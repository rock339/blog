package render

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"html"
	"html/template"
	"io"
	"io/fs"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/quvyn/blog/internal/util"
)

// qqEmailRE 匹配 QQ 邮箱，用于直接取 QQ 头像（对齐 infowe_blog 的头像策略）。
var qqEmailRE = regexp.MustCompile(`^(\d{5,12})@qq\.com$`)

var (
	commentImgRe  = regexp.MustCompile(`!\[([^\]]*)\]\((https?://[^)\s]+|/[^)\s]+)\)`)
	commentLinkRe = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^)\s]+|/[^)\s]+)\)`)
)

// Engine 模板引擎。
type Engine struct {
	tpl *template.Template
}

// New 解析内嵌模板。
func New(fsys fs.FS) (*Engine, error) {
	// 静态资源按内容指纹加版本号：内容不变命中 immutable 缓存，内容一变 URL 立即变化
	var assetMu sync.Mutex
	assetVersions := map[string]string{}
	assetVersion := func(p string) string {
		assetMu.Lock()
		defer assetMu.Unlock()
		if v, ok := assetVersions[p]; ok {
			return v
		}
		v := "0"
		if raw, err := fs.ReadFile(fsys, path.Join("static", p)); err == nil {
			h := fnv.New64a()
			_, _ = h.Write(raw)
			v = strconv.FormatUint(h.Sum64(), 36)
		}
		assetVersions[p] = v
		return v
	}

	funcs := template.FuncMap{
		"safeHTML": func(s string) template.HTML { return template.HTML(s) },
		"safeCSS":  func(s string) template.CSS { return template.CSS(s) },
		"lines": func(s string) []string {
			out := []string{}
			for _, line := range strings.Split(s, "\n") {
				if line = strings.TrimSpace(line); line != "" {
					out = append(out, line)
				}
			}
			return out
		},
		"ternaryCSS": func(name, v string) string {
			if strings.TrimSpace(v) == "" {
				return ""
			}
			return fmt.Sprintf("%s:%s;", name, v)
		},
		"ternaryNum": func(name, v string) string {
			if strings.TrimSpace(v) == "" {
				return ""
			}
			return fmt.Sprintf("%s:%spx;", name, v)
		},
		"safeAttr": func(s string) template.HTMLAttr { return template.HTMLAttr(s) },
		"json": func(v any) template.JS {
			b, _ := json.Marshal(v)
			return template.JS(b)
		},
		"date": func(s, layout string) string {
			if layout == "" {
				layout = "2006-01-02"
			}
			return util.FormatDate(s, layout)
		},
		"dateISO": util.DateISO,
		"wordCount": func(s string) int {
			return len([]rune(util.PlainText(s)))
		},
		"relTime": util.RelativeTime,
		"unixRel": func(f float64) string {
			if f <= 0 {
				return ""
			}
			return util.RelativeTime(time.Unix(int64(f), 0).Format("2006-01-02 15:04:05"))
		},
		"unixDate": func(f float64) string {
			if f <= 0 {
				return ""
			}
			return time.Unix(int64(f), 0).Format("2006-01-02")
		},
		"year":  func(s string) string { return util.YearOf(s) },
		"trunc": util.Truncate,
		"add":   func(a, b int) int { return a + b },
		"sub":   func(a, b int) int { return a - b },
		"seq": func(n int) []int {
			out := make([]int, n)
			for i := range out {
				out[i] = i + 1
			}
			return out
		},
		"join":      strings.Join,
		"lower":     strings.ToLower,
		"upper":     strings.ToUpper,
		"contains":  strings.Contains,
		"hasPrefix": strings.HasPrefix,
		"default": func(def, v string) string {
			if strings.TrimSpace(v) == "" {
				return def
			}
			return v
		},
		"queryEscape": func(s string) string { return template.URLQueryEscaper(s) },
		"asset": func(p string) string {
			p = strings.TrimPrefix(p, "/")
			return "/static/" + p + "?v=" + assetVersion(p)
		},
		"now": func() string { return time.Now().Format("2006") },
		"avatar": func(url, email string) string {
			if strings.TrimSpace(url) != "" {
				return url
			}
			email = strings.ToLower(strings.TrimSpace(email))
			if m := qqEmailRE.FindStringSubmatch(email); m != nil {
				return "https://q1.qlogo.cn/g?b=qq&nk=" + m[1] + "&s=100"
			}
			h := util.HashEmail(email)
			if h != "" {
				return "https://cravatar.cn/avatar/" + h + "?d=mp&s=120"
			}
			return "/static/img/avatar.svg"
		},
		"percent":   func(f float64) string { return fmt.Sprintf("%.0f%%", f) },
		"slug":      util.Slugify,
		"pageRange": util.PageRange,
		"dict": func(values ...any) map[string]any {
			m := map[string]any{}
			for i := 0; i+1 < len(values); i += 2 {
				m[fmt.Sprint(values[i])] = values[i+1]
			}
			return m
		},
		"list": func(values ...any) []any { return values },
		"eqs":  func(a, b string) bool { return a == b },
		"int": func(v any) int {
			if n, ok := v.(int); ok {
				return n
			}
			return 0
		},
		"commentHTML": func(s string) template.HTML {
			esc := html.EscapeString(s)
			esc = commentImgRe.ReplaceAllString(esc, `<a class="comment-img" href="$2" target="_blank" rel="noopener"><img src="$2" alt="$1" loading="lazy"></a>`)
			esc = commentLinkRe.ReplaceAllString(esc, `<a href="$2" target="_blank" rel="noopener nofollow">$1</a>`)
			esc = strings.ReplaceAll(esc, "\n", "<br>")
			return template.HTML(esc)
		},
	}
	patterns := []string{
		"templates/partials/*.html",
		"templates/pages/*.html",
	}
	tpl := template.New("root").Funcs(funcs)
	var err error
	for _, p := range patterns {
		matches, globErr := fs.Glob(fsys, p)
		if globErr != nil {
			return nil, globErr
		}
		for _, m := range matches {
			name := path.Base(m)
			data, readErr := fs.ReadFile(fsys, m)
			if readErr != nil {
				return nil, readErr
			}
			if _, err = tpl.New(name).Parse(string(data)); err != nil {
				return nil, fmt.Errorf("parse %s: %w", m, err)
			}
		}
	}
	if err != nil {
		return nil, err
	}
	return &Engine{tpl: tpl}, nil
}

// Render 渲染页面模板。
func (e *Engine) Render(w io.Writer, name string, data any) error {
	return e.tpl.ExecuteTemplate(w, name, data)
}
