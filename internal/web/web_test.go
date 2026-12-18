package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestCacheSetGetAndInvalidatePath(t *testing.T) {
	c := newPageCache(t.TempDir())
	c.Configure(true, false)
	long := make([]byte, 2048)
	for i := range long {
		long[i] = 'a'
	}
	gz := c.Set("/moments", long, time.Minute)
	if len(gz) == 0 {
		t.Fatal("超过阈值的页面应生成 gzip 副本")
	}
	c.Set("/about", []byte("about"), time.Minute)
	body, cachedGz, etag, ok := c.Get("/about")
	if !ok || string(body) != "about" || len(cachedGz) != 0 || etag == "" {
		t.Fatalf("Get(/about) = %q/%d/%q/%v", body, len(cachedGz), etag, ok)
	}
	c.InvalidatePath("/moments")
	if _, _, _, ok := c.Get("/moments"); ok {
		t.Fatal("/moments 缓存应被清除")
	}
	if _, _, _, ok := c.Get("/about"); !ok {
		t.Fatal("不应误删 /about 缓存")
	}
	if cacheKeyHasPath("/moments-x", "/moments") {
		t.Fatal("路径前缀匹配不应误伤 /moments-x")
	}
}

func TestCacheDiskInvalidateWithIndex(t *testing.T) {
	dir := t.TempDir()
	c := newPageCache(dir)
	c.Configure(true, true)
	c.Set("/moments", []byte("moments"), time.Minute)
	c.Set("/posts?tag=Go", []byte("tag"), time.Minute)
	c.Set("/about", []byte("about"), time.Minute)

	c.InvalidatePath("/moments")
	c.InvalidatePath("/posts")

	// 内存与磁盘都不应再命中
	c.mu.Lock()
	_, memHasMoments := c.mem["/moments"]
	_, memHasPosts := c.mem["/posts?tag=Go"]
	c.mu.Unlock()
	if memHasMoments || memHasPosts {
		t.Fatal("内存缓存应按路径失效")
	}
	if _, _, _, ok := c.Get("/moments"); ok {
		t.Fatal("磁盘 /moments 缓存应被删除")
	}
	if _, _, _, ok := c.Get("/posts?tag=Go"); ok {
		t.Fatal("磁盘 /posts 缓存应被删除")
	}
	if body, _, _, ok := c.Get("/about"); !ok || string(body) != "about" {
		t.Fatal("不应误删 /about 磁盘缓存")
	}
	// 重启（新实例）后从磁盘恢复索引，仍可正确失效
	c2 := newPageCache(dir)
	c2.Configure(true, true)
	c2.InvalidatePath("/about")
	if _, _, _, ok := c2.Get("/about"); ok {
		t.Fatal("重启后索引应能定位并删除 /about 缓存")
	}
}

func TestRequestHelpers(t *testing.T) {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
	r.Header.Set("Accept-Encoding", "gzip, deflate")
	if !acceptsGzip(r) || requestScheme(r) != "http" {
		t.Fatal("gzip 识别或协议推导异常")
	}
	r.Header.Set("X-Forwarded-Proto", "https")
	if requestScheme(r) != "https" {
		t.Fatal("X-Forwarded-Proto=https 应识别为 https")
	}
	if !etagMatches(r, `"abc"`) {
		r.Header.Set("If-None-Match", `W/"abc"`)
		if !etagMatches(r, `"abc"`) {
			t.Fatal("弱 ETag 匹配失败")
		}
	}
	r.Header.Set("If-None-Match", `"other"`)
	if etagMatches(r, `"abc"`) {
		t.Fatal("不匹配的 ETag 不应命中")
	}
	if !staticCompressible("/static/css/app.css") || staticCompressible("/static/img/a.jpg") {
		t.Fatal("静态资源可压缩判断异常")
	}
}

func TestServeCachedBodyETagNotModified(t *testing.T) {
	s := &Server{cache: newPageCache(t.TempDir())}
	s.cache.Configure(true, false)
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/post/hello", nil)
	body := make([]byte, 2048)
	for i := range body {
		body[i] = 'x'
	}
	s.cache.Set("/post/hello", body, time.Minute)

	// 首次命中返回 200 与 ETag
	w := httptest.NewRecorder()
	if !s.serveCachedBody(w, r, "text/html; charset=utf-8") {
		t.Fatal("应命中缓存")
	}
	etag := w.Header().Get("ETag")
	if w.Code != http.StatusOK || etag == "" {
		t.Fatalf("首次命中应为 200 且带 ETag，code=%d etag=%q", w.Code, etag)
	}
	// 带匹配的 If-None-Match 返回 304 且无正文
	r2 := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/post/hello", nil)
	r2.Header.Set("If-None-Match", etag)
	w2 := httptest.NewRecorder()
	if !s.serveCachedBody(w2, r2, "text/html; charset=utf-8") {
		t.Fatal("304 协商也应视为缓存命中")
	}
	if w2.Code != http.StatusNotModified || w2.Body.Len() != 0 {
		t.Fatalf("应返回 304 空正文，code=%d len=%d", w2.Code, w2.Body.Len())
	}
	// 内容变更后 ETag 必须变化
	s.cache.Set("/post/hello", []byte("changed"), time.Minute)
	_, _, newEtag, _ := s.cache.Get("/post/hello")
	if newEtag == etag {
		t.Fatal("内容变更后 ETag 应变化")
	}
}

func TestPaginationPageLink(t *testing.T) {
	p := Pagination{BaseURL: "/posts", Query: "tag=Go"}
	if got := p.PageLink(2); got != "/posts?tag=Go&page=2" {
		t.Fatalf("PageLink = %q", got)
	}
	p2 := Pagination{BaseURL: "/archives"}
	if got := p2.PageLink(3); got != "/archives?page=3" {
		t.Fatalf("PageLink = %q", got)
	}
}

func TestWriteCachedResponse(t *testing.T) {
	body := []byte(strings.Repeat("x", 2048))
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/feed.xml", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	gz := gzipBytes(body)
	w := httptest.NewRecorder()
	writeCachedResponse(w, r, body, gz)
	etag := w.Header().Get("ETag")
	if w.Code != http.StatusOK || etag == "" || w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("MISS 响应应带 ETag 与 gzip，code=%d etag=%q enc=%q", w.Code, etag, w.Header().Get("Content-Encoding"))
	}
	if w.Header().Get("Content-Length") != strconv.Itoa(len(gz)) {
		t.Fatalf("Content-Length 应为 gzip 长度，实际 %q", w.Header().Get("Content-Length"))
	}
	// 带匹配的 If-None-Match 直接 304
	r2 := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/feed.xml", nil)
	r2.Header.Set("If-None-Match", etag)
	w2 := httptest.NewRecorder()
	writeCachedResponse(w2, r2, body, gz)
	if w2.Code != http.StatusNotModified || w2.Body.Len() != 0 {
		t.Fatalf("应返回 304 空正文，code=%d len=%d", w2.Code, w2.Body.Len())
	}
	// 不支持 gzip 时输出明文并声明长度
	r3 := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/feed.xml", nil)
	w3 := httptest.NewRecorder()
	writeCachedResponse(w3, r3, body, gz)
	if w3.Header().Get("Content-Encoding") != "" || w3.Header().Get("Content-Length") != strconv.Itoa(len(body)) || w3.Body.Len() != len(body) {
		t.Fatalf("明文响应异常：enc=%q cl=%q len=%d", w3.Header().Get("Content-Encoding"), w3.Header().Get("Content-Length"), w3.Body.Len())
	}
}

func TestGzipWriterNotModifiedNoDoubleHeader(t *testing.T) {
	body := []byte(strings.Repeat("x", 2048))
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/post/1", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	r.Header.Set("If-None-Match", etagFor(body))
	w := httptest.NewRecorder()
	gz := &gzipWriter{ResponseWriter: w}
	writeCachedResponse(gz, r, body, gzipBytes(body))
	gz.Close()
	if w.Code != http.StatusNotModified || w.Body.Len() != 0 {
		t.Fatalf("应返回 304 空正文，code=%d len=%d", w.Code, w.Body.Len())
	}
	if got := w.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("304 不应带 Content-Encoding，实际 %q", got)
	}
}

func TestAdminAssetETagAndGzip(t *testing.T) {
	long := strings.Repeat("body{}", 400)
	assets := fstest.MapFS{
		"admin/assets/admin.css": {Data: []byte(long)},
		"admin/assets/tiny.txt":  {Data: []byte("hi")},
	}
	s := &Server{Assets: assets, AdminPath: "admin"}
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/admin/assets/admin.css", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	s.adminAsset(w, r)
	etag := w.Header().Get("ETag")
	if w.Code != http.StatusOK || etag == "" {
		t.Fatalf("管理资源应带 ETag，code=%d etag=%q", w.Code, etag)
	}
	if !strings.HasSuffix(etag, `-gzip"`) || w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("可压缩资源 gzip 变体 ETag 应为 -gzip，etag=%q enc=%q", etag, w.Header().Get("Content-Encoding"))
	}
	// 304 协商
	r2 := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/admin/assets/admin.css", nil)
	r2.Header.Set("Accept-Encoding", "gzip")
	r2.Header.Set("If-None-Match", etag)
	w2 := httptest.NewRecorder()
	s.adminAsset(w2, r2)
	if w2.Code != http.StatusNotModified || w2.Body.Len() != 0 {
		t.Fatalf("应返回 304，code=%d len=%d", w2.Code, w2.Body.Len())
	}
	// 不可压缩小文件：无 Content-Encoding，仍有 ETag 与长度
	r3 := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/admin/assets/tiny.txt", nil)
	r3.Header.Set("Accept-Encoding", "gzip")
	w3 := httptest.NewRecorder()
	s.adminAsset(w3, r3)
	if w3.Header().Get("Content-Encoding") != "" || w3.Header().Get("Content-Length") != "2" || w3.Body.String() != "hi" {
		t.Fatalf("小文件响应异常：enc=%q cl=%q body=%q", w3.Header().Get("Content-Encoding"), w3.Header().Get("Content-Length"), w3.Body.String())
	}
}
