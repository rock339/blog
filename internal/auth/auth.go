package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math/big"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/pbkdf2"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

const pbkdfRounds = 210000

// HashPassword PBKDF2-SHA256 密码哈希。
func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := pbkdf2.Key([]byte(password), salt, pbkdfRounds, 32, sha256.New)
	return fmt.Sprintf("pbkdf2_sha256$%d$%s$%s", pbkdfRounds,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword 校验密码。
func VerifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2_sha256" {
		return false
	}
	rounds, err := strconv.Atoi(parts[1])
	if err != nil || rounds < 1000 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil {
		return false
	}
	got := pbkdf2.Key([]byte(password), salt, rounds, len(want), sha256.New)
	return subtle.ConstantTimeCompare(got, want) == 1
}

// NewTOTPSecret 生成 base32 密钥。
func NewTOTPSecret() string {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "JBSWY3DPEHPK3PXP"
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
}

// TOTPCode 计算时间片验证码。
func TOTPCode(secret string, t time.Time) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return "", err
	}
	counter := uint64(t.Unix() / 30)
	buf := make([]byte, 8)
	binary.BigEndian.PutUint64(buf, counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(buf)
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	code := (uint32(sum[offset])&0x7f)<<24 |
		uint32(sum[offset+1])<<16 |
		uint32(sum[offset+2])<<8 |
		uint32(sum[offset+3])
	return fmt.Sprintf("%06d", code%1000000), nil
}

// VerifyTOTP 校验验证码（±1 个时间片）。
func VerifyTOTP(secret, code string) bool {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return false
	}
	now := time.Now()
	for _, delta := range []int64{0, -1, 1} {
		want, err := TOTPCode(secret, now.Add(time.Duration(delta)*30*time.Second))
		if err == nil && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return true
		}
	}
	return false
}

// TOTPURI 生成 otpauth URI（用于手动导入）。
func TOTPURI(secret, account, issuer string) string {
	return fmt.Sprintf("otpauth://totp/%s:%s?secret=%s&issuer=%s&period=30&digits=6",
		urlEncode(issuer), urlEncode(account), secret, urlEncode(issuer))
}

func urlEncode(s string) string {
	r := strings.NewReplacer(" ", "%20", ":", "%3A", "/", "%2F", "@", "%40", "?", "%3F", "&", "%26", "=", "%3D")
	return r.Replace(s)
}

// GenerateRecoveryCodes 生成一次性恢复码（返回明文与 JSON 哈希）。
func GenerateRecoveryCodes(n int) ([]string, string) {
	if n <= 0 {
		n = 8
	}
	plain := make([]string, 0, n)
	hashed := make([]string, 0, n)
	for i := 0; i < n; i++ {
		b := make([]byte, 5)
		_, _ = rand.Read(b)
		code := strings.ToUpper(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
		code = code[:4] + "-" + code[4:8]
		plain = append(plain, code)
		hashed = append(hashed, hashCode(code))
	}
	b, _ := json.Marshal(hashed)
	return plain, string(b)
}

func hashCode(code string) string {
	sum := sha256.Sum256([]byte(strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(code), "-", ""))))
	return hex.EncodeToString(sum[:])
}

// UseRecoveryCode 校验并消耗一个恢复码，返回新的 JSON。
func UseRecoveryCode(codesJSON, code string) (string, bool) {
	var hashes []string
	if err := json.Unmarshal([]byte(codesJSON), &hashes); err != nil {
		return codesJSON, false
	}
	want := hashCode(code)
	for i, h := range hashes {
		if subtle.ConstantTimeCompare([]byte(h), []byte(want)) == 1 {
			hashes = append(hashes[:i], hashes[i+1:]...)
			b, _ := json.Marshal(hashes)
			return string(b), true
		}
	}
	return codesJSON, false
}

// RecoveryCodeCount 剩余恢复码数量。
func RecoveryCodeCount(codesJSON string) int {
	var hashes []string
	if err := json.Unmarshal([]byte(codesJSON), &hashes); err != nil {
		return 0
	}
	return len(hashes)
}

// Captcha 图形验证码。
type Captcha struct {
	Nonce  string
	Answer string
	PNG    []byte
}

var basicFace = basicfont.Face7x13

// NewCaptcha 生成算术验证码。
func NewCaptcha() (*Captcha, error) {
	a, _ := rand.Int(rand.Reader, big.NewInt(9))
	b, _ := rand.Int(rand.Reader, big.NewInt(9))
	op := "+"
	answer := a.Int64() + b.Int64()
	if a.Int64() >= b.Int64() && a.Int64() > 3 {
		op = "-"
		answer = a.Int64() - b.Int64()
	}
	question := fmt.Sprintf("%d %s %d = ?", a.Int64(), op, b.Int64())
	nonce := RandomToken(16)

	img := image.NewRGBA(image.Rect(0, 0, 132, 44))
	bg := color.RGBA{R: 244, G: 247, B: 252, A: 255}
	draw.Draw(img, img.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)

	// 干扰线
	for i := 0; i < 5; i++ {
		x1 := int(randomInt(132))
		y1 := int(randomInt(44))
		x2 := int(randomInt(132))
		y2 := int(randomInt(44))
		c := color.RGBA{R: uint8(120 + randomInt(100)), G: uint8(120 + randomInt(100)), B: uint8(140 + randomInt(100)), A: 255}
		drawLine(img, x1, y1, x2, y2, c)
	}
	// 放大绘制字符
	drawScaledText(img, question, color.RGBA{R: 36, G: 48, B: 72, A: 255})

	var buf strings.Builder
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return &Captcha{Nonce: nonce, Answer: strconv.FormatInt(answer, 10), PNG: []byte(buf.String())}, nil
}

func randomInt(n int64) int64 {
	v, err := rand.Int(rand.Reader, big.NewInt(n))
	if err != nil {
		return 0
	}
	return v.Int64()
}

func drawScaledText(dst *image.RGBA, text string, c color.Color) {
	const scale = 2
	small := image.NewRGBA(image.Rect(0, 0, 60, 16))
	d := &font.Drawer{
		Dst:  small,
		Src:  &image.Uniform{C: c},
		Face: basicFace,
		Dot:  fixed.P(2, 12),
	}
	d.DrawString(text)
	for y := 0; y < small.Bounds().Dy(); y++ {
		for x := 0; x < small.Bounds().Dx(); x++ {
			col := small.At(x, y)
			_, _, _, a := col.RGBA()
			if a == 0 {
				continue
			}
			for dy := 0; dy < scale; dy++ {
				for dx := 0; dx < scale; dx++ {
					dst.Set(8+x*scale+dx, 6+y*scale+dy, col)
				}
			}
		}
	}
}

func drawLine(img *image.RGBA, x1, y1, x2, y2 int, c color.Color) {
	dx := abs(x2 - x1)
	dy := abs(y2 - y1)
	sx, sy := 1, 1
	if x1 > x2 {
		sx = -1
	}
	if y1 > y2 {
		sy = -1
	}
	err := dx - dy
	for {
		if image.Pt(x1, y1).In(img.Bounds()) {
			img.Set(x1, y1, c)
		}
		if x1 == x2 && y1 == y2 {
			break
		}
		e2 := 2 * err
		if e2 > -dy {
			err -= dy
			x1 += sx
		}
		if e2 < dx {
			err += dx
			y1 += sy
		}
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// AnswerHash 验证码答案哈希。
func AnswerHash(nonce, answer string) string {
	sum := sha256.Sum256([]byte(nonce + ":" + strings.TrimSpace(answer)))
	return hex.EncodeToString(sum[:])
}

// RandomToken 随机令牌。
func RandomToken(n int) string {
	b := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}
