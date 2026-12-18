package web

import (
	"net/http"
	"strings"

	"github.com/quvyn/blog/internal/setting"
	"github.com/quvyn/blog/internal/store"
	"github.com/quvyn/blog/internal/util"
)

// adminComments 评论列表。
func (s *Server) adminComments(w http.ResponseWriter, r *http.Request) {
	page := intParam(r, "page", 1)
	per := intParam(r, "per_page", 20)
	q := store.AdminCommentQuery{
		Page:    page,
		PerPage: per,
		Status:  strParam(r, "status"),
		Search:  strParam(r, "q"),
		Kind:    strParam(r, "kind"),
	}
	items, total := s.db(r).AdminComments(q)
	okJSON(w, map[string]any{"items": items, "total": total, "page": page})
}

// adminCommentsBatch 批量审核 / 删除。
func (s *Server) adminCommentsBatch(w http.ResponseWriter, r *http.Request) {
	var in batchInput
	if err := readJSON(r, &in); err != nil || len(in.IDs) == 0 {
		failJSON(w, http.StatusBadRequest, "参数错误")
		return
	}
	var err error
	switch in.Action {
	case "approve", "reject", "pending":
		err = s.db(r).SetCommentStatus(in.IDs, in.Action)
	case "delete":
		err = s.db(r).DeleteComments(in.IDs)
	default:
		failJSON(w, http.StatusBadRequest, "未知操作")
		return
	}
	if err != nil {
		failJSON(w, http.StatusInternalServerError, "操作失败")
		return
	}
	if in.Action == "approve" {
		for _, id := range in.IDs {
			s.notifyApprovedReply(id)
		}
	}
	s.invalidateCommentIDs(in.IDs)
	s.audit(r, "comment_"+in.Action)
	okJSON(w, nil)
}

// adminCommentStatus 单条审核。
func (s *Server) adminCommentStatus(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	var in struct {
		Status string `json:"status"`
	}
	if !body(w, r, &in) {
		return
	}
	if in.Status != "approved" && in.Status != "pending" && in.Status != "rejected" {
		failJSON(w, http.StatusBadRequest, "状态无效")
		return
	}
	if err := s.db(r).SetCommentStatus([]int64{id}, in.Status); err != nil {
		failJSON(w, http.StatusInternalServerError, "操作失败")
		return
	}
	if in.Status == "approved" {
		s.notifyApprovedReply(id)
	}
	s.invalidateCommentIDs([]int64{id})
	s.audit(r, "comment_"+in.Status)
	okJSON(w, nil)
}

// notifyApprovedReply 评论审核通过后，通知被回复的评论者。
func (s *Server) notifyApprovedReply(id int64) {
	cfg := s.DB.Settings()
	if !setting.Bool(cfg, "mail_on_reply") {
		return
	}
	c, err := s.DB.CommentByID(id)
	if err != nil || c.ParentID <= 0 {
		return
	}
	parent, err := s.DB.CommentByID(c.ParentID)
	if err != nil {
		return
	}
	s.goSafe("mailReply", func() { s.Mail.NotifyReply(parent, c) })
}

// adminCommentReply 站长回复。
func (s *Server) adminCommentReply(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	parent, err := s.db(r).CommentByID(id)
	if err != nil {
		failJSON(w, http.StatusNotFound, "评论不存在")
		return
	}
	var in struct {
		Content string `json:"content"`
	}
	if !body(w, r, &in) {
		return
	}
	content := strings.TrimSpace(in.Content)
	if content == "" {
		failJSON(w, http.StatusBadRequest, "回复内容不能为空")
		return
	}
	cfg := s.cfg(r)
	comment := &store.Comment{
		PostID: parent.PostID, MomentID: parent.MomentID, ProjectID: parent.ProjectID,
		ParentID: parent.ID, Author: util.ValueOr(cfg["site_author"], "站长"), Email: cfg["site_email"],
		EmailHash: utilHash(cfg["site_email"]), Content: content, Status: "approved",
		IsOwner: true, UserAgent: r.UserAgent(), UALabel: "站长", CreatedAt: store.Now(),
	}
	if err := s.db(r).CreateComment(comment); err != nil {
		failJSON(w, http.StatusInternalServerError, "回复失败")
		return
	}
	s.invalidateCommentCaches(parent.PostID, parent.MomentID)
	s.audit(r, "comment_reply")
	if setting.Bool(cfg, "mail_on_reply") {
		s.goSafe("mailReply", func() { s.Mail.NotifyReply(parent, comment) })
	}
	okJSON(w, map[string]any{"id": comment.ID})
}

// adminCommentFlags 精选 / 私密。
func (s *Server) adminCommentFlags(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	var in struct {
		Picked  bool `json:"picked"`
		Private bool `json:"private"`
	}
	if !body(w, r, &in) {
		return
	}
	if err := s.db(r).SetCommentFlags(id, in.Picked, in.Private); err != nil {
		failJSON(w, http.StatusInternalServerError, "操作失败")
		return
	}
	s.invalidateCommentIDs([]int64{id})
	okJSON(w, nil)
}

// adminCommentDelete 删除评论。
func (s *Server) adminCommentDelete(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	if err := s.db(r).DeleteComments([]int64{id}); err != nil {
		failJSON(w, http.StatusInternalServerError, "删除失败")
		return
	}
	s.invalidateCommentIDs([]int64{id})
	s.audit(r, "comment_delete")
	okJSON(w, nil)
}

// adminLinks 友链列表。
func (s *Server) adminLinks(w http.ResponseWriter, r *http.Request) {
	status := strParam(r, "status")
	okJSON(w, map[string]any{"items": s.db(r).AdminLinks(status)})
}

type linkPayload struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Description string `json:"description"`
	Avatar      string `json:"avatar"`
	SortOrder   int    `json:"sort_order"`
	Status      string `json:"status"`
	Email       string `json:"email"`
	BacklinkURL string `json:"backlink_url"`
}

func (s *Server) adminLinkSave(w http.ResponseWriter, r *http.Request) {
	var in linkPayload
	if !body(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.URL = strings.TrimSpace(in.URL)
	if in.Name == "" || in.URL == "" {
		failJSON(w, http.StatusBadRequest, "名称和地址必填")
		return
	}
	if id := pathID(r); id > 0 {
		in.ID = id
	}
	link := &store.Link{
		ID: in.ID, Name: in.Name, URL: in.URL, Description: in.Description, Avatar: in.Avatar,
		SortOrder: in.SortOrder, Status: in.Status, Email: in.Email, BacklinkURL: in.BacklinkURL,
	}
	if link.Status == "" {
		link.Status = "approved"
	}
	if err := s.db(r).SaveLink(link); err != nil {
		failJSON(w, http.StatusInternalServerError, "保存失败")
		return
	}
	s.saved(w, r, "link_save", map[string]any{"id": link.ID})
}

func (s *Server) adminLinkDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.db(r).DeleteLink(pathID(r)); err != nil {
		failJSON(w, http.StatusInternalServerError, "删除失败")
		return
	}
	s.saved(w, r, "link_delete", nil)
}

func (s *Server) adminLinksBatch(w http.ResponseWriter, r *http.Request) {
	var in batchInput
	if err := readJSON(r, &in); err != nil || len(in.IDs) == 0 {
		failJSON(w, http.StatusBadRequest, "参数错误")
		return
	}
	switch in.Action {
	case "approve", "reject", "pending":
		if err := s.db(r).SetLinkStatus(in.IDs, in.Action); err != nil {
			failJSON(w, http.StatusInternalServerError, "操作失败")
			return
		}
	case "delete":
		for _, id := range in.IDs {
			_ = s.db(r).DeleteLink(id)
		}
	default:
		failJSON(w, http.StatusBadRequest, "未知操作")
		return
	}
	s.saved(w, r, "link_"+in.Action, nil)
}

// adminRemovals 已解除友链列表。
func (s *Server) adminRemovals(w http.ResponseWriter, r *http.Request) {
	okJSON(w, map[string]any{"items": s.db(r).LinkRemovals()})
}

type removalPayload struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	URL        string `json:"url"`
	Reason     string `json:"reason"`
	ArchiveURL string `json:"archive_url"`
	RemovedAt  string `json:"removed_at"`
}

// adminRemovalSave 新建或更新已解除友链。
func (s *Server) adminRemovalSave(w http.ResponseWriter, r *http.Request) {
	var in removalPayload
	if !body(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		failJSON(w, http.StatusBadRequest, "站点名称不能为空")
		return
	}
	if id := pathID(r); id > 0 {
		in.ID = id
	}
	item := &store.LinkRemoval{
		ID: in.ID, Name: in.Name, URL: in.URL, Reason: in.Reason,
		ArchiveURL: in.ArchiveURL, RemovedAt: in.RemovedAt,
	}
	if err := s.db(r).SaveLinkRemoval(item); err != nil {
		failJSON(w, http.StatusInternalServerError, "保存失败")
		return
	}
	s.saved(w, r, "link_removal_save", map[string]any{"id": item.ID})
}

// adminRemovalDelete 删除已解除友链记录。
func (s *Server) adminRemovalDelete(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	if id <= 0 {
		failJSON(w, http.StatusBadRequest, "参数错误")
		return
	}
	if err := s.db(r).DeleteLinkRemoval(id); err != nil {
		failJSON(w, http.StatusInternalServerError, "删除失败")
		return
	}
	s.saved(w, r, "link_removal_delete", nil)
}

// adminProjects 项目列表。
func (s *Server) adminProjects(w http.ResponseWriter, r *http.Request) {
	okJSON(w, map[string]any{"items": s.db(r).Projects()})
}

type projectPayload struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	URL         string   `json:"url"`
	Stars       int      `json:"stars"`
	Language    string   `json:"language"`
	Topics      []string `json:"topics"`
	SortOrder   int      `json:"sort_order"`
	Featured    bool     `json:"featured"`
	GitHubRepo  string   `json:"github_repo"`
	CustomName  bool     `json:"custom_name"`
}

func (s *Server) adminProjectSave(w http.ResponseWriter, r *http.Request) {
	var in projectPayload
	if !body(w, r, &in) {
		return
	}
	if id := pathID(r); id > 0 {
		in.ID = id
	}
	if strings.TrimSpace(in.Name) == "" {
		failJSON(w, http.StatusBadRequest, "项目名称不能为空")
		return
	}
	p := &store.Project{
		ID: in.ID, Name: strings.TrimSpace(in.Name), Description: in.Description, URL: in.URL,
		Stars: in.Stars, Language: in.Language, Topics: in.Topics, SortOrder: in.SortOrder,
		Featured: in.Featured, GitHubRepo: in.GitHubRepo, CustomName: in.CustomName,
	}
	if in.ID > 0 {
		if old, err := s.db(r).ProjectByID(in.ID); err == nil {
			p.ReadmeHTML = old.ReadmeHTML
			p.ReadmeFetchedAt = old.ReadmeFetchedAt
			p.PushedAt = old.PushedAt
			p.Languages = old.Languages
		}
	}
	if err := s.db(r).SaveProject(p); err != nil {
		failJSON(w, http.StatusInternalServerError, "保存失败")
		return
	}
	s.saved(w, r, "project_save", map[string]any{"id": p.ID})
}

func (s *Server) adminProjectDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.db(r).DeleteProject(pathID(r)); err != nil {
		failJSON(w, http.StatusInternalServerError, "删除失败")
		return
	}
	s.saved(w, r, "project_delete", nil)
}

// adminProjectSync 同步 GitHub 项目。
func (s *Server) adminProjectSync(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID int64 `json:"id"`
	}
	_ = readJSON(r, &in)
	msg, err := s.syncGitHubProjects(r.Context(), in.ID)
	if err != nil {
		failJSON(w, http.StatusBadGateway, err.Error())
		return
	}
	s.saved(w, r, "project_sync", map[string]any{"message": msg})
}

// adminTimeline 时间线列表。
func (s *Server) adminTimeline(w http.ResponseWriter, r *http.Request) {
	okJSON(w, map[string]any{"items": s.db(r).Timeline()})
}

func (s *Server) adminTimelineSave(w http.ResponseWriter, r *http.Request) {
	var in store.TimelineItem
	if !body(w, r, &in) {
		return
	}
	if id := pathID(r); id > 0 {
		in.ID = id
	}
	in.Date = strings.TrimSpace(in.Date)
	in.Content = strings.TrimSpace(in.Content)
	if in.Date == "" || in.Content == "" {
		failJSON(w, http.StatusBadRequest, "日期和内容必填")
		return
	}
	if err := s.db(r).SaveTimeline(&in); err != nil {
		failJSON(w, http.StatusInternalServerError, "保存失败")
		return
	}
	s.saved(w, r, "", map[string]any{"id": in.ID})
}

func (s *Server) adminTimelineDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.db(r).DeleteTimeline(pathID(r)); err != nil {
		failJSON(w, http.StatusInternalServerError, "删除失败")
		return
	}
	s.saved(w, r, "", nil)
}

// adminMoments 瞬间列表（含私密）。
func (s *Server) adminMoments(w http.ResponseWriter, r *http.Request) {
	page := intParam(r, "page", 1)
	per := intParam(r, "per_page", 20)
	items, total := s.db(r).Moments(page, per, true)
	okJSON(w, map[string]any{"items": items, "total": total})
}

type momentPayload struct {
	ID       int64    `json:"id"`
	Content  string   `json:"content"`
	Images   []string `json:"images"`
	Tags     []string `json:"tags"`
	Location string   `json:"location"`
	Private  bool     `json:"private"`
	Pinned   bool     `json:"pinned"`
	Status   string   `json:"status"`
}

func (s *Server) adminMomentSave(w http.ResponseWriter, r *http.Request) {
	var in momentPayload
	if !body(w, r, &in) {
		return
	}
	if id := pathID(r); id > 0 {
		in.ID = id
	}
	if strings.TrimSpace(in.Content) == "" && len(in.Images) == 0 {
		failJSON(w, http.StatusBadRequest, "内容不能为空")
		return
	}
	m := &store.Moment{
		ID: in.ID, Content: in.Content, Images: in.Images, Tags: in.Tags,
		Location: in.Location, Private: in.Private, Pinned: in.Pinned, Status: in.Status,
	}
	if err := s.db(r).SaveMoment(m); err != nil {
		failJSON(w, http.StatusInternalServerError, "保存失败")
		return
	}
	s.saved(w, r, "moment_save", map[string]any{"id": m.ID})
}

func (s *Server) adminMomentDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.db(r).DeleteMoment(pathID(r)); err != nil {
		failJSON(w, http.StatusInternalServerError, "删除失败")
		return
	}
	s.saved(w, r, "", nil)
}

// 工具

func (s *Server) audit(r *http.Request, action string) {
	user, _ := s.db(r).User()
	actor := "admin"
	if user != nil {
		actor = user.Username
	}
	s.db(r).AddAudit(actor, action, "", 0, action, clientIP(r))
}

func utilHash(s string) string {
	return util.HashEmail(s)
}
