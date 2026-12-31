package sqlite

import "embed"

// FS 嵌入 SQLite goose 迁移文件
//
//go:embed *.sql
var FS embed.FS
