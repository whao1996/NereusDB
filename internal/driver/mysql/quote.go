package mysql

import "strings"

// quoteIdent 用反引号包裹标识符，内部反引号按 MySQL 规则双写。
func quoteIdent(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}
