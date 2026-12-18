PRAGMA journal_mode = WAL;
PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS users (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    username       TEXT UNIQUE NOT NULL,
    password_hash  TEXT NOT NULL,
    totp_secret    TEXT NOT NULL DEFAULT '',
    totp_enabled   INTEGER NOT NULL DEFAULT 0,
    recovery_codes TEXT NOT NULL DEFAULT '[]',
    created_at     TEXT NOT NULL DEFAULT '',
    updated_at     TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS sessions (
    token      TEXT PRIMARY KEY,
    user_id    INTEGER NOT NULL,
    csrf       TEXT NOT NULL DEFAULT '',
    ip         TEXT NOT NULL DEFAULT '',
    user_agent TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT '',
    expires_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_sessions_expire ON sessions (expires_at);

CREATE TABLE IF NOT EXISTS login_attempts (
    ip           TEXT PRIMARY KEY,
    fail_count   INTEGER NOT NULL DEFAULT 0,
    last_at      REAL NOT NULL DEFAULT 0,
    locked_until REAL NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS captcha_tokens (
    nonce       TEXT PRIMARY KEY,
    answer_hash TEXT NOT NULL,
    used_at     TEXT NOT NULL DEFAULT '',
    expires_at  INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_captcha_expire ON captcha_tokens (expires_at);

CREATE TABLE IF NOT EXISTS categories (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    name        TEXT NOT NULL,
    slug        TEXT UNIQUE NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    sort_order  INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS posts (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    title         TEXT NOT NULL,
    slug          TEXT UNIQUE NOT NULL,
    content       TEXT NOT NULL DEFAULT '',
    word_count    INTEGER NOT NULL DEFAULT 0,
    excerpt       TEXT NOT NULL DEFAULT '',
    tags          TEXT NOT NULL DEFAULT '[]',
    cover         TEXT NOT NULL DEFAULT '',
    read_time     INTEGER NOT NULL DEFAULT 3,
    views         INTEGER NOT NULL DEFAULT 0,
    status        TEXT NOT NULL DEFAULT 'published',
    is_featured   INTEGER NOT NULL DEFAULT 0,
    allow_comment INTEGER NOT NULL DEFAULT 1,
    category_id   INTEGER DEFAULT NULL,
    created_at    TEXT NOT NULL DEFAULT '',
    updated_at    TEXT NOT NULL DEFAULT '',
    deleted_at    TEXT DEFAULT NULL
);
CREATE INDEX IF NOT EXISTS idx_posts_status ON posts (status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_posts_category ON posts (category_id);
-- 列表页、相关文章按 (精选, 发布时间, ID) 倒序取数；带上 deleted_at 做覆盖索引，
-- 排序与计数都只在索引内完成，不必对全部文章排序并逐行回表。
CREATE INDEX IF NOT EXISTS idx_posts_order ON posts (status, is_featured DESC, created_at DESC, id DESC, deleted_at);
CREATE INDEX IF NOT EXISTS idx_posts_deleted ON posts (deleted_at);

-- 文章标签规范化表：把 posts.tags 的 JSON 数组展开成行，标签筛选、标签聚合与相关文章
-- 都能走索引，不必逐篇 json_each 解析。由触发器与 posts.tags 保持同步。
CREATE TABLE IF NOT EXISTS post_tags (
    post_id INTEGER NOT NULL,
    tag     TEXT NOT NULL,
    PRIMARY KEY (post_id, tag)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS idx_post_tags_tag ON post_tags (tag, post_id);
CREATE TRIGGER IF NOT EXISTS posts_tags_ai AFTER INSERT ON posts BEGIN
    INSERT OR IGNORE INTO post_tags(post_id, tag)
    SELECT new.id, trim(value, ' #') FROM json_each(new.tags) WHERE trim(value, ' #') <> '';
END;
CREATE TRIGGER IF NOT EXISTS posts_tags_au AFTER UPDATE OF tags ON posts BEGIN
    DELETE FROM post_tags WHERE post_id = old.id;
    INSERT OR IGNORE INTO post_tags(post_id, tag)
    SELECT new.id, trim(value, ' #') FROM json_each(new.tags) WHERE trim(value, ' #') <> '';
END;
CREATE TRIGGER IF NOT EXISTS posts_tags_ad AFTER DELETE ON posts BEGIN
    DELETE FROM post_tags WHERE post_id = old.id;
END;

-- 文章全文索引：trigram 分词支持中英文任意子串匹配，避免搜索时全表 LIKE 扫描。
-- 外部内容表只存索引，正文仍以 posts 为准，由触发器保持同步。
CREATE VIRTUAL TABLE IF NOT EXISTS posts_fts USING fts5(
    title, content, excerpt,
    content='posts', content_rowid='id',
    tokenize='trigram'
);
CREATE TRIGGER IF NOT EXISTS posts_fts_ai AFTER INSERT ON posts BEGIN
    INSERT INTO posts_fts(rowid, title, content, excerpt) VALUES (new.id, new.title, new.content, new.excerpt);
END;
CREATE TRIGGER IF NOT EXISTS posts_fts_ad AFTER DELETE ON posts BEGIN
    INSERT INTO posts_fts(posts_fts, rowid, title, content, excerpt) VALUES ('delete', old.id, old.title, old.content, old.excerpt);
END;
CREATE TRIGGER IF NOT EXISTS posts_fts_au AFTER UPDATE OF title, content, excerpt ON posts BEGIN
    INSERT INTO posts_fts(posts_fts, rowid, title, content, excerpt) VALUES ('delete', old.id, old.title, old.content, old.excerpt);
    INSERT INTO posts_fts(rowid, title, content, excerpt) VALUES (new.id, new.title, new.content, new.excerpt);
END;

CREATE TABLE IF NOT EXISTS comments (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    post_id      INTEGER DEFAULT NULL,
    moment_id    INTEGER DEFAULT NULL,
    project_id   INTEGER DEFAULT NULL,
    parent_id    INTEGER NOT NULL DEFAULT 0,
    author       TEXT NOT NULL DEFAULT '匿名',
    email        TEXT NOT NULL DEFAULT '',
    email_hash   TEXT NOT NULL DEFAULT '',
    website      TEXT NOT NULL DEFAULT '',
    content      TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'pending',
    is_private   INTEGER NOT NULL DEFAULT 0,
    notify       INTEGER NOT NULL DEFAULT 1,
    ip_text      TEXT NOT NULL DEFAULT '',
    ip_location  TEXT NOT NULL DEFAULT '',
    user_agent   TEXT NOT NULL DEFAULT '',
    ua_label     TEXT NOT NULL DEFAULT '',
    is_ai        INTEGER NOT NULL DEFAULT 0,
    ai_state     TEXT NOT NULL DEFAULT 'idle',
    ai_meta      TEXT NOT NULL DEFAULT '',
    is_owner     INTEGER NOT NULL DEFAULT 0,
    is_picked    INTEGER NOT NULL DEFAULT 0,
    deleted_at   TEXT DEFAULT NULL,
    created_at   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_comments_post ON comments (post_id, status, created_at);
CREATE INDEX IF NOT EXISTS idx_comments_moment ON comments (moment_id, status, created_at);
CREATE INDEX IF NOT EXISTS idx_comments_status ON comments (status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_comments_parent ON comments (parent_id);

CREATE TABLE IF NOT EXISTS comment_identities (
    email_hash      TEXT PRIMARY KEY,
    email           TEXT NOT NULL DEFAULT '',
    current_author  TEXT NOT NULL DEFAULT '',
    previous_author TEXT NOT NULL DEFAULT '',
    first_seen_at   TEXT NOT NULL DEFAULT '',
    updated_at      TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS projects (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    name             TEXT NOT NULL,
    description      TEXT NOT NULL DEFAULT '',
    url              TEXT NOT NULL DEFAULT '',
    stars            INTEGER NOT NULL DEFAULT 0,
    language         TEXT NOT NULL DEFAULT '',
    languages        TEXT NOT NULL DEFAULT '[]',
    topics           TEXT NOT NULL DEFAULT '[]',
    sort_order       INTEGER NOT NULL DEFAULT 0,
    featured         INTEGER NOT NULL DEFAULT 0,
    github_repo      TEXT NOT NULL DEFAULT '',
    custom_name      INTEGER NOT NULL DEFAULT 0,
    readme_html      TEXT NOT NULL DEFAULT '',
    readme_fetched_at TEXT NOT NULL DEFAULT '',
    pushed_at        TEXT NOT NULL DEFAULT '',
    created_at       TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS links (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    name           TEXT NOT NULL,
    url            TEXT NOT NULL,
    description    TEXT NOT NULL DEFAULT '',
    avatar         TEXT NOT NULL DEFAULT '',
    sort_order     INTEGER NOT NULL DEFAULT 0,
    status         TEXT NOT NULL DEFAULT 'pending',
    email          TEXT NOT NULL DEFAULT '',
    backlink_url   TEXT NOT NULL DEFAULT '',
    ip_text        TEXT NOT NULL DEFAULT '',
    created_at     TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS link_removals (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    name        TEXT NOT NULL DEFAULT '',
    url         TEXT NOT NULL DEFAULT '',
    reason      TEXT NOT NULL DEFAULT '',
    archive_url TEXT NOT NULL DEFAULT '',
    removed_at  TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS timeline (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    date       TEXT NOT NULL,
    content    TEXT NOT NULL,
    sort_order INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS moments (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    content    TEXT NOT NULL DEFAULT '',
    images     TEXT NOT NULL DEFAULT '[]',
    tags       TEXT NOT NULL DEFAULT '[]',
    location   TEXT NOT NULL DEFAULT '',
    is_private INTEGER NOT NULL DEFAULT 0,
    pinned     INTEGER NOT NULL DEFAULT 0,
    likes      INTEGER NOT NULL DEFAULT 0,
    status     TEXT NOT NULL DEFAULT 'published',
    created_at TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_moments_time ON moments (status, created_at DESC);

CREATE TABLE IF NOT EXISTS subscriptions (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    name         TEXT NOT NULL,
    category     TEXT NOT NULL DEFAULT '',
    amount       REAL NOT NULL DEFAULT 0,
    currency     TEXT NOT NULL DEFAULT 'CNY',
    cycle        TEXT NOT NULL DEFAULT 'monthly',
    next_due     TEXT NOT NULL DEFAULT '',
    remind_days  INTEGER NOT NULL DEFAULT 3,
    notes        TEXT NOT NULL DEFAULT '',
    enabled      INTEGER NOT NULL DEFAULT 1,
    created_at   TEXT NOT NULL DEFAULT '',
    updated_at   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_subscriptions_due ON subscriptions (enabled, next_due);

CREATE TABLE IF NOT EXISTS todos (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    title      TEXT NOT NULL,
    done       INTEGER NOT NULL DEFAULT 0,
    priority   TEXT NOT NULL DEFAULT 'normal',
    due_date   TEXT NOT NULL DEFAULT '',
    moment_id  INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL DEFAULT '',
    done_at    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_todos_done ON todos (done, due_date, id);
CREATE INDEX IF NOT EXISTS idx_todos_moment ON todos (moment_id);

CREATE TABLE IF NOT EXISTS audit_logs (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    actor       TEXT NOT NULL DEFAULT 'admin',
    action      TEXT NOT NULL DEFAULT '',
    target_type TEXT NOT NULL DEFAULT '',
    target_id   INTEGER NOT NULL DEFAULT 0,
    detail      TEXT NOT NULL DEFAULT '',
    ip          TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_audit_time ON audit_logs (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_action ON audit_logs (action, created_at DESC);

CREATE TABLE IF NOT EXISTS ai_logs (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    scene      TEXT NOT NULL DEFAULT '',
    target     TEXT NOT NULL DEFAULT '',
    model      TEXT NOT NULL DEFAULT '',
    prompt     TEXT NOT NULL DEFAULT '',
    reply      TEXT NOT NULL DEFAULT '',
    verdict    TEXT NOT NULL DEFAULT '',
    ok         INTEGER NOT NULL DEFAULT 0,
    latency_ms INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_ai_logs_time ON ai_logs (created_at DESC);

CREATE TABLE IF NOT EXISTS oss_objects (
    key         TEXT PRIMARY KEY,
    size        INTEGER NOT NULL DEFAULT 0,
    uploaded_at TEXT NOT NULL DEFAULT ''
);

-- 单管理员硬约束
CREATE TRIGGER IF NOT EXISTS users_single_admin_guard
BEFORE INSERT ON users
WHEN (SELECT COUNT(*) FROM users) >= 1
BEGIN
    SELECT RAISE(ABORT, 'only one admin account is allowed');
END;
