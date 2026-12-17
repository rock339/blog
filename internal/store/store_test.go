package store

import (
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func openTestDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestSetSettingsConcurrent(t *testing.T) {
	db := openTestDB(t)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			k := "site_name"
			if i%2 == 0 {
				k = "site_description"
			}
			_ = db.SetSettings(map[string]string{k: "v"})
		}(i)
	}
	wg.Wait()
	if db.Setting("site_name") != "v" || db.Setting("site_description") != "v" {
		t.Fatalf("lost update: %q %q", db.Setting("site_name"), db.Setting("site_description"))
	}
}

func TestRateAllowLimit(t *testing.T) {
	db := openTestDB(t)
	ok := 0
	for i := 0; i < 10; i++ {
		if db.RateAllow("b", "k", 3, time.Minute) {
			ok++
		}
	}
	if ok != 3 {
		t.Fatalf("want 3 allowed, got %d", ok)
	}
}

func TestLikeMoment(t *testing.T) {
	db := openTestDB(t)
	m := &Moment{Content: "hello", Status: "published"}
	if err := db.SaveMoment(m); err != nil {
		t.Fatalf("save: %v", err)
	}
	id := m.ID
	if n := db.LikeMoment(id); n != 1 {
		t.Fatalf("want 1, got %d", n)
	}
	if n := db.LikeMoment(id); n != 2 {
		t.Fatalf("want 2, got %d", n)
	}
	if n := db.LikeMoment(99999); n != 0 {
		t.Fatalf("missing moment should return 0, got %d", n)
	}
}

func TestCommentStats(t *testing.T) {
	db := openTestDB(t)
	_ = db.CreateComment(&Comment{PostID: 1, Author: "a", Content: "hi", Status: "approved"})
	_ = db.CreateComment(&Comment{PostID: 1, Author: "b", Content: "hi", Status: "pending"})
	s := db.CommentStats()
	if s.Approved != 1 || s.Pending != 1 || s.Total != 2 || s.Today != 2 {
		t.Fatalf("unexpected stats: %+v", s)
	}
}
