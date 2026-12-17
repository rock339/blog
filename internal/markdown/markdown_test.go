package markdown

import (
	"strings"
	"testing"
)

func TestRenderSanitizeAndTOC(t *testing.T) {
	src := "## 标题\n\n<script>alert(1)</script>\n\n### 小节\n\n![配图](/uploads/a.jpg)\n\n[bad](javascript:alert(1))\n"
	res := Render(src, Options{Breaks: true, Sanitize: true})
	if strings.Contains(res.HTML, "<script") {
		t.Fatalf("脚本标签未被清理: %s", res.HTML)
	}
	if strings.Contains(res.HTML, "javascript:") {
		t.Fatalf("危险链接未被清理: %s", res.HTML)
	}
	if len(res.TOC) < 2 || res.TOC[0].Text != "标题" {
		t.Fatalf("目录提取异常: %+v", res.TOC)
	}
	if res.FirstImg != "/uploads/a.jpg" {
		t.Fatalf("首图提取异常: %q", res.FirstImg)
	}
	imgs := ExtractImages(res.HTML)
	if len(imgs) != 1 || imgs[0] != "/uploads/a.jpg" {
		t.Fatalf("图片提取异常: %v", imgs)
	}
}

func TestRenderAdmonitionAndEmbed(t *testing.T) {
	src := "::: warning[注意]\n内容\n:::\n\n[[post:12|别名]]\n"
	res := Render(src, Options{
		Breaks: true,
		Embed: func(kind string, id int64, alias string) string {
			return "<span class=\"embed-post\" data-kind=\"" + kind + "\" data-id=\"" + alias + "\">" + alias + "</span>"
		},
	})
	if !strings.Contains(res.HTML, "admonition warning") {
		t.Fatalf("admonition 未渲染: %s", res.HTML)
	}
	if !strings.Contains(res.HTML, "embed-post") || !strings.Contains(res.HTML, "别名") {
		t.Fatalf("站内卡片嵌入未渲染: %s", res.HTML)
	}
}
