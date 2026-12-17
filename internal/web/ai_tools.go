package web

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/quvyn/blog/internal/ai"
	"github.com/quvyn/blog/internal/setting"
	"github.com/quvyn/blog/internal/store"
	"github.com/quvyn/blog/internal/util"
)

// aiTools 后台 AI 助手可调用的工具定义。
func aiTools() []ai.Tool {
	obj := func(props map[string]any, required ...string) map[string]any {
		if required == nil {
			required = []string{}
		}
		return map[string]any{"type": "object", "properties": props, "required": required}
	}
	str := func(desc string) map[string]any {
		return map[string]any{"type": "string", "description": desc}
	}
	num := func(desc string) map[string]any {
		return map[string]any{"type": "integer", "description": desc}
	}
	return []ai.Tool{
		{Type: "function", Function: ai.ToolFunction{
			Name: "site_stats", Description: "读取站点统计：文章、评论、待审核、访问量等。",
			Parameters: obj(map[string]any{}),
		}},
		{Type: "function", Function: ai.ToolFunction{
			Name: "list_posts", Description: "列出文章，可按状态筛选，返回 id、标题、状态、分类、日期。",
			Parameters: obj(map[string]any{
				"status": str("published / draft / hidden / all，默认 all"),
				"limit":  num("返回条数，默认 10，最多 30"),
			}),
		}},
		{Type: "function", Function: ai.ToolFunction{
			Name: "get_post", Description: "读取一篇文章的完整内容（Markdown，最多 3000 字）。",
			Parameters: obj(map[string]any{"id": num("文章 id")}, "id"),
		}},
		{Type: "function", Function: ai.ToolFunction{
			Name: "list_comments", Description: "列出评论，可按状态筛选，返回 id、作者、摘要、状态。",
			Parameters: obj(map[string]any{
				"status": str("pending / approved / rejected / all，默认 pending"),
				"limit":  num("返回条数，默认 10，最多 30"),
			}),
		}},
		{Type: "function", Function: ai.ToolFunction{
			Name: "create_post", Description: "创建文章。正文用 Markdown。默认存为草稿，只有明确要求时才发布。",
			Parameters: obj(map[string]any{
				"title":    str("文章标题"),
				"content":  str("Markdown 正文"),
				"status":   str("draft / published / hidden，默认 draft"),
				"category": str("分类名称，可留空"),
				"tags":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "标签数组"},
			}, "title", "content"),
		}},
		{Type: "function", Function: ai.ToolFunction{
			Name: "update_post", Description: "修改已有文章的标题、正文、摘要或状态。只需传要改的字段。",
			Parameters: obj(map[string]any{
				"id":      num("文章 id"),
				"title":   str("新标题，可留空"),
				"content": str("新的 Markdown 正文，可留空"),
				"excerpt": str("新摘要，可留空"),
				"status":  str("published / draft / hidden，可留空"),
			}, "id"),
		}},
		{Type: "function", Function: ai.ToolFunction{
			Name: "set_comments_status", Description: "批量修改评论审核状态。",
			Parameters: obj(map[string]any{
				"ids":    map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "评论 id 数组"},
				"status": str("approved / pending / rejected"),
			}, "ids", "status"),
		}},
		{Type: "function", Function: ai.ToolFunction{
			Name: "create_moment", Description: "发布一条瞬间（短动态）。",
			Parameters: obj(map[string]any{
				"content": str("瞬间正文，纯文本或 Markdown"),
				"private": map[string]any{"type": "boolean", "description": "是否私密，默认 false"},
			}, "content"),
		}},
		{Type: "function", Function: ai.ToolFunction{
			Name: "create_category", Description: "新建文章分类。",
			Parameters: obj(map[string]any{"name": str("分类名称")}, "name"),
		}},
	}
}

// aiToolRunner 把工具调用落到站点数据上。
type aiToolRunner struct{ s *Server }

func (r aiToolRunner) RunTool(ctx context.Context, name string, raw json.RawMessage) (string, error) {
	_ = ctx
	cfg := r.s.DB.Settings()
	switch name {
	case "site_stats":
		st := r.s.DB.Stats()
		return fmt.Sprintf("文章 %d 篇，分类 %d 个，标签 %d 个，已通过评论 %d 条，待审核评论 %d 条，项目 %d 个，友链 %d 个，瞬间 %d 条，总访问 %d，总字数 %d。",
			st.Posts, st.Categories, st.Tags, st.Comments, st.Pending, st.Projects, st.Links, st.Moments, st.Views, st.Words), nil

	case "list_posts":
		var in struct {
			Status string `json:"status"`
			Limit  int    `json:"limit"`
		}
		_ = json.Unmarshal(raw, &in)
		limit := clampLimit(in.Limit, 10)
		status := in.Status
		if status == "all" {
			status = ""
		}
		posts, total, err := r.s.DB.AdminPosts(store.PostQuery{Page: 1, PerPage: limit, Status: status})
		if err != nil {
			return "", fmt.Errorf("查询文章失败")
		}
		if len(posts) == 0 {
			return "没有符合条件的文章。", nil
		}
		lines := []string{fmt.Sprintf("共 %d 篇，以下是最新 %d 篇：", total, len(posts))}
		for _, p := range posts {
			lines = append(lines, fmt.Sprintf("#%d《%s》状态 %s，分类 %s，%s，浏览 %d",
				p.ID, p.Title, p.Status, util.ValueOr(p.CategoryName, "无"), util.DateISO(p.CreatedAt), p.Views))
		}
		return strings.Join(lines, "\n"), nil

	case "get_post":
		var in struct {
			ID int64 `json:"id"`
		}
		_ = json.Unmarshal(raw, &in)
		p, err := r.s.DB.PostByID(in.ID)
		if err != nil {
			return "", fmt.Errorf("文章 #%d 不存在", in.ID)
		}
		return fmt.Sprintf("#%d《%s》\n状态：%s\n分类：%s\n标签：%s\n创建：%s\n摘要：%s\n\n正文：\n%s",
			p.ID, p.Title, p.Status, util.ValueOr(p.CategoryName, "无"), strings.Join(p.Tags, "、"),
			util.DateISO(p.CreatedAt), p.Excerpt, util.Truncate(p.Content, 3000)), nil

	case "list_comments":
		var in struct {
			Status string `json:"status"`
			Limit  int    `json:"limit"`
		}
		_ = json.Unmarshal(raw, &in)
		status := in.Status
		if status == "" {
			status = "pending"
		}
		comments, total := r.s.DB.AdminComments(store.AdminCommentQuery{Page: 1, PerPage: clampLimit(in.Limit, 10), Status: status})
		if len(comments) == 0 {
			return "没有符合条件的评论。", nil
		}
		lines := []string{fmt.Sprintf("共 %d 条，以下是 %d 条：", total, len(comments))}
		for _, c := range comments {
			lines = append(lines, fmt.Sprintf("#%d %s（%s，%s）：%s", c.ID, c.Author, c.Status,
				util.DateISO(c.CreatedAt), util.Truncate(util.PlainText(c.Content), 100)))
		}
		return strings.Join(lines, "\n"), nil

	case "create_post":
		if err := requireWrite(cfg); err != nil {
			return "", err
		}
		var in struct {
			Title    string   `json:"title"`
			Content  string   `json:"content"`
			Status   string   `json:"status"`
			Category string   `json:"category"`
			Tags     []string `json:"tags"`
		}
		_ = json.Unmarshal(raw, &in)
		if strings.TrimSpace(in.Content) == "" {
			return "", fmt.Errorf("正文不能为空")
		}
		status := in.Status
		if status != "published" && status != "hidden" {
			status = "draft"
		}
		p, err := r.s.postFromPayload(postPayload{
			Title: in.Title, Content: in.Content, Status: status, Category: in.Category,
			Tags: in.Tags, AllowComment: true,
		})
		if err != nil {
			return "", err
		}
		p.Slug = r.s.uniquePostSlug(p.Slug, 0)
		if err := r.s.DB.CreatePost(p); err != nil {
			return "", fmt.Errorf("保存文章失败")
		}
		r.s.afterPostChange("create", p)
		r.s.DB.AddAudit("AI", "ai_create_post", "post", p.ID, "AI 创建文章："+p.Title, "")
		return fmt.Sprintf("已创建文章 #%d《%s》，当前状态 %s。", p.ID, p.Title, p.Status), nil

	case "update_post":
		if err := requireWrite(cfg); err != nil {
			return "", err
		}
		var in struct {
			ID      int64  `json:"id"`
			Title   string `json:"title"`
			Content string `json:"content"`
			Excerpt string `json:"excerpt"`
			Status  string `json:"status"`
		}
		_ = json.Unmarshal(raw, &in)
		old, err := r.s.DB.PostByID(in.ID)
		if err != nil {
			return "", fmt.Errorf("文章 #%d 不存在", in.ID)
		}
		title := strings.TrimSpace(in.Title)
		if title == "" {
			title = old.Title
		}
		content := in.Content
		if strings.TrimSpace(content) == "" {
			content = old.Content
		}
		excerpt := in.Excerpt
		if strings.TrimSpace(excerpt) == "" {
			excerpt = old.Excerpt
		}
		status := in.Status
		if status != "published" && status != "draft" && status != "hidden" {
			status = old.Status
		}
		p, err := r.s.postFromPayload(postPayload{
			ID: old.ID, Title: title, Slug: old.Slug, Content: content, Excerpt: excerpt,
			Cover: old.Cover, Tags: old.Tags, Status: status, Featured: old.Featured,
			AllowComment: old.AllowComment, CategoryID: old.CategoryID, CreatedAt: old.CreatedAt,
		})
		if err != nil {
			return "", err
		}
		p.Slug = r.s.uniquePostSlug(p.Slug, old.ID)
		if err := r.s.DB.UpdatePost(p); err != nil {
			return "", fmt.Errorf("保存文章失败")
		}
		r.s.afterPostChange("update", p)
		r.s.DB.AddAudit("AI", "ai_update_post", "post", p.ID, "AI 更新文章："+p.Title, "")
		return fmt.Sprintf("已更新文章 #%d《%s》，当前状态 %s。", p.ID, p.Title, p.Status), nil

	case "set_comments_status":
		if err := requireWrite(cfg); err != nil {
			return "", err
		}
		var in struct {
			IDs    []int64 `json:"ids"`
			Status string  `json:"status"`
		}
		_ = json.Unmarshal(raw, &in)
		if len(in.IDs) == 0 {
			return "", fmt.Errorf("缺少评论 id")
		}
		if in.Status != "approved" && in.Status != "pending" && in.Status != "rejected" {
			return "", fmt.Errorf("状态必须是 approved、pending 或 rejected")
		}
		if err := r.s.DB.SetCommentStatus(in.IDs, in.Status); err != nil {
			return "", fmt.Errorf("更新失败")
		}
		r.s.invalidateCommentIDs(in.IDs)
		r.s.DB.AddAudit("AI", "ai_comment_status", "comment", in.IDs[0], fmt.Sprintf("AI 将 %d 条评论改为 %s", len(in.IDs), in.Status), "")
		return fmt.Sprintf("已把 %d 条评论设为 %s。", len(in.IDs), in.Status), nil

	case "create_moment":
		if err := requireWrite(cfg); err != nil {
			return "", err
		}
		var in struct {
			Content string `json:"content"`
			Private bool   `json:"private"`
		}
		_ = json.Unmarshal(raw, &in)
		if strings.TrimSpace(in.Content) == "" {
			return "", fmt.Errorf("瞬间内容不能为空")
		}
		m := &store.Moment{Content: in.Content, Private: in.Private, Status: "published", CreatedAt: store.Now()}
		if err := r.s.DB.SaveMoment(m); err != nil {
			return "", fmt.Errorf("发布瞬间失败")
		}
		r.s.PurgeCache()
		r.s.DB.AddAudit("AI", "ai_create_moment", "moment", m.ID, "AI 发布瞬间", "")
		return fmt.Sprintf("已发布瞬间 #%d。", m.ID), nil

	case "create_category":
		if err := requireWrite(cfg); err != nil {
			return "", err
		}
		var in struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(raw, &in)
		name := strings.TrimSpace(in.Name)
		if name == "" {
			return "", fmt.Errorf("分类名称不能为空")
		}
		for _, c := range r.s.DB.Categories() {
			if c.Name == name {
				return fmt.Sprintf("分类「%s」已存在（id %d）。", c.Name, c.ID), nil
			}
		}
		c := &store.Category{Name: name, Slug: r.s.uniqueCategorySlug(name)}
		if err := r.s.DB.SaveCategory(c); err != nil {
			return "", fmt.Errorf("创建分类失败")
		}
		r.s.PurgeCache()
		r.s.DB.AddAudit("AI", "ai_create_category", "category", c.ID, "AI 创建分类："+c.Name, "")
		return fmt.Sprintf("已创建分类「%s」（id %d，slug %s）。", c.Name, c.ID, c.Slug), nil
	}
	return "", fmt.Errorf("未知工具：%s", name)
}

func requireWrite(cfg map[string]string) error {
	if !setting.Bool(cfg, "ai_tool_write") {
		return fmt.Errorf("AI 写操作已在设置中关闭")
	}
	return nil
}

func clampLimit(v, def int) int {
	if v <= 0 {
		return def
	}
	if v > 30 {
		return 30
	}
	return v
}
