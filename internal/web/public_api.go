package web

import (
	"context"
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/quvyn/blog/internal/auth"
	"github.com/quvyn/blog/internal/setting"
	"github.com/quvyn/blog/internal/store"
	"github.com/quvyn/blog/internal/util"
)

// apiCaptcha 评论验证码。
func (s *Server) apiCaptcha(w http.ResponseWriter, r *http.Request) {
	if !setting.Bool(s.cfg(r), "comment_captcha") {
		okJSON(w, map[string]any{"enabled": false})
		return
	}
	if !s.db(r).RateAllow("captcha", clientIP(r), 30, time.Minute) {
		failJSON(w, http.StatusTooManyRequests, "请求太频繁")
		return
	}
	cap, err := auth.NewCaptcha()
	if err != nil {
		failJSON(w, http.StatusInternalServerError, "验证码生成失败")
		return
	}
	s.db(r).SaveCaptcha(cap.Nonce, auth.AnswerHash(cap.Nonce, cap.Answer), time.Now().Add(5*time.Minute).Unix())
	okJSON(w, map[string]any{
		"enabled": true,
		"nonce":   cap.Nonce,
		"image":   "data:image/png;base64," + base64.StdEncoding.EncodeToString(cap.PNG),
	})
}

// apiSearch 搜索建议。
func (s *Server) apiSearch(w http.ResponseWriter, r *http.Request) {
	if !s.db(r).RateAllow("search", clientIP(r), 60, time.Minute) {
		failJSON(w, http.StatusTooManyRequests, "搜索太频繁，请稍后再试")
		return
	}
	q := strParam(r, "q")
	if q == "" {
		okJSON(w, map[string]any{"items": []any{}})
		return
	}
	posts, _, _ := s.db(r).PostsBrief(store.PostQuery{Page: 1, PerPage: 8, Search: q})
	items := make([]map[string]any, 0, len(posts))
	for _, p := range posts {
		items = append(items, map[string]any{
			"id":    p.ID,
			"title": p.Title,
			"date":  util.DateISO(p.CreatedAt),
			"url":   fmt.Sprintf("/post/%d", p.ID),
		})
	}
	okJSON(w, map[string]any{"items": items})
}

// submitComment 提交评论。
type commentInput struct {
	PostID        int64  `json:"post_id"`
	MomentID      int64  `json:"moment_id"`
	ParentID      int64  `json:"parent_id"`
	Author        string `json:"author"`
	Email         string `json:"email"`
	Website       string `json:"website"`
	Content       string `json:"content"`
	Private       bool   `json:"private"`
	Notify        bool   `json:"notify"`
	CaptchaNonce  string `json:"captcha_nonce"`
	CaptchaAnswer string `json:"captcha_answer"`
	Honeypot      string `json:"website_confirm"`
}

var emailRe = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]{2,}$`)

func (s *Server) submitComment(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg(r)
	if !setting.Bool(cfg, "comments_enabled") {
		failJSON(w, http.StatusForbidden, "评论功能已关闭")
		return
	}
	if !sameOrigin(r) {
		failJSON(w, http.StatusForbidden, "来源校验失败")
		return
	}
	var in commentInput
	if err := readJSON(r, &in); err != nil {
		failJSON(w, http.StatusBadRequest, "参数格式错误")
		return
	}
	if strings.TrimSpace(in.Honeypot) != "" {
		okJSON(w, map[string]any{"status": "approved", "message": "评论已提交"})
		return
	}
	ip := clientIP(r)
	content := strings.TrimSpace(in.Content)
	if len([]rune(content)) < 2 {
		failJSON(w, http.StatusBadRequest, "评论内容太短")
		return
	}
	maxLen := setting.Int(cfg, "comment_max_length", 2000)
	if len([]rune(content)) > maxLen {
		failJSON(w, http.StatusBadRequest, fmt.Sprintf("评论最多 %d 字", maxLen))
		return
	}
	author := strings.TrimSpace(in.Author)
	if author == "" {
		author = "匿名"
	}
	if len([]rune(author)) > 32 {
		failJSON(w, http.StatusBadRequest, "昵称过长")
		return
	}
	email := strings.TrimSpace(in.Email)
	if email != "" && !emailRe.MatchString(email) {
		failJSON(w, http.StatusBadRequest, "邮箱格式不正确")
		return
	}
	website := strings.TrimSpace(in.Website)
	if website != "" && !strings.HasPrefix(website, "http://") && !strings.HasPrefix(website, "https://") {
		website = "https://" + website
	}
	if setting.Bool(cfg, "comment_captcha") {
		hash, ok := s.db(r).ConsumeCaptcha(in.CaptchaNonce)
		if !ok || !constantTimeEq(hash, auth.AnswerHash(in.CaptchaNonce, in.CaptchaAnswer)) {
			failJSON(w, http.StatusBadRequest, "验证码不正确或已过期")
			return
		}
	}

	var post *store.Post
	if in.PostID > 0 {
		p, err := s.db(r).PublicPostByID(in.PostID)
		if err != nil {
			failJSON(w, http.StatusNotFound, "文章不存在")
			return
		}
		if !p.AllowComment {
			failJSON(w, http.StatusForbidden, "这篇文章已关闭评论")
			return
		}
		post = p
	}
	if in.MomentID > 0 {
		if _, err := s.db(r).MomentByID(in.MomentID); err != nil {
			failJSON(w, http.StatusNotFound, "瞬间不存在")
			return
		}
	}
	if in.PostID == 0 && in.MomentID == 0 {
		failJSON(w, http.StatusBadRequest, "缺少评论目标")
		return
	}
	parentID := in.ParentID
	if parentID > 0 {
		parent, err := s.db(r).CommentByID(parentID)
		if err != nil || parent.Status != "approved" || parent.DeletedAt != "" {
			failJSON(w, http.StatusBadRequest, "回复的评论不存在")
			return
		}
		if parent.PostID != in.PostID || parent.MomentID != in.MomentID || parent.ProjectID != 0 {
			failJSON(w, http.StatusBadRequest, "回复的评论不属于当前内容")
			return
		}
	}
	if in.Private && !setting.Bool(cfg, "comment_private") {
		in.Private = false
	}
	status := "approved"
	if setting.Bool(cfg, "comment_moderation") {
		status = "pending"
	}
	if setting.Bool(cfg, "sensitive_filter_enabled") {
		for _, w := range splitLines(cfg["sensitive_words"]) {
			if w != "" && strings.Contains(content, w) {
				status = "pending"
				break
			}
		}
	}
	hash := util.HashEmail(email)
	identity := s.db(r).IdentityByHash(hash)
	if identity != nil && identity.Author != "" && email != "" {
		author = identity.Author
	}
	// 只有通过全部校验、即将落库的评论才消耗限流配额，避免无效请求误伤后续合法提交。
	if !s.db(r).RateAllow("comment", ip, 1, time.Duration(setting.Int(cfg, "comment_cooldown", 20))*time.Second) {
		failJSON(w, http.StatusTooManyRequests, "评论太快了，请稍后再试")
		return
	}
	comment := &store.Comment{
		PostID:     in.PostID,
		MomentID:   in.MomentID,
		ParentID:   parentID,
		Author:     author,
		Email:      email,
		EmailHash:  hash,
		Website:    website,
		Content:    content,
		Status:     status,
		Private:    in.Private,
		Notify:     in.Notify,
		IPText:     ip,
		IPLocation: "",
		UserAgent:  r.UserAgent(),
		UALabel:    util.UALabel(r.UserAgent()),
		CreatedAt:  store.Now(),
	}
	if err := s.db(r).CreateComment(comment); err != nil {
		failJSON(w, http.StatusInternalServerError, "评论保存失败")
		return
	}
	s.db(r).UpsertIdentity(hash, email, author)
	s.derived.Delete("upload_refs")
	if status == "approved" && !comment.Private {
		s.invalidateCommentCaches(comment.PostID, comment.MomentID)
	}
	s.goSafe("ipLocation", func() { s.fillIPLocation(comment.ID, ip) })
	s.afterComment(r, comment, post)
	msg := "评论已发布"
	if status == "pending" {
		msg = "评论已提交，审核通过后显示"
	}
	okJSON(w, map[string]any{"status": status, "message": msg, "id": comment.ID})
}

// afterComment 评论后置处理（AI 审核 / 通知）。
func (s *Server) afterComment(r *http.Request, c *store.Comment, p *store.Post) {
	cfg := s.cfg(r)
	if setting.Bool(cfg, "ai_enabled") && setting.Bool(cfg, "ai_comment_moderation") && c.Status == "pending" {
		s.goSafe("aiModerate", func() { s.aiModerate(context.WithoutCancel(r.Context()), c, p) })
	}
	s.goSafe("barkComment", func() { s.Bark.NotifyComment(c, p) })
	if setting.Bool(cfg, "mail_on_comment") {
		s.goSafe("mailComment", func() { s.Mail.NotifyComment(c, p) })
	}
	// 访客回复别人且直接通过审核时，立即通知被回复者
	if c.ParentID > 0 && c.Status == "approved" && setting.Bool(cfg, "mail_on_reply") {
		if parent, err := s.db(r).CommentByID(c.ParentID); err == nil {
			s.goSafe("mailReply", func() { s.Mail.NotifyReply(parent, c) })
		}
	}
}

// likeMoment 瞬间点赞。
func (s *Server) likeMoment(w http.ResponseWriter, r *http.Request) {
	if !setting.Bool(s.cfg(r), "moments_likes") {
		failJSON(w, http.StatusForbidden, "点赞已关闭")
		return
	}
	if !sameOrigin(r) {
		failJSON(w, http.StatusForbidden, "来源校验失败")
		return
	}
	id := pathID(r)
	if id <= 0 {
		failJSON(w, http.StatusBadRequest, "参数错误")
		return
	}
	// 限流键必须使用服务端可推导的身份（IP）。旧实现用浏览器 Cookie 派生投票键，
	// 客户端不带 Cookie / 每次换 Cookie 即可完全绕过限流。
	if !s.db(r).RateAllow("moment-like", clientIP(r), 30, time.Hour) {
		failJSON(w, http.StatusTooManyRequests, "操作太频繁")
		return
	}
	likes := s.db(r).LikeMoment(id)
	s.cache.InvalidatePath("/moments")
	okJSON(w, map[string]any{"likes": likes})
}

// uploadCommentImage 评论图片上传。
func (s *Server) uploadCommentImage(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg(r)
	if !setting.Bool(cfg, "comment_image_upload") {
		failJSON(w, http.StatusForbidden, "评论图片已关闭")
		return
	}
	if !sameOrigin(r) {
		failJSON(w, http.StatusForbidden, "来源校验失败")
		return
	}
	ip := clientIP(r)
	if !s.db(r).RateAllow("comment-image", ip, 10, time.Hour) {
		failJSON(w, http.StatusTooManyRequests, "上传太频繁")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 6<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		failJSON(w, http.StatusBadRequest, "上传内容无效")
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	file, header, err := r.FormFile("file")
	if err != nil {
		failJSON(w, http.StatusBadRequest, "缺少文件")
		return
	}
	defer func() { _ = file.Close() }()
	if header.Size > 5<<20 {
		failJSON(w, http.StatusBadRequest, "图片不能超过 5MB")
		return
	}
	ext := strings.ToLower(filepath.Ext(header.Filename))
	allowed := false
	for _, e := range imageExts {
		if "."+e == ext {
			allowed = true
			break
		}
	}
	if !allowed {
		failJSON(w, http.StatusBadRequest, "不支持的图片格式")
		return
	}
	dir := filepath.Join(s.UploadDir, "comment", time.Now().Format("200601"))
	_ = os.MkdirAll(dir, 0o750)
	name := util.RandomHex(8) + ext
	full := filepath.Join(dir, name)
	dst, err := os.Create(full)
	if err != nil {
		failJSON(w, http.StatusInternalServerError, "保存失败")
		return
	}
	defer func() { _ = dst.Close() }()
	if _, err := io.Copy(dst, io.LimitReader(file, 8<<20)); err != nil {
		failJSON(w, http.StatusInternalServerError, "写入失败")
		return
	}
	// 魔数校验：拒绝伪装成图片的非图片内容
	if isHEIC(full) {
		sniffed := sniffImageOK(full, ".heic") || sniffImageOK(full, ".heif")
		if !sniffed {
			_ = removeFile(full)
			failJSON(w, http.StatusBadRequest, "不是有效的图片文件")
			return
		}
	} else if !sniffImageOK(full, ext) {
		_ = removeFile(full)
		failJSON(w, http.StatusBadRequest, "不是有效的图片文件")
		return
	}
	if isHEIC(full) {
		_ = dst.Close()
		converted, err := convertHEIC(full)
		if err != nil {
			_ = removeFile(full)
			failJSON(w, http.StatusBadRequest, "HEIC 图片解析失败，请先转换为 JPG 或 PNG 再上传")
			return
		}
		name = filepath.Base(converted)
	}
	sub := "comment/" + time.Now().Format("200601")
	s.invalidateUploadsCache()
	url := "/uploads/" + sub + "/" + name
	if s.OSS.Enabled() {
		s.goSafe("ossUpload", func() { _ = s.OSS.Upload(filepath.Join(dir, name), sub+"/"+name) })
	}
	okJSON(w, map[string]any{"url": url})
}

// linksApply 友链申请提交。
func (s *Server) linksApply(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg(r)
	if !setting.Bool(cfg, "links_apply_enable") {
		failJSON(w, http.StatusForbidden, "暂未开放友链申请")
		return
	}
	if !sameOrigin(r) {
		failJSON(w, http.StatusForbidden, "来源校验失败")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, formBodyMax)
	if err := r.ParseForm(); err != nil {
		failJSON(w, http.StatusBadRequest, "表单无效")
		return
	}
	ip := clientIP(r)
	limit := setting.Int(cfg, "links_hour_limit", 3)
	if limit <= 0 {
		limit = 3
	}
	if !s.db(r).RateAllow("link-apply", ip, limit, time.Hour) {
		failJSON(w, http.StatusTooManyRequests, "申请太频繁，请稍后再试")
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	url := strings.TrimSpace(r.FormValue("url"))
	desc := strings.TrimSpace(r.FormValue("description"))
	avatar := strings.TrimSpace(r.FormValue("avatar"))
	email := strings.TrimSpace(r.FormValue("email"))
	if name == "" || url == "" {
		failJSON(w, http.StatusBadRequest, "站点名称和地址必填")
		return
	}
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		failJSON(w, http.StatusBadRequest, "站点地址需以 http(s):// 开头")
		return
	}
	if avatar != "" && !strings.HasPrefix(avatar, "http://") && !strings.HasPrefix(avatar, "https://") {
		failJSON(w, http.StatusBadRequest, "头像需为完整 URL")
		return
	}
	if email != "" && !emailRe.MatchString(email) {
		failJSON(w, http.StatusBadRequest, "邮箱格式不正确")
		return
	}
	link := &store.Link{
		Name: name, URL: url, Description: desc, Avatar: avatar, Email: email,
		Status: "pending", IPText: ip,
	}
	if err := s.db(r).SaveLink(link); err != nil {
		failJSON(w, http.StatusInternalServerError, "提交失败")
		return
	}
	s.goSafe("barkLinkApply", func() {
		s.Bark.NotifyEvent("link_apply", "新的友链申请", fmt.Sprintf("%s 申请友链：%s", name, desc), url, 0)
	})
	if setting.Bool(cfg, "mail_on_link") {
		s.goSafe("mailLinkApply", func() { s.Mail.NotifyLinkApply(link) })
	}
	okJSON(w, map[string]any{"message": "申请已提交，审核通过后会展示"})
}

// feedOptions 订阅输出配置。
type feedOptions struct {
	Mode       string
	Limit      int
	Images     bool
	Categories bool
	Copyright  string
}

func (s *Server) feedOptions(cfg map[string]string) feedOptions {
	opt := feedOptions{
		Mode:       cfg["feed_mode"],
		Limit:      setting.Int(cfg, "feed_items", 20),
		Images:     true,
		Categories: true,
		Copyright:  "",
	}
	if opt.Mode != "full" {
		opt.Mode = "summary"
	}
	if opt.Limit <= 0 {
		opt.Limit = 20
	}
	if opt.Limit > 50 {
		opt.Limit = 50
	}
	return opt
}

var feedImageRe = regexp.MustCompile(`(?is)<img[^>]*>`)

// feedTime 解析文章时间。
func feedTime(raw string) time.Time {
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", raw, time.Local); err == nil {
		return t
	}
	return time.Now()
}

// absoluteFeedHTML 把站内相对链接改成绝对地址，保证阅读器可访问。
func absoluteFeedHTML(src, base string) string {
	src = strings.ReplaceAll(src, `src="/`, `src="`+base+`/`)
	src = strings.ReplaceAll(src, `href="/`, `href="`+base+`/`)
	return src
}

// feedSummary 条目摘要。
func feedSummary(p store.Post) string {
	if text := strings.TrimSpace(p.Excerpt); text != "" {
		return text
	}
	return util.Truncate(util.PlainText(p.Content), 300)
}

// feedContent 条目正文（摘要或全文 HTML）。
func (s *Server) feedContent(p store.Post, opt feedOptions, siteURL string) string {
	if opt.Mode != "full" {
		return html.EscapeString(feedSummary(p))
	}
	out := absoluteFeedHTML(s.renderMarkdown(p.Content).HTML, siteURL)
	if !opt.Images {
		out = feedImageRe.ReplaceAllString(out, "")
	}
	return out
}

func feedCDATA(s string) string {
	return strings.ReplaceAll(s, "]]>", "]]]]><![CDATA[>")
}

// feedXML RSS 2.0。
func (s *Server) feedXML(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	addVary(w.Header())
	if s.serveCachedBody(w, r, "") {
		return
	}
	opt := s.feedOptions(s.cfg(r))
	posts, _, _ := s.db(r).Posts(store.PostQuery{Page: 1, PerPage: opt.Limit})
	site := s.siteInfoFrom(s.cfg(r))
	updated := time.Now()
	if len(posts) > 0 {
		updated = feedTime(posts[0].UpdatedAt)
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom" xmlns:content="http://purl.org/rss/1.0/modules/content/">` + "\n<channel>\n")
	b.WriteString("<title>" + html.EscapeString(site.Name) + "</title>\n")
	b.WriteString("<link>" + html.EscapeString(site.URL) + "</link>\n")
	b.WriteString("<description>" + html.EscapeString(site.Description) + "</description>\n")
	b.WriteString("<language>zh-CN</language>\n")
	b.WriteString("<lastBuildDate>" + updated.Format(time.RFC1123Z) + "</lastBuildDate>\n")
	b.WriteString("<generator>Quvyn</generator>\n")
	b.WriteString(`<atom:link href="` + html.EscapeString(site.URL) + `/feed.xml" rel="self" type="application/rss+xml"/>` + "\n")
	if opt.Copyright != "" {
		b.WriteString("<copyright>" + html.EscapeString(opt.Copyright) + "</copyright>\n")
	}
	for _, p := range posts {
		link := fmt.Sprintf("%s/post/%d", site.URL, p.ID)
		b.WriteString("<item>\n")
		b.WriteString("<title>" + html.EscapeString(p.Title) + "</title>\n")
		b.WriteString("<link>" + html.EscapeString(link) + "</link>\n")
		b.WriteString(`<guid isPermaLink="true">` + html.EscapeString(link) + "</guid>\n")
		b.WriteString("<pubDate>" + feedTime(p.CreatedAt).Format(time.RFC1123Z) + "</pubDate>\n")
		if opt.Categories {
			for _, tag := range p.Tags {
				b.WriteString("<category>" + html.EscapeString(tag) + "</category>\n")
			}
		}
		b.WriteString("<description>" + html.EscapeString(feedSummary(p)) + "</description>\n")
		if opt.Mode == "full" {
			b.WriteString("<content:encoded><![CDATA[" + feedCDATA(s.feedContent(p, opt, site.URL)) + "]]></content:encoded>\n")
		}
		b.WriteString("</item>\n")
	}
	b.WriteString("</channel></rss>")
	body := []byte(b.String())
	gz := s.cachePut(r, body, cacheFeed)
	if acceptsGzip(r) && len(gz) > 0 {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(gz)
		return
	}
	_, _ = w.Write(body)
}

// feedAtom Atom 1.0。
func (s *Server) feedAtom(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/atom+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	addVary(w.Header())
	if s.serveCachedBody(w, r, "") {
		return
	}
	opt := s.feedOptions(s.cfg(r))
	posts, _, _ := s.db(r).Posts(store.PostQuery{Page: 1, PerPage: opt.Limit})
	site := s.siteInfoFrom(s.cfg(r))
	updated := time.Now()
	if len(posts) > 0 {
		updated = feedTime(posts[0].UpdatedAt)
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	b.WriteString(`<feed xmlns="http://www.w3.org/2005/Atom">` + "\n")
	b.WriteString("<title>" + html.EscapeString(site.Name) + "</title>\n")
	b.WriteString("<subtitle>" + html.EscapeString(site.Description) + "</subtitle>\n")
	b.WriteString(`<link href="` + html.EscapeString(site.URL) + `"/>` + "\n")
	b.WriteString(`<link rel="self" href="` + html.EscapeString(site.URL) + `/atom.xml"/>` + "\n")
	b.WriteString("<id>" + html.EscapeString(site.URL) + "/</id>\n")
	b.WriteString("<updated>" + updated.Format(time.RFC3339) + "</updated>\n")
	b.WriteString("<author><name>" + html.EscapeString(site.Author) + "</name>")
	if site.URL != "" {
		b.WriteString("<uri>" + html.EscapeString(site.URL) + "</uri>")
	}
	b.WriteString("</author>\n")
	b.WriteString("<generator>Quvyn</generator>\n")
	for _, p := range posts {
		link := fmt.Sprintf("%s/post/%d", site.URL, p.ID)
		b.WriteString("<entry>\n")
		b.WriteString("<title>" + html.EscapeString(p.Title) + "</title>\n")
		b.WriteString(`<link href="` + html.EscapeString(link) + `"/>` + "\n")
		b.WriteString("<id>" + html.EscapeString(link) + "</id>\n")
		t := feedTime(p.CreatedAt)
		b.WriteString("<published>" + t.Format(time.RFC3339) + "</published>\n")
		b.WriteString("<updated>" + feedTime(p.UpdatedAt).Format(time.RFC3339) + "</updated>\n")
		if opt.Categories {
			for _, tag := range p.Tags {
				b.WriteString(`<category term="` + html.EscapeString(tag) + `"/>` + "\n")
			}
		}
		b.WriteString(`<summary type="html">` + html.EscapeString(feedSummary(p)) + "</summary>\n")
		if opt.Mode == "full" {
			b.WriteString(`<content type="html">` + html.EscapeString(s.feedContent(p, opt, site.URL)) + "</content>\n")
		}
		b.WriteString("</entry>\n")
	}
	b.WriteString("</feed>")
	body := []byte(b.String())
	gz := s.cachePut(r, body, cacheFeed)
	if acceptsGzip(r) && len(gz) > 0 {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(gz)
		return
	}
	_, _ = w.Write(body)
}

// sitemap 站点地图。
func (s *Server) sitemap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	addVary(w.Header())
	if s.serveCachedBody(w, r, "") {
		return
	}
	site := s.siteInfoFrom(s.cfg(r))
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	add := func(loc, lastmod string) {
		b.WriteString("<url><loc>" + html.EscapeString(loc) + "</loc>")
		if lastmod != "" {
			b.WriteString("<lastmod>" + lastmod + "</lastmod>")
		}
		b.WriteString("</url>\n")
	}
	add(site.URL+"/", "")
	for _, path := range []string{"/posts", "/archives", "/categories", "/tags", "/projects", "/links", "/moments", "/photos", "/about", "/privacy-policy", "/stats"} {
		add(site.URL+path, "")
	}
	for _, p := range s.db(r).PostRefs() {
		add(fmt.Sprintf("%s/post/%d", site.URL, p.ID), util.DateISO(p.UpdatedAt))
	}
	for _, c := range s.db(r).Categories() {
		add(site.URL+"/category/"+c.Slug, "")
	}
	for _, t := range s.db(r).Tags() {
		add(site.URL+"/tag/"+t.Name, "")
	}
	b.WriteString("</urlset>")
	body := []byte(b.String())
	gz := s.cachePut(r, body, cacheFeed)
	if acceptsGzip(r) && len(gz) > 0 {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(gz)
		return
	}
	_, _ = w.Write(body)
}

// robots robots.txt。
func (s *Server) robots(w http.ResponseWriter, r *http.Request) {
	site := s.siteInfoFrom(s.cfg(r))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "User-agent: *\nAllow: /\nDisallow: /"+s.AdminPath+"/\nSitemap: "+site.URL+"/sitemap.xml\n")
}

// fillIPLocation 异步补全 IP 归属地。
func (s *Server) fillIPLocation(commentID int64, ip string) {
	loc := s.ipLocation(ip)
	if loc == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = s.DB.SQL().ExecContext(ctx, `UPDATE comments SET ip_location=? WHERE id=?`, loc, commentID)
}
