package oss

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/quvyn/blog/internal/setting"
	"github.com/quvyn/blog/internal/store"
	"github.com/quvyn/blog/internal/util"
)

// Service S3 兼容对象存储。
type Service struct {
	db        *store.DB
	uploadDir string
}

func New(db *store.DB, uploadDir string) *Service {
	return &Service{db: db, uploadDir: uploadDir}
}

type config struct {
	Enabled   bool
	Endpoint  string
	Region    string
	Bucket    string
	AccessKey string
	SecretKey string
	Prefix    string
	PublicURL string
	PathStyle bool
}

func (s *Service) config() config {
	cfg := s.db.Settings()
	return config{
		Enabled:   setting.Bool(cfg, "oss_enabled"),
		Endpoint:  strings.TrimSuffix(cfg["oss_endpoint"], "/"),
		Region:    util.ValueOr(cfg["oss_region"], "us-east-1"),
		Bucket:    cfg["oss_bucket"],
		AccessKey: cfg["oss_access_key"],
		SecretKey: cfg["oss_secret_key"],
		Prefix:    strings.Trim(cfg["oss_path_prefix"], "/"),
		PublicURL: strings.TrimSuffix(cfg["oss_public_url"], "/"),
		PathStyle: setting.Bool(cfg, "oss_path_style"),
	}
}

// Enabled 是否启用。
func (s *Service) Enabled() bool {
	c := s.config()
	return c.Enabled && c.Endpoint != "" && c.Bucket != "" && c.AccessKey != ""
}

// objectKey 生成对象键。
func (s *Service) objectKey(key string) string {
	c := s.config()
	key = strings.TrimPrefix(key, "/")
	if c.Prefix == "" {
		return key
	}
	return c.Prefix + "/" + key
}

// Upload 上传本地文件。
func (s *Service) Upload(localPath, key string) error {
	if !s.Enabled() {
		return fmt.Errorf("对象存储未启用")
	}
	data, err := os.ReadFile(localPath)
	if err != nil {
		return err
	}
	if err := s.put(s.objectKey(key), data, contentType(localPath)); err != nil {
		return err
	}
	s.db.AddOSSObject(s.objectKey(key), int64(len(data)))
	return nil
}

// Test 测试连通性。
func (s *Service) Test() error {
	if !s.Enabled() {
		return fmt.Errorf("请先补全对象存储配置")
	}
	key := s.objectKey("_probe/" + time.Now().Format("20060102-150405") + ".txt")
	if err := s.put(key, []byte("quvyn blog oss probe"), "text/plain"); err != nil {
		return err
	}
	return s.delete(key)
}

// Migrate 迁移本地历史文件。
func (s *Service) Migrate() (int, error) {
	if !s.Enabled() {
		return 0, fmt.Errorf("对象存储未启用")
	}
	count := 0
	err := filepath.WalkDir(s.uploadDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(s.uploadDir, path)
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		key := filepath.ToSlash(rel)
		if err := s.put(s.objectKey(key), data, contentType(path)); err != nil {
			return nil
		}
		s.db.AddOSSObject(s.objectKey(key), int64(len(data)))
		count++
		return nil
	})
	return count, err
}

func contentType(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".mp4":
		return "video/mp4"
	case ".mp3":
		return "audio/mpeg"
	case ".pdf":
		return "application/pdf"
	case ".css":
		return "text/css"
	case ".js":
		return "text/javascript"
	case ".json":
		return "application/json"
	}
	return "application/octet-stream"
}

func (s *Service) put(key string, data []byte, ctype string) error {
	req, err := s.signedRequest(http.MethodPut, key, data, ctype)
	if err != nil {
		return err
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	return nil
}

func (s *Service) delete(key string) error {
	req, err := s.signedRequest(http.MethodDelete, key, nil, "")
	if err != nil {
		return err
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 && resp.StatusCode != 404 {
		return fmt.Errorf("删除探测对象失败：%s", resp.Status)
	}
	return nil
}

func (s *Service) signedRequest(method, key string, body []byte, ctype string) (*http.Request, error) {
	c := s.config()
	u, err := url.Parse(c.Endpoint)
	if err != nil {
		return nil, err
	}
	var host, path string
	if c.PathStyle {
		host = u.Host
		path = "/" + c.Bucket + "/" + strings.TrimPrefix(key, "/")
	} else {
		host = c.Bucket + "." + u.Host
		path = "/" + strings.TrimPrefix(key, "/")
	}
	if u.Path != "" && u.Path != "/" {
		path = strings.TrimSuffix(u.Path, "/") + path
	}
	endpoint := u.Scheme + "://" + host + path
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, endpoint, reader)
	if err != nil {
		return nil, err
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	sum := sha256.Sum256(body)
	payloadHash := hex.EncodeToString(sum[:])
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	req.Header.Set("Host", host)
	req.Header.Set("x-amz-content-sha256", payloadHash)
	req.Header.Set("x-amz-date", amzDate)

	canonicalHeaders := "host:" + host + "\n" +
		"x-amz-content-sha256:" + payloadHash + "\n" +
		"x-amz-date:" + amzDate + "\n"
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalRequest := strings.Join([]string{
		method,
		uriEncodePath(path),
		"",
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")
	scope := dateStamp + "/" + c.Region + "/s3/aws4_request"
	stringToSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + sha256Hex(canonicalRequest)
	signingKey := deriveKey(c.SecretKey, dateStamp, c.Region, "s3")
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))
	auth := "AWS4-HMAC-SHA256 Credential=" + c.AccessKey + "/" + scope +
		", SignedHeaders=" + signedHeaders + ", Signature=" + signature
	req.Header.Set("Authorization", auth)
	return req, nil
}

func uriEncodePath(path string) string {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		parts[i] = strings.ReplaceAll(url.PathEscape(p), "+", "%20")
	}
	return strings.Join(parts, "/")
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}

func deriveKey(secret, date, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), date)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	return hmacSHA256(kService, "aws4_request")
}
