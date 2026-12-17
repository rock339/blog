package store

import (
	"strings"
	"time"
)

// AuditLog 后台操作审计。
type AuditLog struct {
	ID         int64  `json:"id"`
	Actor      string `json:"actor"`
	Action     string `json:"action"`
	TargetType string `json:"target_type"`
	TargetID   int64  `json:"target_id"`
	Detail     string `json:"detail"`
	IP         string `json:"ip"`
	CreatedAt  string `json:"created_at"`
}

// AddAudit 写审计记录。
func (db *DB) AddAudit(actor, action, targetType string, targetID int64, detail, ip string) {
	_, _ = db.sql.Exec(`INSERT INTO audit_logs(actor,action,target_type,target_id,detail,ip,created_at)
		VALUES(?,?,?,?,?,?,?)`, actor, action, targetType, targetID, detail, ip, Now())
}

// AuditQuery 审计筛选。
type AuditQuery struct {
	Page    int
	PerPage int
	Action  string
	Search  string
	From    string
	To      string
}

// Audits 审计列表。
func (db *DB) Audits(q AuditQuery) ([]AuditLog, int) {
	conds := []string{"1=1"}
	args := []any{}
	if q.Action != "" && q.Action != "all" {
		conds = append(conds, "action=?")
		args = append(args, q.Action)
	}
	if q.Search != "" {
		like := likeArg(q.Search)
		conds = append(conds, "(detail LIKE ? ESCAPE '\\' OR target_type LIKE ? ESCAPE '\\')")
		args = append(args, like, like)
	}
	if q.From != "" {
		conds = append(conds, "created_at >= ?")
		args = append(args, q.From+" 00:00:00")
	}
	if q.To != "" {
		conds = append(conds, "created_at <= ?")
		args = append(args, q.To+" 23:59:59")
	}
	where := strings.Join(conds, " AND ")
	var total int
	_ = db.sql.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE `+where, args...).Scan(&total)
	list := queryList(db, `SELECT id,actor,action,target_type,target_id,detail,ip,created_at
		FROM audit_logs WHERE `+where+` ORDER BY id DESC LIMIT ? OFFSET ?`,
		func(r rowScanner, a *AuditLog) error {
			return r.Scan(&a.ID, &a.Actor, &a.Action, &a.TargetType, &a.TargetID, &a.Detail, &a.IP, &a.CreatedAt)
		}, append(args, pageArgs(q.Page, q.PerPage, 30)...)...)
	return list, total
}

// AILog AI 调用记录。
type AILog struct {
	ID        int64  `json:"id"`
	Scene     string `json:"scene"`
	Target    string `json:"target"`
	Model     string `json:"model"`
	Prompt    string `json:"prompt"`
	Reply     string `json:"reply"`
	Verdict   string `json:"verdict"`
	OK        bool   `json:"ok"`
	LatencyMS int    `json:"latency_ms"`
	CreatedAt string `json:"created_at"`
}

// AddAILog 写 AI 记录。
func (db *DB) AddAILog(l *AILog) {
	_, _ = db.sql.Exec(`INSERT INTO ai_logs(scene,target,model,prompt,reply,verdict,ok,latency_ms,created_at)
		VALUES(?,?,?,?,?,?,?,?,?)`, l.Scene, l.Target, l.Model, l.Prompt, l.Reply, l.Verdict,
		boolInt(l.OK), l.LatencyMS, Now())
}

// AILogs 查询 AI 记录。
func (db *DB) AILogs(page, perPage int, scene string) ([]AILog, int) {
	where := "1=1"
	args := []any{}
	if scene != "" && scene != "all" {
		where = "scene=?"
		args = append(args, scene)
	}
	var total int
	_ = db.sql.QueryRow(`SELECT COUNT(*) FROM ai_logs WHERE `+where, args...).Scan(&total)
	list := queryList(db, `SELECT id,scene,target,model,prompt,reply,verdict,ok,latency_ms,created_at
		FROM ai_logs WHERE `+where+` ORDER BY id DESC LIMIT ? OFFSET ?`,
		func(r rowScanner, l *AILog) error {
			var ok int
			if err := r.Scan(&l.ID, &l.Scene, &l.Target, &l.Model, &l.Prompt, &l.Reply, &l.Verdict, &ok, &l.LatencyMS, &l.CreatedAt); err != nil {
				return err
			}
			l.OK = ok == 1
			return nil
		}, append(args, pageArgs(page, perPage, 30)...)...)
	return list, total
}

// RateAllow 简易滑动窗口限流；读取计数与写入放在同一事务，避免并发超限。
func (db *DB) RateAllow(bucket, key string, limit int, window time.Duration) bool {
	if limit <= 0 {
		return false
	}
	now := float64(time.Now().Unix())
	tx, err := db.sql.Begin()
	if err != nil {
		return false
	}
	defer func() { _ = tx.Rollback() }()
	_, _ = tx.Exec(`DELETE FROM rate_events WHERE bucket=? AND key=? AND ts < ?`, bucket, key, now-window.Seconds()*2)
	var n int
	_ = tx.QueryRow(`SELECT COUNT(*) FROM rate_events WHERE bucket=? AND key=? AND ts >= ?`,
		bucket, key, now-window.Seconds()).Scan(&n)
	if n >= limit {
		return false
	}
	if _, err := tx.Exec(`INSERT INTO rate_events(bucket,key,ts) VALUES(?,?,?)`, bucket, key, now); err != nil {
		return false
	}
	return tx.Commit() == nil
}

// OSSObject 记录已同步对象。
type OSSObject struct {
	Key        string `json:"key"`
	Size       int64  `json:"size"`
	UploadedAt string `json:"uploaded_at"`
}

// AddOSSObject 记录对象。
func (db *DB) AddOSSObject(key string, size int64) {
	_, _ = db.sql.Exec(`INSERT INTO oss_objects(key,size,uploaded_at) VALUES(?,?,?)
		ON CONFLICT(key) DO UPDATE SET size=excluded.size, uploaded_at=excluded.uploaded_at`, key, size, Now())
}
