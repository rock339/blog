package markdown

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
)

// TOCItem 目录项。
type TOCItem struct {
	Level int
	ID    string
	Text  string
}

// EmbedFunc 站内卡片嵌入解析器。
type EmbedFunc func(kind string, id int64, alias string) string

// Options 渲染选项。
type Options struct {
	Breaks   bool
	Embed    EmbedFunc
	Sanitize bool
}

var (
	postEmbedRe    = regexp.MustCompile(`\[\[post:\s*(\d{1,12})(?:\s*\|\s*([^\]\n]{1,80}))?\]\]`)
	projectEmbedRe = regexp.MustCompile(`\[\[projects?:\s*(\d{1,12})(?:\s*\|\s*([^\]\n]{1,80}))?\]\]`)
	headingRe      = regexp.MustCompile(`(?s)<h([2-4])[^>]*id="([^"]*)"[^>]*>(.*?)</h[2-4]>`)
	headingTagRe   = regexp.MustCompile(`(?s)<h([1-6])([^>]*)>(.*?)</h[1-6]>`)
	tagRe          = regexp.MustCompile(`<[^>]+>`)
	imgRe          = regexp.MustCompile(`<img\s+([^>]*?)>`)
	admonOpenRe    = regexp.MustCompile(`^[ \t]{0,3}:::[ \t]*([A-Za-z][\w-]*)(?:\[(.*?)\])?[ \t]*$`)
	admonCloseRe   = regexp.MustCompile(`^[ \t]{0,3}:::[ \t]*$`)
)

func newMarkdown(breaks bool) goldmark.Markdown {
	opts := []goldmark.Option{
		goldmark.WithExtensions(
			extension.GFM,
			extension.Footnote,
			extension.DefinitionList,
			extension.Typographer,
		),
		goldmark.WithParserOptions(
			parser.WithAutoHeadingID(),
		),
		goldmark.WithRendererOptions(
			html.WithUnsafe(),
		),
	}
	if breaks {
		opts = append(opts, goldmark.WithRendererOptions(html.WithHardWraps()))
	}
	return goldmark.New(opts...)
}

var mdWithBreaks = newMarkdown(true)
var mdNoBreaks = newMarkdown(false)

func sanitizer() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.AllowElements("details", "summary", "kbd", "mark", "figure", "figcaption", "video", "source", "picture")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^language-[\w+#-]+$`)).OnElements("code")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^(admonition|admonition-title|note|tip|warning|danger|embed-post|embed-project|post-embed|hljs|table-wrapper|toc|anchor|headerlink)[\w\s-]*$`)).OnElements("div", "span", "p", "a", "table", "section")
	p.AllowAttrs("id").Matching(regexp.MustCompile(`^[^"'\s<>]+$`)).OnElements("h1", "h2", "h3", "h4", "h5", "h6", "a", "div", "span", "li")
	p.AllowAttrs("src", "alt", "title", "width", "height", "loading", "data-src").OnElements("img")
	p.AllowAttrs("controls", "preload", "poster", "loop", "muted", "playsinline", "src").OnElements("video")
	p.AllowAttrs("src", "type").OnElements("source")
	p.AllowAttrs("align").OnElements("th", "td")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^task-list-item[\w\s-]*$`)).OnElements("li")
	p.AllowAttrs("type", "checked", "disabled").OnElements("input")
	p.AllowAttrs("href").Matching(regexp.MustCompile(`^#`)).OnElements("a")
	p.RequireNoFollowOnLinks(false)
	p.AllowRelativeURLs(true)
	return p
}

var sanitizePolicy = sanitizer()

func preprocessAdmonitions(src string) string {
	lines := strings.Split(src, "\n")
	out := make([]string, 0, len(lines))
	inFence := false
	fenceMark := ""
	var stack []string
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			mark := trim[:3]
			if !inFence {
				inFence = true
				fenceMark = mark
			} else if strings.HasPrefix(trim, fenceMark) {
				inFence = false
			}
			out = append(out, line)
			continue
		}
		if !inFence {
			if m := admonOpenRe.FindStringSubmatch(line); m != nil {
				kind := strings.ToLower(m[1])
				switch kind {
				case "info", "abstract", "summary", "question", "example", "quote":
					kind = "note"
				case "hint", "success", "check", "done":
					kind = "tip"
				case "caution", "attention", "important":
					kind = "warning"
				case "error", "failure", "bug", "fail":
					kind = "danger"
				}
				title := strings.TrimSpace(m[2])
				if title == "" {
					title = strings.ToUpper(kind[:1]) + kind[1:]
				}
				stack = append(stack, kind)
				out = append(out, `<div class="admonition `+kind+`">`, `<p class="admonition-title">`+escapeHTML(title)+`</p>`, "")
				continue
			}
			if admonCloseRe.MatchString(line) && len(stack) > 0 {
				stack = stack[:len(stack)-1]
				out = append(out, "", "</div>")
				continue
			}
		}
		out = append(out, line)
	}
	for range stack {
		out = append(out, "</div>")
	}
	return strings.Join(out, "\n")
}

func escapeHTML(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")
	return r.Replace(s)
}

func replaceEmbeds(src string, fn EmbedFunc) string {
	if fn == nil {
		return src
	}
	src = postEmbedRe.ReplaceAllStringFunc(src, func(m string) string {
		sub := postEmbedRe.FindStringSubmatch(m)
		var id int64
		for _, r := range sub[1] {
			id = id*10 + int64(r-'0')
		}
		return fn("post", id, strings.TrimSpace(sub[2]))
	})
	src = projectEmbedRe.ReplaceAllStringFunc(src, func(m string) string {
		sub := projectEmbedRe.FindStringSubmatch(m)
		var id int64
		for _, r := range sub[1] {
			id = id*10 + int64(r-'0')
		}
		return fn("project", id, strings.TrimSpace(sub[2]))
	})
	return src
}

// Result 渲染结果。
type Result struct {
	HTML      string
	TOC       []TOCItem
	FirstImg  string
	PlainText string
	Headings  int
}

// Render 渲染 Markdown。
func Render(src string, opts Options) Result {
	src = preprocessAdmonitions(src)
	src = replaceEmbeds(src, opts.Embed)
	engine := mdNoBreaks
	if opts.Breaks {
		engine = mdWithBreaks
	}
	var buf bytes.Buffer
	if err := engine.Convert([]byte(src), &buf); err != nil {
		return Result{HTML: "<p>" + escapeHTML(src) + "</p>"}
	}
	html := buf.String()
	html = lazyImages(html)
	html = rewriteHeadingIDs(html)
	if opts.Sanitize {
		html = sanitizePolicy.Sanitize(html)
	}
	res := Result{HTML: html}
	res.TOC = extractTOC(html)
	res.Headings = len(res.TOC)
	if m := imgRe.FindStringSubmatch(html); m != nil {
		if srcMatch := srcAttrRe.FindStringSubmatch(m[1]); srcMatch != nil {
			res.FirstImg = srcMatch[1]
		}
	}
	res.PlainText = Plain(html)
	return res
}

func lazyImages(html string) string {
	return imgRe.ReplaceAllStringFunc(html, func(m string) string {
		if strings.Contains(m, "loading=") {
			return m
		}
		return strings.Replace(m, "<img ", `<img loading="lazy" decoding="async" `, 1)
	})
}

// rewriteHeadingIDs 用标题文本生成稳定锚点，保留中文。
func rewriteHeadingIDs(html string) string {
	seen := map[string]int{}
	return headingTagRe.ReplaceAllStringFunc(html, func(m string) string {
		sub := headingTagRe.FindStringSubmatch(m)
		if len(sub) != 4 {
			return m
		}
		level := sub[1]
		text := strings.TrimSpace(tagRe.ReplaceAllString(sub[3], ""))
		text = htmlUnescape(text)
		slug := slugify(text)
		if slug == "" {
			slug = "section"
		}
		if n, ok := seen[slug]; ok {
			seen[slug] = n + 1
			slug = slug + "-" + strconv.Itoa(n)
		} else {
			seen[slug] = 1
		}
		return "<h" + level + ` id="` + slug + `">` + sub[3] + "</h" + level + ">"
	})
}

var slugInvalid = regexp.MustCompile(`[^\p{Han}a-zA-Z0-9]+`)

func slugify(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	s = slugInvalid.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len([]rune(s)) > 60 {
		s = string([]rune(s)[:60])
		s = strings.Trim(s, "-")
	}
	return s
}

func extractTOC(html string) []TOCItem {
	matches := headingRe.FindAllStringSubmatch(html, -1)
	out := make([]TOCItem, 0, len(matches))
	for _, m := range matches {
		level := int(m[1][0] - '0')
		text := strings.TrimSpace(tagRe.ReplaceAllString(m[3], ""))
		if text == "" {
			continue
		}
		out = append(out, TOCItem{Level: level, ID: m[2], Text: htmlUnescape(text)})
	}
	return out
}

var htmlUnescapeReplacer = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&nbsp;", " ")

func htmlUnescape(s string) string {
	return htmlUnescapeReplacer.Replace(s)
}

var (
	scriptRe = regexp.MustCompile(`(?s)<script.*?</script>`)
	styleRe  = regexp.MustCompile(`(?s)<style.*?</style>`)
)

// Plain 将 HTML 转为纯文本。
func Plain(html string) string {
	s := scriptRe.ReplaceAllString(html, " ")
	s = styleRe.ReplaceAllString(s, " ")
	s = tagRe.ReplaceAllString(s, " ")
	s = htmlUnescape(s)
	return strings.Join(strings.Fields(s), " ")
}

// ExtractImages 提取正文中的图片地址（去重）。
func ExtractImages(html string) []string {
	matches := imgRe.FindAllStringSubmatch(html, -1)
	seen := map[string]bool{}
	out := []string{}
	for _, m := range matches {
		if sm := srcAttrRe.FindStringSubmatch(m[1]); sm != nil {
			u := sm[1]
			if u != "" && !seen[u] {
				seen[u] = true
				out = append(out, u)
			}
		}
	}
	return out
}

var (
	srcAttrRe     = regexp.MustCompile(`src="([^"]+)"`)
	mdImageRe     = regexp.MustCompile(`!\[[^\]]*\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
	mdHTMLImageRe = regexp.MustCompile(`<img\s+([^>]*?)>`)
)

// ExtractMarkdownImages 直接从 Markdown 源文提取图片地址（去重）。
// 用于照片墙等只需图片列表的场景，避免完整 Markdown 渲染。
func ExtractMarkdownImages(src string) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, u)
	}
	for _, m := range mdImageRe.FindAllStringSubmatch(src, -1) {
		add(m[1])
	}
	for _, m := range mdHTMLImageRe.FindAllStringSubmatch(src, -1) {
		if sm := srcAttrRe.FindStringSubmatch(m[1]); sm != nil {
			add(sm[1])
		}
	}
	return out
}
