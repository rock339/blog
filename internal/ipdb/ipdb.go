// Package ipdb 提供离线 IP 归属地查询。
// 数据来源：ip2region v1.3.0 的 ip.merge.txt（IPv4），构建时压缩内嵌，运行时首次查询解析。
package ipdb

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"strings"
	"sync"
)

//go:embed ip.merge.txt.gz
var dbGz []byte

type record struct {
	start uint32
	end   uint32
	loc   string
}

var (
	once sync.Once
	recs []record
)

func load() {
	zr, err := gzip.NewReader(bytes.NewReader(dbGz))
	if err != nil {
		return
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return
	}
	list := make([]record, 0, 220000)
	for _, line := range bytes.Split(raw, []byte("\n")) {
		fields := bytes.Split(line, []byte("|"))
		if len(fields) < 6 {
			continue
		}
		start, ok1 := parseIPv4(fields[0])
		end, ok2 := parseIPv4(fields[1])
		if !ok1 || !ok2 {
			continue
		}
		list = append(list, record{start, end, formatLocation(fields, start)})
	}
	recs = list
}

// parseIPv4 把 "a.b.c.d" 转成 32 位整数。
func parseIPv4(b []byte) (uint32, bool) {
	var v uint32
	part, oct := 0, 0
	for _, c := range b {
		if c == '.' {
			if part >= 3 || oct > 255 {
				return 0, false
			}
			v = v<<8 | uint32(oct)
			part++
			oct = 0
			continue
		}
		if c < '0' || c > '9' {
			return 0, false
		}
		oct = oct*10 + int(c-'0')
	}
	if part != 3 || oct > 255 {
		return 0, false
	}
	return v<<8 | uint32(oct), true
}

// formatLocation 拼接「国家 省 市」，跳过空值与占位的 0。
func formatLocation(fields [][]byte, start uint32) string {
	country := string(fields[2])
	if country == "" || country == "0" {
		return "未知"
	}
	// 源数据把 0.0.0.0/8 与部分公网段（如 8.8.8.0/24）都标为「内网IP」，
	// 仅 0.0.0.0/8 才是真正的保留段，其余按未知处理，避免误导。
	if country == "内网IP" {
		if start == 0 {
			return "内网"
		}
		return "未知"
	}
	parts := []string{country}
	for _, idx := range []int{4, 5} {
		if idx >= len(fields) {
			continue
		}
		v := string(bytes.TrimRight(fields[idx], "\r"))
		if v == "" || v == "0" || v == parts[len(parts)-1] {
			continue
		}
		parts = append(parts, v)
	}
	return strings.Join(parts, " ")
}

// Lookup 查询 IP 归属地；未知或 IPv6 返回「未知」。
func Lookup(ip string) string {
	v, ok := parseIPv4([]byte(strings.TrimSpace(ip)))
	if !ok {
		return "未知"
	}
	once.Do(load)
	lo, hi := 0, len(recs)-1
	for lo <= hi {
		mid := (lo + hi) / 2
		r := recs[mid]
		if v < r.start {
			hi = mid - 1
		} else if v > r.end {
			lo = mid + 1
		} else {
			return r.loc
		}
	}
	return "未知"
}
