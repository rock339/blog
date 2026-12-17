package web

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestInjectFooter(t *testing.T) {
	s := &Server{}
	body := []byte("a" + footerTimeToken + "b" + footerQuoteToken + "c")
	out := s.injectFooter(body, 12*time.Millisecond)
	str := string(out)
	if strings.Contains(str, footerTimeToken) || strings.Contains(str, footerQuoteToken) {
		t.Fatalf("tokens not replaced: %q", str)
	}
	if !strings.Contains(str, "12.00 ms") {
		t.Fatalf("elapsed missing: %q", str)
	}
	if !strings.HasPrefix(str, "a12.00 msb") || !strings.HasSuffix(str, "c") {
		t.Fatalf("order broken: %q", str)
	}
	if got := s.injectFooter([]byte("plain"), time.Second); string(got) != "plain" {
		t.Fatalf("unexpected: %q", got)
	}
}

func TestCacheableRequest(t *testing.T) {
	req := func(q string) bool {
		r, _ := http.NewRequest("GET", "http://x/"+q, nil)
		return cacheableRequest(r)
	}
	if !req("") || !req("?page=2") {
		t.Fatal("plain requests should be cacheable")
	}
	if req("?q=x") || req("?page=0") || req("?page=999") {
		t.Fatal("search / bad page must not be cacheable")
	}
}
