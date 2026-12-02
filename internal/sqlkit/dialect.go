package sqlkit

import (
	"fmt"
	"strings"
)

// Dialect 收敛各数据库在引用、占位符与分页上的差异。
// 一期只有 MySQL，PostgreSQL 落地时补第二个实现。
type Dialect interface {
	Name() string
	QuoteIdent(name string) string
	LimitOffset(limit, offset int) string
	Classify(sql string) Risk
}

// For 按声明层给出的方言名取实现。未知方言按 MySQL 处理，
// 因为当前唯一可执行的驱动就是 MySQL，未知方言只可能来自未实现的驱动。
func For(name string) Dialect {
	switch strings.ToLower(name) {
	default:
		return mysqlDialect{}
	}
}

type mysqlDialect struct{}

func (mysqlDialect) Name() string { return "mysql" }

func (mysqlDialect) QuoteIdent(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

func (mysqlDialect) LimitOffset(limit, offset int) string {
	if limit <= 0 {
		return ""
	}
	if offset <= 0 {
		return fmt.Sprintf("LIMIT %d", limit)
	}
	return fmt.Sprintf("LIMIT %d OFFSET %d", limit, offset)
}

func (mysqlDialect) Classify(sql string) Risk { return Classify(sql) }
