package web

import (
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/quvyn/blog/internal/render"
	"github.com/quvyn/blog/internal/store"
	webassets "github.com/quvyn/blog/web"
)

func newBenchServer(b *testing.B) *Server {
	b.Helper()
	db, err := store.Open(filepath.Join(b.TempDir(), "blog.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = db.Close() })
	_ = db.SetSettings(map[string]string{"cache_enabled": "1", "cache_ttl": "300", "site_name": "Bench"})
	eng, err := render.New(webassets.FS)
	if err != nil {
		b.Fatal(err)
	}
	dir := b.TempDir()
	s := New(db, webassets.FS, eng, Config{DataDir: dir, Version: "bench"})
	return s
}

func BenchmarkHomeCacheMiss(b *testing.B) {
	s := newBenchServer(b)
	h := s.Handler()
	for i := 0; i < b.N; i++ {
		s.PurgeCache()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost/", nil))
	}
}

func BenchmarkHomeCacheHit(b *testing.B) {
	s := newBenchServer(b)
	h := s.Handler()
	warm := httptest.NewRecorder()
	h.ServeHTTP(warm, httptest.NewRequest("GET", "http://localhost/", nil))
	if warm.Code != 200 {
		b.Fatalf("warmup status %d", warm.Code)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost/", nil))
	}
}

func BenchmarkInjectFooter(b *testing.B) {
	s := &Server{}
	body := []byte("prefix " + footerTimeToken + " middle " + footerQuoteToken + " suffix")
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = s.injectFooter(body, 0)
	}
}
