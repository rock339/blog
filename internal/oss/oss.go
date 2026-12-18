package oss

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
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
	return s.uploadFile(localPath, s.objectKey(key))
}

// uploadFile 流式计算哈希并上传，避免把整个文件读入内存。
func (s *Service) uploadFile(localPath, objectKey string) error {
	f, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	payloadHash := hex.EncodeToString(h.Sum(nil))
	if err := s.putReader(objectKey, f, st.Size(), payloadHash, contentType(localPath)); err != nil {
		return err
	}
	s.db.AddOSSObject(objectKey, st.Size())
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
		rel, err := filepath.Rel(s.uploadDir, path)
		if err != nil {
			return nil
		}
		key := filepath.ToSlash(rel)
		if err := s.uploadFile(path, s.objectKey(key)); err != nil {
			// 单个文件失败不中断整体迁移，但必须留下记录，否则管理员无从得知有遗漏。
			log.Printf("oss: 迁移 %s 失败：%v", key, err)
			return nil
		}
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
	sum := sha256.Sum256(data)
	return s.putReader(key, bytes.NewReader(data), int64(len(data)), hex.EncodeToString(sum[:]), ctype)
}

func (s *Service) putReader(key string, body io.Reader, size int64, payloadHash, ctype string) error {
	req, err := s.signedRequest(http.MethodPut, key, body, size, payloadHash, ctype)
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
	req, err := s.signedRequest(http.MethodDelete, key, nil, 0, sha256Hex(""), "")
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

func (s *Service) signedRequest(method, key string, body io.Reader, size int64, payloadHash, ctype string) (*http.Request, error) {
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
	req, err := http.NewRequestWithContext(context.Background(), method, endpoint, body)
	if err != nil {
		return nil, err
	}
	if size > 0 {
		req.ContentLength = size
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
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
