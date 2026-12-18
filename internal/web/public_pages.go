package web

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/quvyn/blog/internal/markdown"
	"github.com/quvyn/blog/internal/notify"
	"github.com/quvyn/blog/internal/setting"
	"github.com/quvyn/blog/internal/store"
	"github.com/quvyn/blog/internal/util"
)

// home 首页。
func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	if s.serveCachedPage(w, r, cacheHome) {
		return
	}
	d := s.baseData(r, "index")
	per := d.I("posts_per_page", 12)
	if per <= 0 {
		per = d.I("posts_per_page", 12)
	}
	page := pageParam(r)
	posts, total, err := s.db(r).PostsBrief(store.PostQuery{Page: page, PerPage: per})
	if err != nil {
		s.renderPage(w, r, "500.html", d, cacheNone, http.StatusInternalServerError)
		return
	}
	d.Posts = posts
	s.applyDefaultCover(d.Posts)
	d.Pagination = pagination(r, page, per, total)
	d.Title = d.Site.Name
	if d.Site.Subtitle != "" {
		d.Title += " - " + d.Site.Subtitle
	}
	d.Description = d.Site.Description
	d.Keywords = d.Site.Keywords
	d.Canonical = d.Site.URL + "/"
	d.OGImage = d.Site.Avatar
	s.renderPage(w, r, "index.html", d, cacheHome, http.StatusOK)
}

// postsPage 文章列表。
func (s *Server) postsPage(w http.ResponseWriter, r *http.Request) {
	if s.serveCachedPage(w, r, cacheList) {
		return
	}
	d := s.baseData(r, "posts")
	page := pageParam(r)
	per := d.I("posts_per_page", 12)
	q := store.PostQuery{
		Page:     page,
		PerPage:  per,
		Search:   strParam(r, "q"),
		Tag:      strParam(r, "tag"),
		Year:     strParam(r, "year"),
		Category: strParam(r, "category"),
	}
	if q.Search != "" {
		// 带 q 的请求不进页面缓存，与其他搜索入口共用同一限流桶。
		if !s.db(r).RateAllow("search-page", clientIP(r), 60, time.Minute) {
			http.Error(w, "搜索太频繁，请稍后再试", http.StatusTooManyRequests)
			return
		}
	}
	posts, total, _ := s.db(r).PostsBrief(q)
	d.Posts = posts
	s.applyDefaultCover(d.Posts)
	d.Query = q.Search
	d.Tag = q.Tag
	d.Year = q.Year
	d.Pagination = pagination(r, page, per, total)
	d.Title = "文章"
	if q.Search != "" {
		d.Title = "搜索：" + q.Search
	}
	d.Title += " - " + d.Site.Name
	d.Description = "全部文章列表"
	d.Canonical = d.Site.URL + r.URL.RequestURI()
	s.renderPage(w, r, "posts.html", d, cacheList, http.StatusOK)
}

// postDetail 文章详情。
func (s *Server) postDetail(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var postID int64
	if id, convErr := strconv.ParseInt(key, 10, 64); convErr == nil {
		postID = id
	} else if id, err := s.db(r).PostIDBySlug(key); err == nil {
		postID = id
	}
	if postID > 0 && s.serveCachedPage(w, r, cachePost) {
		s.addPostView(postID)
		return
	}
	var p *store.Post
	var err error
	if postID > 0 {
		p, err = s.db(r).PublicPostByID(postID)
	} else {
		p, err = s.db(r).PostBySlug(key)
	}
	if err != nil || p == nil {
		s.page404(w, r, "文章不存在")
		return
	}
	s.addPostView(p.ID)
	res := s.renderMarkdown(p.Content)
	d := s.baseData(r, "post")
	d.Post = p
	d.Page = "post"
	d.PostHTML = template.HTML(res.HTML)
	ld := map[string]any{
		"@context":      "https://schema.org",
		"@type":         "Article",
		"headline":      p.Title,
		"image":         []string{util.AbsURL(d.Site.URL, p.Cover)},
		"datePublished": p.CreatedAt,
		"dateModified":  p.UpdatedAt,
		"author":        map[string]string{"@type": "Person", "name": d.Site.Author},
		"publisher":     map[string]string{"@type": "Organization", "name": d.Site.Name},
	}
	if p.Cover == "" {
		delete(ld, "image")
	}
	if b, err := json.Marshal(ld); err == nil {
		d.JSONLD = template.JS(b)
	}
	for _, t := range res.TOC {
		d.TOC = append(d.TOC, markdown.TOCItem{Level: t.Level, ID: t.ID, Text: t.Text})
	}
	d.Title = p.Title + " - " + d.Site.Name
	d.Description = util.Truncate(util.PlainText(p.Content), 150)
	d.Canonical = fmt.Sprintf("%s/post/%d", d.Site.URL, p.ID)
	cover := p.Cover
	if cover == "" {
		cover = res.FirstImg
	}
	if cover == "" {
		cover = s.db(r).Setting("post_default_cover")
	}
	if cover == "" {
		cover = d.Site.Avatar
	}
	d.OGImage = util.AbsURL(d.Site.URL, cover)
	d.LatestPosts = []store.Post{}

	roots, total := s.db(r).CommentsForPost(p.ID)
	per := d.I("comments_per_page", 20)
	page := pageParam(r)
	d.CommentTotal = total
	d.CommentPages = (total + per - 1) / per
	if d.CommentPages < 1 {
		d.CommentPages = 1
	}
	if page > d.CommentPages {
		page = d.CommentPages
	}
	start := (page - 1) * per
	end := start + per
	if start > len(roots) {
		start = len(roots)
	}
	if end > len(roots) {
		end = len(roots)
	}
	d.Comments = roots[start:end]
	d.CommentPage = page
	prev, next := s.db(r).AdjacentPosts(p)
	d.PrevPost = prev
	d.NextPost = next
	d.LatestPosts = s.db(r).RelatedPosts(p, 4)
	s.applyDefaultCover(d.LatestPosts)
	s.renderPage(w, r, "post.html", d, cachePost, http.StatusOK)
}

// categoriesPage 分类列表。
func (s *Server) categoriesPage(w http.ResponseWriter, r *http.Request) {
	if s.serveCachedPage(w, r, cacheList) {
		return
	}
	d := s.baseData(r, "categories")
	d.Title = "分类 - " + d.Site.Name
	d.Description = "全部分类"
	d.Canonical = d.Site.URL + "/categories"
	s.renderPage(w, r, "categories.html", d, cacheList, http.StatusOK)
}

// categoryPage 分类文章。
func (s *Server) categoryPage(w http.ResponseWriter, r *http.Request) {
	if s.serveCachedPage(w, r, cacheList) {
		return
	}
	slug := r.PathValue("slug")
	cat, err := s.db(r).CategoryBySlug(slug)
	if err != nil {
		s.page404(w, r, "分类不存在")
		return
	}
	page := pageParam(r)
	per := s.settingIntValue("posts_per_page", 12)
	posts, total, _ := s.db(r).PostsBrief(store.PostQuery{Page: page, PerPage: per, Category: slug})
	d := s.baseData(r, "category")
	d.Category = cat
	d.Posts = posts
	s.applyDefaultCover(d.Posts)
	d.Pagination = pagination(r, page, per, total)
	d.Title = cat.Name + " - " + d.Site.Name
	d.Description = util.Truncate(cat.Description, 100)
	d.Canonical = d.Site.URL + "/category/" + slug
	s.renderPage(w, r, "category.html", d, cacheList, http.StatusOK)
}

// tagsPage 标签列表。
func (s *Server) tagsPage(w http.ResponseWriter, r *http.Request) {
	if s.serveCachedPage(w, r, cacheList) {
		return
	}
	d := s.baseData(r, "tags")
	d.Title = "标签 - " + d.Site.Name
	d.Description = "全部标签"
	d.Canonical = d.Site.URL + "/tags"
	s.renderPage(w, r, "tags.html", d, cacheList, http.StatusOK)
}

// tagPage 标签文章。
func (s *Server) tagPage(w http.ResponseWriter, r *http.Request) {
	if s.serveCachedPage(w, r, cacheList) {
		return
	}
	tag := r.PathValue("tag")
	page := pageParam(r)
	per := s.settingIntValue("posts_per_page", 12)
	posts, total, _ := s.db(r).PostsBrief(store.PostQuery{Page: page, PerPage: per, Tag: tag})
	d := s.baseData(r, "tag")
	d.Tag = tag
	d.Posts = posts
	s.applyDefaultCover(d.Posts)
	d.Pagination = pagination(r, page, per, total)
	d.Title = "#" + tag + " - " + d.Site.Name
	d.Description = "标签：" + tag
	d.Canonical = d.Site.URL + "/tag/" + templateURL(tag)
	s.renderPage(w, r, "tag.html", d, cacheList, http.StatusOK)
}

// archivesPage 归档。
func (s *Server) archivesPage(w http.ResponseWriter, r *http.Request) {
	if s.serveCachedPage(w, r, cacheList) {
		return
	}
	year := strParam(r, "year")
	page := pageParam(r)
	per := 500
	posts, total, _ := s.db(r).PostsBrief(store.PostQuery{Page: page, PerPage: per, Year: year})
	groups := []ArchiveGroup{}
	index := map[string]int{}
	for _, p := range posts {
		y := util.YearOf(p.CreatedAt)
		if _, ok := index[y]; !ok {
			index[y] = len(groups)
			groups = append(groups, ArchiveGroup{Year: y})
		}
		i := index[y]
		groups[i].Posts = append(groups[i].Posts, p)
	}
	d := s.baseData(r, "archives")
	d.Archive = groups
	d.Year = year
	d.Pagination = pagination(r, page, per, total)
	d.Title = "归档 - " + d.Site.Name
	d.Description = "按年份浏览全部文章"
	d.Canonical = d.Site.URL + "/archives"
	s.renderPage(w, r, "archives.html", d, cacheList, http.StatusOK)
}

// archiveYear 旧链接跳转。
func (s *Server) archiveYear(w http.ResponseWriter, r *http.Request) {
	year := r.PathValue("year")
	http.Redirect(w, r, "/archives?year="+year, http.StatusMovedPermanently)
}

// searchPage 搜索。
func (s *Server) searchPage(w http.ResponseWriter, r *http.Request) {
	q := strParam(r, "q")
	page := pageParam(r)
	per := s.settingIntValue("posts_per_page", 12)
	posts := []store.Post{}
	total := 0
	if q != "" {
		// 搜索页不走页面缓存，每次都要全表匹配正文，按 IP 限流以免被刷爆。
		if !s.db(r).RateAllow("search-page", clientIP(r), 60, time.Minute) {
			http.Error(w, "搜索太频繁，请稍后再试", http.StatusTooManyRequests)
			return
		}
		posts, total, _ = s.db(r).PostsBrief(store.PostQuery{Page: page, PerPage: per, Search: q})
		s.applyDefaultCover(posts)
	}
	d := s.baseData(r, "search")
	d.Posts = posts
	d.Query = q
	d.Pagination = pagination(r, page, per, total)
	d.Title = "搜索"
	if q != "" {
		d.Title = "搜索：" + q
	}
	d.Title += " - " + d.Site.Name
	d.Description = "站内搜索"
	s.renderPage(w, r, "search.html", d, cacheNone, http.StatusOK)
}

// projectsPage 项目列表。
func (s *Server) projectsPage(w http.ResponseWriter, r *http.Request) {
	if s.serveCachedPage(w, r, cacheList) {
		return
	}
	d := s.baseData(r, "projects")
	d.Projects = s.db(r).Projects()
	d.Title = "项目 - " + d.Site.Name
	d.Description = "开源项目与作品"
	d.Canonical = d.Site.URL + "/projects"
	s.renderPage(w, r, "projects.html", d, cacheList, http.StatusOK)
}

// projectDetail 项目详情。
func (s *Server) projectDetail(w http.ResponseWriter, r *http.Request) {
	if s.serveCachedPage(w, r, cacheList) {
		return
	}
	id := pathID(r)
	p, err := s.db(r).ProjectByID(id)
	if err != nil {
		s.page404(w, r, "项目不存在")
		return
	}
	d := s.baseData(r, "project")
	d.Project = p
	if p.ReadmeHTML != "" {
		d.ProjectMD = template.HTML(p.ReadmeHTML)
	} else {
		d.ProjectMD = template.HTML(s.renderMarkdown(p.Description).HTML)
	}
	d.Title = p.Name + " - " + d.Site.Name
	d.Description = util.Truncate(p.Description, 150)
	d.Canonical = fmt.Sprintf("%s/projects/%d", d.Site.URL, p.ID)
	s.renderPage(w, r, "project.html", d, cacheList, http.StatusOK)
}

// linksPage 友链。
func (s *Server) linksPage(w http.ResponseWriter, r *http.Request) {
	if s.serveCachedPage(w, r, cacheList) {
		return
	}
	d := s.baseData(r, "links")
	d.Links = s.db(r).Links("approved")
	d.Removals = s.db(r).LinkRemovals()
	d.Title = "友链 - " + d.Site.Name
	d.Description = "友情链接"
	d.Canonical = d.Site.URL + "/links"
	s.renderPage(w, r, "links.html", d, cacheList, http.StatusOK)
}

// privacyPage 隐私政策。
func (s *Server) privacyPage(w http.ResponseWriter, r *http.Request) {
	if s.serveCachedPage(w, r, cacheList) {
		return
	}
	d := s.baseData(r, "privacy")
	d.Title = "隐私政策 - " + d.Site.Name
	d.Description = "本站的隐私政策与数据说明"
	d.Canonical = d.Site.URL + "/privacy-policy"
	d.PrivacyHTML = s.privacyHTML(d.Settings)
	s.renderPage(w, r, "privacy.html", d, cacheList, http.StatusOK)
}

// unsubscribePage 邮件退订：GET 只展示确认页，不修改状态，避免邮件客户端预取误触发。
func (s *Server) unsubscribePage(w http.ResponseWriter, r *http.Request) {
	id := int64(intParam(r, "id", 0))
	token := strParam(r, "token")
	d := s.unsubPageData(r)
	if s.validUnsubToken(id, token) {
		d.UnsubReady = true
		d.UnsubID = id
		d.UnsubToken = token
		d.UnsubMsg = "请点击下方按钮确认退订，确认后这条评论的新回复不再发送邮件提醒。"
	} else {
		d.UnsubMsg = "退订链接无效或已失效。"
	}
	s.renderPage(w, r, "unsubscribe.html", d, cacheNone, http.StatusOK)
}

// unsubscribeConfirm 邮件退订：POST 校验来源、签名与频率后修改通知状态。
func (s *Server) unsubscribeConfirm(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		failJSON(w, http.StatusForbidden, "来源校验失败")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, formBodyMax)
	if err := r.ParseForm(); err != nil {
		failJSON(w, http.StatusBadRequest, "表单无效")
		return
	}
	id := int64(util.ParseNonNeg(r.FormValue("id"), 0, 1_000_000))
	token := r.FormValue("token")
	d := s.unsubPageData(r)
	if !s.db(r).RateAllow("unsubscribe", clientIP(r), 10, time.Minute) {
		d.UnsubMsg = "操作太频繁，请稍后再试。"
		s.renderPage(w, r, "unsubscribe.html", d, cacheNone, http.StatusTooManyRequests)
		return
	}
	if !s.validUnsubToken(id, token) {
		d.UnsubMsg = "退订链接无效或已失效。"
		s.renderPage(w, r, "unsubscribe.html", d, cacheNone, http.StatusBadRequest)
		return
	}
	if err := s.db(r).SetCommentNotify(id, false); err != nil {
		d.UnsubMsg = "退订失败，请稍后再试。"
		s.renderPage(w, r, "unsubscribe.html", d, cacheNone, http.StatusInternalServerError)
		return
	}
	d.UnsubOK = true
	d.UnsubMsg = "已退订，这条评论之后的新回复不再发邮件提醒你。"
	s.renderPage(w, r, "unsubscribe.html", d, cacheNone, http.StatusOK)
}

func (s *Server) unsubPageData(r *http.Request) *PageData {
	d := s.baseData(r, "")
	d.Title = "邮件退订 - " + d.Site.Name
	d.Description = "关闭评论回复邮件提醒"
	d.Canonical = d.Site.URL + "/unsubscribe"
	return d
}

func (s *Server) validUnsubToken(id int64, token string) bool {
	secret := s.DB.Setting("unsub_secret")
	return secret != "" && id > 0 && subtle.ConstantTimeCompare([]byte(token), []byte(notify.SignUnsub(secret, id))) == 1
}

// statsPage 站点统计。
func (s *Server) statsPage(w http.ResponseWriter, r *http.Request) {
	if s.serveCachedPage(w, r, cacheList) {
		return
	}
	d := s.baseData(r, "stats")
	d.Title = "站点统计 - " + d.Site.Name
	d.Description = "这个站点的一些数字：文章、评论、浏览量、友链与瞬间"
	d.Canonical = d.Site.URL + "/stats"
	s.renderPage(w, r, "stats.html", d, cacheList, http.StatusOK)
}

// linksApplyPage 友链申请页。
func (s *Server) linksApplyPage(w http.ResponseWriter, r *http.Request) {
	d := s.baseData(r, "links_apply")
	d.Title = "申请友链 - " + d.Site.Name
	d.Description = "友链申请须知"
	d.Canonical = d.Site.URL + "/links/apply"
	s.renderPage(w, r, "links_apply.html", d, cacheNone, http.StatusOK)
}

// momentsPage 瞬间。
func (s *Server) momentsPage(w http.ResponseWriter, r *http.Request) {
	if !setting.Bool(s.cfg(r), "moments_enable") {
		s.page404(w, r, "页面不存在")
		return
	}
	if s.serveCachedPage(w, r, cacheList) {
		return
	}
	page := pageParam(r)
	per := s.settingIntValue("moments_per_page", 10)
	moments, total := s.db(r).Moments(page, per, false)
	d := s.baseData(r, "moments")
	d.Moments = moments
	d.MomentHTML = make(map[int64]template.HTML, len(moments))
	ids := make([]int64, 0, len(moments))
	for _, m := range moments {
		d.MomentHTML[m.ID] = template.HTML(s.renderMarkdown(m.Content).HTML)
		ids = append(ids, m.ID)
	}
	d.MomentComments = s.db(r).CommentsForMoments(ids)
	d.Pagination = pagination(r, page, per, total)
	d.Title = "瞬间 - " + d.Site.Name
	d.Description = "碎片化的记录与近况"
	d.Canonical = d.Site.URL + "/moments"
	s.renderPage(w, r, "moments.html", d, cacheList, http.StatusOK)
}

// photosPage 照片墙。
func (s *Server) photosPage(w http.ResponseWriter, r *http.Request) {
	if s.serveCachedPage(w, r, cacheList) {
		return
	}
	d := s.baseData(r, "photos")
	groups := s.photos()
	total := 0
	for _, g := range groups {
		total += len(g.Photos)
	}
	d.Photos = groups
	d.PhotoTotal = total
	d.Title = "照片 - " + d.Site.Name
	d.Description = "从文章里走出来的照片墙"
	d.Canonical = d.Site.URL + "/photos"
	s.renderPage(w, r, "photos.html", d, cacheList, http.StatusOK)
}

// aboutPage 关于。
func (s *Server) aboutPage(w http.ResponseWriter, r *http.Request) {
	if s.serveCachedPage(w, r, cacheList) {
		return
	}
	cfg := s.cfg(r)
	d := s.baseData(r, "about")
	d.AboutHTML = s.aboutHTML(cfg)
	d.Timeline = s.db(r).Timeline()
	d.Skills = s.skills(cfg)
	projects := s.db(r).Projects()
	if len(projects) > 3 {
		projects = projects[:3]
	}
	d.Projects = projects
	d.Title = "关于 - " + d.Site.Name
	d.Description = util.Truncate(util.PlainText(cfg["about_intro"]), 150)
	d.Canonical = d.Site.URL + "/about"
	s.renderPage(w, r, "about.html", d, cacheList, http.StatusOK)
}

// 小工具

func (s *Server) settingIntValue(key string, def int) int {
	if n := setting.Int(s.DB.Settings(), key, 0); n > 0 {
		return n
	}
	return def
}

// applyDefaultCover 为没有封面的文章补默认图。
func (s *Server) applyDefaultCover(posts []store.Post) {
	def := strings.TrimSpace(s.DB.Setting("post_default_cover"))
	if def == "" {
		return
	}
	for i := range posts {
		if posts[i].Cover == "" {
			posts[i].Cover = def
		}
	}
}

func templateURL(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, " ", "%20"), "#", "%23")
}
