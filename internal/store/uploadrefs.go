package store

import (
	"database/sql"
	"log"
)

// UploadReferenceTexts 只读取可能包含 /uploads/ 引用的文本列，供孤儿文件扫描使用。
// 相比加载整量 Post/Comment 等结构体，省去 JOIN、子查询与 JSON 解析开销。
func (db *DB) UploadReferenceTexts() []string {
	texts := []string{}
	collect := func(query string, cols int) {
		rows, err := db.sql.QueryContext(db.context(), query)
		if err != nil {
			log.Printf("store: UploadReferenceTexts query: %v", err)
			return
		}
		defer func() { _ = rows.Close() }()
		vals := make([]sql.NullString, cols)
		dest := make([]any, cols)
		for i := range vals {
			dest[i] = &vals[i]
		}
		for rows.Next() {
			if err := rows.Scan(dest...); err != nil {
				continue
			}
			for _, v := range vals {
				if v.String != "" {
					texts = append(texts, v.String)
				}
			}
		}
		if err := rows.Err(); err != nil {
			log.Printf("store: UploadReferenceTexts rows: %v", err)
		}
	}
	collect(`SELECT content, cover, excerpt FROM posts WHERE deleted_at IS NULL`, 3)
	collect(`SELECT content FROM comments WHERE deleted_at IS NULL`, 1)
	collect(`SELECT images, content FROM moments`, 2)
	collect(`SELECT readme_html, description FROM projects`, 2)
	collect(`SELECT avatar FROM links`, 1)
	return texts
}
