package util

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// RandomHex 生成 n 字节随机数的十六进制串。
func RandomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// HashEmail 邮箱归一化哈希（作为评论者身份主键）。
func HashEmail(email string) string {
	e := strings.ToLower(strings.TrimSpace(email))
	if e == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("quvyn-email:" + e))
	return hex.EncodeToString(sum[:])
}

// HashString 通用 SHA-256。
func HashString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

var slugInvalid = regexp.MustCompile(`[^\p{Han}a-zA-Z0-9]+`)

var (
	plainImageRe   = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	plainLinkRe    = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	plainHeadingRe = regexp.MustCompile(`(?m)^#{1,6}\s*`)
	plainQuoteRe   = regexp.MustCompile(`(?m)^>\s?`)
	plainTagRe     = regexp.MustCompile(`<[^>]+>`)
)

// Slugify 生成 URL 别名（保留中文）。
func Slugify(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	s = slugInvalid.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "post-" + strconv.FormatInt(time.Now().Unix(), 36)
	}
	if len([]rune(s)) > 80 {
		s = string([]rune(s)[:80])
		s = strings.Trim(s, "-")
	}
	return s
}

// ValueOr 空值回退。
func ValueOr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

// SiteURL 规范化站点根地址（去掉结尾斜杠）。
func SiteURL(raw string) string {
	u := strings.TrimSuffix(strings.TrimSpace(raw), "/")
	if u == "" {
		return "http://localhost:8090"
	}
	return u
}

// Truncate 按字符截断。
func Truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// IsPrivateIP 内网判断。
func IsPrivateIP(ipStr string) bool {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
}

// UALabel 解析 UA 为可读标签。
func UALabel(ua string) string {
	l := strings.ToLower(ua)
	browser := "浏览器"
	switch {
	case strings.Contains(l, "micromessenger"):
		browser = "微信"
	case strings.Contains(l, "edg/"):
		browser = "Edge"
	case strings.Contains(l, "opr/") || strings.Contains(l, "opera"):
		browser = "Opera"
	case strings.Contains(l, "firefox"):
		browser = "Firefox"
	case strings.Contains(l, "chrome") || strings.Contains(l, "crios"):
		browser = "Chrome"
	case strings.Contains(l, "safari"):
		browser = "Safari"
	case strings.Contains(l, "curl"):
		browser = "curl"
	case strings.Contains(l, "bot") || strings.Contains(l, "spider"):
		browser = "Bot"
	}
	osName := "未知系统"
	switch {
	case strings.Contains(l, "windows"):
		osName = "Windows"
	case strings.Contains(l, "iphone") || strings.Contains(l, "ipad") || strings.Contains(l, "ios"):
		osName = "iOS"
	case strings.Contains(l, "android"):
		osName = "Android"
	case strings.Contains(l, "mac os") || strings.Contains(l, "macintosh"):
		osName = "macOS"
	case strings.Contains(l, "linux"):
		osName = "Linux"
	}
	return browser + " · " + osName
}

// FormatDate 日期格式化。
func FormatDate(s, layout string) string {
	t := parseTime(s)
	if t.IsZero() {
		return s
	}
	return t.Format(layout)
}

func parseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	layouts := []string{"2006-01-02 15:04:05", time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02"}
	for _, l := range layouts {
		if t, err := time.ParseInLocation(l, s, time.Local); err == nil {
			return t
		}
	}
	return time.Time{}
}

// RelativeTime 相对时间。
func RelativeTime(s string) string {
	t := parseTime(s)
	if t.IsZero() {
		return s
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%d 天前", int(d.Hours()/24))
	case d < 365*24*time.Hour:
		return fmt.Sprintf("%d 个月前", int(d.Hours()/24/30))
	default:
		return fmt.Sprintf("%d 年前", int(d.Hours()/24/365))
	}
}

// DateISO 输出 ISO 日期。
func DateISO(s string) string {
	t := parseTime(s)
	if t.IsZero() {
		return s
	}
	return t.Format("2006-01-02")
}

// YearOf 提取年份。
func YearOf(s string) string {
	if len(s) >= 4 {
		return s[:4]
	}
	return s
}

// RunDays 建站天数。
func RunDays(s string) int {
	t := parseTime(s)
	if t.IsZero() {
		return 0
	}
	n := int(time.Since(t).Hours() / 24)
	if n < 0 {
		return 0
	}
	return n
}

// AbsURL 补全站点相对链接。
func AbsURL(siteURL, u string) string {
	u = strings.TrimSpace(u)
	if u == "" {
		return strings.TrimSuffix(siteURL, "/")
	}
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "//") {
		return u
	}
	return strings.TrimSuffix(siteURL, "/") + "/" + strings.TrimPrefix(u, "/")
}

// PlainText 去掉 Markdown 常见标记，用于摘要。
func PlainText(md string) string {
	s := md
	replacements := []struct{ old, new string }{
		{"```", " "}, {"~~~", " "}, {"**", ""}, {"__", ""}, {"~~", ""}, {"`", ""},
	}
	for _, r := range replacements {
		s = strings.ReplaceAll(s, r.old, r.new)
	}
	s = plainImageRe.ReplaceAllString(s, " ")
	s = plainLinkRe.ReplaceAllString(s, "$1")
	s = plainHeadingRe.ReplaceAllString(s, "")
	s = plainQuoteRe.ReplaceAllString(s, "")
	s = plainTagRe.ReplaceAllString(s, " ")
	s = strings.Join(strings.Fields(s), " ")
	return s
}

// DedupeStrings 去重并保留顺序。
func DedupeStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// PageRange 分页页码窗口。
func PageRange(current, totalPages, window int) []int {
	if totalPages <= 0 {
		return nil
	}
	if window <= 0 {
		window = 2
	}
	start := current - window
	if start < 1 {
		start = 1
	}
	end := current + window
	if end > totalPages {
		end = totalPages
	}
	out := make([]int, 0, end-start+1)
	for i := start; i <= end; i++ {
		out = append(out, i)
	}
	return out
}

// ParseNonNeg 解析非负整数：空串或含非法字符时回退 def；
// 当 max>0 且累加值超过 max 时回退 def。前导 '-' 视为无符号，与设置解析语义保持一致。
func ParseNonNeg(s string, def, max int) int {
	if s == "" {
		return def
	}
	n := 0
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			if ch == '-' && n == 0 {
				continue
			}
			return def
		}
		n = n*10 + int(ch-'0')
		if max > 0 && n > max {
			return def
		}
	}
	return n
}
