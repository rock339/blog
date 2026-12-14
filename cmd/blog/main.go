package main

import (
	"flag"
	"log"

	"github.com/quvyn/blog/internal/app"
)

func main() {
	var opts app.Options
	flag.StringVar(&opts.Addr, "addr", "", "监听地址，例如 :8090")
	flag.StringVar(&opts.DataDir, "data", "", "数据目录（默认 data 或 BLOG_DATA_DIR）")
	flag.Parse()
	if err := app.Run(opts); err != nil {
		log.Fatal(err)
	}
}
