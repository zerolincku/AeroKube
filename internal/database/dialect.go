// Package database 提供统一的 SQLite 与 PostgreSQL 连接、方言、迁移及类型扫描能力。
package database

import (
	"encoding/json"
	"strings"
)

// Driver 表示底层数据库驱动类型。
type Driver string

const (
	// DriverPostgres 表示 PostgreSQL 驱动（pgx/v5/stdlib）。
	DriverPostgres Driver = "postgres"
	// DriverSQLite 表示纯 Go SQLite 驱动（modernc.org/sqlite）。
	DriverSQLite Driver = "sqlite"
)

// Dialect 封装 PostgreSQL 与 SQLite 之间极少量的 SQL 语法差异。
type Dialect struct {
	driver Driver
}

// NewDialect 根据驱动名构建方言实例。
func NewDialect(driver Driver) Dialect {
	if driver == DriverPostgres {
		return Dialect{driver: DriverPostgres}
	}
	return Dialect{driver: DriverSQLite}
}

// Driver 返回底层驱动名。
func (d Dialect) Driver() Driver { return d.driver }

// IsSQLite 判断当前方言是否为 SQLite。
func (d Dialect) IsSQLite() bool { return d.driver == DriverSQLite }

// IsPostgres 判断当前方言是否为 PostgreSQL。
func (d Dialect) IsPostgres() bool { return d.driver == DriverPostgres }

// AdvisoryXactLockSQL 返回事务级顾问锁 SQL；SQLite 由单写连接与 BEGIN IMMEDIATE 串行化，返回空串。
func (d Dialect) AdvisoryXactLockSQL() string {
	if d.IsPostgres() {
		return "SELECT pg_advisory_xact_lock($1)"
	}
	return ""
}

// AdvisoryXactLockKeyedSQL 返回基于字符串键哈希的事务级顾问锁 SQL；SQLite 返回空串。
func (d Dialect) AdvisoryXactLockKeyedSQL() string {
	if d.IsPostgres() {
		return "SELECT pg_advisory_xact_lock(hashtextextended($1, $2))"
	}
	return ""
}

// ForUpdate 返回行级排他锁子句；SQLite 下为空串。
func (d Dialect) ForUpdate() string {
	if d.IsPostgres() {
		return " FOR UPDATE"
	}
	return ""
}

// ForUpdateSkipLocked 返回跳过锁定行的排他锁子句；SQLite 下为空串。
func (d Dialect) ForUpdateSkipLocked() string {
	if d.IsPostgres() {
		return " FOR UPDATE SKIP LOCKED"
	}
	return ""
}

// ContainsExpr 返回大小写不敏感的子串包含表达式。
func (d Dialect) ContainsExpr(col string, argIdx int) string {
	if d.IsPostgres() {
		return "strpos(lower(" + col + "), lower($" + itoa(argIdx) + ")) > 0"
	}
	return "instr(lower(" + col + "), lower($" + itoa(argIdx) + ")) > 0"
}

// AuditSearchExpr 返回审计 details 嵌套对象快照关键词检索表达式（匹配 username / display_name / name / code）。
func (d Dialect) AuditSearchExpr(argIdx int) string {
	idx := itoa(argIdx)
	if d.IsPostgres() {
		return `EXISTS (
		SELECT 1 FROM jsonb_path_query(details, 'strict $.** ? (@.type() == "object")') AS snapshot(value)
		CROSS JOIN LATERAL (VALUES (value->>'username'), (value->>'display_name'), (value->>'name'), (value->>'code')) AS field(value)
		WHERE strpos(lower(field.value), lower($` + idx + `)) > 0
	)`
	}
	return `EXISTS (
		SELECT 1 FROM json_tree(details)
		WHERE key IN ('username', 'display_name', 'name', 'code')
		  AND type = 'text'
		  AND instr(lower(value), lower($` + idx + `)) > 0
	)`
}

// OffsetOnlyClause 返回仅指定 OFFSET（无 LIMIT）时的方言片段；SQLite 必须携带 LIMIT -1。
func (d Dialect) OffsetOnlyClause(argIdx int) string {
	idx := itoa(argIdx)
	if d.IsPostgres() {
		return "OFFSET $" + idx
	}
	return "LIMIT -1 OFFSET $" + idx
}

// EncodeStringSlice 将字符串切片编码为数据库参数：SQLite 使用 JSON 数组文本，PostgreSQL 使用 text[] 字面量。
func (d Dialect) EncodeStringSlice(vals []string) any {
	if vals == nil {
		vals = []string{}
	}
	if d.IsPostgres() {
		return encodePGTextArray(vals)
	}
	raw, err := json.Marshal(vals)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func encodePGTextArray(vals []string) string {
	if len(vals) == 0 {
		return "{}"
	}
	var b strings.Builder
	b.WriteByte('{')
	for i, v := range vals {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('"')
		for _, r := range v {
			if r == '\\' || r == '"' {
				b.WriteByte('\\')
			}
			b.WriteRune(r)
		}
		b.WriteByte('"')
	}
	b.WriteByte('}')
	return b.String()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
