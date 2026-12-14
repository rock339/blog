package setting

import "github.com/quvyn/blog/internal/util"

// Option 下拉选项。
type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Field 设置项元数据（后台表单由它驱动）。
type Field struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Group   string   `json:"group"`
	Type    string   `json:"type"`
	Default string   `json:"default"`
	Help    string   `json:"help,omitempty"`
	Options []Option `json:"options,omitempty"`
	Wide    bool     `json:"wide,omitempty"`
}

// Group 设置分组。
type Group struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Icon  string `json:"icon"`
	Intro string `json:"intro"`
}

// Groups 分组顺序。
var Groups = []Group{
	{"site", "站点信息", "globe", "站点名称、作者信息与页脚"},
	{"content", "内容", "file-text", "首页、文章与 RSS"},
	{"appearance", "外观与导航", "palette", "配色、侧栏与导航"},
	{"community", "互动", "message-circle", "评论、友链与瞬间"},
	{"about", "关于与项目", "user", "关于页内容与项目展示"},
	{"notify", "通知", "bell", "邮件与 Bark 推送"},
	{"system", "系统", "shield", "安全、上传、AI、对象存储与缓存"},
}

func txt(key, label, group, def string, help ...string) Field {
	f := Field{Key: key, Label: label, Group: group, Type: "text", Default: def}
	if len(help) > 0 {
		f.Help = help[0]
	}
	return f
}
func area(key, label, group, def, help string) Field {
	return Field{Key: key, Label: label, Group: group, Type: "textarea", Default: def, Help: help, Wide: true}
}
func num(key, label, group, def, help string) Field {
	return Field{Key: key, Label: label, Group: group, Type: "number", Default: def, Help: help}
}
func boolean(key, label, group, def string) Field {
	return Field{Key: key, Label: label, Group: group, Type: "bool", Default: def}
}
func sel(key, label, group, def string, opts []Option) Field {
	return Field{Key: key, Label: label, Group: group, Type: "select", Default: def, Options: opts}
}
func jsonField(key, label, group, def, help string) Field {
	return Field{Key: key, Label: label, Group: group, Type: "json", Default: def, Help: help, Wide: true}
}
func secret(key, label, group, def, help string) Field {
	return Field{Key: key, Label: label, Group: group, Type: "password", Default: def, Help: help}
}

// Fields 全部设置项。
var Fields = []Field{
	// 站点
	txt("site_name", "站点名称", "site", "Quvyn"),
	txt("site_subtitle", "站点副标题", "site", "Go · Code · Life"),
	txt("site_description", "站点描述", "site", "一个用 Go 重写并重新设计的独立博客。"),
	txt("site_url", "站点地址", "site", "http://localhost:8090"),
	txt("site_author", "站长昵称", "site", "Quvyn"),
	txt("site_bio", "站长简介", "site", "写代码，也写生活。"),
	txt("site_avatar", "站长头像 URL", "site", ""),
	txt("site_email", "联系邮箱", "site", ""),
	txt("site_github", "GitHub 主页", "site", ""),
	txt("site_birthday", "建站日期", "site", "2024-01-01"),
	txt("site_icp", "ICP 备案号", "site", ""),
	txt("footer_text", "页脚自定义文案", "site", "Powered by Go · SQLite · Vue"),

	// 首页
	txt("home_banner_image", "首屏背景图", "content", "", "留空使用内置壁纸；填写后全站首屏固定使用该图"),
	txt("home_banner_title", "首屏标题", "content", ""),
	txt("home_banner_subtitle", "首屏副标题", "content", "愿你在这里找到有用的东西"),
	area("home_typewriter_text", "打字机文案（一行一条）", "content", "写代码，也写生活\n记录每一次踩坑与重构", ""),
	area("home_quotes", "首页一言（一行一条，文本|出处）", "content", "保持热爱，奔赴山海|佚名\n代码是写给人看的，只是偶尔让机器执行|Donald Knuth", "留空使用内置文案"),
	sel("home_layout", "首页列表布局", "content", "list", []Option{{"list", "单列列表"}, {"grid", "卡片网格"}, {"mixed", "首篇大卡 + 网格"}}),

	// 文章
	sel("post_layout", "文章页侧栏位置", "content", "right", []Option{{"right", "右侧栏"}, {"left", "左侧栏"}, {"none", "不显示侧栏"}}),
	num("posts_per_page", "文章列表每页条数", "content", "12", ""),
	num("excerpt_length", "摘要截断字数", "content", "120", ""),
	num("post_outdated_days", "文章过期提醒（天）", "content", "180", "0 关闭"),
	txt("post_default_cover", "默认封面图", "content", ""),

	// 外观
	sel("theme_preset", "主题预设", "appearance", "custom", []Option{{"custom", "自定义（使用下方参数）"}, {"simple", "简约 · 纯白卡片"}, {"glass", "玻璃拟态 · 半透明"}, {"reading", "沉浸阅读 · 大字号"}, {"dark", "暗夜 · 深色优先"}}),
	txt("theme_accent", "主题强调色", "appearance", "#1688f8"),
	sel("theme_mode", "默认配色模式", "appearance", "auto", []Option{{"auto", "跟随系统"}, {"light", "浅色"}, {"dark", "深色"}}),
	num("theme_radius", "卡片圆角（px）", "appearance", "8", ""),
	boolean("aside_enable", "启用侧栏", "appearance", "1"),
	area("aside_notice_text", "侧栏公告", "appearance", "欢迎来到本站，评论请遵守社区规范。", ""),
	area("theme_custom_css", "自定义 CSS", "appearance", "", "会追加到全站样式末尾"),

	// 导航
	jsonField("nav_custom", "自定义导航项", "appearance", "[]", `可视化编辑：名称、链接、图标与新窗口打开，可调整顺序`),

	// 评论
	boolean("comments_enabled", "启用评论", "community", "1"),
	boolean("comment_moderation", "新评论需要审核", "community", "0"),
	boolean("comment_captcha", "评论图形验证码", "community", "0"),
	num("comments_per_page", "前台每页评论数", "community", "20", ""),
	boolean("sensitive_filter_enabled", "启用敏感词过滤", "community", "1"),
	area("sensitive_words", "敏感词（一行一个）", "community", "", "命中后评论转人工审核"),

	// 上传
	num("upload_max_size", "单文件大小上限（MB）", "system", "20", ""),

	// 邮件
	txt("smtp_host", "SMTP 服务器", "notify", ""),
	num("smtp_port", "SMTP 端口", "notify", "465", ""),
	txt("smtp_sender_name", "发件人名称", "notify", ""),
	txt("smtp_user", "SMTP 账号", "notify", ""),
	secret("smtp_pass", "SMTP 密码", "notify", "", ""),
	sel("smtp_tls", "加密方式", "notify", "ssl", []Option{{"ssl", "SSL"}, {"starttls", "STARTTLS"}, {"none", "不加密"}}),
	txt("notify_email", "通知收件人", "notify", "", "多个邮箱用逗号分隔"),

	// 安全
	txt("admin_path", "后台入口路径", "system", "admin", "修改后需要重启服务"),
	boolean("login_captcha", "登录图形验证码", "system", "1"),
	num("session_days", "登录会话有效期（天）", "system", "7", ""),

	// RSS 与 Atom
	sel("feed_mode", "输出内容", "content", "summary", []Option{{"summary", "摘要"}, {"full", "全文"}}),
	num("feed_items", "输出条数", "content", "20", "1 - 50 条"),

	// 关于
	area("about_intro", "关于页简介", "about", "这里是关于页简介，可在后台修改。", ""),
	txt("about_now", "正在做什么", "about", "在写 Go，也在写生活。", "显示在关于页的「现在」卡片"),
	area("about_content", "关于页正文（Markdown）", "about", "", ""),
	area("privacy_content", "隐私政策内容（Markdown）", "about", `# 隐私政策

本站是一个个人博客，重视你的隐私。本页说明本站会收集哪些信息以及如何使用。

## 收集的信息

- 评论：昵称、邮箱、网站地址与 IP 归属地，用于展示评论与防止滥用。
- 友链申请：站长昵称、站点名称、站点地址、头像、简介与邮箱，用于审核与展示友链。
- 访问日志：服务器会记录必要的访问日志，用于安全防护与故障排查。

## 信息的使用

- 邮箱仅用于评论回复通知或友链沟通，不会公开或出售。
- IP 归属地仅用于展示评论来源，不用于追踪个人。

## 第三方服务

本站可能使用对象存储、邮件推送等第三方服务，仅传输完成功能所必需的数据。

## 你的权利

如需查询或删除你的评论、友链信息，可通过关于页提供的邮箱联系站长。`, "支持 Markdown，留空则使用默认内容"),

	// 项目
	txt("github_username", "GitHub 用户名", "about", ""),
	secret("github_token", "GitHub Token", "about", "", "用于提高 API 限额"),
	sel("project_layout", "项目列表布局", "about", "grid", []Option{{"grid", "网格"}, {"list", "列表"}}),

	// 友链
	boolean("links_apply_enable", "开放友链申请", "community", "1"),

	// 瞬间
	boolean("moments_enable", "启用瞬间", "community", "1"),

	// AI
	boolean("ai_enabled", "启用 AI 助手", "system", "0"),
	jsonField("ai_providers", "模型列表", "system", "[]",
		`JSON 数组：[{"id":"openai","name":"OpenAI","base_url":"https://api.openai.com/v1","api_key":"sk-...","model":"gpt-4o-mini"}]`),
	txt("ai_active", "当前模型 ID", "system", ""),
	boolean("ai_comment_moderation", "AI 评论审核", "system", "0"),
	boolean("ai_comment_reply", "AI 自动回复", "system", "0"),

	// OSS
	boolean("oss_enabled", "启用对象存储", "system", "0"),
	txt("oss_endpoint", "Endpoint", "system", "", "例如 https://s3.example.com"),
	txt("oss_region", "Region", "system", "us-east-1"),
	txt("oss_bucket", "Bucket", "system", ""),
	txt("oss_access_key", "Access Key", "system", ""),
	secret("oss_secret_key", "Secret Key", "system", "", ""),
	txt("oss_path_prefix", "对象前缀", "system", "uploads/"),
	txt("oss_public_url", "公开访问域名", "system", "", "留空使用 Endpoint/Bucket"),
	boolean("oss_path_style", "Path Style 访问", "system", "1"),

	// Bark
	boolean("bark_enabled", "启用 Bark 推送", "notify", "0"),
	jsonField("bark_devices", "接收设备", "notify", "[]",
		`JSON 数组：[{"name":"iPhone","server_url":"https://api.day.app","device_key":"你的Key"}]`),
	boolean("bark_event_new_comment", "推送：新评论", "notify", "1"),
	boolean("bark_event_new_reply", "推送：新回复", "notify", "1"),
	boolean("bark_event_pending_comment", "推送：评论待审核", "notify", "1"),
	boolean("bark_event_pending_reply", "推送：回复待审核", "notify", "1"),
	boolean("bark_event_login", "推送：账号登录", "notify", "1"),
	boolean("bark_event_login_fail", "推送：登录失败", "notify", "1"),
	boolean("bark_event_post_published", "推送：文章发布", "notify", "0"),
	boolean("bark_event_post_removed", "推送：文章删除", "notify", "0"),
	boolean("bark_event_visibility_change", "推送：文章可见性变化", "notify", "0"),
	boolean("bark_event_link_apply", "推送：友链申请", "notify", "0"),

	// 页面静态缓存
	boolean("cache_enabled", "启用页面缓存", "system", "1"),
	num("cache_ttl", "页面缓存有效期（秒）", "system", "300", "首页、文章、列表与 Feed 共用"),
}

// hiddenFields 不再开放配置、由代码按默认值读取的设置项。
var hiddenFields = []Field{
	// 站点与页面
	txt("site_keywords", "站点关键词", "site", "博客,Go,编程,生活"),
	txt("site_moe_icp", "萌国 ICP 备案号", "site", ""),
	txt("site_police", "公安备案号", "site", ""),
	boolean("footer_since", "页脚显示建站年份", "site", "1"),
	area("stats_code", "统计代码", "site", "", ""),

	// 外观与导航
	txt("theme_font", "正文字体栈", "appearance", ""),
	num("theme_content_width", "内容区最大宽度", "appearance", "1200", ""),
	boolean("page_transition", "页面过渡动效", "appearance", "1"),
	boolean("loading_enable", "加载动画", "appearance", "1"),
	boolean("external_link_confirm", "站外链接确认", "appearance", "1"),
	boolean("back_to_top", "回到顶部", "appearance", "1"),
	boolean("theme_glass", "导航玻璃拟态", "appearance", "1"),
	area("theme_preconnect", "预连接域名", "appearance", "", ""),

	// 评论与上传
	boolean("comment_private", "允许私密评论", "community", "1"),
	boolean("comment_image_upload", "允许评论带图", "community", "1"),
	num("comment_cooldown", "评论冷却（秒）", "community", "20", ""),
	num("comment_max_length", "评论最大字数", "community", "2000", ""),
	boolean("comment_ip_location", "显示 IP 归属地", "community", "1"),
	boolean("watermark_enabled", "图片水印", "system", "0"),
	txt("watermark_text", "水印文字", "system", ""),

	// 通知与安全
	num("smtp_timeout", "SMTP 发送超时", "notify", "10", ""),
	boolean("mail_on_comment", "新评论邮件通知", "notify", "1"),
	boolean("mail_on_reply", "回复邮件通知", "notify", "1"),
	boolean("mail_on_link", "友链申请邮件通知", "notify", "1"),
	boolean("mail_to_commenter", "给评论者发送回复通知", "notify", "1"),
	boolean("force_https", "强制 HTTPS", "system", "0"),
	boolean("security_headers", "安全响应头", "system", "1"),
	boolean("csp_enable", "CSP 内容安全策略", "system", "1"),
	num("login_max_fails", "登录失败上限", "system", "5", ""),
	num("login_lock_minutes", "锁定时长（分钟）", "system", "5", ""),
	jsonField("about_skills", "技能", "about", `[{"name":"Go","level":90},{"name":"Vue","level":82},{"name":"SQLite","level":85}]`, ""),
	boolean("timeline_enable", "关于页显示时间线", "about", "1"),
	num("project_sync_hours", "GitHub 自动同步间隔", "about", "24", ""),
	num("links_hour_limit", "每 IP 每小时申请上限", "community", "3", ""),
	num("moments_per_page", "瞬间每页条数", "community", "10", ""),
	boolean("moments_likes", "瞬间点赞", "community", "1"),
	boolean("moments_comment", "瞬间评论", "community", "1"),

	// AI
	num("ai_temperature", "温度", "system", "0.4", ""),
	num("ai_max_tokens", "最大输出 tokens", "system", "2048", ""),
	num("ai_timeout", "请求超时（秒）", "system", "60", ""),
	area("ai_system_prompt", "系统提示词", "system", "你是这个博客的 AI 助手，只能用简体中文回复。", ""),
	txt("ai_name", "AI 显示昵称", "system", "AI 助手"),
	txt("ai_avatar", "AI 头像 URL", "system", ""),
	boolean("ai_comment_auto_approve", "AI 通过即发布", "system", "0"),
	sel("ai_reply_mode", "回复策略", "system", "random", nil),
	num("ai_reply_rate", "随机回复比例", "system", "30", ""),
	num("ai_daily_limit", "每日调用上限", "system", "300", ""),
	boolean("ai_tool_write", "允许 AI 执行写操作", "system", "1"),

	// 缓存
	boolean("cache_disk", "磁盘持久化缓存", "system", "1"),
}

// HiddenDefaults 已下线后台显示、但运行时仍需默认值的设置项。
func HiddenDefaults() map[string]string {
	m := make(map[string]string, len(hiddenFields))
	for _, f := range hiddenFields {
		m[f.Key] = f.Default
	}
	return m
}

// Defaults 默认值映射。
func Defaults() map[string]string {
	m := make(map[string]string, len(Fields))
	for _, f := range Fields {
		m[f.Key] = f.Default
	}
	return m
}

// FieldByKey 查找设置项。
func FieldByKey(key string) (Field, bool) {
	for _, f := range Fields {
		if f.Key == key {
			return f, true
		}
	}
	return Field{}, false
}

// Bool 解析布尔设置。
func Bool(m map[string]string, key string) bool {
	v := m[key]
	return v == "1" || v == "true" || v == "on"
}

// Int 解析整数设置。
func Int(m map[string]string, key string, def int) int {
	return util.ParseNonNeg(m[key], def, 0)
}
