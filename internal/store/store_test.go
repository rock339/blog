package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func newTestDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "blog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestPostsSlugViewsAndStats(t *testing.T) {
	db := newTestDB(t)
	cat := &Category{Name: "测试", Slug: "test"}
	if err := db.SaveCategory(cat); err != nil {
		t.Fatal(err)
	}
	p1 := &Post{Title: "一", Slug: "same-slug", Content: "你好世界", Status: "published", AllowComment: true, CategoryID: cat.ID}
	if err := db.CreatePost(p1); err != nil {
		t.Fatal(err)
	}
	if db.PostSlugTaken("same-slug", 0) != true {
		t.Fatal("已发布文章 slug 应被判定占用")
	}
	if db.PostSlugTaken("same-slug", p1.ID) != false {
		t.Fatal("排除自身后 slug 应可用")
	}
	p2 := &Post{Title: "二", Slug: "draft-slug", Content: "草稿", Status: "draft"}
	if err := db.CreatePost(p2); err != nil {
		t.Fatal(err)
	}
	if !db.PostSlugTaken("draft-slug", 0) {
		t.Fatal("草稿占用的 slug 也应判定占用")
	}
	if _, err := db.PostBySlug("draft-slug"); err == nil {
		t.Fatal("草稿不应通过前台 slug 查询返回")
	}
	id, err := db.PostIDBySlug("same-slug")
	if err != nil || id != p1.ID {
		t.Fatalf("PostIDBySlug = %d, %v", id, err)
	}
	if err := db.AddPostViews(map[int64]int64{p1.ID: 5}); err != nil {
		t.Fatal(err)
	}
	st := db.Stats()
	if st.Posts != 1 || st.Views != 5 {
		t.Fatalf("Stats posts=%d views=%d", st.Posts, st.Views)
	}
	if st.Words != 6 {
		t.Fatalf("Stats words=%d, want 6", st.Words)
	}
	if err := db.UpdatePost(&Post{ID: p1.ID, Title: "一", Slug: "same-slug", Content: "更新后的正文", Status: "published", AllowComment: true, CategoryID: cat.ID}); err != nil {
		t.Fatal(err)
	}
	if st := db.Stats(); st.Words != 8 {
		t.Fatalf("更新后 Stats words=%d, want 8", st.Words)
	}
}

func TestWithContextSharesSettingsAndLimiter(t *testing.T) {
	db := newTestDB(t)
	reqDB := db.WithContext(context.Background())
	if err := reqDB.SetSettings(map[string]string{"site_name": "请求副本"}); err != nil {
		t.Fatal(err)
	}
	if got := db.Setting("site_name"); got != "请求副本" {
		t.Fatalf("WithContext 副本写入设置未同步到主 DB: %q", got)
	}
	for i := 0; i < 2; i++ {
		if !reqDB.RateAllow("t", "k", 2, 50*time.Millisecond) {
			t.Fatalf("第 %d 次限流应放行", i+1)
		}
	}
	if db.RateAllow("t", "k", 2, 50*time.Millisecond) {
		t.Fatal("超过上限应被限流")
	}
	time.Sleep(60 * time.Millisecond)
	if !db.RateAllow("t", "k", 2, 50*time.Millisecond) {
		t.Fatal("窗口过期后应恢复放行")
	}
}

func TestCascadeDeleteAndUploadRefs(t *testing.T) {
	db := newTestDB(t)
	m := &Moment{Content: "瞬间 ![图](/uploads/m.jpg)", Status: "published"}
	if err := db.SaveMoment(m); err != nil {
		t.Fatal(err)
	}
	mc := &Comment{MomentID: m.ID, Author: "a", Content: "瞬间评论", Status: "approved"}
	if err := db.CreateComment(mc); err != nil {
		t.Fatal(err)
	}
	pr := &Project{Name: "项目", Description: "说明"}
	if err := db.SaveProject(pr); err != nil {
		t.Fatal(err)
	}
	pc := &Comment{ProjectID: pr.ID, Author: "a", Content: "项目评论", Status: "approved"}
	if err := db.CreateComment(pc); err != nil {
		t.Fatal(err)
	}
	texts := db.UploadReferenceTexts()
	found := false
	for _, txt := range texts {
		if txt == m.Content {
			found = true
		}
	}
	if !found {
		t.Fatal("UploadReferenceTexts 未返回瞬间引用")
	}
	if err := db.DeleteMoment(m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CommentByID(mc.ID); err == nil {
		t.Fatal("删除瞬间应级联删除其评论")
	}
	if err := db.DeleteProject(pr.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CommentByID(pc.ID); err == nil {
		t.Fatal("删除项目应级联删除其评论")
	}
}

func TestAdjacentPostsAndCategoryCount(t *testing.T) {
	db := newTestDB(t)
	catA := &Category{Name: "甲", Slug: "cat-a"}
	catB := &Category{Name: "乙", Slug: "cat-b"}
	for _, c := range []*Category{catA, catB} {
		if err := db.SaveCategory(c); err != nil {
			t.Fatal(err)
		}
	}
	// 发布时间全部相同，先后顺序只能由 ID 决定；草稿不应出现在上下篇里。
	mk := func(slug, status string, cat *Category) *Post {
		p := &Post{Title: slug, Slug: slug, Content: "正文", Status: status, CreatedAt: "2026-01-02 10:00:00", CategoryID: cat.ID}
		if err := db.CreatePost(p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := mk("a", "published", catA)
	b := mk("b", "published", catB)
	mk("draft", "draft", catA)
	c := mk("c", "published", catA)

	if prev, next := db.AdjacentPosts(b); prev == nil || prev.ID != a.ID || next == nil || next.ID != c.ID {
		t.Fatalf("中间文章的上下篇应为 a/c，实际 prev=%v next=%v", prev, next)
	}
	if prev, next := db.AdjacentPosts(a); prev != nil || next == nil || next.ID != b.ID {
		t.Fatalf("最早文章不应有上一篇，实际 prev=%v next=%v", prev, next)
	}
	if prev, next := db.AdjacentPosts(c); prev == nil || prev.ID != b.ID || next != nil {
		t.Fatalf("最晚文章不应有下一篇，实际 prev=%v next=%v", prev, next)
	}

	list, total, err := db.Posts(PostQuery{Category: "cat-a", PerPage: 10})
	if err != nil || len(list) != 2 || total != 2 {
		t.Fatalf("分类过滤应为 2 篇，实际 list=%d total=%d err=%v", len(list), total, err)
	}
}
