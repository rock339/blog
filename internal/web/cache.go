package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"hash/fnv"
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
	"sync/atomic"
	"time"
)

type cacheEntry struct {
	body    []byte
	gz      []byte
	etag    string
	expires time.Time
}

// etagFor 按响应体内容计算稳定的 ETag，同一内容（含重启后）得到相同值。
func etagFor(body []byte) string {
	h := fnv.New64a()
	_, _ = h.Write(body)
	return `"` + strconv.FormatUint(h.Sum64(), 36) + `"`
}

// gzipBytes 压缩一份响应体；压缩失败时返回 nil，调用方回退为明文输出。
// 页面缓存与压缩中间件都使用 BestSpeed：文本类响应压缩比损失很小，耗时约为默认级别的三分之一。
func gzipBytes(data []byte) []byte {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return nil
	}
	if _, err := zw.Write(data); err != nil {
		return nil
	}
	if err := zw.Close(); err != nil {
		return nil
	}
	return buf.Bytes()
}

type pageCache struct {
	dir     string
	enabled atomic.Bool
	disk    atomic.Bool
	mu      sync.RWMutex
	mem     map[string]cacheEntry

	// diskIndex 记录磁盘缓存键到文件名与过期时间的映射，
	// 失效与清理时按索引直接删文件，避免每次遍历读取全部 .meta。
	diskMu     sync.Mutex
	diskIndex  map[string]diskEntry
	indexReady bool
}

type diskEntry struct {
	base    string
	expires time.Time
}

func newPageCache(dir string) *pageCache {
	return &pageCache{dir: dir, mem: map[string]cacheEntry{}, diskIndex: map[string]diskEntry{}}
}

func (c *pageCache) Configure(enabled, disk bool) {
	c.enabled.Store(enabled)
	c.disk.Store(disk)
	if disk {
		c.loadDiskIndex()
	}
}

// loadDiskIndex 启动时扫描一次磁盘缓存目录，恢复索引（之后的增删都在内存维护）。
func (c *pageCache) loadDiskIndex() {
	c.diskMu.Lock()
	defer c.diskMu.Unlock()
	if c.indexReady {
		return
	}
	c.indexReady = true
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".meta") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(c.dir, e.Name()))
		if err != nil {
			continue
		}
		var meta struct {
			Expires int64  `json:"expires"`
			Key     string `json:"key"`
		}
		if json.Unmarshal(raw, &meta) != nil || meta.Key == "" {
			continue
		}
		c.diskIndex[meta.Key] = diskEntry{base: strings.TrimSuffix(e.Name(), ".meta"), expires: time.Unix(meta.Expires, 0)}
	}
}

func (c *pageCache) Enabled() bool {
	return c.enabled.Load()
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

func (c *pageCache) Get(key string) ([]byte, []byte, string, bool) {
	c.mu.RLock()
	e, ok := c.mem[key]
	c.mu.RUnlock()
	if ok {
		if time.Now().Before(e.expires) {
			return e.body, e.gz, e.etag, true
		}
		c.mu.Lock()
		delete(c.mem, key)
		c.mu.Unlock()
	}
	if !c.disk.Load() {
		return nil, nil, "", false
	}
	name := c.filename(key)
	body, err := os.ReadFile(filepath.Join(c.dir, name+".html"))
	if err != nil {
		return nil, nil, "", false
	}
	metaRaw, err := os.ReadFile(filepath.Join(c.dir, name+".meta"))
	if err != nil {
		return nil, nil, "", false
	}
	var meta struct {
		Expires int64  `json:"expires"`
		Key     string `json:"key"`
		ETag    string `json:"etag"`
	}
	if json.Unmarshal(metaRaw, &meta) != nil || meta.Expires < time.Now().Unix() {
		removeCacheFiles(c.dir, name)
		c.removeDiskIndexKey(key)
		return nil, nil, "", false
	}
	etag := meta.ETag
	if etag == "" {
		etag = etagFor(body)
	}
	var gz []byte
	if raw, err := os.ReadFile(filepath.Join(c.dir, name+".gz")); err == nil {
		gz = raw
	} else if len(body) >= gzipMinSize {
		// 兼容旧版缓存文件：补齐预压缩副本，避免每次命中重新压缩。
		if gz = gzipBytes(body); gz != nil {
			_ = writeCacheFile(c.dir, name+".gz", gz)
		}
	}
	c.mu.Lock()
	if _, exists := c.mem[key]; !exists && len(c.mem) >= maxCacheEntries {
		c.evictLocked()
	}
	c.mem[key] = cacheEntry{body: body, gz: gz, etag: etag, expires: time.Unix(meta.Expires, 0)}
	c.mu.Unlock()
	return body, gz, etag, true
}

// Set 写入页面缓存并同步生成 gzip 副本，返回压缩后的字节供本次响应复用。
func (c *pageCache) Set(key string, body []byte, ttl time.Duration) []byte {
	if ttl <= 0 || len(body) == 0 || len(body) > 4<<20 {
		return nil
	}
	var gz []byte
	if len(body) >= gzipMinSize {
		gz = gzipBytes(body)
	}
	expires := time.Now().Add(ttl)
	etag := etagFor(body)
	c.mu.Lock()
	if _, ok := c.mem[key]; !ok && len(c.mem) >= maxCacheEntries {
		c.evictLocked()
	}
	c.mem[key] = cacheEntry{body: body, gz: gz, etag: etag, expires: expires}
	c.mu.Unlock()
	if !c.disk.Load() {
		return gz
	}
	name := c.filename(key)
	if err := writeCacheFile(c.dir, name+".html", body); err != nil {
		return gz
	}
	if len(gz) > 0 {
		_ = writeCacheFile(c.dir, name+".gz", gz)
	}
	meta, _ := json.Marshal(map[string]any{"expires": expires.Unix(), "key": key, "etag": etag})
	if err := writeCacheFile(c.dir, name+".meta", meta); err == nil {
		c.diskMu.Lock()
		c.diskIndex[key] = diskEntry{base: name, expires: expires}
		c.diskMu.Unlock()
	}
	return gz
}

func (c *pageCache) removeDiskIndexKey(key string) {
	c.diskMu.Lock()
	delete(c.diskIndex, key)
	c.diskMu.Unlock()
}

// writeCacheFile 先写唯一临时文件再原子重命名，避免并发写同一 key 时互相覆盖。
func writeCacheFile(dir, target string, data []byte) error {
	tmp, err := os.CreateTemp(dir, target+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, filepath.Join(dir, target)); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func removeCacheFiles(dir, base string) {
	for _, ext := range []string{".html", ".meta", ".gz", ".tmp"} {
		_ = os.Remove(filepath.Join(dir, base+ext))
	}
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
	c.diskMu.Lock()
	c.diskIndex = map[string]diskEntry{}
	c.diskMu.Unlock()
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasSuffix(name, ".html") || strings.HasSuffix(name, ".meta") ||
			strings.HasSuffix(name, ".tmp") || strings.HasSuffix(name, ".gz") {
			_ = os.Remove(filepath.Join(c.dir, name))
		}
	}
}

// cacheKeyHasPath 判断缓存键是否属于给定路径（含查询串变体），避免 /moments 误伤 /moments-xxx。
func cacheKeyHasPath(key, path string) bool {
	if key == path {
		return true
	}
	if !strings.HasPrefix(key, path) {
		return false
	}
	rest := key[len(path)]
	return rest == '?' || rest == '/'
}

// InvalidatePath 只失效给定路径下的页面缓存（内存 + 磁盘）。
// 面向前台局部写操作（如瞬间点赞），避免整站缓存被重复清空。
func (c *pageCache) InvalidatePath(path string) {
	c.mu.Lock()
	for k := range c.mem {
		if cacheKeyHasPath(k, path) {
			delete(c.mem, k)
		}
	}
	c.mu.Unlock()
	if !c.disk.Load() {
		return
	}
	// 按内存索引定位待删文件，复杂度与匹配条目数成正比。
	c.diskMu.Lock()
	var bases []string
	for k, e := range c.diskIndex {
		if cacheKeyHasPath(k, path) {
			bases = append(bases, e.base)
			delete(c.diskIndex, k)
		}
	}
	c.diskMu.Unlock()
	for _, base := range bases {
		removeCacheFiles(c.dir, base)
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
	c.diskMu.Lock()
	var bases []string
	for k, e := range c.diskIndex {
		if !e.expires.IsZero() && now.Unix() > e.expires.Unix()+60 {
			bases = append(bases, e.base)
			delete(c.diskIndex, k)
		}
	}
	c.diskMu.Unlock()
	for _, base := range bases {
		removeCacheFiles(c.dir, base)
	}
	// 索引外的遗留文件（如启动前写入且无有效 meta）交给目录扫描兜底清理。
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
			Key     string `json:"key"`
			Expires int64  `json:"expires"`
		}
		if json.Unmarshal(raw, &meta) != nil || meta.Expires == 0 {
			continue
		}
		if meta.Key != "" {
			c.diskMu.Lock()
			_, indexed := c.diskIndex[meta.Key]
			c.diskMu.Unlock()
			if indexed {
				continue
			}
		}
		if now.Unix() > meta.Expires+60 {
			removeCacheFiles(c.dir, strings.TrimSuffix(e.Name(), ".meta"))
		}
	}
}

// PurgeCache 内容变动后清空页面缓存。
func (s *Server) PurgeCache() {
	s.cache.Clear()
	s.derived.Clear()
	log.Printf("页面缓存已清空")
}

// invalidateCommentCaches 评论变更后只失效受影响页面与轻量派生数据，
// 不清空整站页面缓存，也不重算 Stats/Tags 等重型派生缓存。
func (s *Server) invalidateCommentCaches(postID, momentID int64) {
	posts := map[int64]bool{}
	moments := map[int64]bool{}
	if postID > 0 {
		posts[postID] = true
	}
	if momentID > 0 {
		moments[momentID] = true
	}
	s.invalidateCommentTargets(posts, moments)
}

func (s *Server) invalidateCommentTargets(posts, moments map[int64]bool) {
	for id := range posts {
		idStr := strconv.FormatInt(id, 10)
		s.cache.InvalidatePath("/post/" + idStr)
		if p, err := s.DB.PostByID(id); err == nil && p.Slug != "" && p.Slug != idStr {
			s.cache.InvalidatePath("/post/" + p.Slug)
		}
	}
	if len(moments) > 0 {
		s.cache.InvalidatePath("/moments")
	}
	// 首页/列表卡片含评论数，统计页含评论总数，侧栏含最新评论。
	s.cache.InvalidatePath("/")
	s.cache.InvalidatePath("/posts")
	s.cache.InvalidatePath("/stats")
	s.derived.Delete("recent_comments")
	s.derived.Delete("upload_refs")
}

// invalidateCommentIDs 按评论 ID 集合失效其所属内容的缓存。
func (s *Server) invalidateCommentIDs(ids []int64) {
	posts := map[int64]bool{}
	moments := map[int64]bool{}
	for _, id := range ids {
		c, err := s.DB.CommentByID(id)
		if err != nil {
			continue
		}
		if c.PostID > 0 {
			posts[c.PostID] = true
		}
		if c.MomentID > 0 {
			moments[c.MomentID] = true
		}
	}
	s.invalidateCommentTargets(posts, moments)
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

func (c *derivedCache) Clear() {
	c.mu.Lock()
	c.m = map[string]derivedEntry{}
	c.mu.Unlock()
}

func (c *derivedCache) Delete(key string) {
	c.mu.Lock()
	delete(c.m, key)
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

// serveCachedBody 尝试直接输出页面缓存（支持预压缩），命中返回 true。
func (s *Server) serveCachedBody(w http.ResponseWriter, r *http.Request, contentType string) bool {
	// HEAD 与 GET 共用缓存：否则探活之类的 HEAD 请求会绕过缓存，每次都触发完整渲染。
	if !s.cache.Enabled() || (r.Method != http.MethodGet && r.Method != http.MethodHead) || !cacheableRequest(r) {
		return false
	}
	body, gz, etag, ok := s.cache.Get(s.cache.key(r))
	if !ok {
		return false
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.Header().Set("X-Cache", "HIT")
	if etag != "" {
		w.Header().Set("ETag", etag)
		if etagMatches(r, etag) {
			w.WriteHeader(http.StatusNotModified)
			return true
		}
	}
	addVary(w.Header())
	if acceptsGzip(r) && len(gz) > 0 {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", strconv.Itoa(len(gz)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(gz)
		return true
	}
	// 正文长度已知，显式声明后可免掉分块传输编码。
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
	return true
}

// writeCachedResponse 输出刚生成并已写入缓存的正文：带 ETag 与 304 协商，
// 按客户端能力选择预压缩 gzip 或明文，并显式声明 Content-Length。
func writeCachedResponse(w http.ResponseWriter, r *http.Request, body, gz []byte) {
	etag := etagFor(body)
	w.Header().Set("ETag", etag)
	if etagMatches(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	addVary(w.Header())
	if acceptsGzip(r) && len(gz) > 0 {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", strconv.Itoa(len(gz)))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(gz)
		}
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

// cachePut 写入页面缓存，返回预先压缩好的 gzip 字节（未压缩或缓存关闭时为 nil）。
func (s *Server) cachePut(r *http.Request, body []byte, kind int) []byte {
	if !s.cache.Enabled() || r.Method != http.MethodGet || !cacheableRequest(r) {
		return nil
	}
	ttl := s.cacheTTL(kind, s.cfg(r))
	if ttl <= 0 {
		return nil
	}
	return s.cache.Set(s.cache.key(r), body, ttl)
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
