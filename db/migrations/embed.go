// Package migrations 内嵌 postgres 与 sqlite 两套数据库迁移脚本。
package migrations

import "embed"

// FS 包含 postgres/*.sql 与 sqlite/*.sql 迁移文件，供单二进制部署开箱即用。
//
//go:embed postgres/*.sql sqlite/*.sql
var FS embed.FS
