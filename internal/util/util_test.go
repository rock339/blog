package util

import "testing"

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"用 Go 写博客":         "用-go-写博客",
		"  Hello, World! ": "hello-world",
		"---":              "post-",
	}
	for in, want := range cases {
		got := Slugify(in)
		if in == "---" {
			if len(got) < len("post-") {
				t.Fatalf("Slugify(%q) = %q, want post-*", in, got)
			}
			continue
		}
		if got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPlainText(t *testing.T) {
	got := PlainText("## 标题\n\n**加粗** [链接](https://example.com) ![图](/uploads/a.png)\n> 引用")
	want := "标题 加粗 链接 引用"
	if got != want {
		t.Errorf("PlainText = %q, want %q", got, want)
	}
}

func TestParseNonNeg(t *testing.T) {
	if got := ParseNonNeg("12", 1, 100); got != 12 {
		t.Errorf("ParseNonNeg(12) = %d", got)
	}
	if got := ParseNonNeg("abc", 7, 100); got != 7 {
		t.Errorf("ParseNonNeg(abc) = %d, want 7", got)
	}
	if got := ParseNonNeg("200", 7, 100); got != 7 {
		t.Errorf("ParseNonNeg(200,max100) = %d, want 7", got)
	}
	if got := ParseNonNeg("", 9, 100); got != 9 {
		t.Errorf("ParseNonNeg(empty) = %d, want 9", got)
	}
}

func TestURLAndRange(t *testing.T) {
	if got := AbsURL("https://blog.example.com/", "/post/1"); got != "https://blog.example.com/post/1" {
		t.Errorf("AbsURL = %q", got)
	}
	r := PageRange(3, 5, 1)
	if len(r) != 3 || r[0] != 2 || r[2] != 4 {
		t.Errorf("PageRange = %v", r)
	}
	if got := Truncate("你好世界", 2); got != "你好…" {
		t.Errorf("Truncate = %q", got)
	}
}
