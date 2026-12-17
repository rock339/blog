package web

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"html"
	"html/template"
	"strings"
	"time"

	"github.com/quvyn/blog/internal/markdown"
	"github.com/quvyn/blog/internal/util"
)

type mdResult struct {
	HTML     string
	TOC      []tocEntry
	FirstImg string
}

type tocEntry struct {
	Level int
	ID    string
	Text  string
}

// renderMarkdownCached 缓存 Markdown 渲染结果（按内容指纹），文章未修改时复用。
func (s *Server) renderMarkdownCached(src, version string) mdResult {
	sum := sha1.Sum([]byte(src))
	key := "md:" + version + ":" + hex.EncodeToString(sum[:])
	if v, ok := s.derived.Get(key); ok {
		if r, ok := v.(mdResult); ok {
			return r
		}
	}
	res := s.renderMarkdown(src)
	s.derived.Set(key, res, 10*time.Minute)
	return res
}

func (s *Server) renderMarkdown(src string) mdResult {
	res := markdown.Render(src, markdown.Options{
		Breaks:   true,
		Sanitize: true,
		Embed:    s.embedCard,
	})
	out := mdResult{HTML: res.HTML, FirstImg: res.FirstImg}
	for _, t := range res.TOC {
		out.TOC = append(out.TOC, tocEntry{Level: t.Level, ID: t.ID, Text: t.Text})
	}
	return out
}

func (s *Server) embedCard(kind string, id int64, alias string) string {
	switch kind {
	case "post":
		p, err := s.DB.PublicPostByID(id)
		if err != nil {
			label := alias
			if label == "" {
				label = fmt.Sprintf("文章 #%d", id)
			}
			return fmt.Sprintf(`<a class="embed-post is-missing" href="/post/%d">%s</a>`, id, html.EscapeString(label))
		}
		title := alias
		if title == "" {
			title = p.Title
		}
		excerpt := util.Truncate(util.PlainText(p.Content), 100)
		cover := ""
		if p.Cover != "" {
			cover = fmt.Sprintf(`<img src="%s" alt="" loading="lazy">`, html.EscapeString(p.Cover))
		}
		return fmt.Sprintf(`<a class="embed-post" href="/post/%d"><span class="embed-cover">%s</span><span class="embed-body"><strong>%s</strong><span>%s</span><em>%s · %d 分钟</em></span></a>`,
			p.ID, cover, html.EscapeString(title), html.EscapeString(excerpt), util.DateISO(p.CreatedAt), p.ReadTime)
	case "project":
		p, err := s.DB.ProjectByID(id)
		if err != nil {
			return fmt.Sprintf(`<span class="embed-project is-missing">项目 #%d</span>`, id)
		}
		name := alias
		if name == "" {
			name = p.Name
		}
		return fmt.Sprintf(`<a class="embed-project" href="/projects/%d"><strong>%s</strong><span>%s</span></a>`,
			p.ID, html.EscapeString(name), html.EscapeString(util.Truncate(p.Description, 80)))
	}
	return ""
}

// aboutHTML 渲染关于页。
func (s *Server) aboutHTML(cfg map[string]string) template.HTML {
	raw := strings.TrimSpace(cfg["about_content"])
	intro := strings.TrimSpace(cfg["about_intro"])
	if raw == "" {
		raw = intro
	}
	if raw == "" {
		return ""
	}
	return template.HTML(s.renderMarkdownCached(raw, "about:"+raw).HTML)
}

// privacyHTML 渲染隐私政策页。
func (s *Server) privacyHTML(cfg map[string]string) template.HTML {
	raw := strings.TrimSpace(cfg["privacy_content"])
	if raw == "" {
		raw = "本站重视你的隐私。如需了解数据收集方式或删除个人信息，请通过关于页提供的邮箱联系站长。"
	}
	return template.HTML(s.renderMarkdownCached(raw, "privacy:"+raw).HTML)
}