package web

import (
	"encoding/json"
	"fmt"
	"html/template"
	"math/rand/v2"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/quvyn/blog/internal/markdown"
	"github.com/quvyn/blog/internal/setting"
	"github.com/quvyn/blog/internal/store"
	"github.com/quvyn/blog/internal/util"
)

// Site 站点信息。
type Site struct {
	Name        string
	Subtitle    string
	Description string
	Keywords    string
	URL         string
	Author      string
	Bio         string
	Avatar      string
	Email       string
	GitHub      string
	ICP         string
	MoeICP      string
	Police      string
	Birthday    string
	RunDays     int
	Since       string
	Accent      string
}

// NavItem 导航项。
type NavItem struct {
	Label    string
	URL      string
	Icon     string
	Active   bool
	NewTab   bool
	Children []NavItem
}

// LinkItem 页脚 / 侧栏链接。
type LinkItem struct {
	Label string
	URL   string
	Icon  string
}

// Quote 首页一言。
type Quote struct {
	Text   string
	Source string
}

// Skill 技能。
type Skill struct {
	Name  string `json:"name"`
	Level int    `json:"level"`
}

// Photo 照片。
type Photo struct {
	URL       string
	PostTitle string
	PostID    int64
	Date      string
}

// PhotoGroup 照片分组。
type PhotoGroup struct {
	Date   string
	Photos []Photo
}

// ArchiveGroup 年度归档分组。
type ArchiveGroup struct {
	Year  string
	Posts []store.Post
}

// Pagination 分页。
type Pagination struct {
	Page       int
	TotalPages int
	Total      int
	PerPage    int
	Pages      []int
	PrevURL    string
	NextURL    string
	BaseURL    string
	Query      string
	HasPrev    bool
	HasNext    bool
}

// PageLink 生成保留当前其他查询参数的分页链接。
func (p Pagination) PageLink(n int) string {
	if p.Query == "" {
		return fmt.Sprintf("%s?page=%d", p.BaseURL, n)
	}
	return fmt.Sprintf("%s?%s&page=%d", p.BaseURL, p.Query, n)
}

// PageData 模板数据。
type PageData struct {
	Site        Site
	Settings    map[string]string
	Stats       store.Stats
	AdminPath   string
	Page        string
	Title       string
	Description string
	Keywords    string
	Canonical   string
	OGImage     string
	Nav         []NavItem
	Socials     []LinkItem
	Categories  []store.Category
	Tags        []store.TagCount
	LatestPosts []store.Post
	Comments    []*store.Comment

	Posts      []store.Post
	Post       *store.Post
	PrevPost   *store.Post
	NextPost   *store.Post
	PostHTML   template.HTML
	JSONLD     template.JS
	TOC        []markdown.TOCItem
	Archive    []ArchiveGroup
	Category   *store.Category
	Tag        string
	Query      string
	Year       string
	Pagination Pagination

	Projects  []store.Project
	Project   *store.Project
	ProjectMD template.HTML
	Links     []store.Link
	Removals  []store.LinkRemoval

	Moments        []store.Moment
	Moment         *store.Moment
	MomentHTML     map[int64]template.HTML
	MomentComments map[int64][]*store.Comment

	Photos     []PhotoGroup
	PhotoTotal int

	Timeline  []store.TimelineItem
	Skills    []Skill
	AboutHTML template.HTML

	PrivacyHTML template.HTML

	UnsubOK    bool
	UnsubReady bool
	UnsubMsg   string
	UnsubID    int64
	UnsubToken string

	BannerImage  string
	BannerTitle  string
	BannerSub    string
	CommentTotal int
	CommentPage  int
	CommentPages int

	FooterQuote string
	FooterTime  string
}

func (d *PageData) S(key string) string {
	return d.Settings[key]
}

func (d *PageData) B(key string) bool {
	return setting.Bool(d.Settings, key)
}

func (d *PageData) I(key string, def int) int {
	return setting.Int(d.Settings, key, def)
}

// siteInfoFrom 基于已取得的设置快照构造站点信息，避免同一请求内重复读取设置。
func (s *Server) siteInfoFrom(cfg map[string]string) Site {
	site := Site{
		Name:        util.ValueOr(cfg["site_name"], "Quvyn"),
		Subtitle:    cfg["site_subtitle"],
		Description: cfg["site_description"],
		Keywords:    cfg["site_keywords"],
		URL:         util.SiteURL(cfg["site_url"]),
		Author:      util.ValueOr(cfg["site_author"], util.ValueOr(cfg["site_name"], "Quvyn")),
		Bio:         cfg["site_bio"],
		Avatar:      cfg["site_avatar"],
		Email:       cfg["site_email"],
		GitHub:      cfg["site_github"],
		ICP:         cfg["site_icp"],
		MoeICP:      cfg["site_moe_icp"],
		Police:      cfg["site_police"],
		Birthday:    cfg["site_birthday"],
		RunDays:     util.RunDays(cfg["site_birthday"]),
		Accent:      util.ValueOr(cfg["theme_accent"], "#4f8cff"),
	}
	if site.Birthday != "" {
		site.Since = util.YearOf(site.Birthday)
	}
	return site
}

func (s *Server) navItems(r *http.Request, cfg map[string]string) []NavItem {
	item := func(label, u, icon string) NavItem {
		return NavItem{Label: label, URL: u, Icon: icon}
	}
	group := func(label, icon string, children []NavItem) NavItem {
		return NavItem{Label: label, Icon: icon, Children: children}
	}
	content := []NavItem{
		item("文章", "/posts", "file"),
		item("归档", "/archives", "archive"),
		item("分类", "/categories", "folder"),
		item("标签", "/tags", "tag"),
	}

	discover := []NavItem{}
	if setting.Bool(cfg, "moments_enable") {
		discover = append(discover, item("瞬间", "/moments", "zap"))
	}
	discover = append(discover,
		item("照片", "/photos", "camera"),
		item("项目", "/projects", "code"),
	)

	friend := []NavItem{
		item("友情链接", "/links", "link"),
		NavItem{Label: "RSS 订阅", URL: "/feed.xml", Icon: "rss", NewTab: true},
	}

	about := []NavItem{
		item("关于我", "/about", "user"),
		item("站点统计", "/stats", "activity"),
		item("隐私政策", "/privacy-policy", "shield"),
	}

	items := []NavItem{
		item("首页", "/", "home"),
		group("内容", "layers", content),
		group("发现", "compass", discover),
		group("友邻", "link", friend),
		group("关于本站", "user", about),
	}

	var custom []struct {
		Label  string `json:"label"`
		URL    string `json:"url"`
		Icon   string `json:"icon"`
		NewTab bool   `json:"new_tab"`
	}
	if cfg["nav_custom"] != "" {
		_ = json.Unmarshal([]byte(cfg["nav_custom"]), &custom)
	}
	for _, c := range custom {
		if strings.TrimSpace(c.URL) == "" {
			continue
		}
		items = append(items, NavItem{Label: c.Label, URL: c.URL, Icon: c.Icon, NewTab: c.NewTab})
	}

	path := r.URL.Path
	for i := range items {
		if len(items[i].Children) > 0 {
			anyActive := false
			for j := range items[i].Children {
				items[i].Children[j].Active = navMatch(path, items[i].Children[j].URL)
				anyActive = anyActive || items[i].Children[j].Active
			}
			items[i].Active = anyActive
			continue
		}
		items[i].Active = navMatch(path, items[i].URL)
	}
	return items
}

func navMatch(path, u string) bool {
	if u == "" {
		return false
	}
	if u == "/" {
		return path == "/"
	}
	return path == u || strings.HasPrefix(path, u+"/") || (u == "/posts" && strings.HasPrefix(path, "/post/"))
}

func (s *Server) socials(cfg map[string]string) []LinkItem {
	out := []LinkItem{}
	if cfg["site_github"] != "" {
		out = append(out, LinkItem{"GitHub", cfg["site_github"], "github"})
	}
	if cfg["site_email"] != "" {
		out = append(out, LinkItem{"Email", "mailto:" + cfg["site_email"], "mail"})
	}
	return out
}

// defaultQuotes 未配置时的内置一言。
var defaultQuotes = []Quote{
	{"保持热爱，奔赴山海", "佚名"},
	{"代码是写给人看的，只是偶尔让机器执行", "Donald Knuth"},
	{"生活明朗，万物可爱", "汪曾祺"},
	{"所有的问题，最终都是时间问题", "佚名"},
}

func (s *Server) quotes(cfg map[string]string) []Quote {
	raw := strings.TrimSpace(cfg["home_quotes"])
	if raw == "" {
		return defaultQuotes
	}
	out := []Quote{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "|", 2)
		q := Quote{Text: strings.TrimSpace(parts[0])}
		if len(parts) > 1 {
			q.Source = strings.TrimSpace(parts[1])
		}
		out = append(out, q)
	}
	return out
}

// randomFooterQuote 随机取一条页脚一言。
func (s *Server) randomFooterQuote() string {
	bank, _ := s.quoteBank.Load().([]Quote)
	if len(bank) == 0 {
		bank = defaultQuotes
	}
	q := bank[rand.IntN(len(bank))]
	if q.Source != "" {
		return q.Text + " —— " + q.Source
	}
	return q.Text
}

func splitLines(raw string) []string {
	out := []string{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

// heroWallpaper 首屏壁纸：自定义图优先，留空使用内置壁纸。
func heroWallpaper(cfg map[string]string) string {
	if img := strings.TrimSpace(cfg["home_banner_image"]); img != "" {
		return img
	}
	return "/static/img/wallpapers/anime-dusk-coast.jpg"
}

func (s *Server) skills(cfg map[string]string) []Skill {
	var out []Skill
	if cfg["about_skills"] != "" {
		_ = json.Unmarshal([]byte(cfg["about_skills"]), &out)
	}
	if out == nil {
		out = []Skill{}
	}
	return out
}

// commonTTL 站点级公共数据的缓存时长。内容变更时由 PurgeCache 立即失效，
// 这里的 TTL 只做兜底，避免浏览量、评论数等外部变化长期不刷新。
const commonTTL = 60 * time.Second

// commonData 与具体页面无关、但几乎所有页面都要用到的数据。
type commonData struct {
	Stats      store.Stats
	Categories []store.Category
	Tags       []store.TagCount
	Quotes     []Quote
}

// common 读取（或构建）站点级公共数据，避免每个未命中页面缓存的请求重复聚合。
func (s *Server) common(cfg map[string]string) *commonData {
	if v, ok := s.derived.Get("common"); ok {
		if c, ok := v.(*commonData); ok {
			return c
		}
	}
	c := &commonData{
		Stats:      s.DB.Stats(),
		Categories: s.DB.Categories(),
		Tags:       s.DB.Tags(),
		Quotes:     s.quotes(cfg),
	}
	s.quoteBank.Store(c.Quotes)
	s.derived.Set("common", c, commonTTL)
	return c
}

// recentComments 侧栏最新评论，单独缓存，评论变更时只失效这一项，不重算 Stats。
func (s *Server) recentComments() []*store.Comment {
	if v, ok := s.derived.Get("recent_comments"); ok {
		if c, ok := v.([]*store.Comment); ok {
			return c
		}
	}
	c := s.DB.RecentComments(5)
	s.derived.Set("recent_comments", c, 30*time.Second)
	return c
}

// baseData 构造公共模板数据。
func (s *Server) baseData(r *http.Request, page string) *PageData {
	cfg := s.cfg(r)
	site := s.siteInfoFrom(cfg)
	common := s.common(cfg)
	return &PageData{
		Site:        site,
		Settings:    cfg,
		Stats:       common.Stats,
		AdminPath:   s.AdminPath,
		Page:        page,
		Nav:         s.navItems(r, cfg),
		Socials:     s.socials(cfg),
		Categories:  common.Categories,
		Tags:        common.Tags,
		Comments:    s.recentComments(),
		BannerImage: heroWallpaper(cfg),
		BannerTitle: util.ValueOr(cfg["home_banner_title"], site.Name),
		BannerSub:   util.ValueOr(cfg["home_banner_subtitle"], site.Subtitle),
	}
}

// pagination 构造分页数据。
func pagination(r *http.Request, page, perPage, total int) Pagination {
	if perPage <= 0 {
		perPage = 10
	}
	totalPages := (total + perPage - 1) / perPage
	if totalPages < 1 {
		totalPages = 1
	}
	if page < 1 {
		page = 1
	}
	if page > totalPages {
		page = totalPages
	}
	p := Pagination{
		Page:       page,
		TotalPages: totalPages,
		Total:      total,
		PerPage:    perPage,
		Pages:      util.PageRange(page, totalPages, 2),
		HasPrev:    page > 1,
		HasNext:    page < totalPages,
	}
	build := func(n int) string {
		q := r.URL.Query()
		q.Set("page", fmt.Sprint(n))
		return r.URL.Path + "?" + q.Encode()
	}
	if p.HasPrev {
		p.PrevURL = build(page - 1)
	}
	if p.HasNext {
		p.NextURL = build(page + 1)
	}
	p.BaseURL = r.URL.Path
	extra := r.URL.Query()
	extra.Del("page")
	p.Query = extra.Encode()
	return p
}

func pageParam(r *http.Request) int {
	n := intParam(r, "page", 1)
	if n < 1 {
		n = 1
	}
	return n
}

// photos 从文章正文与封面聚合照片。结果按内容指纹缓存，
// 避免每次访问都重新渲染 300 篇文章的 Markdown。
func (s *Server) photos() []PhotoGroup {
	if v, ok := s.derived.Get("photos"); ok {
		if g, ok := v.([]PhotoGroup); ok {
			return g
		}
	}
	posts, _, _ := s.DB.Posts(store.PostQuery{Page: 1, PerPage: 300})
	seen := map[string]bool{}
	groups := map[string][]Photo{}
	order := []string{}
	for _, p := range posts {
		urls := []string{}
		if p.Cover != "" {
			urls = append(urls, p.Cover)
		}
		res := markdown.Render(p.Content, markdown.Options{Breaks: true, Sanitize: true})
		urls = append(urls, markdown.ExtractImages(res.HTML)...)
		day := util.DateISO(p.CreatedAt)
		for _, u := range urls {
			path := strings.SplitN(strings.SplitN(u, "?", 2)[0], "#", 2)[0]
			if !strings.HasPrefix(path, "/uploads/") || seen[path] {
				continue
			}
			lower := strings.ToLower(path)
			ok := false
			for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp", ".gif", ".avif"} {
				if strings.HasSuffix(lower, ext) {
					ok = true
					break
				}
			}
			if !ok {
				continue
			}
			seen[path] = true
			if _, exists := groups[day]; !exists {
				order = append(order, day)
			}
			groups[day] = append(groups[day], Photo{URL: u, PostTitle: p.Title, PostID: p.ID, Date: day})
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(order)))
	out := make([]PhotoGroup, 0, len(order))
	for _, day := range order {
		out = append(out, PhotoGroup{Date: day, Photos: groups[day]})
	}
	s.derived.Set("photos", out, 5*time.Minute)
	return out
}
