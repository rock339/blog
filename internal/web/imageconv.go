package web

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gen2brain/heic"
	"github.com/gen2brain/webp"
)

// heicExtensions 需要转码的苹果图片扩展名。
var heicExtensions = map[string]bool{".heic": true, ".heif": true}

func isHEIC(path string) bool {
	return heicExtensions[strings.ToLower(filepath.Ext(path))]
}

// convertHEIC 把 HEIC/HEIF 解码并重新编码为 WebP，返回新文件路径。
func convertHEIC(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return path, err
	}
	img, err := heic.Decode(f)
	_ = f.Close()
	if err != nil {
		return path, fmt.Errorf("HEIC 解码失败")
	}
	out := strings.TrimSuffix(path, filepath.Ext(path)) + ".webp"
	dst, err := os.Create(out)
	if err != nil {
		return path, err
	}
	if err := webp.Encode(dst, img, webp.Options{Quality: 84, Method: 4}); err != nil {
		_ = dst.Close()
		_ = os.Remove(out)
		return path, fmt.Errorf("WebP 编码失败")
	}
	if err := dst.Close(); err != nil {
		_ = os.Remove(out)
		return path, err
	}
	_ = os.Remove(path)
	return out, nil
}
