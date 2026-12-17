package web

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/quvyn/blog/internal/auth"
	"github.com/quvyn/blog/internal/setting"
	"github.com/quvyn/blog/internal/store"
	"github.com/quvyn/blog/internal/util"
)

// adminCaptcha 后台登录验证码。
func (s *Server) adminCaptcha(w http.ResponseWriter, r *http.Request) {
	if !s.db(r).RateAllow("adm_captcha", clientIP(r), 20, time.Minute) {
		failJSON(w, http.StatusTooManyRequests, "请求太频繁")
		return
	}
	cap, err := auth.NewCaptcha()
	if err != nil {
		failJSON(w, http.StatusInternalServerError, "验证码生成失败")
		return
	}
	s.db(r).SaveCaptcha(cap.Nonce, auth.AnswerHash(cap.Nonce, cap.Answer), time.Now().Add(5*time.Minute).Unix())
	okJSON(w, map[string]any{
		"nonce": cap.Nonce,
		"image": "data:image/png;base64," + base64.StdEncoding.EncodeToString(cap.PNG),
	})
}

type loginInput struct {
	Username      string `json:"username"`
	Password      string `json:"password"`
	Code          string `json:"code"`
	CaptchaNonce  string `json:"captcha_nonce"`
	CaptchaAnswer string `json:"captcha_answer"`
}

// adminLogin 登录。
func (s *Server) adminLogin(w http.ResponseWriter, r *http.Request) {
	// 登录前做来源校验（携带 Origin 时），防止跨站触发登录/锁定受害者 IP
	if !sameOrigin(r) {
		failJSON(w, http.StatusForbidden, "来源校验失败")
		return
	}
	cfg := s.cfg(r)
	ip := clientIP(r)
	attempt := s.db(r).LoginAttempt(ip)
	now := float64(time.Now().Unix())
	if attempt.LockedUntil > now {
		wait := int(attempt.LockedUntil - now)
		failJSON(w, http.StatusTooManyRequests, fmt.Sprintf("尝试次数过多，请 %d 秒后再试", wait))
		return
	}
	var in loginInput
	if err := readJSON(r, &in); err != nil {
		failJSON(w, http.StatusBadRequest, "参数格式错误")
		return
	}
	if setting.Bool(cfg, "login_captcha") {
		hash, ok := s.db(r).ConsumeCaptcha(in.CaptchaNonce)
		if !ok || !constantTimeEq(hash, auth.AnswerHash(in.CaptchaNonce, in.CaptchaAnswer)) {
			failJSON(w, http.StatusBadRequest, "验证码不正确或已过期")
			return
		}
	}
	user, err := s.db(r).User()
	if err != nil {
		failJSON(w, http.StatusInternalServerError, "管理员账号未初始化")
		return
	}
	if !constantTimeEq(strings.TrimSpace(in.Username), user.Username) || !auth.VerifyPassword(user.PasswordHash, in.Password) {
		maxFails := setting.Int(cfg, "login_max_fails", 5)
		lockMin := setting.Int(cfg, "login_lock_minutes", 5)
		s.db(r).RecordLoginFail(ip, maxFails, time.Duration(lockMin)*time.Minute)
		s.db(r).AddAudit("system", "login_fail", "user", user.ID, "登录失败", ip)
		s.Bark.NotifyEvent("login_fail", "登录失败", fmt.Sprintf("IP %s 尝试登录后台，用户名：%s", ip, in.Username), "", 0)
		failJSON(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	recoveryUsed := false
	if user.TOTPEnabled {
		if strings.TrimSpace(in.Code) == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "need_totp": true, "error": "请输入动态验证码"})
			return
		}
		if strings.Contains(in.Code, "-") {
			updated, ok := auth.UseRecoveryCode(user.RecoveryCodes, in.Code)
			if !ok {
				failJSON(w, http.StatusUnauthorized, "恢复码无效")
				return
			}
			_ = s.db(r).UpdateTOTP(user.TOTPSecret, true, updated)
			recoveryUsed = true
		} else if !auth.VerifyTOTP(user.TOTPSecret, in.Code) {
			maxFails := setting.Int(cfg, "login_max_fails", 5)
			lockMin := setting.Int(cfg, "login_lock_minutes", 5)
			s.db(r).RecordLoginFail(ip, maxFails, time.Duration(lockMin)*time.Minute)
			failJSON(w, http.StatusUnauthorized, "动态验证码不正确")
			return
		}
	}
	token := auth.RandomToken(32)
	csrf := auth.RandomToken(16)
	days := setting.Int(cfg, "session_days", 7)
	if days <= 0 {
		days = 7
	}
	sess := &store.Session{
		Token: util.HashString(token), UserID: user.ID, CSRF: csrf, IP: ip, UserAgent: r.UserAgent(),
		CreatedAt: store.Now(), ExpiresAt: time.Now().AddDate(0, 0, days).Format("2006-01-02 15:04:05"),
	}
	if err := s.db(r).CreateSession(sess); err != nil {
		failJSON(w, http.StatusInternalServerError, "会话创建失败")
		return
	}
	s.db(r).ResetLoginFail(ip)
	s.setSessionCookie(w, r, token, days)
	s.db(r).AddAudit(user.Username, "login", "user", user.ID, "登录成功", ip)
	s.Bark.NotifyEvent("login", "后台登录", fmt.Sprintf("IP %s 登录成功", ip), "", 0)
	okJSON(w, map[string]any{
		"csrf": csrf, "username": user.Username,
		"recovery_used": recoveryUsed, "recovery_left": auth.RecoveryCodeCount(user.RecoveryCodes),
	})
}

// adminLogout 退出。
func (s *Server) adminLogout(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		failJSON(w, http.StatusForbidden, "来源校验失败")
		return
	}
	// 有效会话下必须携带 CSRF Token，防止跨站页面强制登出。
	if sess := s.currentSession(r); sess != nil {
		token := r.Header.Get("X-CSRF-Token")
		if token == "" || !constantTimeEq(token, sess.CSRF) {
			failJSON(w, http.StatusForbidden, "CSRF 校验失败")
			return
		}
	}
	if c, err := r.Cookie(cookieSession); err == nil {
		s.db(r).DeleteSession(util.HashString(c.Value))
	}
	s.clearSessionCookie(w, r)
	okJSON(w, nil)
}

// adminSession 会话信息。
func (s *Server) adminSession(w http.ResponseWriter, r *http.Request) {
	sess := s.currentSession(r)
	if sess == nil {
		okJSON(w, map[string]any{"authenticated": false, "site": s.siteInfoFrom(s.cfg(r)).Name})
		return
	}
	user, err := s.db(r).User()
	if err != nil {
		okJSON(w, map[string]any{"authenticated": false})
		return
	}
	okJSON(w, map[string]any{
		"authenticated": true,
		"username":      user.Username,
		"csrf":          sess.CSRF,
		"totp_enabled":  user.TOTPEnabled,
		"recovery_left": auth.RecoveryCodeCount(user.RecoveryCodes),
		"site":          s.siteInfoFrom(s.cfg(r)).Name,
		"version":       s.Version,
	})
}

// adminDashboard 仪表盘。
func (s *Server) adminDashboard(w http.ResponseWriter, r *http.Request) {
	stats := s.db(r).Stats()
	cs := s.db(r).CommentStats()
	recent, _ := s.db(r).AdminComments(store.AdminCommentQuery{Page: 1, PerPage: 6})
	posts, _, _ := s.db(r).AdminPosts(store.PostQuery{Page: 1, PerPage: 5})
	audits, _ := s.db(r).Audits(store.AuditQuery{Page: 1, PerPage: 8})
	var dbSize int64
	if fi, err := statFile(s.db(r).Path); err == nil {
		dbSize = fi
	}
	files, cacheSize := s.cache.Stats()
	okJSON(w, map[string]any{
		"stats":        stats,
		"comments":     cs,
		"recent":       recent,
		"recent_posts": posts,
		"audits":       audits,
		"db_size":      dbSize,
		"cache_files":  files,
		"cache_size":   cacheSize,
		"go_version":   runtime.Version(),
		"bark_enabled": setting.Bool(s.cfg(r), "bark_enabled"),
		"ai_enabled":   setting.Bool(s.cfg(r), "ai_enabled"),
		"pages_count":  stats.Posts,
	})
}

func statFile(path string) (int64, error) {
	fi, err := stat(path)
	if err != nil {
		return 0, err
	}
	return fi, nil
}

// adminSecurity 安全设置概览。
func (s *Server) adminSecurity(w http.ResponseWriter, r *http.Request) {
	user, err := s.db(r).User()
	if err != nil {
		failJSON(w, http.StatusInternalServerError, "账号读取失败")
		return
	}
	okJSON(w, map[string]any{
		"username":      user.Username,
		"totp_enabled":  user.TOTPEnabled,
		"recovery_left": auth.RecoveryCodeCount(user.RecoveryCodes),
		"admin_path":    s.AdminPath,
	})
}

// adminPassword 修改密码。
func (s *Server) adminPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if !body(w, r, &in) {
		return
	}
	user, _ := s.db(r).User()
	if user == nil || !auth.VerifyPassword(user.PasswordHash, in.Current) {
		failJSON(w, http.StatusBadRequest, "当前密码不正确")
		return
	}
	if len(in.New) < 8 {
		failJSON(w, http.StatusBadRequest, "新密码至少 8 位")
		return
	}
	hash, err := auth.HashPassword(in.New)
	if err != nil {
		failJSON(w, http.StatusInternalServerError, "密码加密失败")
		return
	}
	if err := s.db(r).UpdatePassword(hash); err != nil {
		failJSON(w, http.StatusInternalServerError, "保存失败")
		return
	}
	// 改密后吊销全部会话，防止已泄露的会话继续生效
	s.db(r).DeleteAllSessions()
	s.clearSessionCookie(w, r)
	s.db(r).AddAudit(user.Username, "password_change", "user", user.ID, "修改密码", clientIP(r))
	okJSON(w, map[string]any{"message": "密码已更新，请重新登录"})
}

// adminUsername 修改用户名。
func (s *Server) adminUsername(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !body(w, r, &in) {
		return
	}
	user, _ := s.db(r).User()
	if user == nil || !auth.VerifyPassword(user.PasswordHash, in.Password) {
		failJSON(w, http.StatusBadRequest, "密码不正确")
		return
	}
	name := strings.TrimSpace(in.Username)
	if len([]rune(name)) < 2 || len([]rune(name)) > 32 {
		failJSON(w, http.StatusBadRequest, "用户名长度需为 2-32 字")
		return
	}
	if err := s.db(r).UpdateUsername(name); err != nil {
		failJSON(w, http.StatusInternalServerError, "保存失败")
		return
	}
	s.db(r).AddAudit(name, "username_change", "user", user.ID, "修改用户名", clientIP(r))
	okJSON(w, map[string]any{"message": "用户名已更新"})
}

// adminTOTPSetup 生成 TOTP 密钥。
func (s *Server) adminTOTPSetup(w http.ResponseWriter, r *http.Request) {
	user, _ := s.db(r).User()
	if user == nil {
		failJSON(w, http.StatusInternalServerError, "账号异常")
		return
	}
	secret := auth.NewTOTPSecret()
	uri := auth.TOTPURI(secret, user.Username, s.siteInfoFrom(s.cfg(r)).Name)
	okJSON(w, map[string]any{"secret": secret, "uri": uri, "account": user.Username})
}

// adminTOTPEnable 启用双因子。
func (s *Server) adminTOTPEnable(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Secret string `json:"secret"`
		Code   string `json:"code"`
	}
	if !body(w, r, &in) {
		return
	}
	if !auth.VerifyTOTP(in.Secret, in.Code) {
		failJSON(w, http.StatusBadRequest, "动态验证码不正确")
		return
	}
	codes, hashed := auth.GenerateRecoveryCodes(8)
	if err := s.db(r).UpdateTOTP(in.Secret, true, hashed); err != nil {
		failJSON(w, http.StatusInternalServerError, "保存失败")
		return
	}
	user, _ := s.db(r).User()
	if user != nil {
		s.db(r).AddAudit(user.Username, "totp_enable", "user", user.ID, "启用双因子", clientIP(r))
	}
	okJSON(w, map[string]any{"recovery_codes": codes, "message": "双因子已启用"})
}

// adminTOTPDisable 关闭双因子。
func (s *Server) adminTOTPDisable(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if !body(w, r, &in) {
		return
	}
	user, _ := s.db(r).User()
	if user == nil || !auth.VerifyPassword(user.PasswordHash, in.Password) {
		failJSON(w, http.StatusBadRequest, "密码不正确")
		return
	}
	if err := s.db(r).UpdateTOTP("", false, "[]"); err != nil {
		failJSON(w, http.StatusInternalServerError, "保存失败")
		return
	}
	// 关闭双因子后吊销全部会话，强制重新登录
	s.db(r).DeleteAllSessions()
	s.clearSessionCookie(w, r)
	s.db(r).AddAudit(user.Username, "totp_disable", "user", user.ID, "关闭双因子", clientIP(r))
	okJSON(w, map[string]any{"message": "双因子已关闭，请重新登录"})
}

// adminRecovery 重新生成恢复码。
func (s *Server) adminRecovery(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if !body(w, r, &in) {
		return
	}
	user, _ := s.db(r).User()
	if user == nil || !auth.VerifyPassword(user.PasswordHash, in.Password) {
		failJSON(w, http.StatusBadRequest, "密码不正确")
		return
	}
	codes, hashed := auth.GenerateRecoveryCodes(8)
	if err := s.db(r).UpdateTOTP(user.TOTPSecret, user.TOTPEnabled, hashed); err != nil {
		failJSON(w, http.StatusInternalServerError, "保存失败")
		return
	}
	s.db(r).AddAudit(user.Username, "recovery_regenerate", "user", user.ID, "重新生成恢复码", clientIP(r))
	okJSON(w, map[string]any{"recovery_codes": codes})
}

// adminPreview Markdown 预览。
func (s *Server) adminPreview(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Content string `json:"content"`
	}
	if !body(w, r, &in) {
		return
	}
	res := s.renderMarkdown(in.Content)
	okJSON(w, map[string]any{"html": res.HTML})
}

// adminCacheStats 缓存统计。
func (s *Server) adminCacheStats(w http.ResponseWriter, r *http.Request) {
	files, size := s.cache.Stats()
	okJSON(w, map[string]any{"files": files, "size": size, "enabled": s.cache.Enabled()})
}

// adminCacheClear 清空缓存。
func (s *Server) adminCacheClear(w http.ResponseWriter, r *http.Request) {
	s.PurgeCache()
	okJSON(w, map[string]any{"message": "缓存已清空"})
}

// adminBarkTest Bark 测试推送。
func (s *Server) adminBarkTest(w http.ResponseWriter, r *http.Request) {
	result := s.Bark.Test()
	if result.OK {
		okJSON(w, map[string]any{"message": result.Message, "details": result.Details})
		return
	}
	failJSON(w, http.StatusBadGateway, result.Message)
}

// adminOSSTest 对象存储连通性测试。
func (s *Server) adminOSSTest(w http.ResponseWriter, r *http.Request) {
	if err := s.OSS.Test(); err != nil {
		failJSON(w, http.StatusBadGateway, err.Error())
		return
	}
	okJSON(w, map[string]any{"message": "对象存储连接正常"})
}

// adminOSSMigrate 迁移历史文件到对象存储。
func (s *Server) adminOSSMigrate(w http.ResponseWriter, r *http.Request) {
	count, err := s.OSS.Migrate()
	if err != nil {
		failJSON(w, http.StatusBadGateway, err.Error())
		return
	}
	okJSON(w, map[string]any{"message": fmt.Sprintf("已迁移 %d 个文件", count), "count": count})
}

// adminMailTest 发送测试邮件。
func (s *Server) adminMailTest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		To string `json:"to"`
	}
	_ = readJSON(r, &in)
	if err := s.Mail.SendTest(in.To); err != nil {
		failJSON(w, http.StatusBadGateway, err.Error())
		return
	}
	okJSON(w, map[string]any{"message": "测试邮件已发送"})
}
