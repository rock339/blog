package auth

import (
	"strings"
	"testing"
	"time"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("secret123")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "pbkdf2_sha256$") {
		t.Fatalf("unexpected hash format: %q", hash)
	}
	if !VerifyPassword(hash, "secret123") {
		t.Fatal("正确密码校验失败")
	}
	if VerifyPassword(hash, "wrong-password") {
		t.Fatal("错误密码不应通过")
	}
	if VerifyPassword("bad-format", "secret123") {
		t.Fatal("非法哈希不应通过")
	}
}

func TestRecoveryCodes(t *testing.T) {
	plain, encoded := GenerateRecoveryCodes(3)
	if len(plain) != 3 || RecoveryCodeCount(encoded) != 3 {
		t.Fatalf("生成恢复码数量异常: %d / %d", len(plain), RecoveryCodeCount(encoded))
	}
	next, ok := UseRecoveryCode(encoded, plain[0])
	if !ok || RecoveryCodeCount(next) != 2 {
		t.Fatalf("恢复码应被消耗: ok=%v left=%d", ok, RecoveryCodeCount(next))
	}
	if _, ok := UseRecoveryCode(next, plain[0]); ok {
		t.Fatal("恢复码不应可重复使用")
	}
}

func TestTOTP(t *testing.T) {
	secret := NewTOTPSecret()
	code, err := TOTPCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyTOTP(secret, code) {
		t.Fatal("当前时间片 TOTP 校验失败")
	}
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	if VerifyTOTP(secret, wrong) {
		t.Fatal("错误 TOTP 不应通过")
	}
}

func TestCaptcha(t *testing.T) {
	cap, err := NewCaptcha()
	if err != nil {
		t.Fatal(err)
	}
	if cap.Nonce == "" || cap.Answer == "" || len(cap.PNG) == 0 {
		t.Fatalf("验证码字段不完整: %+v", cap)
	}
	if AnswerHash(cap.Nonce, cap.Answer) == AnswerHash(cap.Nonce, cap.Answer+"1") {
		t.Fatal("答案哈希应随答案变化")
	}
}
