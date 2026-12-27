package database

import (
	"database/sql"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

type sqliteErrorCoder interface {
	Code() int
}

const (
	sqliteConstraintCheck      = 275
	sqliteConstraintForeignKey = 787
	sqliteConstraintNotNull    = 1299
	sqliteConstraintPrimaryKey = 1555
	sqliteConstraintTrigger    = 1811 // SQLite ON DELETE RESTRICT 返回 1811 (FOREIGN KEY constraint failed)
	sqliteConstraintUnique     = 2067
)

// IsNotFound 判断错误是否为记录不存在（sql.ErrNoRows）。
func IsNotFound(err error) bool {
	return errors.Is(err, sql.ErrNoRows)
}

// IsUniqueViolation 判断错误是否为唯一键/主键冲突（兼容 PG 与 SQLite）。
func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return true
	}
	var sqErr sqliteErrorCoder
	if errors.As(err, &sqErr) {
		code := sqErr.Code()
		return code == sqliteConstraintUnique || code == sqliteConstraintPrimaryKey
	}
	return false
}

// IsForeignKeyViolation 判断错误是否为外键引用/RESTRICT 冲突（兼容 PG 与 SQLite）。
func IsForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "23503" || pgErr.Code == "23001") {
		return true
	}
	var sqErr sqliteErrorCoder
	if errors.As(err, &sqErr) {
		code := sqErr.Code()
		return code == sqliteConstraintForeignKey || (code == sqliteConstraintTrigger && strings.Contains(strings.ToUpper(err.Error()), "FOREIGN KEY"))
	}
	return false
}

// IsCheckViolation 判断错误是否为 CHECK、NOT NULL 或格式/长度约束冲突（兼容 PG 与 SQLite）。
func IsCheckViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23514", "22001", "22P02":
			return true
		}
	}
	var sqErr sqliteErrorCoder
	if errors.As(err, &sqErr) {
		code := sqErr.Code()
		return code == sqliteConstraintCheck || code == sqliteConstraintNotNull
	}
	return false
}
