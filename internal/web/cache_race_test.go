package web

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

// TestPageCacheConfigureConcurrent 覆盖缓存开关并发读写路径。
// 用途：配合 `CGO_ENABLED=1 go test -race ./internal/web` 检测 Configure 与 Get/Set 的数据竞争。
func TestPageCacheConfigureConcurrent(t *testing.T) {
	c := newPageCache(t.TempDir())
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			key := fmt.Sprintf("/probe-%d", n)
			for j := 0; j < 50; j++ {
				c.Configure(j%2 == 0, j%3 == 0)
				c.Enabled()
				_, _, _, _ = c.Get(key)
				c.Set(key, []byte("body"), time.Second)
			}
		}(i)
	}
	wg.Wait()
}
