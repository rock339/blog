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
	if err := os.MkdirAll(dir, 0o750); err != nil {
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
	if _, err := io.Copy(dst, io.LimitReader(file, int64(maxMB)<<20)); err != nil {
		failJSON(w, http.StatusInternalServerError, "写入失败")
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
	s.invalidateUploadsCache()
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

type uploadItem struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Size    int64  `json:"size"`
	Time    string `json:"time"`
	modTime time.Time
}

type uploadListCache struct {
	items []uploadItem
	at    time.Time
}

const uploadListTTL = 15 * time.Second

// getUploadItems 返回上传文件列表；短时缓存避免每次翻页都全盘遍历。
func (s *Server) getUploadItems(kind string) []uploadItem {
	s.uploadsMu.Lock()
	if c, ok := s.uploadsCache[kind]; ok && time.Since(c.at) < uploadListTTL {
		items := c.items
		s.uploadsMu.Unlock()
		return items
	}
	s.uploadsMu.Unlock()

	root := s.UploadDir
	if kind != "" {
		root = filepath.Join(s.UploadDir, kind)
	}
	items := []uploadItem{}
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(s.UploadDir, path)
		if err != nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		items = append(items, uploadItem{
			Name: filepath.Base(path), URL: "/uploads/" + filepath.ToSlash(rel),
			Size: info.Size(), Time: info.ModTime().Format("2006-01-02 15:04"), modTime: info.ModTime(),
		})
		return nil
	})
	sort.Slice(items, func(i, j int) bool {
		if !items[i].modTime.Equal(items[j].modTime) {
			return items[i].modTime.After(items[j].modTime)
		}
		return items[i].Name < items[j].Name
	})
	s.uploadsMu.Lock()
	if s.uploadsCache == nil {
		s.uploadsCache = map[string]uploadListCache{}
	}
	s.uploadsCache[kind] = uploadListCache{items: items, at: time.Now()}
	s.uploadsMu.Unlock()
	return items
}

func (s *Server) invalidateUploadsCache() {
	s.uploadsMu.Lock()
	s.uploadsCache = nil
	s.uploadsMu.Unlock()
}

// adminUploads 已上传文件列表。
func (s *Server) adminUploads(w http.ResponseWriter, r *http.Request) {
	kind := strParam(r, "kind")
	page := intParam(r, "page", 1)
	per := intParam(r, "per_page", 40)
	items := s.getUploadItems(kind)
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
	s.invalidateUploadsCache()
	okJSON(w, nil)
}

// referencedUploads 收集被引用的上传路径（只读取文本列，不加载完整对象）。
func (s *Server) referencedUploads() map[string]bool {
	refs := map[string]bool{}
	for _, text := range s.DB.UploadReferenceTexts() {
		for _, u := range extractURLs(text) {
			refs[u] = true
		}
	}
	return refs
}

// cachedUploadRefs 缓存引用集合，避免重复扫描全站正文；内容变更时随派生缓存失效。
func (s *Server) cachedUploadRefs() map[string]bool {
	if v, ok := s.derived.Get("upload_refs"); ok {
		if refs, ok := v.(map[string]bool); ok {
			return refs
		}
	}
	refs := s.referencedUploads()
	s.derived.Set("upload_refs", refs, 30*time.Second)
	return refs
}

// adminOrphans 孤儿文件。
func (s *Server) adminOrphans(w http.ResponseWriter, r *http.Request) {
	refs := s.cachedUploadRefs()
	type item struct {
		URL  string `json:"url"`
		Size int64  `json:"size"`
		Time string `json:"time"`
	}
	items := []item{}
	for _, f := range s.getUploadItems("") {
		if refs[f.URL] {
			continue
		}
		items = append(items, item{URL: f.URL, Size: f.Size, Time: f.Time})
	}
	okJSON(w, map[string]any{"items": items, "total": len(items)})
}

// adminOrphanClean 清理孤儿文件。
func (s *Server) adminOrphanClean(w http.ResponseWriter, r *http.Request) {
	s.derived.Delete("upload_refs")
	s.invalidateUploadsCache()
	refs := s.referencedUploads()
	cutoff := time.Now().AddDate(0, 0, -7)
	removed := 0
	for _, f := range s.getUploadItems("") {
		if refs[f.URL] {
			continue
		}
		if f.modTime.After(cutoff) {
			continue
		}
		full := filepath.Join(s.UploadDir, filepath.FromSlash(strings.TrimPrefix(f.URL, "/uploads/")))
		if os.Remove(full) == nil {
			removed++
		}
	}
	s.invalidateUploadsCache()
	s.audit(r, "orphan_clean")
	okJSON(w, map[string]any{"removed": removed})
}

// adminBackups 备份列表。
func (s *Server) adminBackups(w http.ResponseWriter, r *http.Request) {
	dir := filepath.Join(s.DataDir, "backups")
	_ = os.MkdirAll(dir, 0o750)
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
		info, err := e.Info()
		if err != nil {
			continue
		}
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
	if err := os.MkdirAll(dir, 0o750); err != nil {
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
		posts, _, _ := s.db(r).AdminPostsFull(store.PostQuery{Page: 1, PerPage: 10000})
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
		"exported_at":   store.Now(),
		"posts":         s.exportPosts(),
		"categories":    s.db(r).Categories(),
		"comments":      s.exportComments(),
		"links":         s.db(r).AdminLinks("all"),
		"projects":      s.db(r).Projects(),
		"timeline":      s.db(r).Timeline(),
		"moments":       s.exportMoments(),
		"subscriptions": s.db(r).Subscriptions(),
		"todos":         s.db(r).Todos(),
		"settings":      redactedSettings(s.cfg(r)),
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="blog-`+stamp+`.json"`)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(data)
}

func (s *Server) exportPosts() []store.Post {
	posts, _, _ := s.DB.AdminPostsFull(store.PostQuery{Page: 1, PerPage: 10000})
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
	items, total := s.db(r).Audits(store.AuditQuery{
		Page: intParam(r, "page", 1), PerPage: intParam(r, "per_page", 30),
		Action: strParam(r, "action"), Search: strParam(r, "q"),
		From: strParam(r, "from"), To: strParam(r, "to"),
	})
	okJSON(w, map[string]any{"items": items, "total": total})
}

// adminAuditCSV 导出审计 CSV。
func (s *Server) adminAuditCSV(w http.ResponseWriter, r *http.Request) {
	items, _ := s.db(r).Audits(store.AuditQuery{Page: 1, PerPage: 10000,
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
	items, total := s.db(r).AILogs(intParam(r, "page", 1), intParam(r, "per_page", 30), strParam(r, "scene"))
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
	c, err := s.db(r).CommentByID(id)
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
	c, err := s.db(r).CommentByID(id)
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
	s.invalidateCommentCaches(c.PostID, c.MomentID)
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
