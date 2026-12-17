package store

import (
	"database/sql"
	_ "embed"
	"fmt"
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
	settings atomic.Value // map[string]string
	limiter  *rateLimiter
}

// Open 打开（并初始化）数据库。
func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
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
	if err := raw.Ping(); err != nil {
		return nil, err
	}
	db := &DB{sql: raw, Path: path, limiter: newRateLimiter()}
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
	if _, err := db.sql.Exec(schemaSQL); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if err := db.migratePostWordCount(); err != nil {
		return err
	}
	// 已下线能力（订阅服务、探针、服务状态、Bark 插件模式、朋友圈/RSS 抓取）的遗留数据清理。
	for _, q := range []string{
		`DROP TABLE IF EXISTS subscriptions`,
		`DROP TABLE IF EXISTS service_checks`,
		`DROP TABLE IF EXISTS probe_samples`,
		`DROP TABLE IF EXISTS probe_nodes`,
		`DROP TABLE IF EXISTS plugins`,
		`DROP TABLE IF EXISTS feed_items`,
		`DELETE FROM settings WHERE key IN ('nav_subscriptions','nav_status','nav_probe',
			'monitor_services','monitor_interval','status_page_enable','status_expiry_aliyun',
			'status_expiry_tencent','status_expiry_other','probe_enable','probe_token',
			'probe_interval','probe_retain_hours','cache_ttl_status',
			'admin_comments_per_page','projects_per_page','ai_link_moderation',
			'ai_link_auto_approve','ai_extra_blocked_words',
			'ai_comment_min_length','home_banner_enable','home_typewriter_enable',
			'home_wallpaper_source','home_wallpaper_urls','home_wallpaper_api','home_wallpaper_switch',
			'bark_group','bark_icon','bark_sound','bark_volume','bark_badge','bark_badge_enabled',
			'bark_interactive_level','bark_normal_level','bark_security_call','bark_archive',
			'bark_archive_ttl','bark_action','bark_auto_copy','bark_copy','bark_content_max_length',
			'bark_merge_window','bark_quiet_enabled','bark_quiet_from','bark_quiet_to','bark_rate_limit',
			'bark_encrypt_enabled','bark_encrypt_algorithm','bark_encrypt_mode','bark_encrypt_padding',
			'bark_encrypt_key',
			'nav_posts','nav_categories','nav_tags','nav_projects','nav_links','nav_friends',
			'nav_moments','nav_photos','nav_about','nav_privacy','nav_stats','nav_archives',
			'aside_author','aside_notice','aside_categories','aside_tags','aside_webinfo','aside_comments',
			'post_toc','post_copyright','post_share','post_related','post_prev_next','post_views',
			'post_reading_time','post_comment','code_highlight','image_lightbox','home_posts_count',
			'cache_ttl_home','cache_ttl_post','cache_ttl_list','cache_ttl_feed',
			'upload_image_ext','upload_media_ext','upload_file_ext','watermark_position','watermark_size',
			'orphan_auto_clean','orphan_retention_days','unify_www',
			'feed_full_images','feed_categories','feed_copyright','comment_display','fab_shape',
			'links_feed_items','links_feed_enable','links_feed_hours','friends_page_items')`,
		`DELETE FROM settings WHERE key LIKE 'hero_%'`,
	} {
		if _, err := db.sql.Exec(q); err != nil {
			return fmt.Errorf("migrate cleanup: %w", err)
		}
	}
	// 旧库可能残留朋友圈（友链 RSS 抓取）写入 links 表的字段，新库 schema 已不含这些列。
	// 逐个检测后删除，避免在缺失列时执行 DROP COLUMN 报错。
	for _, col := range []string{"rss", "feed_state", "feed_error", "feed_checked_at", "feed_count"} {
		var n int
		_ = db.sql.QueryRow(`SELECT COUNT(1) FROM pragma_table_info('links') WHERE name=?`, col).Scan(&n)
		if n > 0 {
			if _, err := db.sql.Exec(`ALTER TABLE links DROP COLUMN ` + col); err != nil {
				return fmt.Errorf("migrate drop column %s: %w", col, err)
			}
		}
	}
	return nil
}

// migratePostWordCount 为旧库补充 word_count 列并回填，避免 Stats 每次全表扫描正文。
func (db *DB) migratePostWordCount() error {
	var n int
	if err := db.sql.QueryRow(`SELECT COUNT(1) FROM pragma_table_info('posts') WHERE name='word_count'`).Scan(&n); err != nil {
		return fmt.Errorf("migrate word_count check: %w", err)
	}
	if n > 0 {
		return nil
	}
	tx, err := db.sql.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`ALTER TABLE posts ADD COLUMN word_count INTEGER NOT NULL DEFAULT 0`); err != nil {
		return fmt.Errorf("migrate add word_count: %w", err)
	}
	if _, err := tx.Exec(`UPDATE posts SET word_count=LENGTH(content) WHERE LENGTH(content)>0`); err != nil {
		return fmt.Errorf("migrate backfill word_count: %w", err)
	}
	return tx.Commit()
}

// Now 返回数据库统一使用的本地时间字符串。
func Now() string { return time.Now().Format("2006-01-02 15:04:05") }

// BackupTo 备份数据库到指定文件。
func (db *DB) BackupTo(path string) error {
	escaped := strings.ReplaceAll(path, "'", "''")
	_, err := db.sql.Exec(fmt.Sprintf("VACUUM INTO '%s'", escaped))
	return err
}

func (db *DB) loadSettings() error {
	rows, err := db.sql.Query(`SELECT key, value FROM settings`)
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
	tx, err := db.sql.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.Prepare(`INSERT INTO settings(key,value) VALUES(?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for k, v := range values {
		if _, err := stmt.Exec(k, v); err != nil {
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
	_ = db.sql.QueryRow(`SELECT
		(SELECT COUNT(*) FROM posts WHERE status='published' AND deleted_at IS NULL),
		(SELECT COUNT(*) FROM categories),
		(SELECT COUNT(DISTINCT je.value) FROM posts p, json_each(p.tags) je
			WHERE p.status='published' AND p.deleted_at IS NULL AND je.value <> ''),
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

// queryList 执行查询并逐行扫描为列表；查询失败返回空列表。
func queryList[T any](db *DB, query string, scan func(rowScanner, *T) error, args ...any) []T {
	rows, err := db.sql.Query(query, args...)
	if err != nil {
		return []T{}
	}
	defer func() { _ = rows.Close() }()
	out := []T{}
	for rows.Next() {
		var v T
		if scan(rows, &v) == nil {
			out = append(out, v)
		}
	}
	return out
}

// queryOne 查询单行并扫描为对象。
func queryOne[T any](db *DB, query string, scan func(rowScanner, *T) error, args ...any) (*T, error) {
	var v T
	if err := scan(db.sql.QueryRow(query, args...), &v); err != nil {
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
