// Package sqlcgen contains the generated and extension SQL query code.
package sqlcgen

// DB 返回底层的 DBTX 接口实例（可能是一个连接池或一个事务对象）。
func (q *Queries) DB() DBTX {
	return q.db
}
