package store

import (
	"database/sql"
	"time"
)

// User 单管理员账号。
type User struct {
	ID            int64
	Username      string
	PasswordHash  string
	TOTPSecret    string
	TOTPEnabled   bool
	RecoveryCodes string
	CreatedAt     string
	UpdatedAt     string
}

// User 返回唯一管理员。
func (db *DB) User() (*User, error) {
	row := db.sql.QueryRowContext(db.context(), `SELECT id,username,password_hash,totp_secret,totp_enabled,recovery_codes,created_at,updated_at
		FROM users ORDER BY id LIMIT 1`)
	var u User
	var totp int
	if err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.TOTPSecret, &totp, &u.RecoveryCodes, &u.CreatedAt, &u.UpdatedAt); err != nil {
		return nil, err
	}
	u.TOTPEnabled = totp == 1
	return &u, nil
}

// CreateUser 初始化管理员。
func (db *DB) CreateUser(username, hash string) error {
	now := Now()
	_, err := db.sql.ExecContext(db.context(), `INSERT INTO users(username,password_hash,created_at,updated_at) VALUES(?,?,?,?)`,
		username, hash, now, now)
	return err
}

// UpdatePassword 修改密码。
func (db *DB) UpdatePassword(hash string) error {
	_, err := db.sql.ExecContext(db.context(), `UPDATE users SET password_hash=?, updated_at=? WHERE id=(SELECT id FROM users LIMIT 1)`, hash, Now())
	return err
}

// UpdateUsername 修改用户名。
func (db *DB) UpdateUsername(name string) error {
	_, err := db.sql.ExecContext(db.context(), `UPDATE users SET username=?, updated_at=? WHERE id=(SELECT id FROM users LIMIT 1)`, name, Now())
	return err
}

// UpdateTOTP 更新双因子配置。
func (db *DB) UpdateTOTP(secret string, enabled bool, codes string) error {
	_, err := db.sql.ExecContext(db.context(), `UPDATE users SET totp_secret=?, totp_enabled=?, recovery_codes=?, updated_at=?
		WHERE id=(SELECT id FROM users LIMIT 1)`, secret, boolInt(enabled), codes, Now())
	return err
}

// LoginAttempt 登录失败状态。
type LoginAttempt struct {
	IP          string
	FailCount   int
	LastAt      float64
	LockedUntil float64
}

// LoginAttempt 查询来源 IP 的失败记录。
func (db *DB) LoginAttempt(ip string) LoginAttempt {
	row := db.sql.QueryRowContext(db.context(), `SELECT ip,fail_count,last_at,locked_until FROM login_attempts WHERE ip=?`, ip)
	var a LoginAttempt
	if err := row.Scan(&a.IP, &a.FailCount, &a.LastAt, &a.LockedUntil); err != nil {
		return LoginAttempt{IP: ip}
	}
	return a
}

// RecordLoginFail 记录失败并可能上锁。
func (db *DB) RecordLoginFail(ip string, maxFails int, lock time.Duration) LoginAttempt {
	a := db.LoginAttempt(ip)
	a.FailCount++
	a.LastAt = float64(time.Now().Unix())
	if maxFails > 0 && a.FailCount >= maxFails {
		a.LockedUntil = float64(time.Now().Add(lock).Unix())
		a.FailCount = 0
	}
	_, _ = db.sql.ExecContext(db.context(), `INSERT INTO login_attempts(ip,fail_count,last_at,locked_until) VALUES(?,?,?,?)
		ON CONFLICT(ip) DO UPDATE SET fail_count=excluded.fail_count,last_at=excluded.last_at,locked_until=excluded.locked_until`,
		a.IP, a.FailCount, a.LastAt, a.LockedUntil)
	return a
}

// ResetLoginFail 登录成功后清除。
func (db *DB) ResetLoginFail(ip string) {
	_, _ = db.sql.ExecContext(db.context(), `DELETE FROM login_attempts WHERE ip=?`, ip)
}

// Session 登录会话。
type Session struct {
	Token     string
	UserID    int64
	CSRF      string
	IP        string
	UserAgent string
	CreatedAt string
	ExpiresAt string
}

// CreateSession 建立会话。
func (db *DB) CreateSession(s *Session) error {
	_, err := db.sql.ExecContext(db.context(), `INSERT INTO sessions(token,user_id,csrf,ip,user_agent,created_at,expires_at)
		VALUES(?,?,?,?,?,?,?)`, s.Token, s.UserID, s.CSRF, s.IP, s.UserAgent, s.CreatedAt, s.ExpiresAt)
	return err
}

// Session 按 token 读取未过期会话。
func (db *DB) Session(token string) (*Session, error) {
	row := db.sql.QueryRowContext(db.context(), `SELECT token,user_id,csrf,ip,user_agent,created_at,expires_at FROM sessions
		WHERE token=? AND expires_at > ?`, token, Now())
	var s Session
	if err := row.Scan(&s.Token, &s.UserID, &s.CSRF, &s.IP, &s.UserAgent, &s.CreatedAt, &s.ExpiresAt); err != nil {
		return nil, err
	}
	return &s, nil
}

// DeleteSession 退出登录。
func (db *DB) DeleteSession(token string) {
	_, _ = db.sql.ExecContext(db.context(), `DELETE FROM sessions WHERE token=?`, token)
}

// DeleteAllSessions 吊销全部会话（改密/关双因子后强制重新登录，避免已泄露会话继续有效）。
func (db *DB) DeleteAllSessions() {
	_, _ = db.sql.ExecContext(db.context(), `DELETE FROM sessions`)
}

// CleanupSessions 清理过期会话。
func (db *DB) CleanupSessions() {
	_, _ = db.sql.ExecContext(db.context(), `DELETE FROM sessions WHERE expires_at <= ?`, Now())
}

// SaveCaptcha 保存图形验证码答案哈希。
func (db *DB) SaveCaptcha(nonce, answerHash string, expires int64) {
	_, _ = db.sql.ExecContext(db.context(), `INSERT INTO captcha_tokens(nonce,answer_hash,expires_at,created_at) VALUES(?,?,?,?)`,
		nonce, answerHash, expires, Now())
}

// ConsumeCaptcha 一次性消费验证码。
func (db *DB) ConsumeCaptcha(nonce string) (string, bool) {
	var hash string
	var used string
	var expires int64
	err := db.sql.QueryRowContext(db.context(), `SELECT answer_hash,used_at,expires_at FROM captcha_tokens WHERE nonce=?`, nonce).Scan(&hash, &used, &expires)
	if err != nil {
		return "", false
	}
	if used != "" || expires < time.Now().Unix() {
		return "", false
	}
	res, err := db.sql.ExecContext(db.context(), `UPDATE captcha_tokens SET used_at=? WHERE nonce=? AND used_at=''`, Now(), nonce)
	if err != nil {
		return "", false
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return "", false
	}
	return hash, true
}

// CleanupCaptcha 清理过期验证码。
func (db *DB) CleanupCaptcha() {
	_, _ = db.sql.ExecContext(db.context(), `DELETE FROM captcha_tokens WHERE expires_at < ?`, time.Now().Unix()-3600)
}

// HasUser 是否已初始化管理员。
func (db *DB) HasUser() bool {
	var n int
	_ = db.sql.QueryRowContext(db.context(), `SELECT COUNT(*) FROM users`).Scan(&n)
	return n > 0
}

var _ = sql.ErrNoRows
