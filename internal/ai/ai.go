package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/quvyn/blog/internal/setting"
	"github.com/quvyn/blog/internal/store"
	"github.com/quvyn/blog/internal/util"
)

// Provider 模型提供方。
type Provider struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key"`
	Model   string `json:"model"`
}

// Message 对话消息。
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// ToolCall 模型请求调用的工具。
type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// Tool 工具定义（OpenAI function calling 格式）。
type Tool struct {
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

// ToolFunction 工具函数描述。
type ToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// ToolRunner 工具执行器，由调用方实现。
type ToolRunner interface {
	RunTool(ctx context.Context, name string, args json.RawMessage) (string, error)
}

// ToolTrace 一次工具调用记录。
type ToolTrace struct {
	Name   string `json:"name"`
	Args   string `json:"args"`
	Result string `json:"result"`
	OK     bool   `json:"ok"`
}

// ChatResult 对话结果。
type ChatResult struct {
	Reply string      `json:"reply"`
	Tools []ToolTrace `json:"tools"`
}

// Service AI 服务。
type Service struct {
	db *store.DB
}

func New(db *store.DB) *Service { return &Service{db: db} }

func (s *Service) config() (map[string]string, []Provider, *Provider) {
	cfg := s.db.Settings()
	var providers []Provider
	if cfg["ai_providers"] != "" {
		_ = json.Unmarshal([]byte(cfg["ai_providers"]), &providers)
	}
	var active *Provider
	for i := range providers {
		if providers[i].ID == cfg["ai_active"] {
			active = &providers[i]
			break
		}
	}
	if active == nil && len(providers) > 0 {
		active = &providers[0]
	}
	return cfg, providers, active
}

// Enabled 是否启用。
func (s *Service) Enabled() bool {
	cfg, _, p := s.config()
	return setting.Bool(cfg, "ai_enabled") && p != nil && p.APIKey != ""
}

type completionRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Temperature float64   `json:"temperature"`
	MaxTokens   int       `json:"max_tokens,omitempty"`
	Tools       []Tool    `json:"tools,omitempty"`
	ToolChoice  string    `json:"tool_choice,omitempty"`
}

type completionResponse struct {
	Choices []struct {
		Message Message `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (s *Service) complete(ctx context.Context, system, user string, maxTokens int) (string, error) {
	cfg, _, p := s.config()
	if p == nil {
		return "", fmt.Errorf("未配置 AI 模型")
	}
	if !setting.Bool(cfg, "ai_enabled") {
		return "", fmt.Errorf("AI 助手未启用")
	}
	if limit := intValue(cfg["ai_daily_limit"], 300); limit > 0 {
		var used int
		_ = s.db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_logs WHERE date(created_at)=date('now','localtime')`).Scan(&used)
		if used >= limit {
			return "", fmt.Errorf("今日 AI 调用已达上限（%d 次）", limit)
		}
	}
	messages := []Message{}
	if strings.TrimSpace(system) != "" {
		messages = append(messages, Message{Role: "system", Content: system})
	}
	messages = append(messages, Message{Role: "user", Content: user})
	body, _ := json.Marshal(completionRequest{
		Model:       p.Model,
		Messages:    messages,
		Temperature: floatValue(cfg["ai_temperature"], 0.4),
		MaxTokens:   maxTokens,
	})
	base := strings.TrimSuffix(p.BaseURL, "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	timeout := intValue(cfg["ai_timeout"], 60)
	if timeout <= 0 {
		timeout = 60
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.APIKey)
	start := time.Now()
	resp, err := (&http.Client{Timeout: time.Duration(timeout) * time.Second}).Do(req)
	latency := int(time.Since(start).Milliseconds())
	if err != nil {
		s.db.AddAILog(&store.AILog{Scene: "chat", Model: p.Model, Prompt: user, Reply: err.Error(), OK: false, LatencyMS: latency})
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		errMsg := string(raw)
		var er completionResponse
		if json.Unmarshal(raw, &er) == nil && er.Error != nil {
			errMsg = er.Error.Message
		}
		s.db.AddAILog(&store.AILog{Scene: "chat", Model: p.Model, Prompt: user, Reply: util.Truncate(errMsg, 300), OK: false, LatencyMS: latency})
		return "", fmt.Errorf("AI 接口错误：%s", util.Truncate(errMsg, 200))
	}
	var out completionResponse
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Choices) == 0 {
		return "", fmt.Errorf("AI 返回格式异常")
	}
	reply := strings.TrimSpace(out.Choices[0].Message.Content)
	s.db.AddAILog(&store.AILog{Scene: "chat", Model: p.Model, Prompt: user, Reply: util.Truncate(reply, 2000), OK: true, LatencyMS: latency})
	return reply, nil
}

// Chat 后台对话（支持工具调用，最多 4 轮）。
func (s *Service) Chat(ctx context.Context, messages []Message, tools []Tool, runner ToolRunner) (*ChatResult, error) {
	cfg, _, p := s.config()
	if p == nil {
		return nil, fmt.Errorf("未配置 AI 模型")
	}
	if !setting.Bool(cfg, "ai_enabled") {
		return nil, fmt.Errorf("AI 助手未启用")
	}
	if limit := intValue(cfg["ai_daily_limit"], 300); limit > 0 {
		var used int
		_ = s.db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_logs WHERE date(created_at)=date('now','localtime')`).Scan(&used)
		if used >= limit {
			return nil, fmt.Errorf("今日 AI 调用已达上限（%d 次）", limit)
		}
	}
	system := strings.TrimSpace(cfg["ai_system_prompt"])
	if system == "" {
		system = "你是这个博客的 AI 助手，只能用简体中文回复，回答要具体、简洁。"
	}
	system += "\n\n你可以调用工具查询或修改站点数据；修改类工具会直接生效，执行前必须确认信息完整，不要编造不存在的文章或评论。"
	all := append([]Message{{Role: "system", Content: system}}, messages...)
	traces := []ToolTrace{}
	for round := 0; round < 4; round++ {
		assistant, latency, err := s.callModel(ctx, p, cfg, all, tools)
		if err != nil {
			s.db.AddAILog(&store.AILog{Scene: "admin_chat", Model: p.Model,
				Prompt: util.Truncate(lastUser(messages), 500), Reply: util.Truncate(err.Error(), 500), OK: false, LatencyMS: latency})
			return nil, err
		}
		all = append(all, *assistant)
		if len(assistant.ToolCalls) == 0 {
			reply := strings.TrimSpace(assistant.Content)
			s.db.AddAILog(&store.AILog{Scene: "admin_chat", Model: p.Model,
				Prompt: util.Truncate(lastUser(messages), 500), Reply: util.Truncate(reply, 2000), OK: true, LatencyMS: latency})
			return &ChatResult{Reply: reply, Tools: traces}, nil
		}
		if runner == nil {
			return nil, fmt.Errorf("模型请求调用工具，但服务端未启用工具执行")
		}
		for _, tc := range assistant.ToolCalls {
			trace := ToolTrace{Name: tc.Function.Name, Args: tc.Function.Arguments}
			out, err := runner.RunTool(ctx, tc.Function.Name, json.RawMessage(tc.Function.Arguments))
			if err != nil {
				trace.OK = false
				trace.Result = err.Error()
				out = "工具执行失败：" + err.Error()
			} else {
				trace.OK = true
				trace.Result = out
			}
			traces = append(traces, trace)
			all = append(all, Message{Role: "tool", ToolCallID: tc.ID, Content: out})
		}
	}
	// 轮次用尽：不再提供工具，要求模型直接总结。
	assistant, latency, err := s.callModel(ctx, p, cfg, all, nil)
	if err != nil {
		return nil, err
	}
	reply := strings.TrimSpace(assistant.Content)
	s.db.AddAILog(&store.AILog{Scene: "admin_chat", Model: p.Model,
		Prompt: util.Truncate(lastUser(messages), 500), Reply: util.Truncate(reply, 2000), OK: true, LatencyMS: latency})
	return &ChatResult{Reply: reply, Tools: traces}, nil
}

// callModel 单次调用对话接口。
func (s *Service) callModel(ctx context.Context, p *Provider, cfg map[string]string, messages []Message, tools []Tool) (*Message, int, error) {
	body, _ := json.Marshal(completionRequest{
		Model:       p.Model,
		Messages:    messages,
		Temperature: floatValue(cfg["ai_temperature"], 0.4),
		MaxTokens:   intValue(cfg["ai_max_tokens"], 2048),
		Tools:       tools,
		ToolChoice:  toolChoice(tools),
	})
	base := strings.TrimSuffix(p.BaseURL, "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	timeout := intValue(cfg["ai_timeout"], 60)
	if timeout <= 0 {
		timeout = 60
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.APIKey)
	start := time.Now()
	resp, err := (&http.Client{Timeout: time.Duration(timeout) * time.Second}).Do(req)
	latency := int(time.Since(start).Milliseconds())
	if err != nil {
		return nil, latency, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode >= 400 {
		msg := util.Truncate(string(raw), 200)
		var er completionResponse
		if json.Unmarshal(raw, &er) == nil && er.Error != nil {
			msg = util.Truncate(er.Error.Message, 200)
		}
		return nil, latency, fmt.Errorf("AI 接口错误：%s", msg)
	}
	var out completionResponse
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Choices) == 0 {
		return nil, latency, fmt.Errorf("AI 返回格式异常")
	}
	msg := out.Choices[0].Message
	if msg.Role == "" {
		msg.Role = "assistant"
	}
	return &msg, latency, nil
}

func toolChoice(tools []Tool) string {
	if len(tools) == 0 {
		return ""
	}
	return "auto"
}

func lastUser(messages []Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" {
			return messages[i].Content
		}
	}
	return ""
}

// ModerateComment 评论审核。
func (s *Service) ModerateComment(ctx context.Context, c *store.Comment, postTitle string) (string, string) {
	if !s.Enabled() {
		return "review", "AI 未启用"
	}
	system := "你是博客评论审核员。只输出 JSON：{\"verdict\":\"approve|reject|review\",\"reason\":\"中文短句\"}。" +
		"广告、辱骂、色情、政治敏感、人身攻击判 reject；正常讨论判 approve；无法判断时 review。"
	user := fmt.Sprintf("文章：%s\n昵称：%s\n评论：%s", postTitle, c.Author, c.Content)
	reply, err := s.complete(ctx, system, user, 200)
	if err != nil {
		return "review", err.Error()
	}
	verdict, reason := parseVerdict(reply)
	s.db.AddAILog(&store.AILog{Scene: "comment_moderation", Target: fmt.Sprint(c.ID), Model: "active",
		Prompt: util.Truncate(user, 500), Reply: util.Truncate(reply, 500), Verdict: verdict, OK: true})
	return verdict, reason
}

func parseVerdict(raw string) (string, string) {
	text := strings.TrimSpace(raw)
	if idx := strings.Index(text, "{"); idx >= 0 {
		if end := strings.LastIndex(text, "}"); end > idx {
			text = text[idx : end+1]
		}
	}
	var v struct {
		Verdict string `json:"verdict"`
		Reason  string `json:"reason"`
	}
	if json.Unmarshal([]byte(text), &v) == nil {
		verdict := strings.ToLower(strings.TrimSpace(v.Verdict))
		if verdict != "approve" && verdict != "reject" && verdict != "review" {
			verdict = "review"
		}
		return verdict, strings.TrimSpace(v.Reason)
	}
	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(lower, "approve"):
		return "approve", util.Truncate(raw, 80)
	case strings.Contains(lower, "reject"):
		return "reject", util.Truncate(raw, 80)
	}
	return "review", util.Truncate(raw, 80)
}

// ReplyComment 生成评论回复。
func (s *Service) ReplyComment(ctx context.Context, c *store.Comment, postTitle, excerpt string) (string, error) {
	if !s.Enabled() {
		return "", fmt.Errorf("AI 未启用")
	}
	system := "你是博客站长，用简体中文回复读者评论。语气真诚、简洁，50-150 字；结合文章内容，不编造事实，不营销，不要出现“作为 AI”。"
	user := fmt.Sprintf("文章标题：%s\n文章摘要：%s\n读者 %s 的评论：%s", postTitle, excerpt, c.Author, c.Content)
	reply, err := s.complete(ctx, system, user, 400)
	if err != nil {
		return "", err
	}
	s.db.AddAILog(&store.AILog{Scene: "comment_reply", Target: fmt.Sprint(c.ID), Model: "active",
		Prompt: util.Truncate(user, 500), Reply: util.Truncate(reply, 1000), OK: true})
	return reply, nil
}

func intValue(v string, def int) int {
	n := 0
	negative := false
	for i, r := range strings.TrimSpace(v) {
		if i == 0 && r == '-' {
			negative = true
			continue
		}
		if r < '0' || r > '9' {
			return def
		}
		n = n*10 + int(r-'0')
	}
	if v == "" {
		return def
	}
	if negative {
		return -n
	}
	return n
}

func floatValue(v string, def float64) float64 {
	v = strings.TrimSpace(v)
	if v == "" {
		return def
	}
	var f float64
	if _, err := fmt.Sscan(v, &f); err != nil {
		return def
	}
	return f
}
