package web

import (
	"net/http"
	"strings"
	"time"

	"github.com/quvyn/blog/internal/store"
)

// ---------------- 订阅管理 ----------------

func (s *Server) adminSubscriptions(w http.ResponseWriter, r *http.Request) {
	today := time.Now().Format("2006-01-02")
	items, summary := s.db(r).SubscriptionOverview(today)
	okJSON(w, map[string]any{"items": items, "summary": summary})
}

type subscriptionPayload struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Category   string  `json:"category"`
	Amount     float64 `json:"amount"`
	Currency   string  `json:"currency"`
	Cycle      string  `json:"cycle"`
	NextDue    string  `json:"next_due"`
	RemindDays int     `json:"remind_days"`
	Notes      string  `json:"notes"`
	Enabled    *bool   `json:"enabled"`
}

func (s *Server) adminSubscriptionSave(w http.ResponseWriter, r *http.Request) {
	var in subscriptionPayload
	if !body(w, r, &in) {
		return
	}
	if id := pathID(r); id > 0 {
		in.ID = id
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		failJSON(w, http.StatusBadRequest, "名称必填")
		return
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	sub := &store.Subscription{
		ID: in.ID, Name: in.Name, Category: strings.TrimSpace(in.Category),
		Amount: in.Amount, Currency: strings.TrimSpace(in.Currency), Cycle: in.Cycle,
		NextDue: strings.TrimSpace(in.NextDue), RemindDays: in.RemindDays,
		Notes: in.Notes, Enabled: enabled,
	}
	if err := s.db(r).SaveSubscription(sub); err != nil {
		failJSON(w, http.StatusInternalServerError, "保存失败")
		return
	}
	s.saved(w, r, "subscription_save", map[string]any{"id": sub.ID})
}

func (s *Server) adminSubscriptionDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.db(r).DeleteSubscription(pathID(r)); err != nil {
		failJSON(w, http.StatusInternalServerError, "删除失败")
		return
	}
	s.saved(w, r, "", nil)
}

// ---------------- 待办事项 ----------------

func (s *Server) adminTodos(w http.ResponseWriter, r *http.Request) {
	items, total, done := s.db(r).TodoOverview()
	okJSON(w, map[string]any{"items": items, "total": total, "done": done})
}

type todoPayload struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Done     bool   `json:"done"`
	Priority string `json:"priority"`
	DueDate  string `json:"due_date"`
}

func (s *Server) adminTodoSave(w http.ResponseWriter, r *http.Request) {
	var in todoPayload
	if !body(w, r, &in) {
		return
	}
	if id := pathID(r); id > 0 {
		in.ID = id
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		failJSON(w, http.StatusBadRequest, "标题必填")
		return
	}
	t := &store.Todo{ID: in.ID, Title: in.Title, Done: in.Done, Priority: in.Priority, DueDate: strings.TrimSpace(in.DueDate)}
	if err := s.db(r).SaveTodo(t); err != nil {
		failJSON(w, http.StatusInternalServerError, "保存失败")
		return
	}
	s.saved(w, r, "todo_save", map[string]any{"id": t.ID})
}

func (s *Server) adminTodoToggle(w http.ResponseWriter, r *http.Request) {
	t, err := s.db(r).ToggleTodo(pathID(r))
	if err != nil {
		failJSON(w, http.StatusNotFound, "待办不存在")
		return
	}
	s.saved(w, r, "", map[string]any{"item": t})
}

func (s *Server) adminTodoDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.db(r).DeleteTodo(pathID(r)); err != nil {
		failJSON(w, http.StatusInternalServerError, "删除失败")
		return
	}
	s.saved(w, r, "", nil)
}
