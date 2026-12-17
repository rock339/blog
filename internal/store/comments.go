package store

import (
	"database/sql"
	"strings"
)

// Comment 评论。
type Comment struct {
	ID         int64      `json:"id"`
	PostID     int64      `json:"post_id"`
	MomentID   int64      `json:"moment_id"`
	ProjectID  int64      `json:"project_id"`
	ParentID   int64      `json:"parent_id"`
	Author     string     `json:"author"`
	Email      string     `json:"email"`
	EmailHash  string     `json:"-"`
	Website    string     `json:"website"`
	Content    string     `json:"content"`
	Status     string     `json:"status"`
	Private    bool       `json:"private"`
	Notify     bool       `json:"notify"`
	IPText     string     `json:"ip_text"`
	IPLocation string     `json:"ip_location"`
	UserAgent  string     `json:"user_agent"`
	UALabel    string     `json:"ua_label"`
	IsAI       bool       `json:"is_ai"`
	AIState    string     `json:"ai_state"`
	AIMeta     string     `json:"ai_meta"`
	IsOwner    bool       `json:"is_owner"`
	IsPicked   bool       `json:"is_picked"`
	CreatedAt  string     `json:"created_at"`
	DeletedAt  string     `json:"deleted_at"`
	Children   []*Comment `json:"children"`
	ReplyTo    string     `json:"reply_to"`
	PostTitle  string     `json:"post_title"`
	MomentText string     `json:"moment_text"`
}

const commentColumns = `c.id,c.post_id,COALESCE(c.moment_id,0),COALESCE(c.project_id,0),c.parent_id,c.author,
	c.email,c.email_hash,c.website,c.content,c.status,c.is_private,c.notify,c.ip_text,c.ip_location,
	c.user_agent,c.ua_label,c.is_ai,c.ai_state,c.ai_meta,c.is_owner,c.is_picked,c.created_at,
	COALESCE(c.deleted_at,''),COALESCE(p.title,''),COALESCE(substr(m.content,1,40),'')`

func scanComment(r rowScanner, c *Comment) error {
	var private, notify, isAI, isOwner, isPicked int
	err := r.Scan(&c.ID, &c.PostID, &c.MomentID, &c.ProjectID, &c.ParentID, &c.Author,
		&c.Email, &c.EmailHash, &c.Website, &c.Content, &c.Status, &private, &notify,
		&c.IPText, &c.IPLocation, &c.UserAgent, &c.UALabel, &isAI, &c.AIState, &c.AIMeta,
		&isOwner, &isPicked, &c.CreatedAt, &c.DeletedAt, &c.PostTitle, &c.MomentText)
	if err != nil {
		return err
	}
	c.Private = private == 1
	c.Notify = notify == 1
	c.IsAI = isAI == 1
	c.IsOwner = isOwner == 1
	c.IsPicked = isPicked == 1
	c.Children = []*Comment{}
	return nil
}

const commentJoin = ` FROM comments c
	LEFT JOIN posts p ON p.id=c.post_id
	LEFT JOIN moments m ON m.id=c.moment_id`

// CommentsForPost 前台文章评论（已通过，树形）。
func (db *DB) CommentsForPost(postID int64) ([]*Comment, int) {
	all := pointers(queryList(db, `SELECT `+commentColumns+commentJoin+`
		WHERE c.post_id=? AND c.status='approved' AND c.is_private=0 AND c.deleted_at IS NULL
		ORDER BY c.created_at ASC, c.id ASC`, scanComment, postID))
	byID := map[int64]*Comment{}
	for _, c := range all {
		byID[c.ID] = c
	}
	roots := []*Comment{}
	for _, c := range all {
		if c.ParentID > 0 {
			parent, ok := byID[c.ParentID]
			if !ok {
				// 父评论被过滤（私密/未通过）时，回复不应上浮为根评论
				continue
			}
			c.ReplyTo = parent.Author
			parent.Children = append(parent.Children, c)
			continue
		}
		roots = append(roots, c)
	}
	return roots, len(roots)
}

// CommentsForMoment 瞬间评论。
func (db *DB) CommentsForMoment(momentID int64) []*Comment {
	return db.CommentsForMoments([]int64{momentID})[momentID]
}

// CommentsForMoments 批量查询多个瞬间的评论，避免列表页 N+1。
func (db *DB) CommentsForMoments(momentIDs []int64) map[int64][]*Comment {
	out := make(map[int64][]*Comment, len(momentIDs))
	if len(momentIDs) == 0 {
		return out
	}
	ph, args := whereIn(momentIDs)
	for _, c := range pointers(queryList(db, `SELECT `+commentColumns+commentJoin+`
		WHERE c.moment_id IN (`+ph+`) AND c.status='approved' AND c.is_private=0 AND c.deleted_at IS NULL
		ORDER BY c.created_at ASC, c.id ASC`, scanComment, args...)) {
		out[c.MomentID] = append(out[c.MomentID], c)
	}
	for _, id := range momentIDs {
		if out[id] == nil {
			out[id] = []*Comment{}
		}
	}
	return out
}

// CommentByID 查询单条评论。
func (db *DB) CommentByID(id int64) (*Comment, error) {
	return queryOne(db, `SELECT `+commentColumns+commentJoin+` WHERE c.id=?`, scanComment, id)
}

// AdminCommentQuery 后台评论查询。
type AdminCommentQuery struct {
	Page    int
	PerPage int
	Status  string
	Search  string
	PostID  int64
	Kind    string // all / post / moment
}

// AdminComments 后台评论列表。
func (db *DB) AdminComments(q AdminCommentQuery) ([]*Comment, int) {
	conds := []string{"c.deleted_at IS NULL"}
	args := []any{}
	if q.Status != "" && q.Status != "all" {
		conds = append(conds, "c.status=?")
		args = append(args, q.Status)
	}
	if q.Search != "" {
		like := likeArg(q.Search)
		conds = append(conds, "(c.author LIKE ? ESCAPE '\\' OR c.content LIKE ? ESCAPE '\\' OR c.email LIKE ? ESCAPE '\\')")
		args = append(args, like, like, like)
	}
	if q.PostID > 0 {
		conds = append(conds, "c.post_id=?")
		args = append(args, q.PostID)
	}
	switch q.Kind {
	case "moment":
		conds = append(conds, "c.moment_id IS NOT NULL")
	case "post":
		conds = append(conds, "c.post_id IS NOT NULL")
	}
	where := strings.Join(conds, " AND ")
	var total int
	if err := db.sql.QueryRow(`SELECT COUNT(*) FROM comments c WHERE `+where, args...).Scan(&total); err != nil {
		return []*Comment{}, 0
	}
	list := pointers(queryList(db, `SELECT `+commentColumns+commentJoin+` WHERE `+where+`
		ORDER BY c.created_at DESC, c.id DESC LIMIT ? OFFSET ?`, scanComment,
		append(args, pageArgs(q.Page, q.PerPage, 20)...)...))
	return list, total
}

// RecentComments 最新评论（侧栏 / 后台仪表盘）。
func (db *DB) RecentComments(limit int) []*Comment {
	if limit <= 0 {
		limit = 5
	}
	return pointers(queryList(db, `SELECT `+commentColumns+commentJoin+`
		WHERE c.status='approved' AND c.deleted_at IS NULL AND c.is_private=0
		ORDER BY c.created_at DESC LIMIT ?`, scanComment, limit))
}

// CreateComment 新建评论。
func (db *DB) CreateComment(c *Comment) error {
	if c.CreatedAt == "" {
		c.CreatedAt = Now()
	}
	if c.Status == "" {
		c.Status = "pending"
	}
	if c.ParentID < 0 {
		c.ParentID = 0
	}
	var moment any
	if c.MomentID > 0 {
		moment = c.MomentID
	}
	var project any
	if c.ProjectID > 0 {
		project = c.ProjectID
	}
	var post any
	if c.PostID > 0 {
		post = c.PostID
	}
	res, err := db.sql.Exec(`INSERT INTO comments(post_id,moment_id,project_id,parent_id,author,email,email_hash,
		website,content,status,is_private,notify,ip_text,ip_location,user_agent,ua_label,is_ai,ai_state,ai_meta,
		is_owner,is_picked,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		post, moment, project, c.ParentID, c.Author, c.Email, c.EmailHash, c.Website, c.Content, c.Status,
		boolInt(c.Private), boolInt(c.Notify), c.IPText, c.IPLocation, c.UserAgent, c.UALabel,
		boolInt(c.IsAI), c.AIState, c.AIMeta, boolInt(c.IsOwner), boolInt(c.IsPicked), c.CreatedAt)
	if err != nil {
		return err
	}
	c.ID, _ = res.LastInsertId()
	return nil
}

// SetCommentStatus 审核状态。
func (db *DB) SetCommentStatus(ids []int64, status string) error {
	if len(ids) == 0 {
		return nil
	}
	ph, args := whereIn(ids)
	_, err := db.sql.Exec(`UPDATE comments SET status=? WHERE id IN (`+ph+`)`, append([]any{status}, args...)...)
	return err
}

// SetCommentNotify 开启 / 关闭该评论的回复邮件通知。
func (db *DB) SetCommentNotify(id int64, notify bool) error {
	_, err := db.sql.Exec(`UPDATE comments SET notify=? WHERE id=?`, boolInt(notify), id)
	return err
}

// SetCommentFlags 精选 / 私密。
func (db *DB) SetCommentFlags(id int64, picked, private bool) error {
	_, err := db.sql.Exec(`UPDATE comments SET is_picked=?, is_private=? WHERE id=?`, boolInt(picked), boolInt(private), id)
	return err
}

// SetCommentAI 更新 AI 状态。
func (db *DB) SetCommentAI(id int64, state, meta string) error {
	_, err := db.sql.Exec(`UPDATE comments SET ai_state=?, ai_meta=? WHERE id=?`, state, meta, id)
	return err
}

// DeleteComments 软删除。
func (db *DB) DeleteComments(ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	ph, args := whereIn(ids)
	_, err := db.sql.Exec(`UPDATE comments SET deleted_at=? WHERE id IN (`+ph+`)`, append([]any{Now()}, args...)...)
	return err
}

// CommentIdentity 评论者身份。
type CommentIdentity struct {
	EmailHash   string
	Email       string
	Author      string
	PrevAuthor  string
	FirstSeenAt string
	UpdatedAt   string
	CommentNum  int
}

// IdentityByHash 查询身份。
func (db *DB) IdentityByHash(hash string) *CommentIdentity {
	row := db.sql.QueryRow(`SELECT i.email_hash,i.email,i.current_author,i.previous_author,i.first_seen_at,i.updated_at,
		(SELECT COUNT(*) FROM comments c WHERE c.email_hash=i.email_hash AND c.deleted_at IS NULL)
		FROM comment_identities i WHERE i.email_hash=?`, hash)
	var ci CommentIdentity
	if err := row.Scan(&ci.EmailHash, &ci.Email, &ci.Author, &ci.PrevAuthor, &ci.FirstSeenAt, &ci.UpdatedAt, &ci.CommentNum); err != nil {
		return nil
	}
	return &ci
}

// UpsertIdentity 记录评论者身份。
func (db *DB) UpsertIdentity(hash, email, author string) {
	if hash == "" {
		return
	}
	now := Now()
	_, _ = db.sql.Exec(`INSERT INTO comment_identities(email_hash,email,current_author,previous_author,first_seen_at,updated_at)
		VALUES(?,?,?,'',?,?) ON CONFLICT(email_hash) DO UPDATE SET
		email=excluded.email,
		previous_author=CASE WHEN comment_identities.current_author <> excluded.current_author
			THEN comment_identities.current_author ELSE comment_identities.previous_author END,
		current_author=excluded.current_author, updated_at=excluded.updated_at`,
		hash, email, author, now, now)
}

// CommentStats 评论统计。
type CommentStats struct {
	Approved int `json:"approved"`
	Pending  int `json:"pending"`
	Today    int `json:"today"`
	Total    int `json:"total"`
}

// CommentStats 统计。
func (db *DB) CommentStats() CommentStats {
	var s CommentStats
	_ = db.sql.QueryRow(`SELECT
		COALESCE(SUM(CASE WHEN status='approved' AND deleted_at IS NULL THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN status='pending' AND deleted_at IS NULL THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN deleted_at IS NULL AND date(created_at)=date('now','localtime') THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN deleted_at IS NULL THEN 1 ELSE 0 END),0)
		FROM comments`).Scan(&s.Approved, &s.Pending, &s.Today, &s.Total)
	return s
}

var _ = sql.ErrNoRows
