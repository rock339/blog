package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/quvyn/blog/internal/auth"
	"github.com/quvyn/blog/internal/render"
	"github.com/quvyn/blog/internal/setting"
	"github.com/quvyn/blog/internal/store"
	"github.com/quvyn/blog/internal/web"
	webassets "github.com/quvyn/blog/web"
)

// Version 应用版本。
const Version = "1.0.0"

// Options 启动参数。
type Options struct {
	DataDir string
	Addr    string
}

// Run 启动应用。
func Run(opts Options) error {
	dataDir := opts.DataDir
	if dataDir == "" {
		dataDir = os.Getenv("BLOG_DATA_DIR")
	}
	if dataDir == "" {
		dataDir = "data"
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	db, err := store.Open(filepath.Join(dataDir, "blog.db"))
	if err != nil {
		return fmt.Errorf("打开数据库失败：%w", err)
	}
	defer func() { _ = db.Close() }()
	if err := Seed(db); err != nil {
		return fmt.Errorf("初始化失败：%w", err)
	}
	engine, err := render.New(webassets.FS)
	if err != nil {
		return fmt.Errorf("模板解析失败：%w", err)
	}
	server := web.New(db, webassets.FS, engine, web.Config{DataDir: dataDir, Version: Version})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	server.StartBackground(ctx)
	defer server.Stop()

	addr := opts.Addr
	if addr == "" {
		addr = os.Getenv("BLOG_ADDR")
	}
	if addr == "" {
		addr = ":8090"
	}
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	log.Printf("Quvyn Blog %s 已启动：http://localhost%s（后台 /%s/）", Version, addr, server.AdminPath)
	serveErr := make(chan error, 1)
	go func() { serveErr <- httpServer.ListenAndServe() }()
	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Printf("收到退出信号，开始优雅关闭…")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			log.Printf("优雅关闭超时：%v", err)
		}
	}
	return nil
}

// Seed 初始化默认数据。
func Seed(db *store.DB) error {
	defaults := setting.Defaults()
	for k, v := range setting.HiddenDefaults() {
		defaults[k] = v
	}
	existing := db.Settings()
	missing := map[string]string{}
	for k, v := range defaults {
		if _, ok := existing[k]; !ok {
			missing[k] = v
		}
	}
	if err := db.SetSettings(missing); err != nil {
		return err
	}
	// 退订链接签名密钥：首次启动生成后固定，避免重启导致旧链接失效
	if db.Setting("unsub_secret") == "" {
		buf := make([]byte, 16)
		if _, err := rand.Read(buf); err != nil {
			return err
		}
		if err := db.SetSettings(map[string]string{"unsub_secret": hex.EncodeToString(buf)}); err != nil {
			return err
		}
	}
	// 管理员
	if !db.HasUser() {
		hash, err := auth.HashPassword("admin123")
		if err != nil {
			return err
		}
		if err := db.CreateUser("admin", hash); err != nil {
			return err
		}
		log.Printf("已创建默认管理员：admin / admin123，请立即修改密码")
	}
	// 示例分类
	if len(db.Categories()) == 0 {
		cat := &store.Category{Name: "随笔", Slug: "essay", Description: "随手写下的想法与记录", SortOrder: 1}
		if err := db.SaveCategory(cat); err != nil {
			return err
		}
	}
	// 示例文章
	posts, total, _ := db.AdminPosts(store.PostQuery{Page: 1, PerPage: 1})
	if total == 0 && len(posts) == 0 {
		cats := db.Categories()
		var catID int64
		if len(cats) > 0 {
			catID = cats[0].ID
		}
		content := strings.TrimSpace(`# 欢迎

这是你的新博客，由 **Go + SQLite + Vue** 驱动，前台按 Butterfly 的信息架构重新实现，视觉上参考了极简卡片式布局。

## 已经就绪的能力

- 文章：Markdown、分类、标签、精选、草稿 / 隐藏、回收站
- 评论：嵌套回复、审核、私密评论、身份标签、IP 归属地
- 内容：瞬间、照片墙、项目、友链、时间线、RSS、站点地图
- 媒体：图片上传自动转 WebP，支持 HEIC / HEIF 直接上传
- 后台：Vue 单页管理、TOTP 双因子、恢复码、审计日志
- 通知：Bark 推送（内置）、SMTP 邮件
- 内置能力：页面静态缓存、AI 助手、S3 对象存储

## 下一步

1. 进入后台修改站点信息与密码
2. 在「外观与布局」里挑选配色和侧栏组件
3. 写下第一篇文章

> 在后台「账号与安全」中可以开启 TOTP 双因子登录。
`)
		p := &store.Post{
			Title: "欢迎来到新博客", Slug: "welcome", Content: content,
			Excerpt: "这是新博客的第一篇文章，介绍了已经就绪的能力和下一步建议。",
			Tags:    []string{"公告", "开始"}, Status: "published", AllowComment: true,
			CategoryID: catID, ReadTime: store.ReadingTime(content), CreatedAt: store.Now(),
		}
		if err := db.CreatePost(p); err != nil {
			return err
		}
	}
	return nil
}
