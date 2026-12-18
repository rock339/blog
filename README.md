# Quvyn Blog

一个使用 **Go + SQLite + 原生 JavaScript/Vue** 构建的单进程自托管博客。前台采用卡片式布局，后台为 Vue 单页管理界面；模板、样式、脚本与图片资源均通过 `embed.FS` 打包进单个可执行文件，部署时只需一个二进制和一个数据目录。

## 功能特性

### 内容与展示

- 文章：Markdown 写作、代码高亮、分类、标签、精选、草稿 / 隐藏状态、置顶、回收站
- 文章互动：阅读量、阅读时长、目录、上一篇 / 下一篇、相关文章
- 评论：嵌套回复、审核、私密评论、博主身份标识、IP 归属地、邮件通知、验证码与频率限制
- 其他内容：瞬间（说说）、照片墙、项目集、友链与友链申请、时间线、归档、统计页
- 订阅与分享：RSS / Atom、Sitemap、robots.txt、退订链接
- 搜索：文章全文搜索与搜索建议接口
- 响应式布局、深色模式、侧边栏组件、配色与布局配置

### 媒体与存储

- 后台图片上传，自动压缩并转换为 WebP；支持 HEIC / HEIF
- 评论图片上传（校验文件类型、大小与频率）
- 媒体库、孤儿文件扫描与清理
- 可选 S3 兼容对象存储（OSS）迁移
- 数据库备份、下载、删除，以及 Markdown / JSON 导出

### 后台与安全

- 管理路径可配置（修改后重启生效）
- 会话 Cookie：`HttpOnly`、`SameSite=Lax`，HTTPS 下自动添加 `Secure`
- 写操作强制 CSRF Token 与同源校验
- 登录失败锁定、可选图形验证码、TOTP 双因子认证与恢复码
- 会话 Token 仅以哈希形式存入数据库
- 管理操作审计日志与 CSV 导出（含 CSV 公式注入防护）
- 安全响应头、CSP、请求体大小限制、panic 恢复与访问日志

### 性能与通知

- SQLite WAL、忙等待、连接池与预处理语句
- 页面内存 / 磁盘二级缓存，写操作后自动失效
- 每个请求的设置快照，避免请求内配置不一致
- 后台任务：缓存清理、会话清理、IP 归属地补全
- Bark 推送与 SMTP 邮件通知
- 可选 AI 助手：评论审核、回复建议与对话日志

## 技术栈

| 层 | 技术 |
| --- | --- |
| 后端 | Go 1.27.5+（`go.mod` 已声明 `toolchain`，语言版本 Go 1.26） |
| 数据库 | SQLite（`modernc.org/sqlite`，纯 Go，无需 CGO） |
| 模板 | `html/template` + `goldmark` Markdown |
| 前端 | 原生 JavaScript、Vue 3（本地 vendor，无 CDN 依赖） |
| 图片 | `golang.org/x/image`、HEIC / WebP 编解码 |
| 安全 | `golang.org/x/crypto`、`bluemonday` |

## 目录结构

```text
.
├── cmd/blog/              # 程序入口
├── internal/
│   ├── ai/                # AI 助手
│   ├── app/               # 启动、迁移与首次初始化
│   ├── auth/              # 密码、随机会话、TOTP
│   ├── bark/              # Bark 通知
│   ├── notify/            # 邮件与退订签名
│   ├── oss/               # S3 兼容对象存储
│   ├── render/            # 模板渲染
│   ├── setting/           # 设置项定义与默认值
│   ├── store/             # SQLite 数据访问层
│   ├── util/              # 通用工具
│   └── web/               # 路由、中间件、页面与 API
├── web/
│   ├── admin/             # 后台单页应用
│   ├── static/            # 前台 CSS / JS / 图片 / vendor
│   ├── templates/         # 页面与局部模板
│   └── embed.go           # 嵌入资源声明
├── data/                  # 运行时生成（不要提交）
├── go.mod
└── main 构建入口：cmd/blog
```

## 快速开始

### 环境要求

- Go **1.27.5 或更高版本**。`go.mod` 已通过 `toolchain go1.27.5` 固定最低工具链，用于修复 multipart 上传解析、HTTP 头解析等标准库已知漏洞；模块语言版本仍为 Go 1.26
- 若本机版本较旧，`GOTOOLCHAIN=auto`（默认）会在首次构建时自动下载该工具链；离线环境请自行安装 Go 1.27.5+ 并设置 `GOTOOLCHAIN=local`
- 无需单独安装 SQLite；数据库驱动为纯 Go 实现

### 构建与运行

```bash
# 下载依赖
go mod download

# 构建
go build -o blog ./cmd/blog

# 运行（默认监听 :8090，数据目录 ./data）
./blog
```

也可以直接运行：

```bash
go run ./cmd/blog
```

启动后访问：

- 首页：<http://localhost:8090/>
- 后台：<http://localhost:8090/admin/>

### 默认管理员

首次启动且数据库中尚无管理员时，会自动创建：

```text
用户名：admin
密码：admin123
```

> **安全警告：该密码仅用于首次登录。部署到公网后请立即在「账号与安全」中修改，并建议开启 TOTP 双因子认证。**

首次启动还会生成示例分类和一篇欢迎文章，可在后台编辑或删除。

## 配置

### 启动参数

| 参数 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `-addr` | `BLOG_ADDR` | `:8090` | 监听地址，例如 `127.0.0.1:8090` 或 `:8090` |
| `-data` | `BLOG_DATA_DIR` | `data` | 数据目录；参数优先级高于环境变量 |

示例：

```bash
BLOG_ADDR=127.0.0.1:8090 BLOG_DATA_DIR=/var/lib/blog ./blog
```

优先级：命令行参数 > 环境变量 > 默认值。

### 数据目录

```text
data/
├── blog.db          # SQLite 数据库（文章、评论、用户、设置、审计日志等）
├── blog.db-wal      # WAL 运行时文件
├── blog.db-shm      # 共享内存运行时文件
├── uploads/         # 本地上传文件
├── backups/         # 后台生成的数据库备份
└── cache/           # 页面磁盘缓存
```

以上内容均属于**本地运行时数据**，不应提交到 Git 或公开分享。尤其是 `blog.db`，其中包含密码哈希、会话、TOTP 密钥、SMTP / OSS / AI Token 等敏感信息。

### 站点配置

登录后台后，可在「设置」中配置：

- 站点名称、URL、描述、备案信息与统计代码
- 管理员路径、每页数量、评论审核与频率限制
- 缓存策略、图片水印与上传限制
- SMTP、Bark、S3 / OSS、AI 与 GitHub Token

管理路径修改后需要重启服务生效。若启用 HTTPS 反向代理，请正确传递 `X-Forwarded-Proto`，以便会话 Cookie 自动带上 `Secure`。

## 部署建议

### systemd 示例

```ini
[Unit]
Description=Quvyn Blog
After=network.target

[Service]
Type=simple
User=blog
WorkingDirectory=/opt/blog
ExecStart=/opt/blog/blog -addr=127.0.0.1:8090 -data=/var/lib/blog
Restart=always
RestartSec=3
Environment=BLOG_DATA_DIR=/var/lib/blog

[Install]
WantedBy=multi-user.target
```

### 反向代理

生产环境建议由 Nginx / Caddy 终止 HTTPS，并将请求转发到 `127.0.0.1:8090`：

```nginx
server {
    listen 443 ssl;
    server_name blog.example.com;

    # ssl_certificate / ssl_certificate_key 略

    client_max_body_size 12m;

    location / {
        proxy_pass http://127.0.0.1:8090;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

> 请将 `client_max_body_size` 调整为不小于后台允许的最大上传体积。

## 备份与迁移

- 可直接在后台「备份与恢复」中创建、下载数据库备份。
- 手动备份 SQLite 时，建议使用后台备份功能，或使用 SQLite 的 `VACUUM INTO` / `.backup`，避免直接复制正在写入的 WAL 数据库。
- 迁移到新服务器时：
  1. 停止旧实例；
  2. 备份数据库与 `uploads/` 目录；
  3. 将二者放入新实例的数据目录；
  4. 启动新实例并检查站点 URL、反向代理与 HTTPS 配置。

## 开发与检查

```bash
# 格式化
gofmt -w ./cmd ./internal

# 编译全部包
go build ./...

# 静态检查
go vet ./...

# 本地回归启动
go run ./cmd/blog -addr=:8090 -data=./data
```

前端为无构建步骤的原生资源，直接修改 `web/` 下的文件后重新编译即可（资源通过 `go:embed` 打入二进制）。

## 安全说明

- 不要将 `data/`、`.env`、Cookie 文件、数据库备份或包含 Token 的调试文件提交到仓库。
- 部署后立即修改默认管理员密码，并开启 TOTP。
- 公网部署请使用 HTTPS，并正确设置站点 URL 与 `X-Forwarded-Proto`。
- 后台管理路径不是身份认证的替代品；即使修改了路径，仍应使用强密码与双因子认证。
- 如怀疑数据库或 Token 泄露，请同时更换管理员密码、TOTP 恢复码及后台中配置的 SMTP / OSS / AI / GitHub 密钥。
