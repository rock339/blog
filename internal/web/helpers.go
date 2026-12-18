package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/quvyn/blog/internal/store"
	"github.com/quvyn/blog/internal/util"
)

type ctxKey string

const (
	ctxSession  = ctxKey("session")
	ctxUser     = ctxKey("user")
	ctxStart    = ctxKey("start")
	ctxSettings = ctxKey("settings")
	ctxDB       = ctxKey("db")
)

// db 返回绑定当前请求 context 的数据库句柄，使慢查询可随请求取消；无请求场景回退全局 DB。
func (s *Server) db(r *http.Request) *store.DB {
	if r != nil {
		if v, ok := r.Context().Value(ctxDB).(*store.DB); ok && v != nil {
			return v
		}
	}
	return s.DB
}

const (
	cookieSession = "qv_session"
)

// serveCachedPage 在 handler 最前面尝试命中页面缓存；命中时不再加载任何业务数据。
func (s *Server) serveCachedPage(w http.ResponseWriter, r *http.Request, cacheKind int) bool {
	if cacheKind == cacheNone {
		return false
	}
	return s.serveCachedBody(w, r, "text/html; charset=utf-8")
}

func acceptsGzip(r *http.Request) bool {
	return strings.Contains(strings.ToLower(r.Header.Get("Accept-Encoding")), "gzip")
}

// addVary 标记响应随 Accept-Encoding 变化，避免缓存把 gzip 版本发给不支持的客户端。
func addVary(h http.Header) {
	for _, v := range h.Values("Vary") {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), "Accept-Encoding") {
				return
			}
		}
	}
	h.Add("Vary", "Accept-Encoding")
}

func formatElapsed(d time.Duration) string {
	return fmt.Sprintf("%.2f ms", float64(d.Microseconds())/1000)
}

// renderPage 渲染 HTML 并按需写入页面缓存（缓存命中已在 handler 前置处理）。
func (s *Server) renderPage(w http.ResponseWriter, r *http.Request, tpl string, data *PageData, cacheKind, status int) {
	start, _ := r.Context().Value(ctxStart).(time.Time)
	if start.IsZero() {
		start = time.Now()
	}
	if cacheKind == cacheNone {
		w.Header().Set("Cache-Control", "no-cache, must-revalidate")
	}
	data.FooterQuote = s.randomFooterQuote()
	if data.FooterQuote == "" {
		data.FooterQuote = defaultQuotes[0].Text
	}
	data.FooterTime = formatElapsed(time.Since(start))
	var buf bytes.Buffer
	if err := s.Engine.Render(&buf, tpl, data); err != nil {
		log.Printf("模板渲染失败 %s: %v", tpl, err)
		data.Title = "页面渲染失败"
		var fallback bytes.Buffer
		if e := s.Engine.Render(&fallback, "500.html", data); e != nil {
			http.Error(w, "template error: "+err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write(fallback.Bytes())
		return
	}
	body := buf.Bytes()
	if status == http.StatusOK && cacheKind != cacheNone {
		gz := s.cachePut(r, body, cacheKind)
		if acceptsGzip(r) && len(gz) > 0 {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Encoding", "gzip")
			addVary(w.Header())
			w.Header().Set("X-Cache", "MISS")
			w.WriteHeader(status)
			_, _ = w.Write(gz)
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Cache", "MISS")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// siteURL 站点地址。
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func okJSON(w http.ResponseWriter, v any) {
	if v == nil {
		v = map[string]any{"ok": true}
	}
	writeJSON(w, http.StatusOK, v)
}

func failJSON(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": msg})
}

// formBodyMax 公共表单接口的请求体上限。这类表单只有几个短字段，
// 不设上限时未登录请求可在限流生效前让服务读满 10MB。
const formBodyMax = 64 << 10

func readJSON(r *http.Request, dst any) error {
	defer func() { _ = r.Body.Close() }()
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20))
	return dec.Decode(dst)
}

// body 解析 JSON 请求体，失败时直接返回 400。
func body(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := readJSON(r, dst); err != nil {
		failJSON(w, http.StatusBadRequest, "参数错误")
		return false
	}
	return true
}

// pathID 解析路径参数 id，失败返回 0。
func pathID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

// batchInput 批量操作请求体。
type batchInput struct {
	Action string  `json:"action"`
	IDs    []int64 `json:"ids"`
}

// saved 保存成功后统一清缓存、写审计（action 非空时）并响应。
func (s *Server) saved(w http.ResponseWriter, r *http.Request, action string, v any) {
	s.PurgeCache()
	if action != "" {
		s.audit(r, action)
	}
	okJSON(w, v)
}

// page404 渲染带自定义标题的 404 页面。
func (s *Server) page404(w http.ResponseWriter, r *http.Request, title string) {
	d := s.baseData(r, "404")
	d.Title = title + " - " + d.Site.Name
	s.renderPage(w, r, "404.html", d, cacheNone, http.StatusNotFound)
}

// goSafe 启动后台任务，捕获 panic，避免单个任务异常导致整个进程退出。
func (s *Server) goSafe(name string, fn func()) {
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("后台任务 %s panic: %v", name, rec)
			}
		}()
		fn()
	}()
}

func intParam(r *http.Request, name string, def int) int {
	return util.ParseNonNeg(r.URL.Query().Get(name), def, 1_000_000)
}

func strParam(r *http.Request, name string) string {
	return strings.TrimSpace(r.URL.Query().Get(name))
}

// 会话与 Cookie。

func (s *Server) cookieSecure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return r.Header.Get("X-Forwarded-Proto") == "https"
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string, days int) {
	if days <= 0 {
		days = 7
	}
	http.SetCookie(w, &http.Cookie{
		Name:     cookieSession,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.cookieSecure(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   days * 86400,
		Expires:  time.Now().AddDate(0, 0, days),
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieSession,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   s.cookieSecure(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func (s *Server) currentSession(r *http.Request) *store.Session {
	if v, ok := r.Context().Value(ctxSession).(*store.Session); ok {
		return v
	}
	c, err := r.Cookie(cookieSession)
	if err != nil || c.Value == "" {
		return nil
	}
	sess, err := s.db(r).Session(util.HashString(c.Value))
	if err != nil {
		return nil
	}
	return sess
}

func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		origin = r.Header.Get("Referer")
	}
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

// requireAuth 后台鉴权 + CSRF 校验。
func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess := s.currentSession(r)
		if sess == nil {
			failJSON(w, http.StatusUnauthorized, "登录已过期，请重新登录")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			token := r.Header.Get("X-CSRF-Token")
			if token == "" || !constantTimeEq(token, sess.CSRF) {
				failJSON(w, http.StatusForbidden, "CSRF 校验失败")
				return
			}
			if !sameOrigin(r) {
				failJSON(w, http.StatusForbidden, "来源校验失败")
				return
			}
		}
		ctx := context.WithValue(r.Context(), ctxSession, sess)
		next(w, r.WithContext(ctx))
	}
}

// siteURL 站点地址。
func (s *Server) siteURL() string {
	return util.SiteURL(s.DB.Setting("site_url"))
}

func requestScheme(r *http.Request) string {
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		return "https"
	}
	return "http"
}

// withSettings 在每个请求入口取一次设置快照，保证同一请求内读到的配置一致，
// 也避免中间件与页面渲染重复读取设置。site_url 未配置时按当前请求推导绝对地址，
// 避免 canonical / sitemap / RSS 指向 localhost。
func (s *Server) withSettings(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := s.DB.Settings()
		if strings.TrimSpace(cfg["site_url"]) == "" && r.Host != "" {
			cloned := make(map[string]string, len(cfg)+1)
			for k, v := range cfg {
				cloned[k] = v
			}
			cloned["site_url"] = requestScheme(r) + "://" + r.Host
			cfg = cloned
		}
		ctx := context.WithValue(r.Context(), ctxSettings, cfg)
		ctx = context.WithValue(ctx, ctxDB, s.DB.WithContext(r.Context()))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// cfg 返回当前请求的设置快照；无快照时回退实时读取。
func (s *Server) cfg(r *http.Request) map[string]string {
	if v, ok := r.Context().Value(ctxSettings).(map[string]string); ok && v != nil {
		return v
	}
	return s.DB.Settings()
}
