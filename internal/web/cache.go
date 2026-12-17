package web

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type cacheEntry struct {
	body    []byte
	expires time.Time
}

type pageCache struct {
	dir     string
	enabled bool
	disk    bool
	mu      sync.RWMutex
	mem     map[string]cacheEntry
}

func newPageCache(dir string) *pageCache {
	return &pageCache{dir: dir, mem: map[string]cacheEntry{}}
}

func (c *pageCache) Configure(enabled, disk bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.enabled = enabled
	c.disk = disk
}

func (c *pageCache) Enabled() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.enabled
}

// 只把白名单参数纳入缓存键，避免任意 query 生成无限缓存文件
var cachedParams = map[string]bool{
	"page": true, "tag": true, "category": true,
	"year": true, "month": true, "name": true, "sort": true, "link": true,
}

// maxCacheEntries 内存缓存条目上限，防止异常参数组合把内存撑爆。
const maxCacheEntries = 512

// maxCachedPage 只缓存这个范围内的分页，超出视为异常请求直接跳过缓存。
const maxCachedPage = 200

// cacheableRequest 判断请求是否适合进入页面缓存。
// 搜索结果与超大分页的组合会无限膨胀缓存键，直接不缓存。
func cacheableRequest(r *http.Request) bool {
	q := r.URL.Query()
	if q.Get("q") != "" {
		return false
	}
	if p := q.Get("page"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > maxCachedPage {
			return false
		}
	}
	return true
}

func (c *pageCache) key(r *http.Request) string {
	q := r.URL.Query()
	keys := make([]string, 0, len(q))
	for k := range q {
		if cachedParams[k] {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return r.URL.Path
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(r.URL.Path)
	b.WriteByte('?')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(url.QueryEscape(q.Get(k)))
	}
	return b.String()
}

func (c *pageCache) filename(key string) string {
	sum := sha1.Sum([]byte(key))
	return hex.EncodeToString(sum[:])
}

func (c *pageCache) Get(key string) ([]byte, bool) {
	c.mu.RLock()
	e, ok := c.mem[key]
	c.mu.RUnlock()
	if ok {
		if time.Now().Before(e.expires) {
			return e.body, true
		}
		c.mu.Lock()
		delete(c.mem, key)
		c.mu.Unlock()
	}
	if !c.disk {
		return nil, false
	}
	name := c.filename(key)
	body, err := os.ReadFile(filepath.Join(c.dir, name+".html"))
	if err != nil {
		return nil, false
	}
	metaRaw, err := os.ReadFile(filepath.Join(c.dir, name+".meta"))
	if err != nil {
		return nil, false
	}
	var meta struct {
		Expires int64  `json:"expires"`
		Key     string `json:"key"`
	}
	if json.Unmarshal(metaRaw, &meta) != nil || meta.Expires < time.Now().Unix() {
		_ = os.Remove(filepath.Join(c.dir, name+".html"))
		_ = os.Remove(filepath.Join(c.dir, name+".meta"))
		return nil, false
	}
	c.mu.Lock()
	c.mem[key] = cacheEntry{body: body, expires: time.Unix(meta.Expires, 0)}
	c.mu.Unlock()
	return body, true
}

func (c *pageCache) Set(key string, body []byte, ttl time.Duration) {
	if ttl <= 0 || len(body) == 0 || len(body) > 4<<20 {
		return
	}
	expires := time.Now().Add(ttl)
	c.mu.Lock()
	if _, ok := c.mem[key]; !ok && len(c.mem) >= maxCacheEntries {
		c.evictLocked()
	}
	c.mem[key] = cacheEntry{body: body, expires: expires}
	c.mu.Unlock()
	if !c.disk {
		return
	}
	name := c.filename(key)
	tmp := filepath.Join(c.dir, name+".tmp")
	if err := os.WriteFile(tmp, body, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, filepath.Join(c.dir, name+".html"))
	meta, _ := json.Marshal(map[string]any{"expires": expires.Unix(), "key": key})
	_ = os.WriteFile(filepath.Join(c.dir, name+".meta"), meta, 0o644)
}

// evictLocked 先清掉过期条目；仍然超限时淘汰最早过期的四分之一。
// 调用方需持有写锁。
func (c *pageCache) evictLocked() {
	now := time.Now()
	for k, v := range c.mem {
		if now.After(v.expires) {
			delete(c.mem, k)
		}
	}
	if len(c.mem) < maxCacheEntries {
		return
	}
	type item struct {
		key string
		exp time.Time
	}
	list := make([]item, 0, len(c.mem))
	for k, v := range c.mem {
		list = append(list, item{k, v.expires})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].exp.Before(list[j].exp) })
	for _, it := range list[:len(list)/4+1] {
		delete(c.mem, it.key)
	}
}

func (c *pageCache) Clear() {
	c.mu.Lock()
	c.mem = map[string]cacheEntry{}
	c.mu.Unlock()
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".html") || strings.HasSuffix(e.Name(), ".meta") || strings.HasSuffix(e.Name(), ".tmp") {
			_ = os.Remove(filepath.Join(c.dir, e.Name()))
		}
	}
}

func (c *pageCache) Stats() (files int, bytes int64) {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return 0, 0
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".html") {
			if info, err := e.Info(); err == nil {
				files++
				bytes += info.Size()
			}
		}
	}
	return
}

func (c *pageCache) janitor(stop <-chan struct{}) {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			now := time.Now()
			c.mu.Lock()
			for k, v := range c.mem {
				if now.After(v.expires) {
					delete(c.mem, k)
				}
			}
			c.mu.Unlock()
			c.cleanExpiredDisk(now)
		}
	}
}

// cleanExpiredDisk 删除早已过期的磁盘缓存文件，避免长期堆积。
func (c *pageCache) cleanExpiredDisk(now time.Time) {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".meta") {
			continue
		}
		metaPath := filepath.Join(c.dir, e.Name())
		raw, err := os.ReadFile(metaPath)
		if err != nil {
			continue
		}
		var meta struct {
			Expires int64 `json:"expires"`
		}
		if json.Unmarshal(raw, &meta) != nil || meta.Expires == 0 {
			continue
		}
		if now.Unix() > meta.Expires+60 {
			base := strings.TrimSuffix(e.Name(), ".meta")
			_ = os.Remove(metaPath)
			_ = os.Remove(filepath.Join(c.dir, base+".html"))
		}
	}
}

// PurgeCache 内容变动后清空页面缓存。
func (s *Server) PurgeCache() {
	s.cache.Clear()
	s.derived.Clear()
	log.Printf("页面缓存已清空")
}

// derivedCache 缓存站点级派生数据（侧栏统计、照片聚合等）。
// 与页面缓存互补：它缓存的是「数据」而非「渲染结果」，供未命中页面缓存的请求复用。
type derivedCache struct {
	mu sync.RWMutex
	m  map[string]derivedEntry
}

type derivedEntry struct {
	val     any
	expires time.Time
}

func newDerivedCache() *derivedCache {
	return &derivedCache{m: map[string]derivedEntry{}}
}

func (c *derivedCache) Get(key string) (any, bool) {
	c.mu.RLock()
	e, ok := c.m[key]
	c.mu.RUnlock()
	if !ok || time.Now().After(e.expires) {
		return nil, false
	}
	return e.val, true
}

func (c *derivedCache) Set(key string, val any, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	c.mu.Lock()
	c.m[key] = derivedEntry{val: val, expires: time.Now().Add(ttl)}
	c.mu.Unlock()
}

// tryCache 在进入耗时 handler（数据库查询 + Markdown 渲染）之前先尝试命中页面缓存。
// 命中时直接输出完整响应并返回 true，未命中返回 false 让 handler 正常构建数据。
func (s *Server) tryCache(w http.ResponseWriter, r *http.Request) bool {
	body, ok := s.cacheGet(r)
	if !ok {
		return false
	}
	start, _ := r.Context().Value(ctxStart).(time.Time)
	if start.IsZero() {
		start = time.Now()
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Cache", "HIT")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(s.injectFooter(body, time.Since(start)))
	return true
}

func (c *derivedCache) Clear() {
	c.mu.Lock()
	c.m = map[string]derivedEntry{}
	c.mu.Unlock()
}

func (s *Server) cacheJanitor(ctx context.Context) {
	stop := make(chan struct{})
	go func() {
		<-ctx.Done()
		close(stop)
	}()
	s.cache.janitor(stop)
}

// 缓存命中辅助。
func (s *Server) cacheGet(r *http.Request) ([]byte, bool) {
	if !s.cache.Enabled() || r.Method != http.MethodGet || !cacheableRequest(r) {
		return nil, false
	}
	return s.cache.Get(s.cache.key(r))
}

func (s *Server) cachePut(r *http.Request, body []byte, kind int) {
	if !s.cache.Enabled() || r.Method != http.MethodGet || !cacheableRequest(r) {
		return
	}
	ttl := s.cacheTTL(kind, s.cfg(r))
	if ttl <= 0 {
		return
	}
	s.cache.Set(s.cache.key(r), body, ttl)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	// 只有请求来自本机/内网反代时才信任转发头，避免伪造 IP 绕过限流与登录锁定
	if !trustedProxy(host) {
		return host
	}
	if v := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); v != "" {
		return strings.TrimSpace(strings.Split(v, ",")[0])
	}
	if v := strings.TrimSpace(r.Header.Get("X-Real-IP")); v != "" {
		return strings.TrimSpace(strings.Split(v, ",")[0])
	}
	if v := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); v != "" {
		// 由受信反代追加的真实客户端 IP 在最右段（最靠近本服务一跳）。
		// 取最右段可避免客户端通过伪造 XFF 头绕过按 IP 的限流与登录锁定。
		parts := strings.Split(v, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			if p := strings.TrimSpace(parts[i]); p != "" {
				return p
			}
		}
	}
	return host
}

func trustedProxy(host string) bool {
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}
