package web

import (
	"context"
	"log"
	"sync"
	"time"
)

// viewCounter 进程内浏览量缓冲：页面访问只做内存累加，定时批量落库，
// 避免每次浏览触发一次 SQLite 写事务与 WAL 放大。
type viewCounter struct {
	mu      sync.Mutex
	pending map[int64]int64
}

func (v *viewCounter) Add(id int64) {
	if id <= 0 {
		return
	}
	v.mu.Lock()
	if v.pending == nil {
		v.pending = map[int64]int64{}
	}
	v.pending[id]++
	v.mu.Unlock()
}

func (v *viewCounter) Drain() map[int64]int64 {
	v.mu.Lock()
	if len(v.pending) == 0 {
		v.mu.Unlock()
		return nil
	}
	out := v.pending
	v.pending = map[int64]int64{}
	v.mu.Unlock()
	return out
}

func (v *viewCounter) Merge(counts map[int64]int64) {
	if len(counts) == 0 {
		return
	}
	v.mu.Lock()
	if v.pending == nil {
		v.pending = map[int64]int64{}
	}
	for id, n := range counts {
		v.pending[id] += n
	}
	v.mu.Unlock()
}

func (s *Server) addPostView(id int64) {
	s.views.Add(id)
}

func (s *Server) flushPostViews() {
	counts := s.views.Drain()
	if len(counts) == 0 {
		return
	}
	if err := s.DB.AddPostViews(counts); err != nil {
		log.Printf("刷新浏览量失败：%v", err)
		s.views.Merge(counts)
	}
}

func (s *Server) viewsFlushLoop(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			s.flushPostViews()
			return
		case <-ticker.C:
			s.flushPostViews()
		}
	}
}
