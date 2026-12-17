package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/quvyn/blog/internal/store"
	"github.com/quvyn/blog/internal/util"
)

const (
	footerQuoteToken = "__QV_FOOTER_QUOTE__"
	footerTimeToken  = "__QV_QUERY_TIME__"
)

type ctxKey string

const (
	ctxSession  = ctxKey("session")
	ctxUser     = ctxKey("user")
	ctxStart    = ctxKey("start")
	ctxSettings = ctxKey("settings")
)

const (
	cookieSession = "qv_session"
	cookieVoter   = "qv_voter"
)

// renderPage 渲染 HTML，并按需读写页面缓存。
func (s *Server) renderPage(w http.ResponseWriter, r *http.Request, tpl string, data *PageData, cacheKind, status int) {
	start, _ := r.Context().Value(ctxStart).(time.Time)
	if start.IsZero() {
		start = time.Now()
	}
	if cacheKind == cacheNone {
		w.Header().Set("Cache-Control", "no-cache, must-revalidate")
	} else if body, ok := s.cacheGet(r); ok {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Cache", "HIT")
		w.WriteHeader(status)
		_, _ = w.Write(s.injectFooter(body, time.Since(start)))
		return
	}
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
		_, _ = w.Write(s.injectFooter(fallback.Bytes(), time.Since(start)))
		return
	}
	if status == http.StatusOK && cacheKind != cacheNone {
		// 缓存保留占位符，命中时再注入本次耗时与随机一言。
		s.cachePut(r, buf.Bytes(), cacheKind)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Cache", "MISS")
	w.WriteHeader(status)
	_, _ = w.Write(s.injectFooter(buf.Bytes(), time.Since(start)))
}

var (
	footerQuoteBytes = []byte(footerQuoteToken)
	footerTimeBytes  = []byte(footerTimeToken)
)

// injectFooter 把缓存正文中的页脚占位符替换为本次请求的耗时与随机一言。
// 单次线性扫描替换，避免两次全量拷贝。
func (s *Server) injectFooter(body []byte, elapsed time.Duration) []byte {
	ti := bytes.Index(body, footerTimeBytes)
	qi := bytes.Index(body, footerQuoteBytes)
	if ti < 0 && qi < 0 {
		return body
	}
	ms := []byte(fmt.Sprintf("%.2f ms", float64(elapsed.Microseconds())/1000))
	quote := s.randomFooterQuote()
	if quote == "" {
		quote = defaultQuotes[0].Text
	}
	quoted := []byte(html.EscapeString(quote))
	out := make([]byte, 0, len(body)+len(quoted)+16)
	rest, ti, qi := body, ti, qi
	for ti >= 0 || qi >= 0 {
		if ti >= 0 && (qi < 0 || ti < qi) {
			out = append(out, rest[:ti]...)
			out = append(out, ms...)
			rest = rest[ti+len(footerTimeBytes):]
		} else {
			out = append(out, rest[:qi]...)
			out = append(out, quoted...)
			rest = rest[qi+len(footerQuoteBytes):]
		}
		ti = bytes.Index(rest, footerTimeBytes)
		qi = bytes.Index(rest, footerQuoteBytes)
	}
	return append(out, rest...)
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

func readJSON(r *http.Request, dst any) error {
	defer func() { _ = r.Body.Close() }()
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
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
	sess, err := s.DB.Session(util.HashString(c.Value))
	if err != nil {
		return nil
	}
	return sess
}

func (s *Server) voterToken(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(cookieVoter); err == nil && len(c.Value) >= 16 {
		return util.HashString(c.Value)
	}
	token := util.RandomHex(16)
	http.SetCookie(w, &http.Cookie{
		Name:     cookieVoter,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.cookieSecure(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   365 * 86400,
	})
	return util.HashString(token)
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

// withSettings 在每个请求入口取一次设置快照，保证同一请求内读到的配置一致，
// 也避免中间件与页面渲染重复读取设置。
func (s *Server) withSettings(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), ctxSettings, s.DB.Settings())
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
