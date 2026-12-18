package store

import (
	"context"
	"database/sql"
	"regexp"
	"strings"
	"time"
)

// ---------------- 瞬间标签与任务解析 ----------------

var (
	momentTagRe  = regexp.MustCompile(`(^|\s)#([\p{L}\p{N}_\-\x{4e00}-\x{9fff}]+)`)
	momentTaskRe = regexp.MustCompile(`(?m)^\s*[-*+]\s+\[([ xX])\]\s+(.+)$`)
)

// extractMomentTags 从正文中提取 #标签。
func extractMomentTags(content string) []string {
	out := []string{}
	for _, m := range momentTagRe.FindAllStringSubmatch(content, -1) {
		if len(m) > 2 {
			out = append(out, m[2])
		}
	}
	return out
}

// mergeMomentTags 合并手动标签与正文标签，去重保序。
func mergeMomentTags(manual, extracted []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, list := range [][]string{manual, extracted} {
		for _, t := range list {
			t = strings.TrimSpace(strings.Trim(t, "#"))
			if t == "" || seen[t] {
				continue
			}
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

type momentTask struct {
	Title string
	Done  bool
}

// extractMomentTasks 从正文中提取 Markdown 任务列表项。
func extractMomentTasks(content string) []momentTask {
	out := []momentTask{}
	for _, m := range momentTaskRe.FindAllStringSubmatch(content, -1) {
		if len(m) < 3 {
			continue
		}
		title := strings.TrimSpace(m[2])
		if title == "" {
			continue
		}
		out = append(out, momentTask{Title: title, Done: m[1] != " "})
	}
	return out
}

// ---------------- 待办事项 ----------------

const todoColumns = `id,title,done,priority,due_date,moment_id,created_at,updated_at,done_at`

// sqlExecer 统一 *sql.DB 与 *sql.Tx 的执行接口，便于复用写操作。
type sqlExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Todo 待办事项。
type Todo struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Done      bool   `json:"done"`
	Priority  string `json:"priority"`
	DueDate   string `json:"due_date"`
	MomentID  int64  `json:"moment_id"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	DoneAt    string `json:"done_at"`
}

func scanTodo(r rowScanner, t *Todo) error {
	var done int
	err := r.Scan(&t.ID, &t.Title, &done, &t.Priority, &t.DueDate, &t.MomentID, &t.CreatedAt, &t.UpdatedAt, &t.DoneAt)
	if err != nil {
		return err
	}
	t.Done = done == 1
	return nil
}

// Todos 待办列表：未完成在前，按到期日与创建时间排序。
func (db *DB) Todos() []Todo {
	return queryList(db, `SELECT `+todoColumns+` FROM todos
		ORDER BY done ASC, due_date = '' ASC, due_date ASC, id DESC`, scanTodo)
}

// TodoOverview 返回待办列表及总数、已完成数（单次查询）。
func (db *DB) TodoOverview() ([]Todo, int, int) {
	items := db.Todos()
	done := 0
	for _, t := range items {
		if t.Done {
			done++
		}
	}
	return items, len(items), done
}

// TodoByID 查询单个待办。
func (db *DB) TodoByID(id int64) (*Todo, error) {
	return queryOne(db, `SELECT `+todoColumns+` FROM todos WHERE id=?`, scanTodo, id)
}

// SaveTodo 新建或更新待办。
func (db *DB) SaveTodo(t *Todo) error {
	return db.saveTodo(db.sql, t)
}

func (db *DB) saveTodo(ex sqlExecer, t *Todo) error {
	return saveTodoWithContext(ex, db.context(), t)
}

func saveTodoTx(tx *sql.Tx, ctx context.Context, t *Todo) error {
	return saveTodoWithContext(tx, ctx, t)
}

func saveTodoWithContext(ex sqlExecer, ctx context.Context, t *Todo) error {
	t.Title = strings.TrimSpace(t.Title)
	if t.Priority == "" {
		t.Priority = "normal"
	}
	now := Now()
	if t.Done {
		if t.DoneAt == "" {
			t.DoneAt = now
		}
	} else {
		t.DoneAt = ""
	}
	if t.ID == 0 {
		if t.CreatedAt == "" {
			t.CreatedAt = now
		}
		t.UpdatedAt = t.CreatedAt
		res, err := ex.ExecContext(ctx, `INSERT INTO todos(title,done,priority,due_date,moment_id,created_at,updated_at,done_at)
			VALUES(?,?,?,?,?,?,?,?)`, t.Title, boolInt(t.Done), t.Priority, t.DueDate, t.MomentID, t.CreatedAt, t.UpdatedAt, t.DoneAt)
		if err != nil {
			return err
		}
		t.ID, _ = res.LastInsertId()
		return nil
	}
	t.UpdatedAt = now
	_, err := ex.ExecContext(ctx, `UPDATE todos SET title=?,done=?,priority=?,due_date=?,updated_at=?,done_at=? WHERE id=?`,
		t.Title, boolInt(t.Done), t.Priority, t.DueDate, t.UpdatedAt, t.DoneAt, t.ID)
	return err
}

// ToggleTodo 切换完成状态并记录完成时间。
func (db *DB) ToggleTodo(id int64) (*Todo, error) {
	now := Now()
	res, err := db.sql.ExecContext(db.context(), `UPDATE todos SET
		done = CASE done WHEN 1 THEN 0 ELSE 1 END,
		done_at = CASE done WHEN 1 THEN '' ELSE ? END,
		updated_at = ?
		WHERE id=?`, now, now, id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, sql.ErrNoRows
	}
	return db.TodoByID(id)
}

// DeleteTodo 删除待办。
func (db *DB) DeleteTodo(id int64) error {
	_, err := db.sql.ExecContext(db.context(), `DELETE FROM todos WHERE id=?`, id)
	return err
}

// syncMomentTodos 在事务内将瞬间正文中的任务项同步为待办：
// 已有同标题任务只更新完成状态，新增项插入，正文已移除的任务删除。
func syncMomentTodos(tx *sql.Tx, momentID int64, content string) error {
	ctx := context.Background()
	tasks := extractMomentTasks(content)
	existing, err := momentTodosTx(tx, ctx, momentID)
	if err != nil {
		return err
	}
	byTitle := make(map[string]Todo, len(existing))
	for _, t := range existing {
		byTitle[t.Title] = t
	}
	keep := make(map[string]bool, len(tasks))
	now := Now()
	for _, task := range tasks {
		if keep[task.Title] {
			continue
		}
		keep[task.Title] = true
		if cur, ok := byTitle[task.Title]; ok {
			if cur.Done != task.Done {
				doneAt := ""
				if task.Done {
					doneAt = now
				}
				if _, err := tx.ExecContext(ctx, `UPDATE todos SET done=?,done_at=?,updated_at=? WHERE id=?`,
					boolInt(task.Done), doneAt, now, cur.ID); err != nil {
					return err
				}
			}
			continue
		}
		nt := &Todo{Title: task.Title, Done: task.Done, Priority: "normal", MomentID: momentID}
		if task.Done {
			nt.DoneAt = now
		}
		if err := saveTodoTx(tx, ctx, nt); err != nil {
			return err
		}
	}
	for _, t := range existing {
		if !keep[t.Title] {
			if _, err := tx.ExecContext(ctx, `DELETE FROM todos WHERE id=?`, t.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// momentTodosTx 在事务内读取某个瞬间关联的待办。
func momentTodosTx(tx *sql.Tx, ctx context.Context, momentID int64) ([]Todo, error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+todoColumns+` FROM todos WHERE moment_id=?`, momentID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Todo{}
	for rows.Next() {
		var t Todo
		if err := scanTodo(rows, &t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ---------------- 订阅管理 ----------------

const (
	subscriptionColumns = `id,name,category,amount,currency,cycle,next_due,remind_days,notes,enabled,created_at,updated_at`
	dateLayout          = "2006-01-02"
)

// Subscription 订阅服务（iCloud、QQ 音乐等）。
type Subscription struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Category   string  `json:"category"`
	Amount     float64 `json:"amount"`
	Currency   string  `json:"currency"`
	Cycle      string  `json:"cycle"`
	NextDue    string  `json:"next_due"`
	RemindDays int     `json:"remind_days"`
	Notes      string  `json:"notes"`
	Enabled    bool    `json:"enabled"`
	CreatedAt  string  `json:"created_at"`
	UpdatedAt  string  `json:"updated_at"`
}

func scanSubscription(r rowScanner, s *Subscription) error {
	var enabled int
	err := r.Scan(&s.ID, &s.Name, &s.Category, &s.Amount, &s.Currency, &s.Cycle,
		&s.NextDue, &s.RemindDays, &s.Notes, &enabled, &s.CreatedAt, &s.UpdatedAt)
	if err != nil {
		return err
	}
	s.Enabled = enabled == 1
	return nil
}

// parseDay 解析 YYYY-MM-DD 日期（本地时区）。
func parseDay(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation(dateLayout, s, time.Local)
	return t, err == nil
}

// daysUntil 计算距下次到期日的天数。
func daysUntil(nextDue string, now time.Time) (int, bool) {
	due, ok := parseDay(nextDue)
	if !ok {
		return 0, false
	}
	return int(due.Sub(now).Hours() / 24), true
}

// inRemindWindow 判断启用订阅是否已进入提醒窗口（含逾期）。
func (s Subscription) inRemindWindow(now time.Time) bool {
	if !s.Enabled {
		return false
	}
	days, ok := daysUntil(s.NextDue, now)
	return ok && days <= s.RemindDays
}

// monthlyAmount 将订阅金额按周期折算为月均金额。
func (s Subscription) monthlyAmount() float64 {
	switch s.Cycle {
	case "yearly":
		return s.Amount / 12
	case "quarterly":
		return s.Amount / 3
	case "weekly":
		return s.Amount * 52 / 12
	case "daily":
		return s.Amount * 30
	default:
		return s.Amount
	}
}

// Subscriptions 全部订阅，按下次到期日升序。
func (db *DB) Subscriptions() []Subscription {
	return queryList(db, `SELECT `+subscriptionColumns+`
		FROM subscriptions ORDER BY next_due = '' ASC, next_due ASC, id DESC`, scanSubscription)
}

// SubscriptionByID 查询单个订阅。
func (db *DB) SubscriptionByID(id int64) (*Subscription, error) {
	return queryOne(db, `SELECT `+subscriptionColumns+` FROM subscriptions WHERE id=?`, scanSubscription, id)
}

// SaveSubscription 新建或更新订阅。
func (db *DB) SaveSubscription(sub *Subscription) error {
	sub.Name = strings.TrimSpace(sub.Name)
	if sub.Currency == "" {
		sub.Currency = "CNY"
	}
	if sub.Cycle == "" {
		sub.Cycle = "monthly"
	}
	if sub.RemindDays < 0 {
		sub.RemindDays = 0
	}
	if sub.ID == 0 {
		if sub.CreatedAt == "" {
			sub.CreatedAt = Now()
		}
		sub.UpdatedAt = sub.CreatedAt
		res, err := db.sql.ExecContext(db.context(), `INSERT INTO subscriptions(name,category,amount,currency,cycle,next_due,remind_days,notes,enabled,created_at,updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?)`, sub.Name, sub.Category, sub.Amount, sub.Currency, sub.Cycle,
			sub.NextDue, sub.RemindDays, sub.Notes, boolInt(sub.Enabled), sub.CreatedAt, sub.UpdatedAt)
		if err != nil {
			return err
		}
		sub.ID, _ = res.LastInsertId()
		return nil
	}
	sub.UpdatedAt = Now()
	_, err := db.sql.ExecContext(db.context(), `UPDATE subscriptions SET name=?,category=?,amount=?,currency=?,cycle=?,next_due=?,remind_days=?,notes=?,enabled=?,updated_at=? WHERE id=?`,
		sub.Name, sub.Category, sub.Amount, sub.Currency, sub.Cycle, sub.NextDue, sub.RemindDays, sub.Notes, boolInt(sub.Enabled), sub.UpdatedAt, sub.ID)
	return err
}

// DeleteSubscription 删除订阅。
func (db *DB) DeleteSubscription(id int64) error {
	_, err := db.sql.ExecContext(db.context(), `DELETE FROM subscriptions WHERE id=?`, id)
	return err
}

// DueSubscriptions 返回已进入提醒窗口（下次到期日在今天之后 remind_days 天内，含逾期）的启用订阅。
func (db *DB) DueSubscriptions(today string) []Subscription {
	now, ok := parseDay(today)
	if !ok {
		return []Subscription{}
	}
	out := []Subscription{}
	for _, sub := range db.Subscriptions() {
		if sub.inRemindWindow(now) {
			out = append(out, sub)
		}
	}
	return out
}

// SubscriptionSummary 订阅汇总。
type SubscriptionSummary struct {
	Total   int     `json:"total"`
	Enabled int     `json:"enabled"`
	Monthly float64 `json:"monthly"`
	Yearly  float64 `json:"yearly"`
	DueSoon int     `json:"due_soon"`
}

// summarizeSubscriptions 汇总已加载的订阅，按月 / 年归一化金额便于比较。
func summarizeSubscriptions(all []Subscription, now time.Time) SubscriptionSummary {
	sum := SubscriptionSummary{Total: len(all)}
	for _, sub := range all {
		if !sub.Enabled {
			continue
		}
		sum.Enabled++
		monthly := sub.monthlyAmount()
		sum.Monthly += monthly
		sum.Yearly += monthly * 12
		if sub.inRemindWindow(now) {
			sum.DueSoon++
		}
	}
	return sum
}

// SubscriptionOverview 一次性返回订阅列表与汇总，避免重复查询。
func (db *DB) SubscriptionOverview(today string) ([]Subscription, SubscriptionSummary) {
	all := db.Subscriptions()
	now, _ := parseDay(today)
	return all, summarizeSubscriptions(all, now)
}

// SubscriptionSummary 订阅汇总，按月 / 年归一化金额便于比较。
func (db *DB) SubscriptionSummary(today string) SubscriptionSummary {
	_, sum := db.SubscriptionOverview(today)
	return sum
}
