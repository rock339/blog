package web

import (
	"archive/zip"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/quvyn/blog/internal/ai"
	"github.com/quvyn/blog/internal/setting"
	"github.com/quvyn/blog/internal/store"
	"github.com/quvyn/blog/internal/util"
)

// adminUpload 上传文件。
func (s *Server) adminUpload(w http.ResponseWriter, r *http.Request) {
	kind := strParam(r, "kind")
	if kind == "" {
		kind = "image"
	}
	if kind != "image" && kind != "media" && kind != "file" {
		failJSON(w, http.StatusBadRequest, "上传类型无效")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	if err := r.ParseMultipartForm(64 << 20); err != nil {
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
	maxMB := setting.Int(s.cfg(r), "upload_max_size", 20)
	if header.Size > int64(maxMB)<<20 {
		failJSON(w, http.StatusBadRequest, fmt.Sprintf("文件不能超过 %dMB", maxMB))
		return
	}
	ext := strings.ToLower(filepath.Ext(header.Filename))
	allowed := s.allowedExt(kind)
	ok := false
	for _, e := range allowed {
		if "."+strings.TrimSpace(e) == ext {
			ok = true
			break
		}
	}
	if !ok {
		failJSON(w, http.StatusBadRequest, "不支持的文件类型")
		return
	}
	sub := kind + "/" + time.Now().Format("200601")
	dir := filepath.Join(s.UploadDir, sub)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		failJSON(w, http.StatusInternalServerError, "目录创建失败")
		return
	}
	base := sanitizeFilename(strings.TrimSuffix(filepath.Base(header.Filename), ext))
	name := base + "-" + util.RandomHex(4) + ext
	full := filepath.Join(dir, name)
	dst, err := os.Create(full)
	if err != nil {
		failJSON(w, http.StatusInternalServerError, "写入失败")
		return
	}
	defer func() { _ = dst.Close() }()
	limit := int64(maxMB) << 20
	n, err := io.Copy(dst, io.LimitReader(file, limit+1))
	if err != nil {
		_ = dst.Close()
		_ = removeFile(full)
		failJSON(w, http.StatusInternalServerError, "写入失败")
		return
	}
	if n > limit {
		_ = dst.Close()
		_ = removeFile(full)
		failJSON(w, http.StatusBadRequest, fmt.Sprintf("文件不能超过 %dMB", maxMB))
		return
	}
	url := "/uploads/" + sub + "/" + name
	if kind == "image" {
		if isHEIC(full) {
			converted, err := convertHEIC(full)
			if err != nil {
				_ = removeFile(full)
				failJSON(w, http.StatusBadRequest, "HEIC 图片解析失败，请先转换为 JPG 或 PNG 再上传")
				return
			}
			name = filepath.Base(converted)
			full = converted
			url = "/uploads/" + sub + "/" + name
		} else if !sniffImageOK(full, ext) {
			_ = removeFile(full)
			failJSON(w, http.StatusBadRequest, "不是有效的图片文件")
			return
		}
		s.maybeWatermark(full, s.cfg(r))
	}
	if s.OSS.Enabled() {
		s.goSafe("ossUpload", func() { _ = s.OSS.Upload(full, sub+"/"+name) })
	}
	okJSON(w, map[string]any{"url": url, "name": name, "size": header.Size})
}

func sanitizeFilename(name string) string {
	name = strings.TrimSpace(name)
	var b strings.Builder
	for _, r := range name {
		if r < 32 || strings.ContainsRune(`/\:*?"<>|`, r) {
			b.WriteRune('-')
			continue
		}
		b.WriteRune(r)
	}
	out := strings.Trim(b.String(), "-. ")
	if out == "" {
		out = "file"
	}
	if len([]rune(out)) > 60 {
		out = string([]rune(out)[:60])
	}
	return out
}

func (s *Server) allowedExt(kind string) []string {
	switch kind {
	case "media":
		return mediaExts
	case "file":
		return fileExts
	}
	return imageExts
}

var (
	imageExts = []string{"jpg", "jpeg", "png", "gif", "webp", "avif", "heic", "heif"}
	mediaExts = []string{"mp4", "webm", "mp3", "wav", "ogg", "m4a", "flac"}
	fileExts  = []string{"pdf", "zip", "7z", "rar", "tar", "gz", "txt", "md", "json", "csv",
		"yml", "yaml", "doc", "docx", "xls", "xlsx", "ppt", "pptx", "py", "js", "css", "sql"}
)

// adminUploads 已上传文件列表。
func (s *Server) adminUploads(w http.ResponseWriter, r *http.Request) {
	kind := strParam(r, "kind")
	page := intParam(r, "page", 1)
	per := intParam(r, "per_page", 40)
	root := s.UploadDir
	if kind != "" {
		root = filepath.Join(s.UploadDir, kind)
	}
	type item struct {
		Name string `json:"name"`
		URL  string `json:"url"`
		Size int64  `json:"size"`
		Time string `json:"time"`
	}
	items := []item{}
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(s.UploadDir, path)
		info, err := d.Info()
		if err != nil {
			return nil
		}
		items = append(items, item{
			Name: filepath.Base(path), URL: "/uploads/" + filepath.ToSlash(rel),
			Size: info.Size(), Time: info.ModTime().Format("2006-01-02 15:04"),
		})
		return nil
	})
	sort.Slice(items, func(i, j int) bool { return items[i].Time > items[j].Time })
	total := len(items)
	start := (page - 1) * per
	if start > total {
		start = total
	}
	end := start + per
	if end > total {
		end = total
	}
	okJSON(w, map[string]any{"items": items[start:end], "total": total, "page": page})
}

// adminUploadDelete 删除文件。
func (s *Server) adminUploadDelete(w http.ResponseWriter, r *http.Request) {
	path := strParam(r, "path")
	if path == "" || strings.Contains(path, "..") {
		failJSON(w, http.StatusBadRequest, "路径无效")
		return
	}
	full := filepath.Join(s.UploadDir, filepath.FromSlash(strings.TrimPrefix(path, "/uploads/")))
	if err := os.Remove(full); err != nil {
		failJSON(w, http.StatusInternalServerError, "删除失败")
		return
	}
	okJSON(w, nil)
}

// referencedUploads 收集被引用的上传路径。
func (s *Server) referencedUploads() map[string]bool {
	refs := map[string]bool{}
	posts, _, _ := s.DB.AdminPosts(store.PostQuery{Page: 1, PerPage: 10000})
	for _, p := range posts {
		for _, u := range extractURLs(p.Content + " " + p.Cover + " " + p.Excerpt) {
			refs[u] = true
		}
	}
	comments, _ := s.DB.AdminComments(store.AdminCommentQuery{Page: 1, PerPage: 10000})
	for _, c := range comments {
		for _, u := range extractURLs(c.Content) {
			refs[u] = true
		}
	}
	moments, _ := s.DB.Moments(1, 1000, true)
	for _, m := range moments {
		for _, u := range m.Images {
			refs[u] = true
		}
		for _, u := range extractURLs(m.Content) {
			refs[u] = true
		}
	}
	for _, p := range s.DB.Projects() {
		for _, u := range extractURLs(p.ReadmeHTML + " " + p.Description) {
			refs[u] = true
		}
	}
	for _, l := range s.DB.AdminLinks("all") {
		for _, u := range extractURLs(l.Avatar) {
			refs[u] = true
		}
	}
	return refs
}

// adminOrphans 孤儿文件。
func (s *Server) adminOrphans(w http.ResponseWriter, r *http.Request) {
	refs := s.referencedUploads()
	type item struct {
		URL  string `json:"url"`
		Size int64  `json:"size"`
		Time string `json:"time"`
	}
	items := []item{}
	_ = filepath.WalkDir(s.UploadDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(s.UploadDir, path)
		url := "/uploads/" + filepath.ToSlash(rel)
		if refs[url] {
			return nil
		}
		info, _ := d.Info()
		items = append(items, item{URL: url, Size: info.Size(), Time: info.ModTime().Format("2006-01-02 15:04")})
		return nil
	})
	okJSON(w, map[string]any{"items": items, "total": len(items)})
}

// adminOrphanClean 清理孤儿文件。
func (s *Server) adminOrphanClean(w http.ResponseWriter, r *http.Request) {
	refs := s.referencedUploads()
	cutoff := time.Now().AddDate(0, 0, -7)
	removed := 0
	_ = filepath.WalkDir(s.UploadDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(s.UploadDir, path)
		url := "/uploads/" + filepath.ToSlash(rel)
		if refs[url] {
			return nil
		}
		info, _ := d.Info()
		if info != nil && info.ModTime().After(cutoff) {
			return nil
		}
		if os.Remove(path) == nil {
			removed++
		}
		return nil
	})
	s.audit(r, "orphan_clean")
	okJSON(w, map[string]any{"removed": removed})
}

// adminBackups 备份列表。
func (s *Server) adminBackups(w http.ResponseWriter, r *http.Request) {
	dir := filepath.Join(s.DataDir, "backups")
	_ = os.MkdirAll(dir, 0o755)
	type item struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
		Time string `json:"time"`
	}
	items := []item{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, _ := e.Info()
		items = append(items, item{e.Name(), info.Size(), info.ModTime().Format("2006-01-02 15:04")})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Time > items[j].Time })
	okJSON(w, map[string]any{"items": items})
}

// 备份保留份数。
const backupKeep = 7

// backupNow 创建数据库备份并清理超期备份。
func (s *Server) backupNow() (string, error) {
	dir := filepath.Join(s.DataDir, "backups")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := "blog-" + time.Now().Format("20060102-150405") + ".db"
	if err := s.DB.BackupTo(filepath.Join(dir, name)); err != nil {
		return "", err
	}
	entries, _ := os.ReadDir(dir)
	names := []string{}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".db") {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	if len(names) > backupKeep {
		for _, old := range names[backupKeep:] {
			_ = os.Remove(filepath.Join(dir, old))
		}
	}
	return name, nil
}

// autoBackup 每天自动备份一次。
func (s *Server) autoBackup() {
	entries, _ := os.ReadDir(filepath.Join(s.DataDir, "backups"))
	latest := time.Time{}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && strings.HasSuffix(e.Name(), ".db") && info.ModTime().After(latest) {
			latest = info.ModTime()
		}
	}
	if time.Since(latest) < 24*time.Hour {
		return
	}
	name, err := s.backupNow()
	if err != nil {
		log.Printf("自动备份失败：%v", err)
		return
	}
	log.Printf("自动备份完成：%s", name)
}

// adminBackupCreate 创建备份。
func (s *Server) adminBackupCreate(w http.ResponseWriter, r *http.Request) {
	name, err := s.backupNow()
	if err != nil {
		failJSON(w, http.StatusInternalServerError, "备份失败："+err.Error())
		return
	}
	s.audit(r, "backup_create")
	okJSON(w, map[string]any{"name": name})
}

// adminBackupDownload 下载备份。
func (s *Server) adminBackupDownload(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(strParam(r, "name"))
	if !strings.HasSuffix(name, ".db") {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(s.DataDir, "backups", name)
	if _, err := os.Stat(full); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeFile(w, r, full)
}

// adminBackupDelete 删除备份。
func (s *Server) adminBackupDelete(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(strParam(r, "name"))
	if !strings.HasSuffix(name, ".db") {
		failJSON(w, http.StatusBadRequest, "参数错误")
		return
	}
	_ = os.Remove(filepath.Join(s.DataDir, "backups", name))
	okJSON(w, nil)
}

// adminExport 导出 JSON / Markdown。
func (s *Server) adminExport(w http.ResponseWriter, r *http.Request) {
	format := strParam(r, "format")
	stamp := time.Now().Format("20060102-1504")
	if format == "md" {
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="posts-`+stamp+`.zip"`)
		zw := zip.NewWriter(w)
		defer func() { _ = zw.Close() }()
		posts, _, _ := s.DB.AdminPosts(store.PostQuery{Page: 1, PerPage: 10000})
		for _, p := range posts {
			f, err := zw.Create(fmt.Sprintf("posts/%04d-%s.md", p.ID, p.Slug))
			if err != nil {
				continue
			}
			tags, _ := json.Marshal(p.Tags)
			front := fmt.Sprintf("---\ntitle: %q\ndate: %s\ntags: %s\nstatus: %s\n---\n\n", p.Title, p.CreatedAt, string(tags), p.Status)
			_, _ = io.WriteString(f, front+p.Content)
		}
		return
	}
	data := map[string]any{
		"exported_at": store.Now(),
		"posts":       s.exportPosts(),
		"categories":  s.DB.Categories(),
		"comments":    s.exportComments(),
		"links":       s.DB.AdminLinks("all"),
		"projects":    s.DB.Projects(),
		"timeline":    s.DB.Timeline(),
		"moments":     s.exportMoments(),
		"settings":    redactedSettings(s.cfg(r)),
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="blog-`+stamp+`.json"`)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(data)
}

func (s *Server) exportPosts() []store.Post {
	posts, _, _ := s.DB.AdminPosts(store.PostQuery{Page: 1, PerPage: 10000})
	return posts
}

func (s *Server) exportComments() []*store.Comment {
	items, _ := s.DB.AdminComments(store.AdminCommentQuery{Page: 1, PerPage: 10000})
	return items
}

func (s *Server) exportMoments() []store.Moment {
	items, _ := s.DB.Moments(1, 1000, true)
	return items
}

// redactedSettings 导出前抹掉密钥类设置，避免备份文件泄漏凭据。
func redactedSettings(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		lower := strings.ToLower(k)
		secret := false
		for _, suffix := range []string{"_key", "_secret", "_password", "_pass", "_token", "_apikey"} {
			if strings.HasSuffix(lower, suffix) {
				secret = true
				break
			}
		}
		if secret {
			out[k] = ""
			continue
		}
		out[k] = v
	}
	return out
}

// adminAudit 审计列表。
func (s *Server) adminAudit(w http.ResponseWriter, r *http.Request) {
	items, total := s.DB.Audits(store.AuditQuery{
		Page: intParam(r, "page", 1), PerPage: intParam(r, "per_page", 30),
		Action: strParam(r, "action"), Search: strParam(r, "q"),
		From: strParam(r, "from"), To: strParam(r, "to"),
	})
	okJSON(w, map[string]any{"items": items, "total": total})
}

// adminAuditCSV 导出审计 CSV。
func (s *Server) adminAuditCSV(w http.ResponseWriter, r *http.Request) {
	items, _ := s.DB.Audits(store.AuditQuery{Page: 1, PerPage: 10000,
		Action: strParam(r, "action"), Search: strParam(r, "q"),
		From: strParam(r, "from"), To: strParam(r, "to")})
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="audit-`+time.Now().Format("20060102")+`.csv"`)
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"时间", "操作者", "动作", "对象", "ID", "详情", "IP"})
	for _, a := range items {
		_ = cw.Write([]string{a.CreatedAt, csvSafe(a.Actor), csvSafe(a.Action), csvSafe(a.TargetType),
			strconv.FormatInt(a.TargetID, 10), csvSafe(a.Detail), csvSafe(a.IP)})
	}
	cw.Flush()
}

// csvSafe 防止 CSV 公式注入。
// 先剥离前导制表/空格/不间断空格再判首个可见字符，否则 " =1+1"、" =HYPERLINK(...)" 等可绕过。
func csvSafe(v string) string {
	if v == "" {
		return v
	}
	trimmed := strings.TrimLeft(v, " \t\r\n\u00a0")
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@':
			return "'" + v
		}
	}
	return v
}

// adminAILogs AI 记录。
func (s *Server) adminAILogs(w http.ResponseWriter, r *http.Request) {
	items, total := s.DB.AILogs(intParam(r, "page", 1), intParam(r, "per_page", 30), strParam(r, "scene"))
	okJSON(w, map[string]any{"items": items, "total": total})
}

// adminAIChat AI 对话。
func (s *Server) adminAIChat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Messages []ai.Message `json:"messages"`
	}
	if err := readJSON(r, &in); err != nil || len(in.Messages) == 0 {
		failJSON(w, http.StatusBadRequest, "参数错误")
		return
	}
	res, err := s.AI.Chat(r.Context(), in.Messages, aiTools(), aiToolRunner{s: s})
	if err != nil {
		failJSON(w, http.StatusBadGateway, err.Error())
		return
	}
	okJSON(w, map[string]any{"reply": res.Reply, "tools": res.Tools})
}

// adminAIModerate 人工触发 AI 审核。
func (s *Server) adminAIModerate(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	c, err := s.DB.CommentByID(id)
	if err != nil {
		failJSON(w, http.StatusNotFound, "评论不存在")
		return
	}
	verdict, reason := s.AI.ModerateComment(r.Context(), c, c.PostTitle)
	s.recordAIVerdict(id, verdict, reason)
	okJSON(w, map[string]any{"verdict": verdict, "reason": reason})
}

// adminAIReply 人工触发 AI 回复。
func (s *Server) adminAIReply(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	c, err := s.DB.CommentByID(id)
	if err != nil {
		failJSON(w, http.StatusNotFound, "评论不存在")
		return
	}
	reply, err := s.AI.ReplyComment(r.Context(), c, c.PostTitle, "")
	if err != nil {
		failJSON(w, http.StatusBadGateway, err.Error())
		return
	}
	aiComment, err := s.aiReplyTo(c, reply)
	if err != nil {
		failJSON(w, http.StatusInternalServerError, "写入失败")
		return
	}
	s.PurgeCache()
	okJSON(w, map[string]any{"reply": reply, "id": aiComment.ID})
}

// stat 文件大小。
func stat(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}
