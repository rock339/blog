package web

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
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
	for {
		hours := setting.Int(s.DB.Settings(), "project_sync_hours", 24)
		if hours <= 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(6 * time.Hour):
				continue
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(hours) * time.Hour):
			if s.DB.Setting("github_username") != "" {
				_, _ = s.syncGitHubProjects(ctx, 0)
			}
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
			s.autoBackup()
			s.remindSubscriptions()
		}
	}
}

// remindSubscriptions 每日检查一次即将到期 / 已逾期的订阅并推送提醒。
func (s *Server) remindSubscriptions() {
	today := time.Now().Format("2006-01-02")
	if s.DB.Setting("sub_remind_last") == today {
		return
	}
	due := s.DB.DueSubscriptions(today)
	if len(due) > 0 {
		names := make([]string, 0, len(due))
		for _, sub := range due {
			names = append(names, sub.Name+"("+sub.NextDue+")")
		}
		s.Bark.NotifyEvent("subscription_due", "订阅即将到期", strings.Join(names, "、"), "", 0)
	}
	_ = s.DB.SetSettings(map[string]string{"sub_remind_last": today})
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
		s.invalidateCommentIDs([]int64{id})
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

// aiModerate 异步 AI 审核。
func (s *Server) aiModerate(parent context.Context, c *store.Comment, p *store.Post) {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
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
			s.invalidateCommentCaches(c.PostID, c.MomentID)
		}
	}
}
