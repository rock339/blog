package web

import (
	"context"
	"encoding/json"
	"regexp"
	"time"

	"github.com/quvyn/blog/internal/ipdb"
	"github.com/quvyn/blog/internal/setting"
	"github.com/quvyn/blog/internal/store"
	"github.com/quvyn/blog/internal/util"
)

var uploadURLRe = regexp.MustCompile(`/uploads/[A-Za-z0-9_\-./%]+`)

func extractURLs(s string) []string {
	matches := uploadURLRe.FindAllString(s, -1)
	return util.DedupeStrings(matches)
}

// syncLoop GitHub 项目自动同步。
func (s *Server) syncLoop(ctx context.Context) {
	wait := func(d time.Duration) bool {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			return true
		}
	}
	for {
		hours := setting.Int(s.DB.Settings(), "project_sync_hours", 24)
		if hours <= 0 {
			if !wait(6 * time.Hour) {
				return
			}
			continue
		}
		if !wait(time.Duration(hours) * time.Hour) {
			return
		}
		if s.DB.Setting("github_username") != "" {
			_, _ = s.syncGitHubProjects(0)
		}
	}
}

// cleanupLoop 日清理。
func (s *Server) cleanupLoop(ctx context.Context) {
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.DB.CleanupSessions()
			s.DB.CleanupCaptcha()
			_, _ = s.DB.SQL().Exec(`DELETE FROM rate_events WHERE ts < ?`, float64(time.Now().Add(-48*time.Hour).Unix()))
			s.autoBackup()
		}
	}
}

// ipLocation 查询 IP 归属地（内网直判，其余走离线库）。
func (s *Server) ipLocation(ip string) string {
	if ip == "" {
		return ""
	}
	if util.IsPrivateIP(ip) {
		return "内网"
	}
	return ipdb.Lookup(ip)
}

// recordAIVerdict 记录 AI 审核结论，并按配置自动通过 / 拒绝。
func (s *Server) recordAIVerdict(id int64, verdict, reason string) {
	meta, _ := json.Marshal(map[string]string{"verdict": verdict, "reason": reason})
	_ = s.DB.SetCommentAI(id, verdict, string(meta))
	if s.DB.Setting("ai_comment_auto_approve") != "1" {
		return
	}
	switch verdict {
	case "approve":
		_ = s.DB.SetCommentStatus([]int64{id}, "approved")
		s.PurgeCache()
	case "reject":
		_ = s.DB.SetCommentStatus([]int64{id}, "rejected")
	}
}

// aiReplyTo 以 AI 身份回复评论并写入。
func (s *Server) aiReplyTo(c *store.Comment, reply string) (*store.Comment, error) {
	cfg := s.DB.Settings()
	comment := &store.Comment{
		PostID: c.PostID, MomentID: c.MomentID, ProjectID: c.ProjectID, ParentID: c.ID,
		Author: util.ValueOr(cfg["ai_name"], "AI 助手"), Content: reply, Status: "approved",
		IsAI: true, AIState: "replied", UALabel: "AI", CreatedAt: store.Now(),
	}
	return comment, s.DB.CreateComment(comment)
}

// aiModerate 异步 AI 审核。超时继承自服务 ctx，服务停止时可及时取消。
func (s *Server) aiModerate(ctx context.Context, c *store.Comment, p *store.Post) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	title := ""
	if p != nil {
		title = p.Title
	}
	verdict, reason := s.AI.ModerateComment(ctx, c, title)
	s.recordAIVerdict(c.ID, verdict, reason)
	cfg := s.DB.Settings()
	if !setting.Bool(cfg, "ai_comment_reply") {
		return
	}
	should := cfg["ai_reply_mode"] == "all"
	if cfg["ai_reply_mode"] == "random" {
		should = time.Now().UnixNano()%100 < int64(setting.Int(cfg, "ai_reply_rate", 30))
	}
	if !should {
		return
	}
	if reply, err := s.AI.ReplyComment(ctx, c, title, ""); err == nil && reply != "" {
		if _, err := s.aiReplyTo(c, reply); err == nil {
			s.PurgeCache()
		}
	}
}
