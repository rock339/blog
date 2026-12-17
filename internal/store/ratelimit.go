package store

import (
	"sync"
	"time"
)

// rateLimiter 进程内滑动窗口限流器。
// 旧实现每次检查执行 3 条 SQL 并持续写入 rate_events 表，既慢又让表无限增长；
// 单进程 SQLite 站点用内存计数即可，重启后重置也是可接受的语义。
type rateLimiter struct {
	mu        sync.Mutex
	buckets   map[string]*rateBucket
	lastSweep time.Time
}

type rateBucket struct {
	hits   []time.Time
	window time.Duration
	last   time.Time
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{buckets: map[string]*rateBucket{}}
}

func (l *rateLimiter) allow(bucket, key string, limit int, window time.Duration) bool {
	if limit <= 0 {
		return false
	}
	now := time.Now()
	cutoff := now.Add(-window)
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.lastSweep.IsZero() || now.Sub(l.lastSweep) > time.Minute {
		for k, b := range l.buckets {
			if now.Sub(b.last) > b.window {
				delete(l.buckets, k)
			}
		}
		l.lastSweep = now
	}

	k := bucket + "\x00" + key
	b, ok := l.buckets[k]
	if !ok {
		b = &rateBucket{}
		l.buckets[k] = b
	}
	if window > b.window {
		b.window = window
	}
	// hits 按时间递增，剪掉窗口外的记录。
	drop := 0
	for drop < len(b.hits) && !b.hits[drop].After(cutoff) {
		drop++
	}
	if drop > 0 {
		b.hits = append(b.hits[:0], b.hits[drop:]...)
	}
	if len(b.hits) >= limit {
		return false
	}
	b.hits = append(b.hits, now)
	b.last = now
	return true
}
