package webassets

import "embed"

// FS 内嵌前台模板、静态资源与后台管理界面。
//
//go:embed templates static admin
var FS embed.FS
