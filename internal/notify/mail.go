package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html"
	"log"
	"mime"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/quvyn/blog/internal/setting"
	"github.com/quvyn/blog/internal/store"
	"github.com/quvyn/blog/internal/util"
)

// Mailer 邮件通知。
type Mailer struct {
	db *store.DB
}

func NewMailer(db *store.DB) *Mailer { return &Mailer{db: db} }

// Enabled 是否配置了 SMTP。
func (m *Mailer) Enabled() bool {
	cfg := m.db.Settings()
	return cfg["smtp_host"] != "" && cfg["smtp_user"] != ""
}

func (m *Mailer) siteURL() string {
	return util.SiteURL(m.db.Setting("site_url"))
}

func (m *Mailer) siteName() string {
	return util.ValueOr(m.db.Setting("site_name"), "Blog")
}

// NotifyComment 通知管理员有新评论。
func (m *Mailer) NotifyComment(c *store.Comment, p *store.Post) {
	if !m.Enabled() {
		return
	}
	cfg := m.db.Settings()
	to := strings.TrimSpace(cfg["notify_email"])
	if to == "" {
		return
	}
	subject := "新评论：" + c.Author
	target := m.siteURL()
	if p != nil {
		target = fmt.Sprintf("%s/post/%d", m.siteURL(), p.ID)
	}
	body := m.layout("收到一条新评论", fmt.Sprintf(`
		<p><strong>%s</strong> 在 <a href="%s">%s</a> 留言：</p>
		<blockquote style="margin:16px 0;padding:12px 16px;background:#f5f7fb;border-left:3px solid #4f8cff;border-radius:6px;color:#333">%s</blockquote>
		<p style="color:#888;font-size:13px">IP：%s · %s</p>`,
		html.EscapeString(c.Author), target, html.EscapeString(m.subjectTitle(p, c)), html.EscapeString(c.Content),
		html.EscapeString(c.IPText), html.EscapeString(c.UALabel)))
	_ = m.send(to, subject, body)
}

// SignUnsub 生成退订签名（HMAC-SHA256 十六进制前 32 位）。
func SignUnsub(secret string, id int64) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = fmt.Fprintf(mac, "unsub:%d", id)
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

// UnsubscribeURL 该评论的退订链接；未配置签名密钥时返回空串。
func (m *Mailer) UnsubscribeURL(id int64) string {
	secret := m.db.Setting("unsub_secret")
	if secret == "" || id <= 0 {
		return ""
	}
	return fmt.Sprintf("%s/unsubscribe?id=%d&token=%s", m.siteURL(), id, SignUnsub(secret, id))
}

// NotifyReply 通知评论者收到回复。
func (m *Mailer) NotifyReply(parent, reply *store.Comment) {
	cfg := m.db.Settings()
	if !setting.Bool(cfg, "mail_to_commenter") || parent.Email == "" || !parent.Notify {
		return
	}
	// 自己回复自己不再提醒
	if reply.Email != "" && strings.EqualFold(reply.Email, parent.Email) {
		return
	}
	if !m.Enabled() {
		return
	}
	subject := "你的评论收到了回复"
	target := m.siteURL()
	if reply.PostID > 0 {
		target = fmt.Sprintf("%s/post/%d#comment-%d", m.siteURL(), reply.PostID, reply.ID)
	}
	footer := ""
	if unsub := m.UnsubscribeURL(parent.ID); unsub != "" {
		footer = fmt.Sprintf(`<p style="margin:20px 0 0;color:#98a2b3;font-size:12px">不想再收到回复提醒？<a href="%s" style="color:#98a2b3">点此退订</a></p>`, unsub)
	}
	body := m.layout("收到一条回复", fmt.Sprintf(`
		<p>%s，你在《%s》下的评论收到了回复：</p>
		<blockquote style="margin:16px 0;padding:12px 16px;background:#f5f7fb;border-left:3px solid #4f8cff;border-radius:6px">%s</blockquote>
		<p style="margin:16px 0"><strong>%s：</strong></p>
		<p style="padding:12px 16px;background:#fafbfd;border-radius:6px">%s</p>
		<p><a href="%s" style="color:#4f8cff">查看完整对话</a></p>%s`,
		html.EscapeString(parent.Author), html.EscapeString(m.postTitle(parent.PostID)),
		html.EscapeString(util.Truncate(parent.Content, 120)), html.EscapeString(reply.Author),
		html.EscapeString(reply.Content), target, footer))
	_ = m.send(parent.Email, subject, body)
}

// NotifyLinkApply 通知管理员友链申请。
func (m *Mailer) NotifyLinkApply(l *store.Link) {
	if !m.Enabled() {
		return
	}
	to := strings.TrimSpace(m.db.Setting("notify_email"))
	if to == "" {
		return
	}
	body := m.layout("新的友链申请", fmt.Sprintf(`
		<p>站点：<a href="%s">%s</a></p>
		<p>描述：%s</p>
		<p>邮箱：%s</p>
		<p>IP：%s</p>`, html.EscapeString(l.URL), html.EscapeString(l.Name),
		html.EscapeString(l.Description), html.EscapeString(l.Email), html.EscapeString(l.IPText)))
	_ = m.send(to, "新的友链申请："+l.Name, body)
}

// SendTest 测试邮件。
func (m *Mailer) SendTest(to string) error {
	if strings.TrimSpace(to) == "" {
		to = m.db.Setting("notify_email")
	}
	if to == "" {
		return fmt.Errorf("未配置收件人")
	}
	return m.send(to, "Quvyn Blog 测试邮件", m.layout("SMTP 配置成功", "<p>如果你看到这封邮件，说明邮件通知已经可用。</p>"))
}

func (m *Mailer) subjectTitle(p *store.Post, c *store.Comment) string {
	if p != nil {
		return p.Title
	}
	if c.MomentText != "" {
		return c.MomentText
	}
	return "站点留言"
}

func (m *Mailer) postTitle(id int64) string {
	if id <= 0 {
		return "站点"
	}
	if p, err := m.db.PublicPostByID(id); err == nil {
		return p.Title
	}
	return "文章"
}

func (m *Mailer) layout(title, content string) string {
	return fmt.Sprintf(`<!DOCTYPE html><html><head><meta charset="utf-8"></head>
<body style="margin:0;padding:24px;background:#f2f5fa;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,'Helvetica Neue',Arial,'PingFang SC','Microsoft YaHei',sans-serif">
<div style="max-width:600px;margin:0 auto;background:#fff;border-radius:14px;overflow:hidden;box-shadow:0 8px 30px rgba(30,50,90,.08)">
<div style="padding:22px 28px;background:linear-gradient(135deg,#4f8cff,#7aa8ff);color:#fff">
<h2 style="margin:0;font-size:19px;font-weight:600">%s</h2>
<p style="margin:6px 0 0;opacity:.9;font-size:13px">%s</p></div>
<div style="padding:24px 28px;color:#334;font-size:14px;line-height:1.8">%s</div>
<div style="padding:16px 28px;border-top:1px solid #eef1f7;color:#98a2b3;font-size:12px">此邮件由 %s 自动发送，请勿直接回复。</div>
</div></body></html>`, html.EscapeString(title), html.EscapeString(m.siteName()), content, html.EscapeString(m.siteName()))
}

func (m *Mailer) send(to, subject, body string) error {
	cfg := m.db.Settings()
	host := cfg["smtp_host"]
	port := 465
	if p, err := strconv.Atoi(cfg["smtp_port"]); err == nil && p > 0 {
		port = p
	}
	user := cfg["smtp_user"]
	pass := cfg["smtp_pass"]
	senderName := util.ValueOr(cfg["smtp_sender_name"], m.siteName())
	from := user
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	timeout := 10 * time.Second
	if t, err := strconv.Atoi(cfg["smtp_timeout"]); err == nil && t > 0 {
		timeout = time.Duration(t) * time.Second
	}
	var client *smtp.Client
	var err error
	tlsMode := util.ValueOr(cfg["smtp_tls"], "ssl")
	dialer := &net.Dialer{Timeout: timeout}
	if tlsMode == "ssl" {
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: &tls.Config{ServerName: host}}
		conn, dialErr := tlsDialer.DialContext(context.Background(), "tcp", addr)
		if dialErr != nil {
			return dialErr
		}
		client, err = smtp.NewClient(conn, host)
	} else {
		conn, dialErr := dialer.DialContext(context.Background(), "tcp", addr)
		if dialErr != nil {
			return dialErr
		}
		client, err = smtp.NewClient(conn, host)
		if err == nil && tlsMode == "starttls" {
			if ok, _ := client.Extension("STARTTLS"); ok {
				err = client.StartTLS(&tls.Config{ServerName: host})
			}
		}
	}
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	if user != "" {
		auth := smtp.PlainAuth("", user, pass, host)
		if err := client.Auth(auth); err != nil {
			return err
		}
	}
	if err := client.Mail(from); err != nil {
		return err
	}
	recipients := strings.Split(to, ",")
	for _, r := range recipients {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if err := client.Rcpt(r); err != nil {
			return err
		}
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("From: " + mime.BEncoding.Encode("UTF-8", senderName) + " <" + from + ">\r\n")
	b.WriteString("To: " + to + "\r\n")
	b.WriteString("Subject: " + mime.BEncoding.Encode("UTF-8", subject) + "\r\n")
	b.WriteString("Date: " + time.Now().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/html; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
	b.WriteString(base64.StdEncoding.EncodeToString([]byte(body)))
	if _, err := w.Write([]byte(b.String())); err != nil {
		_ = w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	if err := client.Quit(); err != nil {
		log.Printf("mail quit: %v", err)
	}
	return nil
}
