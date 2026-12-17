package store

import (
	"encoding/json"
)

// Project 项目。
type Project struct {
	ID              int64           `json:"id"`
	Name            string          `json:"name"`
	Description     string          `json:"description"`
	URL             string          `json:"url"`
	Stars           int             `json:"stars"`
	Language        string          `json:"language"`
	Languages       []LanguageShare `json:"languages"`
	Topics          []string        `json:"topics"`
	SortOrder       int             `json:"sort_order"`
	Featured        bool            `json:"featured"`
	GitHubRepo      string          `json:"github_repo"`
	CustomName      bool            `json:"custom_name"`
	ReadmeHTML      string          `json:"readme_html"`
	ReadmeFetchedAt string          `json:"readme_fetched_at"`
	PushedAt        string          `json:"pushed_at"`
	CreatedAt       string          `json:"created_at"`
	CommentCount    int             `json:"comment_count"`
}

// LanguageShare 语言占比。
type LanguageShare struct {
	Name    string  `json:"name"`
	Percent float64 `json:"percent"`
}

func scanProject(r rowScanner, p *Project) error {
	var langs, topics string
	var featured, custom int
	err := r.Scan(&p.ID, &p.Name, &p.Description, &p.URL, &p.Stars, &p.Language, &langs, &topics,
		&p.SortOrder, &featured, &p.GitHubRepo, &custom, &p.ReadmeHTML, &p.ReadmeFetchedAt, &p.PushedAt, &p.CreatedAt)
	if err != nil {
		return err
	}
	p.Languages = []LanguageShare{}
	p.Topics = []string{}
	_ = json.Unmarshal([]byte(langs), &p.Languages)
	_ = json.Unmarshal([]byte(topics), &p.Topics)
	if p.Languages == nil {
		p.Languages = []LanguageShare{}
	}
	if p.Topics == nil {
		p.Topics = []string{}
	}
	p.Featured = featured == 1
	p.CustomName = custom == 1
	return nil
}

const projectColumns = `id,name,description,url,stars,language,languages,topics,sort_order,featured,
	github_repo,custom_name,readme_html,readme_fetched_at,pushed_at,created_at`

// Projects 项目列表。
func (db *DB) Projects() []Project {
	return queryList(db, `SELECT `+projectColumns+` FROM projects
		ORDER BY featured DESC, sort_order ASC, stars DESC, id ASC`, scanProject)
}

// ProjectByID 查询项目。
func (db *DB) ProjectByID(id int64) (*Project, error) {
	return queryOne(db, `SELECT `+projectColumns+` FROM projects WHERE id=?`, scanProject, id)
}

// SaveProject 新建或更新项目。
func (db *DB) SaveProject(p *Project) error {
	langs, _ := json.Marshal(p.Languages)
	topics, _ := json.Marshal(p.Topics)
	if p.CreatedAt == "" {
		p.CreatedAt = Now()
	}
	if p.ID == 0 {
		res, err := db.sql.ExecContext(db.context(), `INSERT INTO projects(name,description,url,stars,language,languages,topics,
			sort_order,featured,github_repo,custom_name,readme_html,readme_fetched_at,pushed_at,created_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			p.Name, p.Description, p.URL, p.Stars, p.Language, string(langs), string(topics),
			p.SortOrder, boolInt(p.Featured), p.GitHubRepo, boolInt(p.CustomName),
			p.ReadmeHTML, p.ReadmeFetchedAt, p.PushedAt, p.CreatedAt)
		if err != nil {
			return err
		}
		p.ID, _ = res.LastInsertId()
		return nil
	}
	_, err := db.sql.ExecContext(db.context(), `UPDATE projects SET name=?,description=?,url=?,stars=?,language=?,languages=?,topics=?,
		sort_order=?,featured=?,github_repo=?,custom_name=?,readme_html=?,readme_fetched_at=?,pushed_at=? WHERE id=?`,
		p.Name, p.Description, p.URL, p.Stars, p.Language, string(langs), string(topics),
		p.SortOrder, boolInt(p.Featured), p.GitHubRepo, boolInt(p.CustomName),
		p.ReadmeHTML, p.ReadmeFetchedAt, p.PushedAt, p.ID)
	return err
}

// DeleteProject 删除项目，并级联清理其评论。
func (db *DB) DeleteProject(id int64) error {
	tx, err := db.sql.BeginTx(db.context(), nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(db.context(), `DELETE FROM comments WHERE project_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(db.context(), `DELETE FROM projects WHERE id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// Link 友情链接。
type Link struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Description string `json:"description"`
	Avatar      string `json:"avatar"`
	SortOrder   int    `json:"sort_order"`
	Status      string `json:"status"`
	Email       string `json:"email"`
	BacklinkURL string `json:"backlink_url"`
	IPText      string `json:"ip_text"`
	CreatedAt   string `json:"created_at"`
}

const linkColumns = `id,name,url,description,avatar,sort_order,status,email,backlink_url,ip_text,created_at`

func scanLink(r rowScanner, l *Link) error {
	return r.Scan(&l.ID, &l.Name, &l.URL, &l.Description, &l.Avatar, &l.SortOrder, &l.Status,
		&l.Email, &l.BacklinkURL, &l.IPText, &l.CreatedAt)
}

// Links 按状态查询友链。
func (db *DB) Links(status string) []Link {
	return queryList(db, `SELECT `+linkColumns+` FROM links WHERE status=? ORDER BY sort_order ASC, id ASC`, scanLink, status)
}

// AdminLinks 后台友链列表。
func (db *DB) AdminLinks(status string) []Link {
	if status != "" && status != "all" {
		return db.Links(status)
	}
	return queryList(db, `SELECT `+linkColumns+` FROM links ORDER BY status ASC, sort_order ASC, id DESC`, scanLink)
}

// SaveLink 新建或更新友链。
func (db *DB) SaveLink(l *Link) error {
	if l.CreatedAt == "" {
		l.CreatedAt = Now()
	}
	if l.Status == "" {
		l.Status = "pending"
	}
	if l.ID == 0 {
		res, err := db.sql.ExecContext(db.context(), `INSERT INTO links(name,url,description,avatar,sort_order,status,email,
			backlink_url,ip_text,created_at)
			VALUES(?,?,?,?,?,?,?,?,?,?)`,
			l.Name, l.URL, l.Description, l.Avatar, l.SortOrder, l.Status, l.Email,
			l.BacklinkURL, l.IPText, l.CreatedAt)
		if err != nil {
			return err
		}
		l.ID, _ = res.LastInsertId()
		return nil
	}
	_, err := db.sql.ExecContext(db.context(), `UPDATE links SET name=?,url=?,description=?,avatar=?,sort_order=?,status=?,email=?,
		backlink_url=? WHERE id=?`, l.Name, l.URL, l.Description, l.Avatar, l.SortOrder, l.Status,
		l.Email, l.BacklinkURL, l.ID)
	return err
}

// SetLinkStatus 审核友链。
func (db *DB) SetLinkStatus(ids []int64, status string) error {
	if len(ids) == 0 {
		return nil
	}
	ph, args := whereIn(ids)
	_, err := db.sql.ExecContext(db.context(), `UPDATE links SET status=? WHERE id IN (`+ph+`)`, append([]any{status}, args...)...)
	return err
}

// DeleteLink 删除友链。
func (db *DB) DeleteLink(id int64) error {
	_, err := db.sql.ExecContext(db.context(), `DELETE FROM links WHERE id=?`, id)
	return err
}

// LinkRemoval 已解除的友链记录。
type LinkRemoval struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	URL        string `json:"url"`
	Reason     string `json:"reason"`
	ArchiveURL string `json:"archive_url"`
	RemovedAt  string `json:"removed_at"`
	CreatedAt  string `json:"created_at"`
}

const linkRemovalColumns = `id,name,url,reason,archive_url,removed_at,created_at`

func scanLinkRemoval(r rowScanner, l *LinkRemoval) error {
	return r.Scan(&l.ID, &l.Name, &l.URL, &l.Reason, &l.ArchiveURL, &l.RemovedAt, &l.CreatedAt)
}

// LinkRemovals 已解除友链列表。
func (db *DB) LinkRemovals() []LinkRemoval {
	return queryList(db, `SELECT `+linkRemovalColumns+` FROM link_removals
		ORDER BY removed_at DESC, id DESC`, scanLinkRemoval)
}

// SaveLinkRemoval 新建或更新已解除友链记录。
func (db *DB) SaveLinkRemoval(l *LinkRemoval) error {
	if l.CreatedAt == "" {
		l.CreatedAt = Now()
	}
	if l.ID == 0 {
		res, err := db.sql.ExecContext(db.context(), `INSERT INTO link_removals(name,url,reason,archive_url,removed_at,created_at)
			VALUES(?,?,?,?,?,?)`, l.Name, l.URL, l.Reason, l.ArchiveURL, l.RemovedAt, l.CreatedAt)
		if err != nil {
			return err
		}
		l.ID, _ = res.LastInsertId()
		return nil
	}
	_, err := db.sql.ExecContext(db.context(), `UPDATE link_removals SET name=?,url=?,reason=?,archive_url=?,removed_at=? WHERE id=?`,
		l.Name, l.URL, l.Reason, l.ArchiveURL, l.RemovedAt, l.ID)
	return err
}

// DeleteLinkRemoval 删除已解除友链记录。
func (db *DB) DeleteLinkRemoval(id int64) error {
	_, err := db.sql.ExecContext(db.context(), `DELETE FROM link_removals WHERE id=?`, id)
	return err
}
