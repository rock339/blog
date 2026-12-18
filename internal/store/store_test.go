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

func TestPostSearchFTSAndTriggers(t *testing.T) {
	db := newTestDB(t)
	mk := func(slug, title, content string) {
		p := &Post{Title: title, Slug: slug, Content: content, Status: "published", CreatedAt: "2026-01-02 10:00:00"}
		if err := db.CreatePost(p); err != nil {
			t.Fatal(err)
		}
	}
	mk("go-concurrency", "Go 并发编程", "深入理解 goroutine 与 channel 调度。")
	mk("redis-cache", "Redis 缓存实践", "用 Redis 给博客做页面缓存与热点数据加速。")

	// 3 个字符以上走 FTS5 trigram，中英文都要能命中
	for _, q := range []string{"并发编", "Redis", "页面缓存"} {
		list, _, err := db.PostsBrief(PostQuery{Search: q, PerPage: 10})
		if err != nil {
			t.Fatalf("搜索 %q 出错：%v", q, err)
		}
		if len(list) == 0 {
			t.Fatalf("搜索 %q 应至少命中 1 篇", q)
		}
	}
	// 2 个字符回退 LIKE
	list, _, err := db.PostsBrief(PostQuery{Search: "并发", PerPage: 10})
	if err != nil || len(list) != 1 || list[0].Slug != "go-concurrency" {
		t.Fatalf("2 字符搜索应命中 Go 并发编程，实际 %v err=%v", list, err)
	}
	// 引号与 FTS 特殊字符按字面处理，不报语法错误
	if _, _, err := db.PostsBrief(PostQuery{Search: `"goroutine" OR 调度*`, PerPage: 10}); err != nil {
		t.Fatalf("特殊字符搜索不应报错：%v", err)
	}
	// 更新后索引同步：旧关键词不再命中，新关键词命中
	p, err := db.PostBySlug("redis-cache")
	if err != nil {
		t.Fatal(err)
	}
	p.Title = "Kafka 消息队列"
	p.Content = "改为 Kafka 驱动的异步日志管道。"
	if err := db.UpdatePost(p); err != nil {
		t.Fatal(err)
	}
	if list, _, err := db.PostsBrief(PostQuery{Search: "页面缓存", PerPage: 10}); err != nil || len(list) != 0 {
		t.Fatalf("更新后旧关键词不应命中，实际 %v err=%v", list, err)
	}
	if list, _, err := db.PostsBrief(PostQuery{Search: "消息队列", PerPage: 10}); err != nil || len(list) != 1 {
		t.Fatalf("更新后新关键词应命中，实际 %v err=%v", list, err)
	}
	// 软删除（草稿/回收站）不进入前台搜索结果
	p.Status = "draft"
	if err := db.UpdatePost(p); err != nil {
		t.Fatal(err)
	}
	if list, _, err := db.PostsBrief(PostQuery{Search: "消息队列", PerPage: 10}); err != nil || len(list) != 0 {
		t.Fatalf("草稿不应出现在前台搜索，实际 %v err=%v", list, err)
	}
}

func TestPostTagsIndexAndTriggers(t *testing.T) {
	db := newTestDB(t)
	mk := func(slug, title string, tags []string, status string) *Post {
		p := &Post{Title: title, Slug: slug, Content: "正文", Tags: tags, Status: status, CreatedAt: "2026-01-02 10:00:00"}
		if err := db.CreatePost(p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := mk("a", "Go 并发", []string{"Go", "并发"}, "published")
	b := mk("b", "Go 缓存", []string{"Go", "缓存"}, "published")
	mk("c", "草稿", []string{"Go"}, "draft")

	// 标签筛选只返回已发布且带该标签的文章
	list, total, err := db.PostsBrief(PostQuery{Tag: "Go", PerPage: 10})
	if err != nil || total != 2 || len(list) != 2 {
		t.Fatalf("tag=Go 应命中 2 篇已发布文章，实际 list=%d total=%d err=%v", len(list), total, err)
	}
	// 标签聚合计数
	tags := db.Tags()
	counts := map[string]int{}
	for _, tc := range tags {
		counts[tc.Name] = tc.Count
	}
	if counts["Go"] != 2 || counts["并发"] != 1 {
		t.Fatalf("标签聚合不符预期：%v", counts)
	}
	if st := db.Stats(); st.Tags != 3 {
		t.Fatalf("已发布文章应有 3 个不同标签，实际 %d", st.Tags)
	}
	// 相关文章按共享标签命中
	rel := db.RelatedPosts(a, 4)
	if len(rel) == 0 || rel[0].ID != b.ID {
		t.Fatalf("相关文章应包含 b，实际 %v", rel)
	}
	// 更新标签后同步：a 不再带 并发
	a.Tags = []string{"Go"}
	if err := db.UpdatePost(a); err != nil {
		t.Fatal(err)
	}
	if _, total, _ := db.PostsBrief(PostQuery{Tag: "并发", PerPage: 10}); total != 0 {
		t.Fatalf("移除标签后不应再按 并发 命中，实际 total=%d", total)
	}
	// 彻底删除后索引清理
	if err := db.PurgePosts([]int64{b.ID}); err != nil {
		t.Fatal(err)
	}
	if _, total, _ := db.PostsBrief(PostQuery{Tag: "缓存", PerPage: 10}); total != 0 {
		t.Fatalf("删除文章后标签索引应清理，实际 total=%d", total)
	}
}

func TestCommentStatsSingleQuery(t *testing.T) {
	db := newTestDB(t)
	p := &Post{Title: "文章", Slug: "stats-post", Content: "正文", Status: "published"}
	if err := db.CreatePost(p); err != nil {
		t.Fatal(err)
	}
	mk := func(status string, created string) {
		c := &Comment{PostID: p.ID, Author: "访客", Content: "内容", Status: status, CreatedAt: created}
		if err := db.CreateComment(c); err != nil {
			t.Fatal(err)
		}
	}
	mk("approved", "2020-01-01 10:00:00")
	mk("approved", Now())
	mk("pending", Now())
	// 软删除评论不计入任何统计
	c := &Comment{PostID: p.ID, Author: "访客", Content: "删除", Status: "approved", CreatedAt: Now()}
	if err := db.CreateComment(c); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteComments([]int64{c.ID}); err != nil {
		t.Fatal(err)
	}
	st := db.CommentStats()
	if st.Approved != 2 || st.Pending != 1 || st.Today != 2 || st.Total != 3 {
		t.Fatalf("CommentStats = %+v，期望 Approved=2 Pending=1 Today=2 Total=3", st)
	}
}
