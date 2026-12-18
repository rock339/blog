package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"unicode/utf8"
)

// Post 文章。
type Post struct {
	ID           int64    `json:"id"`
	Title        string   `json:"title"`
	Slug         string   `json:"slug"`
	Content      string   `json:"content"`
	Excerpt      string   `json:"excerpt"`
	Tags         []string `json:"tags"`
	Cover        string   `json:"cover"`
	ReadTime     int      `json:"read_time"`
	Views        int      `json:"views"`
	Status       string   `json:"status"`
	Featured     bool     `json:"featured"`
	AllowComment bool     `json:"allow_comment"`
	CategoryID   int64    `json:"category_id"`
	CategoryName string   `json:"category_name"`
	CategorySlug string   `json:"category_slug"`
	CreatedAt    string   `json:"created_at"`
	UpdatedAt    string   `json:"updated_at"`
	DeletedAt    string   `json:"deleted_at"`
	CommentCount int      `json:"comment_count"`
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanPost(r rowScanner, p *Post) error {
	var tags string
	var featured, allowComment int
	var catID sql.NullInt64
	var catName, catSlug sql.NullString
	var deleted sql.NullString
	var commentCount int
	err := r.Scan(&p.ID, &p.Title, &p.Slug, &p.Content, &p.Excerpt, &tags, &p.Cover,
		&p.ReadTime, &p.Views, &p.Status, &featured, &allowComment, &catID,
		&p.CreatedAt, &p.UpdatedAt, &deleted, &catName, &catSlug, &commentCount)
	if err != nil {
		return err
	}
	p.Tags = parseTags(tags)
	p.Featured = featured == 1
	p.AllowComment = allowComment == 1
	p.CategoryID = catID.Int64
	p.CategoryName = catName.String
	p.CategorySlug = catSlug.String
	p.DeletedAt = deleted.String
	p.CommentCount = commentCount
	return nil
}

func parseTags(raw string) []string {
	out := []string{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	if out == nil {
		out = []string{}
	}
	return out
}

func encodeTags(tags []string) string {
	clean := make([]string, 0, len(tags))
	seen := map[string]bool{}
	for _, t := range tags {
		t = strings.TrimSpace(strings.Trim(t, "#"))
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		clean = append(clean, t)
	}
	b, _ := json.Marshal(clean)
	return string(b)
}

// PostQuery 文章查询条件。
type PostQuery struct {
	Page         int
	PerPage      int
	Category     string
	Tag          string
	Search       string
	Year         string
	Status       string
	Trash        bool
	FeaturedOnly bool
	Order        string
	WithDeleted  bool
	IgnoreStatus bool
}

const postColumns = `p.id, p.title, p.slug, p.content, p.excerpt, p.tags, p.cover,
	p.read_time, p.views, p.status, p.is_featured, p.allow_comment, p.category_id,
	p.created_at, p.updated_at, p.deleted_at,
	COALESCE(c.name,''), COALESCE(c.slug,''),
	(SELECT COUNT(*) FROM comments cm WHERE cm.post_id=p.id AND cm.status='approved' AND cm.deleted_at IS NULL)`

// postColumnsBrief 列表场景不读取正文，用空串占位以保持扫描顺序一致。
const postColumnsBrief = `p.id, p.title, p.slug, '' AS content, p.excerpt, p.tags, p.cover,
	p.read_time, p.views, p.status, p.is_featured, p.allow_comment, p.category_id,
	p.created_at, p.updated_at, p.deleted_at,
	COALESCE(c.name,''), COALESCE(c.slug,''),
	(SELECT COUNT(*) FROM comments cm WHERE cm.post_id=p.id AND cm.status='approved' AND cm.deleted_at IS NULL)`

// queryPostsCols 分页查询文章。计数不关联分类表：条件只引用 posts 自身列，
// 才能走覆盖索引，否则 COUNT 需要对每篇文章做一次关联查询。
func (db *DB) queryPostsCols(cols, where string, args []any, order string, page, perPage int) ([]Post, int, error) {
	countSQL := `SELECT COUNT(*) FROM posts p WHERE ` + where
	var total int
	if err := db.sql.QueryRowContext(db.context(), countSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if page < 1 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 10
	}
	sqlText := `SELECT ` + cols + ` FROM posts p LEFT JOIN categories c ON c.id=p.category_id
		WHERE ` + where + ` ORDER BY ` + order + ` LIMIT ? OFFSET ?`
	qArgs := append(append([]any{}, args...), perPage, (page-1)*perPage)
	rows, err := db.sql.QueryContext(db.context(), sqlText, qArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	list := []Post{}
	for rows.Next() {
		var p Post
		if err := scanPost(rows, &p); err != nil {
			return nil, 0, err
		}
		list = append(list, p)
	}
	return list, total, rows.Err()
}

// PostRef 站点地图等只需少量文章字段的场景。
type PostRef struct {
	ID        int64  `json:"id"`
	UpdatedAt string `json:"updated_at"`
}

// PostRefs 返回全部已发布文章的 ID 与更新时间，不读取正文，避免整篇内容进内存。
func (db *DB) PostRefs() []PostRef {
	return queryList(db, `SELECT id, updated_at FROM posts
		WHERE status='published' AND deleted_at IS NULL
		ORDER BY created_at DESC`, func(r rowScanner, v *PostRef) error {
		return r.Scan(&v.ID, &v.UpdatedAt)
	})
}

// ftsQuery 把用户输入包成 FTS5 短语：引号内按字面做子串匹配，通配符等特殊字符不会被解释。
func ftsQuery(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// searchClause 构造文章搜索条件。3 个字符及以上走 FTS5 trigram 索引，
// 更短的查询无法产出 trigram，回退到 LIKE 以保证结果正确。
func searchClause(search string, likeCols ...string) (string, []any) {
	if utf8.RuneCountInString(search) >= 3 {
		return "p.id IN (SELECT rowid FROM posts_fts WHERE posts_fts MATCH ?)", []any{ftsQuery(search)}
	}
	like := likeArg(search)
	or := make([]string, 0, len(likeCols))
	args := make([]any, 0, len(likeCols))
	for _, col := range likeCols {
		or = append(or, col+` LIKE ? ESCAPE '\'`)
		args = append(args, like)
	}
	return "(" + strings.Join(or, " OR ") + ")", args
}

// Posts 前台文章列表（含正文）。
func (db *DB) Posts(q PostQuery) ([]Post, int, error) {
	return db.posts(q, postColumns)
}

// PostsBrief 前台文章列表，不读取正文。列表与卡片页只需摘要，正文交给详情页。
func (db *DB) PostsBrief(q PostQuery) ([]Post, int, error) {
	return db.posts(q, postColumnsBrief)
}

func (db *DB) posts(q PostQuery, cols string) ([]Post, int, error) {
	conds := []string{"p.deleted_at IS NULL"}
	args := []any{}
	if !q.IgnoreStatus {
		if q.Status == "" {
			q.Status = "published"
		}
		conds = append(conds, "p.status = ?")
		args = append(args, q.Status)
	}
	if q.Category != "" {
		conds = append(conds, "p.category_id = (SELECT id FROM categories WHERE slug=?)")
		args = append(args, q.Category)
	}
	if q.Tag != "" {
		conds = append(conds, "p.id IN (SELECT post_id FROM post_tags WHERE tag = ?)")
		args = append(args, q.Tag)
	}
	if q.Search != "" {
		cond, sargs := searchClause(q.Search, "p.title", "p.content", "p.excerpt")
		conds = append(conds, cond)
		args = append(args, sargs...)
	}
	if q.Year != "" {
		conds = append(conds, "strftime('%Y', p.created_at) = ?")
		args = append(args, q.Year)
	}
	if q.FeaturedOnly {
		conds = append(conds, "p.is_featured = 1")
	}
	order := "p.is_featured DESC, p.created_at DESC, p.id DESC"
	switch q.Order {
	case "oldest":
		order = "p.created_at ASC, p.id ASC"
	case "views":
		order = "p.views DESC, p.created_at DESC"
	}
	return db.queryPostsCols(cols, strings.Join(conds, " AND "), args, order, q.Page, q.PerPage)
}

// AdminPosts 后台文章列表（含草稿、隐藏、回收站），不读取正文以减小响应与内存。
// 需要正文的场景（编辑、导出）使用 PostByID 或 AdminPostsFull。
func (db *DB) AdminPosts(q PostQuery) ([]Post, int, error) {
	return db.adminPosts(q, postColumnsBrief)
}

// AdminPostsFull 后台文章列表（含正文），供导出等需要完整内容的场景使用。
func (db *DB) AdminPostsFull(q PostQuery) ([]Post, int, error) {
	return db.adminPosts(q, postColumns)
}

func (db *DB) adminPosts(q PostQuery, cols string) ([]Post, int, error) {
	conds := []string{}
	args := []any{}
	if q.Trash {
		conds = append(conds, "p.deleted_at IS NOT NULL")
	} else {
		conds = append(conds, "p.deleted_at IS NULL")
	}
	if q.Status != "" && q.Status != "all" {
		conds = append(conds, "p.status = ?")
		args = append(args, q.Status)
	}
	if q.Search != "" {
		cond, sargs := searchClause(q.Search, "p.title", "p.content")
		conds = append(conds, cond)
		args = append(args, sargs...)
	}
	if q.Category != "" {
		conds = append(conds, "p.category_id = (SELECT id FROM categories WHERE slug=?)")
		args = append(args, q.Category)
	}
	if len(conds) == 0 {
		conds = append(conds, "1=1")
	}
	order := "p.updated_at DESC, p.id DESC"
	return db.queryPostsCols(cols, strings.Join(conds, " AND "), args, order, q.Page, q.PerPage)
}

// PostByID 按 ID 查询（后台）。
func (db *DB) PostByID(id int64) (*Post, error) {
	return queryOne(db, `SELECT `+postColumns+` FROM posts p LEFT JOIN categories c ON c.id=p.category_id WHERE p.id=?`, scanPost, id)
}

// PublicPostByID 前台按 ID 查询可见文章。
func (db *DB) PublicPostByID(id int64) (*Post, error) {
	return queryOne(db, `SELECT `+postColumns+` FROM posts p LEFT JOIN categories c ON c.id=p.category_id
		WHERE p.id=? AND p.deleted_at IS NULL AND p.status IN ('published','hidden')`, scanPost, id)
}

// PostBySlug 按别名查询。
func (db *DB) PostBySlug(slug string) (*Post, error) {
	return queryOne(db, `SELECT `+postColumns+` FROM posts p LEFT JOIN categories c ON c.id=p.category_id
		WHERE p.slug=? AND p.deleted_at IS NULL AND p.status IN ('published','hidden')`, scanPost, slug)
}

// PostIDBySlug 只查询前台可见文章的 ID，供页面缓存命中时低成本记录浏览量。
func (db *DB) PostIDBySlug(slug string) (int64, error) {
	var id int64
	err := db.sql.QueryRowContext(db.context(), `SELECT id FROM posts
		WHERE slug=? AND deleted_at IS NULL AND status IN ('published','hidden')`, slug).Scan(&id)
	return id, err
}

// PostSlugTaken 判断 slug 是否已被其他文章占用（含草稿、隐藏与回收站）。
// posts.slug 有全表 UNIQUE 约束，查重不能沿用只覆盖前台可见文章的条件。
func (db *DB) PostSlugTaken(slug string, excludeID int64) bool {
	var id int64
	if err := db.sql.QueryRowContext(db.context(), `SELECT id FROM posts WHERE slug=? LIMIT 1`, slug).Scan(&id); err != nil {
		// 无记录才表示可用；查询本身失败时按已占用处理，交给后续后缀重试。
		return !errors.Is(err, sql.ErrNoRows)
	}
	return id != excludeID
}

// AdjacentPosts 上一篇 / 下一篇。
// 用行值比较 (created_at, id) 与索引顺序一致，SQLite 可直接按索引定位；
// 拆成 OR 条件时无法利用索引范围，只能逐行回表判断后再排序。
func (db *DB) AdjacentPosts(p *Post) (prev, next *Post) {
	prev, _ = queryOne(db, `SELECT `+postColumns+` FROM posts p LEFT JOIN categories c ON c.id=p.category_id
		WHERE p.deleted_at IS NULL AND p.status='published' AND (p.created_at, p.id) < (?, ?)
		ORDER BY p.created_at DESC, p.id DESC LIMIT 1`, scanPost, p.CreatedAt, p.ID)
	next, _ = queryOne(db, `SELECT `+postColumns+` FROM posts p LEFT JOIN categories c ON c.id=p.category_id
		WHERE p.deleted_at IS NULL AND p.status='published' AND (p.created_at, p.id) > (?, ?)
		ORDER BY p.created_at ASC, p.id ASC LIMIT 1`, scanPost, p.CreatedAt, p.ID)
	return
}

// RelatedPosts 相关文章（同分类或同标签）。
func (db *DB) RelatedPosts(p *Post, limit int) []Post {
	if limit <= 0 {
		limit = 4
	}
	rows, err := db.sql.QueryContext(db.context(), `SELECT `+postColumns+` FROM posts p LEFT JOIN categories c ON c.id=p.category_id
		WHERE p.deleted_at IS NULL AND p.status='published' AND p.id <> ?
		AND (p.category_id = ? OR p.id IN (SELECT post_id FROM post_tags WHERE tag IN (SELECT tag FROM post_tags WHERE post_id = ?)))
		ORDER BY p.is_featured DESC, p.created_at DESC LIMIT ?`,
		p.ID, p.CategoryID, p.ID, limit)
	if err != nil {
		return []Post{}
	}
	defer func() { _ = rows.Close() }()
	out := []Post{}
	for rows.Next() {
		var x Post
		if scanPost(rows, &x) == nil {
			out = append(out, x)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("store: RelatedPosts rows: %v", err)
	}
	return out
}

// CreatePost 新建文章。
func (db *DB) CreatePost(p *Post) error {
	if p.CreatedAt == "" {
		p.CreatedAt = Now()
	}
	p.UpdatedAt = p.CreatedAt
	res, err := db.sql.ExecContext(db.context(), `INSERT INTO posts(title,slug,content,word_count,excerpt,tags,cover,read_time,views,status,
		is_featured,allow_comment,category_id,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.Title, p.Slug, p.Content, utf8.RuneCountInString(p.Content), p.Excerpt, encodeTags(p.Tags), p.Cover, p.ReadTime, p.Views,
		p.Status, boolInt(p.Featured), boolInt(p.AllowComment), nullInt(p.CategoryID), p.CreatedAt, p.UpdatedAt)
	if err != nil {
		return err
	}
	p.ID, _ = res.LastInsertId()
	return nil
}

// UpdatePost 更新文章。
func (db *DB) UpdatePost(p *Post) error {
	p.UpdatedAt = Now()
	_, err := db.sql.ExecContext(db.context(), `UPDATE posts SET title=?,slug=?,content=?,word_count=?,excerpt=?,tags=?,cover=?,
		read_time=?,status=?,is_featured=?,allow_comment=?,category_id=?,updated_at=? WHERE id=?`,
		p.Title, p.Slug, p.Content, utf8.RuneCountInString(p.Content), p.Excerpt, encodeTags(p.Tags), p.Cover, p.ReadTime,
		p.Status, boolInt(p.Featured), boolInt(p.AllowComment), nullInt(p.CategoryID), p.UpdatedAt, p.ID)
	return err
}

// SetPostsStatus 批量修改状态。
func (db *DB) SetPostsStatus(ids []int64, status string) error {
	if len(ids) == 0 {
		return nil
	}
	ph, args := whereIn(ids)
	_, err := db.sql.ExecContext(db.context(), `UPDATE posts SET status=?, updated_at=? WHERE id IN (`+ph+`)`,
		append([]any{status, Now()}, args...)...)
	return err
}

// SetPostsFeatured 批量设置精选。
func (db *DB) SetPostsFeatured(ids []int64, featured bool) error {
	if len(ids) == 0 {
		return nil
	}
	ph, args := whereIn(ids)
	_, err := db.sql.ExecContext(db.context(), `UPDATE posts SET is_featured=? WHERE id IN (`+ph+`)`,
		append([]any{boolInt(featured)}, args...)...)
	return err
}

// TrashPosts 移入回收站。
func (db *DB) TrashPosts(ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	ph, args := whereIn(ids)
	_, err := db.sql.ExecContext(db.context(), `UPDATE posts SET deleted_at=? WHERE id IN (`+ph+`)`, append([]any{Now()}, args...)...)
	return err
}

// RestorePosts 恢复文章。
func (db *DB) RestorePosts(ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	ph, args := whereIn(ids)
	_, err := db.sql.ExecContext(db.context(), `UPDATE posts SET deleted_at=NULL WHERE id IN (`+ph+`)`, args...)
	return err
}

// PurgePosts 彻底删除。
func (db *DB) PurgePosts(ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	ph, args := whereIn(ids)
	tx, err := db.sql.BeginTx(db.context(), nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(db.context(), `DELETE FROM comments WHERE post_id IN (`+ph+`)`, args...); err != nil {
		return err
	}
	if _, err := tx.ExecContext(db.context(), `DELETE FROM posts WHERE id IN (`+ph+`)`, args...); err != nil {
		return err
	}
	return tx.Commit()
}

// AddPostViews 批量累加文章浏览量（单事务，一次刷入内存缓冲的计数）。
func (db *DB) AddPostViews(counts map[int64]int64) error {
	if len(counts) == 0 {
		return nil
	}
	tx, err := db.sql.BeginTx(db.context(), nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(db.context(), `UPDATE posts SET views=views+? WHERE id=?`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for id, n := range counts {
		if n <= 0 {
			continue
		}
		if _, err := stmt.ExecContext(db.context(), n, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Category 分类。
type Category struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
	SortOrder   int    `json:"sort_order"`
	Count       int    `json:"count"`
	CreatedAt   string `json:"created_at"`
}

const categoryColumns = `c.id,c.name,c.slug,c.description,c.sort_order,c.created_at,
	(SELECT COUNT(*) FROM posts p WHERE p.category_id=c.id AND p.status='published' AND p.deleted_at IS NULL)`

func scanCategory(r rowScanner, c *Category) error {
	return r.Scan(&c.ID, &c.Name, &c.Slug, &c.Description, &c.SortOrder, &c.CreatedAt, &c.Count)
}

// Categories 分类列表（含已发布文章数）。
func (db *DB) Categories() []Category {
	return queryList(db, `SELECT `+categoryColumns+` FROM categories c ORDER BY c.sort_order ASC, c.id ASC`, scanCategory)
}

// CategoryBySlug 查询分类。
func (db *DB) CategoryBySlug(slug string) (*Category, error) {
	return queryOne(db, `SELECT `+categoryColumns+` FROM categories c WHERE c.slug=?`, scanCategory, slug)
}

// SaveCategory 新建或更新分类。
func (db *DB) SaveCategory(c *Category) error {
	if c.ID == 0 {
		if c.CreatedAt == "" {
			c.CreatedAt = Now()
		}
		res, err := db.sql.ExecContext(db.context(), `INSERT INTO categories(name,slug,description,sort_order,created_at) VALUES(?,?,?,?,?)`,
			c.Name, c.Slug, c.Description, c.SortOrder, c.CreatedAt)
		if err != nil {
			return err
		}
		c.ID, _ = res.LastInsertId()
		return nil
	}
	_, err := db.sql.ExecContext(db.context(), `UPDATE categories SET name=?,slug=?,description=?,sort_order=? WHERE id=?`,
		c.Name, c.Slug, c.Description, c.SortOrder, c.ID)
	return err
}

// DeleteCategory 删除分类，文章分类置空。
func (db *DB) DeleteCategory(id int64) error {
	tx, err := db.sql.BeginTx(db.context(), nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(db.context(), `UPDATE posts SET category_id=NULL WHERE category_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(db.context(), `DELETE FROM categories WHERE id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// TagCount 标签统计。
type TagCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Tags 标签聚合。
func (db *DB) Tags() []TagCount {
	return queryList(db, `SELECT pt.tag, COUNT(*) FROM post_tags pt JOIN posts p ON p.id = pt.post_id
		WHERE p.status='published' AND p.deleted_at IS NULL AND pt.tag <> ''
		GROUP BY pt.tag ORDER BY COUNT(*) DESC, pt.tag ASC`,
		func(r rowScanner, t *TagCount) error { return r.Scan(&t.Name, &t.Count) })
}

// Moment 瞬间（兼容 Memos 风格：Markdown 正文、#标签、置顶、任务列表）。
type Moment struct {
	ID        int64    `json:"id"`
	Content   string   `json:"content"`
	Images    []string `json:"images"`
	Tags      []string `json:"tags"`
	Location  string   `json:"location"`
	Private   bool     `json:"private"`
	Pinned    bool     `json:"pinned"`
	Likes     int      `json:"likes"`
	Status    string   `json:"status"`
	CreatedAt string   `json:"created_at"`
	UpdatedAt string   `json:"updated_at"`
	Comments  int      `json:"comments"`
}

func scanMoment(r rowScanner, m *Moment) error {
	var images, tags string
	var private, pinned int
	err := r.Scan(&m.ID, &m.Content, &images, &tags, &m.Location, &private, &pinned, &m.Likes,
		&m.Status, &m.CreatedAt, &m.UpdatedAt, &m.Comments)
	if err != nil {
		return err
	}
	m.Images = []string{}
	m.Tags = []string{}
	_ = json.Unmarshal([]byte(images), &m.Images)
	_ = json.Unmarshal([]byte(tags), &m.Tags)
	if m.Images == nil {
		m.Images = []string{}
	}
	if m.Tags == nil {
		m.Tags = []string{}
	}
	m.Private = private == 1
	m.Pinned = pinned == 1
	return nil
}

const momentColumns = `m.id,m.content,m.images,m.tags,m.location,m.is_private,m.pinned,m.likes,m.status,m.created_at,m.updated_at,
	(SELECT COUNT(*) FROM comments c WHERE c.moment_id=m.id AND c.status='approved' AND c.deleted_at IS NULL)`

// Moments 瞬间列表，置顶优先。
func (db *DB) Moments(page, perPage int, includePrivate bool) ([]Moment, int) {
	where := "m.status='published' AND m.is_private=0"
	if includePrivate {
		where = "1=1"
	}
	var total int
	_ = db.sql.QueryRowContext(db.context(), `SELECT COUNT(*) FROM moments m WHERE `+where).Scan(&total)
	list := queryList(db, `SELECT `+momentColumns+` FROM moments m WHERE `+where+`
		ORDER BY m.pinned DESC, m.created_at DESC, m.id DESC LIMIT ? OFFSET ?`, scanMoment, pageArgs(page, perPage, 10)...)
	return list, total
}

// MomentByID 查询单个瞬间。
func (db *DB) MomentByID(id int64) (*Moment, error) {
	return queryOne(db, `SELECT `+momentColumns+` FROM moments m WHERE m.id=?`, scanMoment, id)
}

// SaveMoment 新建或更新瞬间：合并正文中的 #标签，并同步任务列表到待办（同一事务）。
func (db *DB) SaveMoment(m *Moment) error {
	m.Tags = mergeMomentTags(m.Tags, extractMomentTags(m.Content))
	images, _ := json.Marshal(m.Images)
	tags, _ := json.Marshal(m.Tags)
	if m.Status == "" {
		m.Status = "published"
	}
	ctx := db.context()
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if m.ID == 0 {
		if m.CreatedAt == "" {
			m.CreatedAt = Now()
		}
		m.UpdatedAt = m.CreatedAt
		res, err := tx.ExecContext(ctx, `INSERT INTO moments(content,images,tags,location,is_private,pinned,likes,status,created_at,updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?)`, m.Content, string(images), string(tags), m.Location,
			boolInt(m.Private), boolInt(m.Pinned), m.Likes, m.Status, m.CreatedAt, m.UpdatedAt)
		if err != nil {
			return err
		}
		m.ID, _ = res.LastInsertId()
	} else {
		m.UpdatedAt = Now()
		if _, err := tx.ExecContext(ctx, `UPDATE moments SET content=?,images=?,tags=?,location=?,is_private=?,pinned=?,status=?,updated_at=? WHERE id=?`,
			m.Content, string(images), string(tags), m.Location, boolInt(m.Private), boolInt(m.Pinned), m.Status, m.UpdatedAt, m.ID); err != nil {
			return err
		}
	}
	if err := syncMomentTodos(tx, m.ID, m.Content); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteMoment 删除瞬间，并级联清理其评论与由它生成的任务。
func (db *DB) DeleteMoment(id int64) error {
	tx, err := db.sql.BeginTx(db.context(), nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(db.context(), `DELETE FROM comments WHERE moment_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(db.context(), `DELETE FROM todos WHERE moment_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(db.context(), `DELETE FROM moments WHERE id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// LikeMoment 点赞。
func (db *DB) LikeMoment(id int64) int {
	_, _ = db.sql.ExecContext(db.context(), `UPDATE moments SET likes=likes+1 WHERE id=?`, id)
	var n int
	_ = db.sql.QueryRowContext(db.context(), `SELECT likes FROM moments WHERE id=?`, id).Scan(&n)
	return n
}

// TimelineItem 关于页时间线。
type TimelineItem struct {
	ID        int64  `json:"id"`
	Date      string `json:"date"`
	Content   string `json:"content"`
	SortOrder int    `json:"sort_order"`
	CreatedAt string `json:"created_at"`
}

// Timeline 时间线列表。
func (db *DB) Timeline() []TimelineItem {
	return queryList(db, `SELECT id,date,content,sort_order,created_at FROM timeline
		ORDER BY date DESC, sort_order ASC, id DESC`,
		func(r rowScanner, t *TimelineItem) error {
			return r.Scan(&t.ID, &t.Date, &t.Content, &t.SortOrder, &t.CreatedAt)
		})
}

// SaveTimeline 新建或更新时间线。
func (db *DB) SaveTimeline(t *TimelineItem) error {
	if t.ID == 0 {
		if t.CreatedAt == "" {
			t.CreatedAt = Now()
		}
		res, err := db.sql.ExecContext(db.context(), `INSERT INTO timeline(date,content,sort_order,created_at) VALUES(?,?,?,?)`,
			t.Date, t.Content, t.SortOrder, t.CreatedAt)
		if err != nil {
			return err
		}
		t.ID, _ = res.LastInsertId()
		return nil
	}
	_, err := db.sql.ExecContext(db.context(), `UPDATE timeline SET date=?,content=?,sort_order=? WHERE id=?`, t.Date, t.Content, t.SortOrder, t.ID)
	return err
}

// DeleteTimeline 删除时间线。
func (db *DB) DeleteTimeline(id int64) error {
	_, err := db.sql.ExecContext(db.context(), `DELETE FROM timeline WHERE id=?`, id)
	return err
}

// ReadingTime 根据字数估算阅读时长（每分钟 400 字）。
func ReadingTime(content string) int {
	n := len([]rune(content))
	if n == 0 {
		return 1
	}
	m := n / 400
	if n%400 != 0 {
		m++
	}
	if m < 1 {
		m = 1
	}
	if m > 120 {
		m = 120
	}
	return m
}
