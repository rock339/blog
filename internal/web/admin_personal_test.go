package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/quvyn/blog/internal/store"
)

func newPersonalTestServer(t *testing.T) (*Server, *store.DB) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "blog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	s := &Server{
		DB:        db,
		AdminPath: "admin",
		cache:     newPageCache(t.TempDir()),
		derived:   newDerivedCache(),
	}
	return s, db
}

func authedRequest(method, target, body string) *http.Request {
	var r *http.Request
	if body == "" {
		r = httptest.NewRequestWithContext(context.Background(), method, target, nil)
	} else {
		r = httptest.NewRequestWithContext(context.Background(), method, target, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	}
	r.Header.Set("X-CSRF-Token", "test-csrf")
	ctx := context.WithValue(r.Context(), ctxSession, &store.Session{Token: "t", UserID: 1, CSRF: "test-csrf", ExpiresAt: store.Now()})
	return r.WithContext(ctx)
}

func TestAdminSubscriptionAPI(t *testing.T) {
	s, db := newPersonalTestServer(t)

	// 未登录应 401
	w := httptest.NewRecorder()
	s.requireAuth(s.adminSubscriptions)(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/admin/api/subscriptions", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("未登录应返回 401，实际 %d", w.Code)
	}

	// 新增订阅
	w = httptest.NewRecorder()
	s.requireAuth(s.adminSubscriptionSave)(w, authedRequest(http.MethodPost, "/admin/api/subscriptions",
		`{"name":"iCloud+","category":"云存储","amount":68,"cycle":"monthly","next_due":"2099-01-01","remind_days":3,"enabled":true}`))
	if w.Code != http.StatusOK {
		t.Fatalf("新增订阅失败 code=%d body=%s", w.Code, w.Body.String())
	}
	// 名称为空应 400
	w = httptest.NewRecorder()
	s.requireAuth(s.adminSubscriptionSave)(w, authedRequest(http.MethodPost, "/admin/api/subscriptions", `{"name":"  "}`))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("空名称应返回 400，实际 %d", w.Code)
	}

	// 列表与汇总
	w = httptest.NewRecorder()
	s.requireAuth(s.adminSubscriptions)(w, authedRequest(http.MethodGet, "/admin/api/subscriptions", ""))
	var resp struct {
		Items   []store.Subscription      `json:"items"`
		Summary store.SubscriptionSummary `json:"summary"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Items) != 1 || resp.Items[0].Name != "iCloud+" || resp.Summary.Monthly != 68 || resp.Summary.Enabled != 1 {
		t.Fatalf("订阅列表/汇总异常：%+v", resp)
	}

	// 更新（携带 id 路径参数）
	idPath := "/admin/api/subscriptions/" + itoa64(resp.Items[0].ID)
	w = httptest.NewRecorder()
	r := authedRequest(http.MethodPut, idPath, `{"name":"iCloud+","amount":88,"cycle":"monthly","enabled":false}`)
	r.SetPathValue("id", itoa64(resp.Items[0].ID))
	s.requireAuth(s.adminSubscriptionSave)(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("更新订阅失败 code=%d body=%s", w.Code, w.Body.String())
	}
	if got, _ := db.SubscriptionByID(resp.Items[0].ID); got.Amount != 88 || got.Enabled {
		t.Fatalf("订阅更新未生效：%+v", got)
	}

	// 删除
	w = httptest.NewRecorder()
	r = authedRequest(http.MethodDelete, idPath, "")
	r.SetPathValue("id", itoa64(resp.Items[0].ID))
	s.requireAuth(s.adminSubscriptionDelete)(w, r)
	if w.Code != http.StatusOK || len(db.Subscriptions()) != 0 {
		t.Fatalf("删除订阅失败 code=%d 剩余=%d", w.Code, len(db.Subscriptions()))
	}
}

func TestAdminTodoAPIAndMomentSync(t *testing.T) {
	s, db := newPersonalTestServer(t)

	// 通过瞬间正文创建待办
	m := &store.Moment{Content: "计划：\n- [ ] 买牛奶\n- [ ] 写周报"}
	if err := db.SaveMoment(m); err != nil {
		t.Fatal(err)
	}

	// 列表
	w := httptest.NewRecorder()
	s.requireAuth(s.adminTodos)(w, authedRequest(http.MethodGet, "/admin/api/todos", ""))
	var listResp struct {
		Items []store.Todo `json:"items"`
		Total int          `json:"total"`
		Done  int          `json:"done"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if listResp.Total != 2 || listResp.Done != 0 {
		t.Fatalf("待办列表统计异常：%+v", listResp)
	}

	// 切换完成状态
	target := listResp.Items[0].ID
	w = httptest.NewRecorder()
	r := authedRequest(http.MethodPost, "/admin/api/todos/"+itoa64(target)+"/toggle", "{}")
	r.SetPathValue("id", itoa64(target))
	s.requireAuth(s.adminTodoToggle)(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("切换待办失败 code=%d body=%s", w.Code, w.Body.String())
	}
	if got, _ := db.TodoByID(target); !got.Done || got.DoneAt == "" {
		t.Fatalf("待办未切换为已完成：%+v", got)
	}

	// 新增 + 编辑（路径 id 优先）
	w = httptest.NewRecorder()
	s.requireAuth(s.adminTodoSave)(w, authedRequest(http.MethodPost, "/admin/api/todos", `{"title":"手动待办","priority":"high","due_date":"2026-01-01"}`))
	if w.Code != http.StatusOK {
		t.Fatalf("新增待办失败 code=%d", w.Code)
	}
	var saved map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &saved)
	id := int64(saved["id"].(float64))
	w = httptest.NewRecorder()
	r = authedRequest(http.MethodPut, "/admin/api/todos/"+itoa64(id), `{"title":"已修改","priority":"low"}`)
	r.SetPathValue("id", itoa64(id))
	s.requireAuth(s.adminTodoSave)(w, r)
	if got, _ := db.TodoByID(id); got.Title != "已修改" || got.Priority != "low" {
		t.Fatalf("编辑待办未生效：%+v", got)
	}

	// 空标题 400
	w = httptest.NewRecorder()
	s.requireAuth(s.adminTodoSave)(w, authedRequest(http.MethodPost, "/admin/api/todos", `{"title":""}`))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("空标题应 400，实际 %d", w.Code)
	}

	// 删除
	w = httptest.NewRecorder()
	r = authedRequest(http.MethodDelete, "/admin/api/todos/"+itoa64(id), "")
	r.SetPathValue("id", itoa64(id))
	s.requireAuth(s.adminTodoDelete)(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("删除待办失败 code=%d", w.Code)
	}
	if _, err := db.TodoByID(id); err == nil {
		t.Fatal("删除后不应再查到此待办")
	}

	// 不存在的待办 toggle 返回 404
	w = httptest.NewRecorder()
	r = authedRequest(http.MethodPost, "/admin/api/todos/999999/toggle", "{}")
	r.SetPathValue("id", "999999")
	s.requireAuth(s.adminTodoToggle)(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("不存在的待办应 404，实际 %d", w.Code)
	}
}

func TestMomentSaveAPI(t *testing.T) {
	s, db := newPersonalTestServer(t)
	w := httptest.NewRecorder()
	s.requireAuth(s.adminMomentSave)(w, authedRequest(http.MethodPost, "/admin/api/moments", `{"content":"#随手记\n- [ ] 做件事","pinned":true,"private":true}`))
	if w.Code != http.StatusOK {
		t.Fatalf("保存瞬间失败 code=%d body=%s", w.Code, w.Body.String())
	}
	list, total := db.Moments(1, 10, true)
	if total != 1 || len(list) != 1 {
		t.Fatalf("瞬间应创建成功：%d %+v", total, list)
	}
	if !list[0].Pinned || !list[0].Private || len(list[0].Tags) != 1 || list[0].Tags[0] != "随手记" {
		t.Fatalf("瞬间字段异常：%+v", list[0])
	}
	if len(db.Todos()) != 1 {
		t.Fatal("瞬间中的任务应同步为待办")
	}
	// 私密瞬间不出现在公开列表
	if _, pubTotal := db.Moments(1, 10, false); pubTotal != 0 {
		t.Fatal("私密瞬间不应出现在公开列表")
	}
	// 空白内容 400
	w = httptest.NewRecorder()
	s.requireAuth(s.adminMomentSave)(w, authedRequest(http.MethodPost, "/admin/api/moments", `{"content":"   "}`))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("空内容应 400，实际 %d", w.Code)
	}
	// 删除瞬间级联清理待办
	w = httptest.NewRecorder()
	r := authedRequest(http.MethodDelete, "/admin/api/moments/"+itoa64(list[0].ID), "")
	r.SetPathValue("id", itoa64(list[0].ID))
	s.requireAuth(s.adminMomentDelete)(w, r)
	if w.Code != http.StatusOK || len(db.Todos()) != 0 {
		t.Fatalf("删除瞬间失败或待办残留 code=%d todos=%d", w.Code, len(db.Todos()))
	}
}

func itoa64(v int64) string {
	return strconv.FormatInt(v, 10)
}
