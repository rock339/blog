package bark

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/quvyn/blog/internal/setting"
	"github.com/quvyn/blog/internal/store"
	"github.com/quvyn/blog/internal/util"
)

// Device 接收设备。
type Device struct {
	Name      string `json:"name"`
	ServerURL string `json:"server_url"`
	DeviceKey string `json:"device_key"`
}

// Config 推送配置。
type Config struct {
	Enabled     bool
	Devices     []Device
	Group       string
	LevelNormal string
	ContentMax  int
	MergeWindow time.Duration
	RateLimit   int
}

// Service Bark 推送服务。
type Service struct {
	db *store.DB

	mu     sync.Mutex
	dedupe map[string]time.Time
	merge  map[string]*mergeState
	rate   []time.Time
	health map[string]*deviceHealth
}

type mergeState struct {
	start   time.Time
	pending int
	titles  []string
	lastURL string
}

type deviceHealth struct {
	fails     int
	lastError string
	until     time.Time
}

// Result 推送 / 测试结果。
type Result struct {
	OK      bool
	Message string
	Details []string
}

func New(db *store.DB) *Service {
	return &Service{
		db:     db,
		dedupe: map[string]time.Time{},
		merge:  map[string]*mergeState{},
		health: map[string]*deviceHealth{},
	}
}

// Config 读取当前配置。
func (s *Service) Config() Config {
	cfg := s.db.Settings()
	c := Config{
		Enabled:     setting.Bool(cfg, "bark_enabled"),
		Group:       strings.TrimSpace(cfg["site_name"]),
		LevelNormal: "active",
		ContentMax:  200,
		MergeWindow: 2 * time.Minute,
		RateLimit:   20,
	}
	var devices []Device
	if raw := cfg["bark_devices"]; raw != "" {
		_ = json.Unmarshal([]byte(raw), &devices)
	}
	for _, d := range devices {
		if strings.TrimSpace(d.DeviceKey) == "" {
			continue
		}
		if strings.TrimSpace(d.ServerURL) == "" {
			d.ServerURL = "https://api.day.app"
		}
		c.Devices = append(c.Devices, d)
	}
	if c.Group == "" {
		c.Group = util.ValueOr(cfg["site_name"], "Blog")
	}
	return c
}

// NotifyComment 评论事件。
func (s *Service) NotifyComment(c *store.Comment, p *store.Post) {
	if c == nil {
		return
	}
	kind := "comment"
	title := "新评论"
	if c.ParentID > 0 {
		kind = "reply"
		title = "新回复"
	}
	if c.IsOwner {
		return
	}
	if c.Status == "pending" {
		if kind == "reply" {
			kind = "pending_reply"
			title = "回复待审核"
		} else {
			kind = "pending_comment"
			title = "评论待审核"
		}
	}
	target := ""
	subject := c.Author
	if p != nil {
		target = fmt.Sprintf("%s/post/%d", s.siteURL(), p.ID)
	}
	body := subject + "：" + util.Truncate(c.Content, 160)
	s.NotifyEvent(kind, title, body, target, c.ID)
}

// NotifyEvent 事件入口。
func (s *Service) NotifyEvent(kind, title, body, target string, subjectID int64) {
	cfg := s.Config()
	if !cfg.Enabled || len(cfg.Devices) == 0 {
		return
	}
	if !s.eventEnabled(kind) {
		return
	}
	security := kind == "login_fail" || strings.HasPrefix(kind, "security")
	if !security {
		if !s.allowRate(cfg.RateLimit) {
			log.Printf("bark: 触发限流，跳过 %s", kind)
			return
		}
	}
	key := fmt.Sprintf("%s:%d", kind, subjectID)
	if subjectID == 0 {
		key = kind + ":" + util.HashString(title + body)[:8]
	}
	if !s.claim(key) {
		return
	}
	if !security && cfg.MergeWindow > 0 && isCommentEvent(kind) {
		if merged, summary := s.mergeEvent(cfg, kind, title, target); merged {
			s.goSafe(func() { s.deliver(cfg, "合并通知", summary, target, false) })
			return
		}
	}
	sendTitle := title
	if kind == "comment" {
		sendTitle = "新评论"
	}
	if !security {
		s.goSafe(func() { s.deliver(cfg, sendTitle, body, target, false) })
		return
	}
	sendTitle = "安全提醒 · " + title
	s.goSafe(func() { s.deliver(cfg, sendTitle, body, target, true) })
}

// isCommentEvent 评论类事件（参与合并与分级）。
func isCommentEvent(kind string) bool {
	switch kind {
	case "comment", "reply", "pending_comment", "pending_reply":
		return true
	}
	return false
}

func (s *Service) eventEnabled(kind string) bool {
	key := map[string]string{
		"comment":                "bark_event_new_comment",
		"reply":                  "bark_event_new_reply",
		"pending_comment":        "bark_event_pending_comment",
		"pending_reply":          "bark_event_pending_reply",
		"login":                  "bark_event_login",
		"login_fail":             "bark_event_login_fail",
		"post_published":         "bark_event_post_published",
		"post_removed":           "bark_event_post_removed",
		"post_visibility_change": "bark_event_visibility_change",
		"link_apply":             "bark_event_link_apply",
		"subscription_due":       "bark_event_subscription_due",
	}[kind]
	if key == "" {
		return true
	}
	return setting.Bool(s.db.Settings(), key)
}

func (s *Service) claim(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, t := range s.dedupe {
		if now.Sub(t) > 10*time.Second {
			delete(s.dedupe, k)
		}
	}
	if t, ok := s.dedupe[key]; ok && now.Sub(t) < 2*time.Second {
		return false
	}
	s.dedupe[key] = now
	return true
}

func (s *Service) allowRate(limit int) bool {
	if limit <= 0 {
		limit = 20
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	kept := s.rate[:0]
	for _, t := range s.rate {
		if now.Sub(t) < time.Minute {
			kept = append(kept, t)
		}
	}
	s.rate = kept
	if len(s.rate) >= limit {
		return false
	}
	s.rate = append(s.rate, now)
	return true
}

// mergeEvent 评论爆发合并：前两条即时送达，其后合并成摘要。
func (s *Service) mergeEvent(cfg Config, kind, title, target string) (bool, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	st, ok := s.merge[kind]
	if !ok || now.Sub(st.start) > cfg.MergeWindow {
		s.merge[kind] = &mergeState{start: now, pending: 1, titles: []string{title}, lastURL: target}
		return false, ""
	}
	st.pending++
	st.titles = append(st.titles, title)
	if st.pending <= 2 {
		return false, ""
	}
	return true, fmt.Sprintf("最近 %s 内收到 %d 条%s，点击查看最新动态", humanWindow(cfg.MergeWindow), st.pending, titleLabel(kind))
}

func humanWindow(d time.Duration) string {
	if d%time.Minute == 0 {
		return fmt.Sprintf("%d 分钟", int(d.Minutes()))
	}
	return d.String()
}

func titleLabel(kind string) string {
	if strings.Contains(kind, "reply") {
		return "回复"
	}
	return "评论"
}

// goSafe 在独立 goroutine 中推送并捕获 panic，避免单个推送任务异常导致整个进程退出。
func (s *Service) goSafe(fn func()) {
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("bark: 推送任务 panic: %v", rec)
			}
		}()
		fn()
	}()
}

// deliver 投递到所有设备。
func (s *Service) deliver(cfg Config, title, body, target string, security bool) {
	title = util.Truncate(title, 40)
	body = util.Truncate(strings.TrimSpace(body), cfg.ContentMax)
	level := cfg.LevelNormal
	if security {
		level = "critical"
	}
	params := map[string]any{
		"title":     title,
		"body":      body,
		"group":     cfg.Group,
		"level":     level,
		"action":    "url",
		"sound":     "bell",
		"isArchive": "1",
		"ttl":       7 * 86400,
	}
	if target != "" {
		params["url"] = target
	}
	if security {
		params["call"] = "1"
	}
	for _, dev := range cfg.Devices {
		if s.deviceCooling(dev.DeviceKey) {
			continue
		}
		if err := s.send(dev, params); err != nil {
			log.Printf("bark: 推送到 %s 失败：%v", dev.Name, err)
			s.markFail(dev.DeviceKey, err)
		} else {
			s.markOK(dev.DeviceKey)
		}
	}
}

func (s *Service) deviceCooling(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.health[key]
	if !ok {
		return false
	}
	return time.Now().Before(h.until)
}

func (s *Service) markFail(key string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.health[key]
	if !ok {
		h = &deviceHealth{}
		s.health[key] = h
	}
	h.fails++
	h.lastError = err.Error()
	if h.fails >= 5 {
		h.until = time.Now().Add(10 * time.Minute)
	}
}

func (s *Service) markOK(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.health, key)
}

// send 单设备投递（含重试）。
func (s *Service) send(dev Device, params map[string]any) error {
	body, contentType, err := s.buildBody(dev, params)
	if err != nil {
		return err
	}
	endpoint := strings.TrimSuffix(dev.ServerURL, "/") + "/push"
	client := &http.Client{Timeout: 10 * time.Second}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", contentType)
		resp, err := client.Do(req)
		if err == nil {
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			if resp.StatusCode < 400 {
				return nil
			}
			lastErr = fmt.Errorf("%s: %s", resp.Status, util.Truncate(string(raw), 100))
			if resp.StatusCode < 500 {
				return lastErr
			}
		} else {
			lastErr = err
		}
		time.Sleep(time.Duration(300*(attempt+1)) * time.Millisecond)
	}
	return lastErr
}

// buildBody 构造推送请求体。
func (s *Service) buildBody(dev Device, params map[string]any) ([]byte, string, error) {
	payload := map[string]any{"device_key": dev.DeviceKey}
	for k, v := range params {
		payload[k] = v
	}
	b, err := json.Marshal(payload)
	return b, "application/json; charset=utf-8", err
}

// Test 发送测试推送。
func (s *Service) Test() Result {
	cfg := s.Config()
	if len(cfg.Devices) == 0 {
		return Result{OK: false, Message: "请先配置接收设备"}
	}
	params := map[string]any{
		"title": "Quvyn Blog 测试推送",
		"body":  "如果你看到这条消息，说明 Bark 配置已生效。",
		"group": cfg.Group,
		"level": "active",
		"sound": "bell",
	}
	res := Result{OK: true}
	for _, dev := range cfg.Devices {
		if err := s.send(dev, params); err != nil {
			res.OK = false
			res.Details = append(res.Details, fmt.Sprintf("%s：失败（%v）", dev.Name, err))
		} else {
			res.Details = append(res.Details, dev.Name+"：成功")
		}
	}
	if res.OK {
		res.Message = "测试推送已发送"
	} else {
		res.Message = "部分设备推送失败"
	}
	return res
}

func (s *Service) siteURL() string {
	return util.SiteURL(s.db.Setting("site_url"))
}
