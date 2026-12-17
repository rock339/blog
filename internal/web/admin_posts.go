package web

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/quvyn/blog/internal/setting"
	"github.com/quvyn/blog/internal/store"
	"github.com/quvyn/blog/internal/util"
)

// adminPosts 后台文章列表。
func (s *Server) adminPosts(w http.ResponseWriter, r *http.Request) {
	page := intParam(r, "page", 1)
	per := intParam(r, "per_page", 15)
	q := store.PostQuery{
		Page:    page,
		PerPage: per,
		Status:  strParam(r, "status"),
		Search:  strParam(r, "q"),
	}
	posts, total, err := s.db(r).AdminPosts(q)
	if err != nil {
		failJSON(w, http.StatusInternalServerError, "查询失败")
		return
	}
	okJSON(w, map[string]any{"items": posts, "total": total, "page": page, "per_page": per})
}

// adminPostsTrash 回收站。
func (s *Server) adminPostsTrash(w http.ResponseWriter, r *http.Request) {
	posts, total, _ := s.db(r).AdminPosts(store.PostQuery{Page: 1, PerPage: 200, Trash: true})
	okJSON(w, map[string]any{"items": posts, "total": total})
}

// adminPostGet 文章详情。
func (s *Server) adminPostGet(w http.ResponseWriter, r *http.Request) {
	p, err := s.db(r).PostByID(pathID(r))
	if err != nil {
		failJSON(w, http.StatusNotFound, "文章不存在")
		return
	}
	okJSON(w, p)
}

type postPayload struct {
	ID           int64    `json:"id"`
	Title        string   `json:"title"`
	Slug         string   `json:"slug"`
	Content      string   `json:"content"`
	Excerpt      string   `json:"excerpt"`
	Cover        string   `json:"cover"`
	Tags         []string `json:"tags"`
	Status       string   `json:"status"`
	Featured     bool     `json:"featured"`
	AllowComment bool     `json:"allow_comment"`
	CategoryID   int64    `json:"category_id"`
	Category     string   `json:"category"`
	CreatedAt    string   `json:"created_at"`
}

func (s *Server) postFromPayload(in postPayload) (*store.Post, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, fmt.Errorf("标题不能为空")
	}
	if len([]rune(title)) > 120 {
		return nil, fmt.Errorf("标题最多 120 字")
	}
	status := in.Status
	if status != "published" && status != "draft" && status != "hidden" {
		status = "published"
	}
	slug := util.Slugify(in.Slug)
	if strings.TrimSpace(in.Slug) == "" {
		slug = util.Slugify(title)
	}
	content := in.Content
	excerpt := strings.TrimSpace(in.Excerpt)
	if excerpt == "" {
		excerpt = util.Truncate(util.PlainText(content), setting.Int(s.DB.Settings(), "excerpt_length", 120))
	}
	p := &store.Post{
		ID:           in.ID,
		Title:        title,
		Slug:         slug,
		Content:      content,
		Excerpt:      excerpt,
		Tags:         in.Tags,
		Cover:        strings.TrimSpace(in.Cover),
		Status:       status,
		Featured:     in.Featured,
		AllowComment: in.AllowComment,
		CategoryID:   in.CategoryID,
		CreatedAt:    strings.TrimSpace(in.CreatedAt),
		ReadTime:     store.ReadingTime(content),
	}
	if p.CreatedAt == "" {
		p.CreatedAt = store.Now()
	}
	if p.CategoryID == 0 && strings.TrimSpace(in.Category) != "" {
		name := strings.TrimSpace(in.Category)
		found := false
		for _, c := range s.DB.Categories() {
			if c.Name == name || c.Slug == util.Slugify(name) {
				p.CategoryID = c.ID
				found = true
				break
			}
		}
		if !found {
			c := &store.Category{Name: name, Slug: s.uniqueCategorySlug(name)}
			if err := s.DB.SaveCategory(c); err == nil {
				p.CategoryID = c.ID
			}
		}
	}
	return p, nil
}

func (s *Server) uniqueCategorySlug(name string) string {
	base := util.Slugify(name)
	slug := base
	for i := 2; i < 100; i++ {
		if _, err := s.DB.CategoryBySlug(slug); err != nil {
			return slug
		}
		slug = fmt.Sprintf("%s-%d", base, i)
	}
	return base + "-" + util.RandomHex(3)
}

func (s *Server) uniquePostSlug(base string, excludeID int64) string {
	slug := base
	for i := 2; i < 200; i++ {
		if !s.DB.PostSlugTaken(slug, excludeID) {
			return slug
		}
		slug = fmt.Sprintf("%s-%d", base, i)
	}
	return base + "-" + util.RandomHex(3)
}

// adminPostCreate 新建文章。
func (s *Server) adminPostCreate(w http.ResponseWriter, r *http.Request) {
	var in postPayload
	if !body(w, r, &in) {
		return
	}
	p, err := s.postFromPayload(in)
	if err != nil {
		failJSON(w, http.StatusBadRequest, err.Error())
		return
	}
	p.Slug = s.uniquePostSlug(p.Slug, 0)
	if err := s.db(r).CreatePost(p); err != nil {
		failJSON(w, http.StatusInternalServerError, "保存失败")
		return
	}
	s.afterPostChange("create", p)
	okJSON(w, map[string]any{"id": p.ID, "slug": p.Slug})
}

// adminPostUpdate 更新文章。
func (s *Server) adminPostUpdate(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	old, err := s.db(r).PostByID(id)
	if err != nil {
		failJSON(w, http.StatusNotFound, "文章不存在")
		return
	}
	var in postPayload
	if !body(w, r, &in) {
		return
	}
	in.ID = id
	p, err := s.postFromPayload(in)
	if err != nil {
		failJSON(w, http.StatusBadRequest, err.Error())
		return
	}
	p.Slug = s.uniquePostSlug(p.Slug, id)
	if in.CreatedAt == "" {
		p.CreatedAt = old.CreatedAt
	}
	if err := s.db(r).UpdatePost(p); err != nil {
		failJSON(w, http.StatusInternalServerError, "保存失败")
		return
	}
	s.afterPostChange("update", p)
	okJSON(w, map[string]any{"id": p.ID, "slug": p.Slug})
}

// adminPostDelete 删除（软删除）。
func (s *Server) adminPostDelete(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	if id <= 0 {
		failJSON(w, http.StatusBadRequest, "参数错误")
		return
	}
	if err := s.db(r).TrashPosts([]int64{id}); err != nil {
		failJSON(w, http.StatusInternalServerError, "删除失败")
		return
	}
	s.afterPostChange("delete", nil)
	okJSON(w, nil)
}

// adminPostBatch 批量操作。
func (s *Server) adminPostBatch(w http.ResponseWriter, r *http.Request) {
	var in batchInput
	if err := readJSON(r, &in); err != nil || len(in.IDs) == 0 {
		failJSON(w, http.StatusBadRequest, "参数错误")
		return
	}
	var err error
	switch in.Action {
	case "publish", "draft", "hidden":
		err = s.db(r).SetPostsStatus(in.IDs, in.Action)
	case "trash":
		err = s.db(r).TrashPosts(in.IDs)
	case "restore":
		err = s.db(r).RestorePosts(in.IDs)
	case "purge", "empty":
		err = s.db(r).PurgePosts(in.IDs)
	case "featured":
		err = s.db(r).SetPostsFeatured(in.IDs, true)
	case "unfeatured":
		err = s.db(r).SetPostsFeatured(in.IDs, false)
	default:
		failJSON(w, http.StatusBadRequest, "未知操作")
		return
	}
	if err != nil {
		failJSON(w, http.StatusInternalServerError, "操作失败")
		return
	}
	s.afterPostChange(in.Action, nil)
	okJSON(w, nil)
}

func (s *Server) afterPostChange(action string, p *store.Post) {
	s.PurgeCache()
	user, _ := s.DB.User()
	actor := "admin"
	if user != nil {
		actor = user.Username
	}
	detail := action
	var targetID int64
	if p != nil {
		detail = action + "：" + p.Title
		targetID = p.ID
	}
	s.DB.AddAudit(actor, "post_"+action, "post", targetID, detail, "")
	if p != nil && action == "update" {
		s.Bark.NotifyEvent("post_visibility_change", "文章更新", p.Title, fmt.Sprintf("%s/post/%d", s.siteURL(), p.ID), 0)
	}
	if p != nil && action == "create" && p.Status == "published" {
		s.Bark.NotifyEvent("post_published", "新文章发布", p.Title, fmt.Sprintf("%s/post/%d", s.siteURL(), p.ID), 0)
	}
}

// adminCategories 分类列表。
func (s *Server) adminCategories(w http.ResponseWriter, r *http.Request) {
	okJSON(w, map[string]any{"items": s.db(r).Categories()})
}

// adminCategorySave 新建 / 更新分类。
func (s *Server) adminCategorySave(w http.ResponseWriter, r *http.Request) {
	var in store.Category
	if !body(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		failJSON(w, http.StatusBadRequest, "分类名称不能为空")
		return
	}
	if id := pathID(r); id > 0 {
		in.ID = id
	}
	if strings.TrimSpace(in.Slug) == "" {
		in.Slug = util.Slugify(in.Name)
	} else {
		in.Slug = util.Slugify(in.Slug)
	}
	if err := s.db(r).SaveCategory(&in); err != nil {
		failJSON(w, http.StatusInternalServerError, "保存失败："+err.Error())
		return
	}
	s.saved(w, r, "", map[string]any{"id": in.ID})
}

// adminCategoryDelete 删除分类。
func (s *Server) adminCategoryDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.db(r).DeleteCategory(pathID(r)); err != nil {
		failJSON(w, http.StatusInternalServerError, "删除失败")
		return
	}
	s.saved(w, r, "", nil)
}

// adminTags 标签统计。
func (s *Server) adminTags(w http.ResponseWriter, r *http.Request) {
	okJSON(w, map[string]any{"items": s.db(r).Tags()})
}

// adminSettings 读取设置。
func (s *Server) adminSettings(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg(r)
	values := make(map[string]string, len(cfg)+len(setting.Fields))
	for k, v := range cfg {
		values[k] = v
	}
	for k, v := range setting.Defaults() {
		if _, ok := values[k]; !ok {
			values[k] = v
		}
	}
	okJSON(w, map[string]any{"values": values})
}

// adminSettingsSave 保存设置。
func (s *Server) adminSettingsSave(w http.ResponseWriter, r *http.Request) {
	var in map[string]string
	if !body(w, r, &in) {
		return
	}
	clean := map[string]string{}
	for k, v := range in {
		if _, ok := setting.FieldByKey(k); !ok {
			continue
		}
		clean[k] = v
	}
	if len(clean) == 0 {
		failJSON(w, http.StatusBadRequest, "没有可保存的设置")
		return
	}
	applyThemePreset(clean)
	if err := s.db(r).SetSettings(clean); err != nil {
		failJSON(w, http.StatusInternalServerError, "保存失败")
		return
	}
	s.cache.Configure(s.db(r).Setting("cache_enabled") == "1", s.db(r).Setting("cache_disk") == "1")
	s.PurgeCache()
	user, _ := s.db(r).User()
	actor := "admin"
	if user != nil {
		actor = user.Username
	}
	s.db(r).AddAudit(actor, "settings_update", "settings", 0, fmt.Sprintf("%d 项设置", len(clean)), clientIP(r))
	okJSON(w, map[string]any{"message": "设置已保存", "saved": len(clean)})
}

// applyThemePreset 把主题预设展开成具体外观参数。
func applyThemePreset(values map[string]string) {
	presets := map[string]map[string]string{
		"simple": {
			"theme_accent": "#1677ff", "theme_radius": "14", "theme_content_width": "1152",
			"theme_glass": "0", "page_transition": "1", "loading_enable": "1",
		},
		"glass": {
			"theme_accent": "#7c9cff", "theme_radius": "18", "theme_content_width": "1200",
			"theme_glass": "1", "page_transition": "1", "loading_enable": "1",
		},
		"reading": {
			"theme_accent": "#b45309", "theme_radius": "6", "theme_content_width": "960",
			"theme_glass": "0", "page_transition": "0", "aside_enable": "0",
		},
		"dark": {
			"theme_accent": "#8ab4ff", "theme_radius": "10", "theme_content_width": "1200",
			"theme_glass": "1", "theme_mode": "dark",
		},
	}
	preset, ok := presets[values["theme_preset"]]
	if !ok {
		return
	}
	for k, v := range preset {
		values[k] = v
	}
}

// adminSchema 设置结构。
func (s *Server) adminSchema(w http.ResponseWriter, r *http.Request) {
	okJSON(w, map[string]any{
		"groups": setting.Groups,
		"fields": setting.Fields,
	})
}
