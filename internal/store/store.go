package store

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

// DB 封装 SQLite 连接与设置缓存。
// 设置属于「读极多、写极少」，用 atomic.Value 持有不可变快照，
// 读取零锁开销；写入时整体替换新 map，避免读写互相阻塞。
type DB struct {
	sql      *sql.DB
	Path     string
	settings *atomic.Value // map[string]string；指针共享，请求副本写入后全局可见
	limiter  *rateLimiter
	ctx      context.Context
}

// WithContext 返回共享底层连接池与状态、但绑定指定 context 的 DB 副本。
func (db *DB) WithContext(ctx context.Context) *DB {
	if ctx == nil {
		ctx = context.Background()
	}
	return &DB{sql: db.sql, Path: db.Path, settings: db.settings, limiter: db.limiter, ctx: ctx}
}

func (db *DB) context() context.Context {
	if db.ctx != nil {
		return db.ctx
	}
	return context.Background()
}

// Open 打开（并初始化）数据库。
func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	dsn := "file:" + path + "?_pragma=busy_timeout(8000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)" +
		"&_pragma=cache_size(-16000)&_pragma=mmap_size(134217728)&_pragma=temp_store(MEMORY)"
	raw, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	raw.SetMaxOpenConns(8)
	raw.SetMaxIdleConns(8)
	if err := raw.PingContext(context.Background()); err != nil {
		return nil, err
	}
	db := &DB{sql: raw, Path: path, settings: new(atomic.Value), limiter: newRateLimiter()}
	db.settings.Store(map[string]string{})
	if err := db.migrate(); err != nil {
		return nil, err
	}
	if err := db.loadSettings(); err != nil {
		return nil, err
	}
	return db, nil
}

func (db *DB) SQL() *sql.DB { return db.sql }

func (db *DB) Close() error { return db.sql.Close() }

func (db *DB) migrate() error {
	// 首次创建全文索引虚表 / 标签规范化表时，需要从 posts 回填历史数据（之后由触发器同步）。
	var ftsCount, tagIndexCount int
	if err := db.sql.QueryRowContext(db.context(), `SELECT COUNT(1) FROM sqlite_master WHERE type='table' AND name='posts_fts'`).Scan(&ftsCount); err != nil {
		return fmt.Errorf("migrate check posts_fts: %w", err)
	}
	if err := db.sql.QueryRowContext(db.context(), `SELECT COUNT(1) FROM sqlite_master WHERE type='table' AND name='post_tags'`).Scan(&tagIndexCount); err != nil {
		return fmt.Errorf("migrate check post_tags: %w", err)
	}
	if _, err := db.sql.ExecContext(db.context(), schemaSQL); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if ftsCount == 0 {
		if _, err := db.sql.ExecContext(db.context(), `INSERT INTO posts_fts(posts_fts) VALUES('rebuild')`); err != nil {
			return fmt.Errorf("migrate fts rebuild: %w", err)
		}
	}
	if tagIndexCount == 0 {
		if _, err := db.sql.ExecContext(db.context(), `INSERT OR IGNORE INTO post_tags(post_id, tag)
			SELECT p.id, trim(value, ' #') FROM posts p, json_each(p.tags) WHERE trim(value, ' #') <> ''`); err != nil {
			return fmt.Errorf("migrate post_tags rebuild: %w", err)
		}
	}
	if err := db.migratePostWordCount(); err != nil {
		return err
	}
	if err := db.migrateMomentPinned(); err != nil {
		return err
	}
	// 限流已改为进程内计数，旧库的 rate_events 表不再读写，直接清掉以免长期占空间。
	if _, err := db.sql.ExecContext(db.context(), `DROP TABLE IF EXISTS rate_events`); err != nil {
		return fmt.Errorf("migrate drop rate_events: %w", err)
	}
	// 旧库可能残留朋友圈（友链 RSS 抓取）写入 links 表的字段，新库 schema 已不含这些列。
	// 逐个检测后删除，避免在缺失列时执行 DROP COLUMN 报错。
	for _, col := range []string{"rss", "feed_state", "feed_error", "feed_checked_at", "feed_count"} {
		var n int
		_ = db.sql.QueryRowContext(db.context(), `SELECT COUNT(1) FROM pragma_table_info('links') WHERE name=?`, col).Scan(&n)
		if n > 0 {
			if _, err := db.sql.ExecContext(db.context(), `ALTER TABLE links DROP COLUMN `+col); err != nil {
				return fmt.Errorf("migrate drop column %s: %w", col, err)
			}
		}
	}
	return nil
}

// migratePostWordCount 为旧库补充 word_count 列并回填，避免 Stats 每次全表扫描正文。
func (db *DB) migratePostWordCount() error {
	var n int
	if err := db.sql.QueryRowContext(db.context(), `SELECT COUNT(1) FROM pragma_table_info('posts') WHERE name='word_count'`).Scan(&n); err != nil {
		return fmt.Errorf("migrate word_count check: %w", err)
	}
	if n > 0 {
		return nil
	}
	tx, err := db.sql.BeginTx(db.context(), nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(db.context(), `ALTER TABLE posts ADD COLUMN word_count INTEGER NOT NULL DEFAULT 0`); err != nil {
		return fmt.Errorf("migrate add word_count: %w", err)
	}
	if _, err := tx.ExecContext(db.context(), `UPDATE posts SET word_count=LENGTH(content) WHERE LENGTH(content)>0`); err != nil {
		return fmt.Errorf("migrate backfill word_count: %w", err)
	}
	return tx.Commit()
}

// migrateMomentPinned 为旧库补充瞬间置顶列。
func (db *DB) migrateMomentPinned() error {
	var n int
	if err := db.sql.QueryRowContext(db.context(), `SELECT COUNT(1) FROM pragma_table_info('moments') WHERE name='pinned'`).Scan(&n); err != nil {
		return fmt.Errorf("migrate pinned check: %w", err)
	}
	if n > 0 {
		return nil
	}
	if _, err := db.sql.ExecContext(db.context(), `ALTER TABLE moments ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0`); err != nil {
		return fmt.Errorf("migrate add pinned: %w", err)
	}
	return nil
}

// Now 返回数据库统一使用的本地时间字符串。
func Now() string { return time.Now().Format("2006-01-02 15:04:05") }

// BackupTo 备份数据库到指定文件。
func (db *DB) BackupTo(path string) error {
	escaped := strings.ReplaceAll(path, "'", "''")
	_, err := db.sql.ExecContext(db.context(), fmt.Sprintf("VACUUM INTO '%s'", escaped))
	return err
}

func (db *DB) loadSettings() error {
	rows, err := db.sql.QueryContext(db.context(), `SELECT key, value FROM settings`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	m := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return err
		}
		m[k] = v
	}
	db.settings.Store(m)
	return rows.Err()
}

// Settings 返回当前设置快照。快照写入后不再修改（写操作会整体换新），
// 调用方只读，故无需每次深拷贝。
func (db *DB) Settings() map[string]string {
	m, _ := db.settings.Load().(map[string]string)
	if m == nil {
		return map[string]string{}
	}
	return m
}

// Setting 读取单个设置。
func (db *DB) Setting(key string) string {
	m, _ := db.settings.Load().(map[string]string)
	return m[key]
}

// SetSettings 批量写入设置。
func (db *DB) SetSettings(values map[string]string) error {
	if len(values) == 0 {
		return nil
	}
	tx, err := db.sql.BeginTx(db.context(), nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(db.context(), `INSERT INTO settings(key,value) VALUES(?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for k, v := range values {
		if _, err := stmt.ExecContext(db.context(), k, v); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	cur := db.Settings()
	next := make(map[string]string, len(cur)+len(values))
	for k, v := range cur {
		next[k] = v
	}
	for k, v := range values {
		next[k] = v
	}
	db.settings.Store(next)
	return nil
}

// Stats 站点统计。
type Stats struct {
	Posts       int   `json:"posts"`
	Categories  int   `json:"categories"`
	Tags        int   `json:"tags"`
	Comments    int   `json:"comments"`
	Pending     int   `json:"pending"`
	Projects    int   `json:"projects"`
	Links       int   `json:"links"`
	PendingLink int   `json:"pending_links"`
	Moments     int   `json:"moments"`
	Views       int64 `json:"views"`
	Words       int64 `json:"words"`
}

func (db *DB) Stats() Stats {
	var s Stats
	err := db.sql.QueryRowContext(db.context(), `SELECT
		(SELECT COUNT(*) FROM posts WHERE status='published' AND deleted_at IS NULL),
		(SELECT COUNT(*) FROM categories),
		(SELECT COUNT(DISTINCT pt.tag) FROM post_tags pt JOIN posts p ON p.id = pt.post_id
			WHERE p.status='published' AND p.deleted_at IS NULL AND pt.tag <> ''),
		(SELECT COUNT(*) FROM comments WHERE deleted_at IS NULL AND status='approved'),
		(SELECT COUNT(*) FROM comments WHERE deleted_at IS NULL AND status='pending'),
		(SELECT COUNT(*) FROM projects),
		(SELECT COUNT(*) FROM links WHERE status='approved'),
		(SELECT COUNT(*) FROM links WHERE status='pending'),
		(SELECT COUNT(*) FROM moments WHERE status='published' AND is_private=0),
		(SELECT COALESCE(SUM(views),0) FROM posts WHERE deleted_at IS NULL),
		(SELECT COALESCE(SUM(word_count),0) FROM posts WHERE deleted_at IS NULL)`).
		Scan(&s.Posts, &s.Categories, &s.Tags, &s.Comments, &s.Pending, &s.Projects,
			&s.Links, &s.PendingLink, &s.Moments, &s.Views, &s.Words)
	if err != nil {
		log.Printf("store: 统计信息查询失败：%v", err)
	}
	return s
}

// 通用小工具。

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullInt(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

func likeArg(s string) string {
	return "%" + strings.ReplaceAll(strings.ReplaceAll(s, "%", `\%`), "_", `\_`) + "%"
}

// whereIn 生成 IN 子句的占位符与参数。
func whereIn(ids []int64) (string, []any) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return strings.TrimSuffix(strings.Repeat("?,", len(ids)), ","), args
}

// pageArgs 规范化分页参数，返回 LIMIT / OFFSET 参数。
func pageArgs(page, perPage, defPerPage int) []any {
	if page < 1 {
		page = 1
	}
	if perPage <= 0 {
		perPage = defPerPage
	}
	return []any{perPage, (page - 1) * perPage}
}

// queryList 执行查询并逐行扫描为列表；查询失败会记录日志并返回空列表。
func queryList[T any](db *DB, query string, scan func(rowScanner, *T) error, args ...any) []T {
	rows, err := db.sql.QueryContext(db.context(), query, args...)
	if err != nil {
		log.Printf("store: 查询失败：%v", err)
		return []T{}
	}
	defer func() { _ = rows.Close() }()
	out := []T{}
	for rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			log.Printf("store: 扫描结果失败：%v", err)
			continue
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		log.Printf("store: 遍历结果失败：%v", err)
	}
	return out
}

// queryOne 查询单行并扫描为对象。
func queryOne[T any](db *DB, query string, scan func(rowScanner, *T) error, args ...any) (*T, error) {
	var v T
	if err := scan(db.sql.QueryRowContext(db.context(), query, args...), &v); err != nil {
		return nil, err
	}
	return &v, nil
}

// pointers 把值列表转为指针列表（切片底层数组固定，指针稳定）。
func pointers[T any](list []T) []*T {
	out := make([]*T, len(list))
	for i := range list {
		out[i] = &list[i]
	}
	return out
}
