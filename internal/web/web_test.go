package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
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
	body, cachedGz, ok := c.Get("/about")
	if !ok || string(body) != "about" || len(cachedGz) != 0 {
		t.Fatalf("Get(/about) = %q/%d/%v", body, len(cachedGz), ok)
	}
	c.InvalidatePath("/moments")
	if _, _, ok := c.Get("/moments"); ok {
		t.Fatal("/moments 缓存应被清除")
	}
	if _, _, ok := c.Get("/about"); !ok {
		t.Fatal("不应误删 /about 缓存")
	}
	if cacheKeyHasPath("/moments-x", "/moments") {
		t.Fatal("路径前缀匹配不应误伤 /moments-x")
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
