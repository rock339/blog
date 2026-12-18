package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/subtle"
	"encoding/json"
	"hash/fnv"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/quvyn/blog/internal/ai"
	"github.com/quvyn/blog/internal/bark"
	"github.com/quvyn/blog/internal/notify"
	"github.com/quvyn/blog/internal/oss"
	"github.com/quvyn/blog/internal/render"
	"github.com/quvyn/blog/internal/setting"
	"github.com/quvyn/blog/internal/store"
)

// Server HTTP 服务。
type Server struct {
	DB        *store.DB
	Engine    *render.Engine
	Assets    fs.FS
	Version   string
	AdminPath string
	DataDir   string
	UploadDir string

	Bark *bark.Service
	AI   *ai.Service
	OSS  *oss.Service
	Mail *notify.Mailer

	cache   *pageCache
	derived *derivedCache
	cancel  context.CancelFunc

	uploadsMu    sync.Mutex
	uploadsCache map[string]uploadListCache
	views        viewCounter
	viewsDone    chan struct{}
	staticGz     sync.Map // 静态资源预压缩缓存：路径 -> []byte
	staticHashes sync.Map // 静态资源内容指纹：路径 -> string
	logCount     atomic.Uint64
	adminHead    []byte
	adminTail    []byte

	quoteBank atomic.Value // []Quote，baseData 刷新，页脚随机一言读取
}

// Config 服务配置。
type Config struct {
	DataDir string
	Version string
}

// New 构造服务器。
func New(db *store.DB, assets fs.FS, engine *render.Engine, cfg Config) *Server {
	adminPath := strings.Trim(db.Setting("admin_path"), "/ ")
	if adminPath == "" {
		adminPath = "admin"
	}
	dataDir := cfg.DataDir
	uploadDir := filepath.Join(dataDir, "uploads")
	cacheDir := filepath.Join(dataDir, "cache")
	_ = os.MkdirAll(uploadDir, 0o750)
	_ = os.MkdirAll(cacheDir, 0o750)
	version := cfg.Version
	if version == "" {
		version = "1.0.0"
	}
	s := &Server{
		DB:        db,
		Engine:    engine,
		Assets:    assets,
		Version:   version,
		AdminPath: adminPath,
		DataDir:   dataDir,
		UploadDir: uploadDir,
		cache:     newPageCache(cacheDir),
		derived:   newDerivedCache(),
	}
	s.Bark = bark.New(db)
	s.AI = ai.New(db)
	s.OSS = oss.New(db, uploadDir)
	s.Mail = notify.NewMailer(db)
	s.cache.Configure(db.Setting("cache_enabled") == "1", db.Setting("cache_disk") == "1")
	if raw, err := fs.ReadFile(assets, "admin/index.html"); err == nil {
		if parts := bytes.SplitN(raw, []byte("<!--APP_CONFIG-->"), 2); len(parts) == 2 {
			s.adminHead, s.adminTail = parts[0], parts[1]
		}
	}
	return s
}

// StartBackground 启动后台任务。
func (s *Server) StartBackground(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.goSafe("cacheJanitor", func() { s.cacheJanitor(ctx) })
	s.goSafe("syncLoop", func() { s.syncLoop(ctx) })
	s.goSafe("cleanupLoop", func() { s.cleanupLoop(ctx) })
	s.viewsDone = make(chan struct{})
	s.goSafe("viewsFlush", func() {
		defer close(s.viewsDone)
		s.viewsFlushLoop(ctx)
	})
}

// Stop 停止后台任务。
func (s *Server) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	if s.viewsDone != nil {
		<-s.viewsDone
	}
	s.flushPostViews()
}

// Handler 返回 HTTP 处理器。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// 公共页面
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /posts", s.postsPage)
	mux.HandleFunc("GET /post/{key}", s.postDetail)
	mux.HandleFunc("GET /categories", s.categoriesPage)
	mux.HandleFunc("GET /category/{slug}", s.categoryPage)
	mux.HandleFunc("GET /tags", s.tagsPage)
	mux.HandleFunc("GET /tag/{tag}", s.tagPage)
	mux.HandleFunc("GET /archives", s.archivesPage)
	mux.HandleFunc("GET /archive/{year}", s.archiveYear)
	mux.HandleFunc("GET /search", s.searchPage)
	mux.HandleFunc("GET /projects", s.projectsPage)
	mux.HandleFunc("GET /projects/{id}", s.projectDetail)
	mux.HandleFunc("GET /links", s.linksPage)
	mux.HandleFunc("GET /links/apply", s.linksApplyPage)
	mux.HandleFunc("POST /links/apply", s.linksApply)
	mux.HandleFunc("GET /moments", s.momentsPage)
	mux.HandleFunc("GET /photos", s.photosPage)
	mux.HandleFunc("GET /about", s.aboutPage)
	mux.HandleFunc("GET /privacy-policy", s.privacyPage)
	mux.HandleFunc("GET /unsubscribe", s.unsubscribePage)
	mux.HandleFunc("POST /unsubscribe", s.unsubscribeConfirm)
	mux.HandleFunc("GET /stats", s.statsPage)
	mux.HandleFunc("GET /feed.xml", s.feedXML)
	mux.HandleFunc("GET /atom.xml", s.feedAtom)
	mux.HandleFunc("GET /rss.xml", s.feedXML)
	mux.HandleFunc("GET /sitemap.xml", s.sitemap)
	mux.HandleFunc("GET /robots.txt", s.robots)

	// 公共接口
	mux.HandleFunc("GET /api/captcha", s.apiCaptcha)
	mux.HandleFunc("POST /api/comments", s.submitComment)
	mux.HandleFunc("POST /api/moments/{id}/like", s.likeMoment)
	mux.HandleFunc("POST /api/upload/comment", s.uploadCommentImage)
	mux.HandleFunc("GET /api/search", s.apiSearch)

	// 静态资源
	mux.HandleFunc("GET /uploads/{path...}", s.serveUpload)
	mux.HandleFunc("GET /static/{path...}", s.serveStatic)
	mux.HandleFunc("GET /favicon.ico", s.favicon)

	// 后台入口（路径可配置，重启生效）
	base := "/" + s.AdminPath
	mux.HandleFunc("GET "+base+"/{$}", s.adminIndex)
	mux.HandleFunc("GET "+base+"/assets/{path...}", s.adminAsset)
	mux.HandleFunc("GET "+base, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, base+"/", http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET "+base+"/api/captcha", s.adminCaptcha)
	mux.HandleFunc("POST "+base+"/api/login", s.adminLogin)
	mux.HandleFunc("POST "+base+"/api/logout", s.adminLogout)
	mux.HandleFunc("GET "+base+"/api/session", s.adminSession)
	mux.HandleFunc("GET "+base+"/api/dashboard", s.requireAuth(s.adminDashboard))

	mux.HandleFunc("GET "+base+"/api/posts", s.requireAuth(s.adminPosts))
	mux.HandleFunc("POST "+base+"/api/posts", s.requireAuth(s.adminPostCreate))
	mux.HandleFunc("GET "+base+"/api/posts/trash", s.requireAuth(s.adminPostsTrash))
	mux.HandleFunc("GET "+base+"/api/posts/{id}", s.requireAuth(s.adminPostGet))
	mux.HandleFunc("PUT "+base+"/api/posts/{id}", s.requireAuth(s.adminPostUpdate))
	mux.HandleFunc("DELETE "+base+"/api/posts/{id}", s.requireAuth(s.adminPostDelete))
	mux.HandleFunc("POST "+base+"/api/posts/batch", s.requireAuth(s.adminPostBatch))
	mux.HandleFunc("GET "+base+"/api/categories", s.requireAuth(s.adminCategories))
	mux.HandleFunc("POST "+base+"/api/categories", s.requireAuth(s.adminCategorySave))
	mux.HandleFunc("PUT "+base+"/api/categories/{id}", s.requireAuth(s.adminCategorySave))
	mux.HandleFunc("DELETE "+base+"/api/categories/{id}", s.requireAuth(s.adminCategoryDelete))
	mux.HandleFunc("GET "+base+"/api/tags", s.requireAuth(s.adminTags))
	mux.HandleFunc("GET "+base+"/api/comments", s.requireAuth(s.adminComments))
	mux.HandleFunc("POST "+base+"/api/comments/batch", s.requireAuth(s.adminCommentsBatch))
	mux.HandleFunc("POST "+base+"/api/comments/{id}/status", s.requireAuth(s.adminCommentStatus))
	mux.HandleFunc("POST "+base+"/api/comments/{id}/reply", s.requireAuth(s.adminCommentReply))
	mux.HandleFunc("POST "+base+"/api/comments/{id}/flags", s.requireAuth(s.adminCommentFlags))
	mux.HandleFunc("DELETE "+base+"/api/comments/{id}", s.requireAuth(s.adminCommentDelete))
	mux.HandleFunc("GET "+base+"/api/links", s.requireAuth(s.adminLinks))
	mux.HandleFunc("POST "+base+"/api/links", s.requireAuth(s.adminLinkSave))
	mux.HandleFunc("PUT "+base+"/api/links/{id}", s.requireAuth(s.adminLinkSave))
	mux.HandleFunc("DELETE "+base+"/api/links/{id}", s.requireAuth(s.adminLinkDelete))
	mux.HandleFunc("POST "+base+"/api/links/batch", s.requireAuth(s.adminLinksBatch))
	mux.HandleFunc("GET "+base+"/api/removals", s.requireAuth(s.adminRemovals))
	mux.HandleFunc("POST "+base+"/api/removals", s.requireAuth(s.adminRemovalSave))
	mux.HandleFunc("PUT "+base+"/api/removals/{id}", s.requireAuth(s.adminRemovalSave))
	mux.HandleFunc("DELETE "+base+"/api/removals/{id}", s.requireAuth(s.adminRemovalDelete))
	mux.HandleFunc("GET "+base+"/api/projects", s.requireAuth(s.adminProjects))
	mux.HandleFunc("POST "+base+"/api/projects", s.requireAuth(s.adminProjectSave))
	mux.HandleFunc("PUT "+base+"/api/projects/{id}", s.requireAuth(s.adminProjectSave))
	mux.HandleFunc("DELETE "+base+"/api/projects/{id}", s.requireAuth(s.adminProjectDelete))
	mux.HandleFunc("POST "+base+"/api/projects/sync", s.requireAuth(s.adminProjectSync))
	mux.HandleFunc("GET "+base+"/api/timeline", s.requireAuth(s.adminTimeline))
	mux.HandleFunc("POST "+base+"/api/timeline", s.requireAuth(s.adminTimelineSave))
	mux.HandleFunc("PUT "+base+"/api/timeline/{id}", s.requireAuth(s.adminTimelineSave))
	mux.HandleFunc("DELETE "+base+"/api/timeline/{id}", s.requireAuth(s.adminTimelineDelete))
	mux.HandleFunc("GET "+base+"/api/moments", s.requireAuth(s.adminMoments))
	mux.HandleFunc("POST "+base+"/api/moments", s.requireAuth(s.adminMomentSave))
	mux.HandleFunc("PUT "+base+"/api/moments/{id}", s.requireAuth(s.adminMomentSave))
	mux.HandleFunc("DELETE "+base+"/api/moments/{id}", s.requireAuth(s.adminMomentDelete))
	mux.HandleFunc("GET "+base+"/api/subscriptions", s.requireAuth(s.adminSubscriptions))
	mux.HandleFunc("POST "+base+"/api/subscriptions", s.requireAuth(s.adminSubscriptionSave))
	mux.HandleFunc("PUT "+base+"/api/subscriptions/{id}", s.requireAuth(s.adminSubscriptionSave))
	mux.HandleFunc("DELETE "+base+"/api/subscriptions/{id}", s.requireAuth(s.adminSubscriptionDelete))
	mux.HandleFunc("GET "+base+"/api/todos", s.requireAuth(s.adminTodos))
	mux.HandleFunc("POST "+base+"/api/todos", s.requireAuth(s.adminTodoSave))
	mux.HandleFunc("PUT "+base+"/api/todos/{id}", s.requireAuth(s.adminTodoSave))
	mux.HandleFunc("POST "+base+"/api/todos/{id}/toggle", s.requireAuth(s.adminTodoToggle))
	mux.HandleFunc("DELETE "+base+"/api/todos/{id}", s.requireAuth(s.adminTodoDelete))
	mux.HandleFunc("GET "+base+"/api/settings", s.requireAuth(s.adminSettings))
	mux.HandleFunc("PUT "+base+"/api/settings", s.requireAuth(s.adminSettingsSave))
	mux.HandleFunc("GET "+base+"/api/schema", s.requireAuth(s.adminSchema))
	mux.HandleFunc("POST "+base+"/api/upload", s.requireAuth(s.adminUpload))
	mux.HandleFunc("GET "+base+"/api/uploads", s.requireAuth(s.adminUploads))
	mux.HandleFunc("DELETE "+base+"/api/uploads", s.requireAuth(s.adminUploadDelete))
	mux.HandleFunc("GET "+base+"/api/orphans", s.requireAuth(s.adminOrphans))
	mux.HandleFunc("POST "+base+"/api/orphans/clean", s.requireAuth(s.adminOrphanClean))
	mux.HandleFunc("GET "+base+"/api/backups", s.requireAuth(s.adminBackups))
	mux.HandleFunc("POST "+base+"/api/backups", s.requireAuth(s.adminBackupCreate))
	mux.HandleFunc("GET "+base+"/api/backups/download", s.requireAuth(s.adminBackupDownload))
	mux.HandleFunc("DELETE "+base+"/api/backups", s.requireAuth(s.adminBackupDelete))
	mux.HandleFunc("GET "+base+"/api/export", s.requireAuth(s.adminExport))
	mux.HandleFunc("GET "+base+"/api/audit", s.requireAuth(s.adminAudit))
	mux.HandleFunc("GET "+base+"/api/audit.csv", s.requireAuth(s.adminAuditCSV))
	mux.HandleFunc("GET "+base+"/api/ai/logs", s.requireAuth(s.adminAILogs))
	mux.HandleFunc("POST "+base+"/api/ai/chat", s.requireAuth(s.adminAIChat))
	mux.HandleFunc("POST "+base+"/api/ai/moderate/{id}", s.requireAuth(s.adminAIModerate))
	mux.HandleFunc("POST "+base+"/api/ai/reply/{id}", s.requireAuth(s.adminAIReply))
	mux.HandleFunc("POST "+base+"/api/bark/test", s.requireAuth(s.adminBarkTest))
	mux.HandleFunc("POST "+base+"/api/oss/test", s.requireAuth(s.adminOSSTest))
	mux.HandleFunc("POST "+base+"/api/oss/migrate", s.requireAuth(s.adminOSSMigrate))
	mux.HandleFunc("POST "+base+"/api/mail/test", s.requireAuth(s.adminMailTest))
	mux.HandleFunc("GET "+base+"/api/cache/stats", s.requireAuth(s.adminCacheStats))
	mux.HandleFunc("POST "+base+"/api/cache/clear", s.requireAuth(s.adminCacheClear))
	mux.HandleFunc("POST "+base+"/api/preview", s.requireAuth(s.adminPreview))
	mux.HandleFunc("GET "+base+"/api/security", s.requireAuth(s.adminSecurity))
	mux.HandleFunc("POST "+base+"/api/security/password", s.requireAuth(s.adminPassword))
	mux.HandleFunc("POST "+base+"/api/security/username", s.requireAuth(s.adminUsername))
	mux.HandleFunc("POST "+base+"/api/security/totp/setup", s.requireAuth(s.adminTOTPSetup))
	mux.HandleFunc("POST "+base+"/api/security/totp/enable", s.requireAuth(s.adminTOTPEnable))
	mux.HandleFunc("POST "+base+"/api/security/totp/disable", s.requireAuth(s.adminTOTPDisable))
	mux.HandleFunc("POST "+base+"/api/security/recovery", s.requireAuth(s.adminRecovery))

	// 兜底
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("/", s.notFound)

	return s.logRequests(s.withSettings(s.recoverPanic(s.securityHeaders(s.compress(s.redirectRules(mux))))))
}

// healthz 轻量健康检查：只探测数据库，不渲染模板、不写缓存。
func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := s.db(r).SQL().PingContext(ctx); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, "db unavailable")
		return
	}
	_, _ = io.WriteString(w, "ok")
}

// handleNotFound 404。
func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/static/") || strings.HasPrefix(r.URL.Path, "/uploads/") {
		http.NotFound(w, r)
		return
	}
	s.renderPage(w, r, "404.html", s.baseData(r, "404"), cacheNone, http.StatusNotFound)
}

func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) {
	sub, err := fs.Sub(s.Assets, "static")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/static/")
	if p == "" || strings.Contains(p, "..") {
		http.NotFound(w, r)
		return
	}
	f, err := sub.Open(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = f.Close() }()
	stat, _ := f.Stat()
	if stat != nil && stat.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
	hash := s.staticHash(sub, p)
	if staticCompressible(p) {
		addVary(w.Header())
		if acceptsGzip(r) {
			if gz, ok := s.staticGzip(sub, p); ok {
				etag := `"` + hash + `-gzip"`
				w.Header().Set("ETag", etag)
				w.Header().Set("Content-Encoding", "gzip")
				if etagMatches(r, etag) {
					w.WriteHeader(http.StatusNotModified)
					return
				}
				http.ServeContent(w, r, filepath.Base(p), stat.ModTime(), bytes.NewReader(gz))
				return
			}
		}
	}
	etag := `"` + hash + `"`
	w.Header().Set("ETag", etag)
	if etagMatches(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	http.ServeContent(w, r, filepath.Base(p), stat.ModTime(), f.(io.ReadSeeker))
}

func staticCompressible(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".css", ".js", ".svg", ".json", ".txt":
		return true
	}
	return false
}

func etagMatches(r *http.Request, etag string) bool {
	inm := r.Header.Get("If-None-Match")
	if inm == "" {
		return false
	}
	for _, part := range strings.Split(inm, ",") {
		part = strings.TrimSpace(part)
		if part == "*" || part == etag || strings.TrimPrefix(part, "W/") == etag {
			return true
		}
	}
	return false
}

// staticHash 计算静态资源内容指纹并缓存，用于 ETag 与 304 复用。
func (s *Server) staticHash(sub fs.FS, p string) string {
	if v, ok := s.staticHashes.Load(p); ok {
		return v.(string)
	}
	raw, err := fs.ReadFile(sub, p)
	if err != nil {
		return "0"
	}
	h := fnv.New64a()
	_, _ = h.Write(raw)
	v := strconv.FormatUint(h.Sum64(), 36)
	s.staticHashes.Store(p, v)
	return v
}

// staticGzip 首次请求时压缩并缓存静态资源，后续请求直接复用。
func (s *Server) staticGzip(sub fs.FS, p string) ([]byte, bool) {
	if v, ok := s.staticGz.Load(p); ok {
		return v.([]byte), true
	}
	raw, err := fs.ReadFile(sub, p)
	if err != nil || len(raw) < gzipMinSize {
		return nil, false
	}
	gz := gzipBytes(raw)
	if gz == nil {
		return nil, false
	}
	s.staticGz.Store(p, gz)
	return gz, true
}

func (s *Server) serveUpload(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.URL.Path, "/uploads/")
	if p == "" || strings.Contains(p, "..") {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(s.UploadDir, filepath.FromSlash(p))
	if st, err := os.Stat(full); err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=2592000")
	// 只允许图片 / 音视频内联展示，其余（js、json、md 等）强制下载并禁止执行，
	// 避免同源托管用户上传内容造成存储型 XSS。
	switch strings.ToLower(filepath.Ext(full)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif", ".heic", ".heif",
		".mp4", ".webm", ".mp3", ".wav", ".ogg", ".m4a", ".flac":
		http.ServeFile(w, r, full)
	default:
		w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(full)+`"`)
		w.Header().Set("Content-Security-Policy", "sandbox")
		http.ServeFile(w, r, full)
	}
}

func (s *Server) favicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=604800")
	_, _ = io.WriteString(w, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="16" fill="#4f8cff"/><path d="M20 40V24h10a8 8 0 0 1 0 16h-4l10 8" fill="none" stroke="#fff" stroke-width="5" stroke-linecap="round" stroke-linejoin="round"/></svg>`)
}

// adminIndex 后台 SPA 入口。
func (s *Server) adminIndex(w http.ResponseWriter, r *http.Request) {
	if len(s.adminHead) == 0 && len(s.adminTail) == 0 {
		http.Error(w, "admin ui missing", http.StatusInternalServerError)
		return
	}
	// 内联到 <script> 的配置必须经 JSON 编码：encoding/json 默认转义 <、>、&，
	// 避免配置值中的 </script> 提前闭合脚本块造成注入。
	boot, err := json.Marshal(struct {
		Base    string `json:"base"`
		Version string `json:"version"`
		Title   string `json:"title"`
	}{"/" + s.AdminPath, s.Version, s.siteInfoFrom(s.cfg(r)).Name})
	if err != nil {
		http.Error(w, "admin config error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(s.adminHead)
	_, _ = io.WriteString(w, `<script>window.__BLOG__=`)
	_, _ = w.Write(boot)
	_, _ = io.WriteString(w, `;</script>`)
	_, _ = w.Write(s.adminTail)
}

func (s *Server) adminAsset(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.URL.Path, "/"+s.AdminPath+"/assets/")
	if p == "" || strings.Contains(p, "..") {
		http.NotFound(w, r)
		return
	}
	fsPath := "admin/assets/" + p
	f, err := fs.ReadFile(s.Assets, fsPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	switch {
	case strings.HasSuffix(p, ".js"):
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	case strings.HasSuffix(p, ".css"):
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case strings.HasSuffix(p, ".svg"):
		w.Header().Set("Content-Type", "image/svg+xml")
	case strings.HasSuffix(p, ".json"):
		w.Header().Set("Content-Type", "application/json")
	}
	w.Header().Set("Cache-Control", "no-cache")
	hash, ok := s.staticHashes.Load(fsPath)
	if !ok {
		h := fnv.New64a()
		_, _ = h.Write(f)
		hash = strconv.FormatUint(h.Sum64(), 36)
		s.staticHashes.Store(fsPath, hash)
	}
	hashStr := hash.(string)
	body := f
	compressed := false
	if staticCompressible(p) {
		addVary(w.Header())
		if acceptsGzip(r) {
			if v, ok := s.staticGz.Load(fsPath); ok {
				body = v.([]byte)
				compressed = true
			} else if len(f) >= gzipMinSize {
				if comp := gzipBytes(f); comp != nil {
					s.staticGz.Store(fsPath, comp)
					body = comp
					compressed = true
				}
			}
		}
	}
	etag := `"` + hashStr + `"`
	if compressed {
		etag = `"` + hashStr + `-gzip"`
	}
	w.Header().Set("ETag", etag)
	if etagMatches(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if compressed {
		w.Header().Set("Content-Encoding", "gzip")
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	_, _ = w.Write(body)
}

// 中间件

func (s *Server) recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic: %v %s %s", rec, r.Method, r.URL.Path)
				s.renderPage(w, r, "500.html", s.baseData(r, "500"), cacheNone, http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := s.cfg(r)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		if s.cookieSecure(r) {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		if cfg["security_headers"] == "1" {
			w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
			if cfg["csp_enable"] == "1" {
				scriptSrc := "script-src 'self' 'unsafe-inline'"
				if strings.HasPrefix(r.URL.Path, "/"+s.AdminPath) {
					// 后台使用 Vue 运行时编译模板，需要 eval。
					scriptSrc += " 'unsafe-eval'"
				}
				w.Header().Set("Content-Security-Policy",
					"default-src 'self'; img-src 'self' data: https:; media-src 'self' https:; "+
						"style-src 'self' 'unsafe-inline'; "+scriptSrc+"; "+
						"connect-src 'self'; font-src 'self' data:; frame-ancestors 'self'; base-uri 'self'")
			}
		}
		next.ServeHTTP(w, r)
	})
}

// httpsRedirectTarget 基于已配置的站点地址生成 HTTPS 跳转目标。
// 不使用请求的 Host 头，避免反代/恶意 Host 造成开放重定向。
func (s *Server) httpsRedirectTarget(r *http.Request) string {
	raw := strings.TrimSpace(s.db(r).Setting("site_url"))
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	u.Scheme = "https"
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimSuffix(u.String(), "/") + r.URL.RequestURI()
}

func (s *Server) redirectRules(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := s.cfg(r)
		if cfg["force_https"] == "1" && r.Header.Get("X-Forwarded-Proto") == "http" {
			target := s.httpsRedirectTarget(r)
			if target != "" {
				http.Redirect(w, r, target, http.StatusMovedPermanently)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// gzipMinSize 小于该长度的响应不压缩：小响应省不下带宽，反而白耗 CPU。
const gzipMinSize = 1024

func (s *Server) compress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || !acceptsGzip(r) ||
			strings.HasPrefix(r.URL.Path, "/uploads/") || strings.HasPrefix(r.URL.Path, "/static/") {
			next.ServeHTTP(w, r)
			return
		}
		addVary(w.Header())
		gz := &gzipWriter{ResponseWriter: w}
		next.ServeHTTP(gz, r)
		gz.Close()
	})
}

// gzipWriter 延迟决策的 gzip 包装：先缓冲，超过阈值才真正压缩，
// 小响应原样输出并保留原始 Content-Length。
type gzipWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	buf         []byte
	code        int
	wroteHeader bool
	decided     bool
}

func (g *gzipWriter) WriteHeader(code int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	g.code = code
	// handler 已输出预压缩响应（缓存命中/静态资源）或无正文状态码时直接透传，避免二次压缩或重复写头。
	if strings.EqualFold(g.Header().Get("Content-Encoding"), "gzip") ||
		code == http.StatusNotModified || code == http.StatusNoContent {
		g.decided = true
		g.ResponseWriter.WriteHeader(code)
	}
}

func (g *gzipWriter) Write(b []byte) (int, error) {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	if g.decided {
		if g.gz != nil {
			return g.gz.Write(b)
		}
		return g.ResponseWriter.Write(b)
	}
	g.buf = append(g.buf, b...)
	if len(g.buf) < gzipMinSize {
		return len(b), nil
	}
	return g.flush(len(b))
}

// flush 做出压缩决策并写出已缓冲的内容，written 为本次 Write 的字节数。
func (g *gzipWriter) flush(written int) (int, error) {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	g.decided = true
	body := g.buf
	g.buf = nil
	if g.code == http.StatusNoContent || g.code == http.StatusNotModified || len(body) < gzipMinSize {
		g.Header().Del("Content-Encoding")
		g.ResponseWriter.WriteHeader(g.code)
		if len(body) > 0 {
			if _, err := g.ResponseWriter.Write(body); err != nil {
				return written, err
			}
		}
		return written, nil
	}
	g.Header().Set("Content-Encoding", "gzip")
	g.Header().Del("Content-Length")
	g.ResponseWriter.WriteHeader(g.code)
	g.gz, _ = gzip.NewWriterLevel(g.ResponseWriter, gzip.BestSpeed)
	if _, err := g.gz.Write(body); err != nil {
		return written, err
	}
	return written, nil
}

func (g *gzipWriter) Close() {
	if !g.decided {
		_, _ = g.flush(0)
	}
	if g.gz != nil {
		_ = g.gz.Close()
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// logRequests 记录访问日志：仅记录错误、写请求、慢请求与 0.1% 抽样正常请求，
// 不记录查询串与完整 UA，避免高并发写日志与隐私/磁盘放大。
func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		r = r.WithContext(context.WithValue(r.Context(), ctxStart, start))
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if strings.HasPrefix(r.URL.Path, "/static/") || strings.HasPrefix(r.URL.Path, "/uploads/") {
			return
		}
		status := rec.status
		if status == 0 {
			status = http.StatusOK
		}
		elapsed := time.Since(start)
		n := s.logCount.Add(1)
		if status >= 400 || r.Method != http.MethodGet || elapsed >= 100*time.Millisecond || n%1000 == 1 {
			log.Printf("%s %s %d %s", r.Method, r.URL.Path, status, elapsed.Round(time.Millisecond))
		}
	})
}

// 常量

const (
	cacheNone = iota
	cacheHome
	cachePost
	cacheList
	cacheFeed
)

func (s *Server) cacheTTL(_ int, cfg map[string]string) time.Duration {
	if cfg["cache_enabled"] != "1" {
		return 0
	}
	sec := setting.Int(cfg, "cache_ttl", 300)
	if sec <= 0 {
		return 0
	}
	return time.Duration(sec) * time.Second
}

func constantTimeEq(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
