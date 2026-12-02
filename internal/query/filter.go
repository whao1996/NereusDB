package query

import (
	"fmt"
	"strings"

	"nereusdb/internal/sqlkit"
)

// Filter 是一条筛选条件，仅包含启用中的条件，由服务层组装。
type Filter struct {
	Column   string `json:"column"`
	Operator string `json:"operator"`
	Value    string `json:"value,omitempty"`
}

// Sort 是一个排序项，按切片顺序拼接。
type Sort struct {
	Column string `json:"column"`
	Desc   bool   `json:"desc"`
}

// operators 是允许下发的操作符白名单。
// 需要值的操作符为 true，IS NULL 类不需要值。
var operators = map[string]bool{
	"=":          true,
	"!=":         true,
	">":          true,
	">=":         true,
	"<":          true,
	"<=":         true,
	"LIKE":       true,
	"NOT LIKE":   true,
	"IS NULL":    false,
	"IS NOT NULL": false,
}

// buildWhere 把筛选条件拼成 WHERE 子句，空条件返回空串。
// 列名走方言转义，操作符走白名单，值一律按字符串字面量转义，
// 交给数据库做隐式类型转换，与行编辑的写回语义一致。
func buildWhere(dialect sqlkit.Dialect, logic string, filters []Filter) (string, error) {
	if len(filters) == 0 {
		return "", nil
	}
	joiner := " AND "
	if strings.EqualFold(logic, "or") {
		joiner = " OR "
	}

	parts := make([]string, 0, len(filters))
	for _, filter := range filters {
		if strings.TrimSpace(filter.Column) == "" {
			return "", fmt.Errorf("筛选条件缺少列名")
		}
		needsValue, ok := operators[strings.ToUpper(strings.TrimSpace(filter.Operator))]
		if !ok {
			return "", fmt.Errorf("不支持的筛选操作符 %q", filter.Operator)
		}
		clause := dialect.QuoteIdent(filter.Column) + " " + strings.ToUpper(filter.Operator)
		if needsValue {
			clause += " " + quoteLiteral(filter.Value)
		}
		parts = append(parts, clause)
	}
	return " WHERE " + strings.Join(parts, joiner), nil
}

// buildOrderBy 把排序项拼成 ORDER BY 子句，空条件返回空串。
func buildOrderBy(dialect sqlkit.Dialect, sorts []Sort) (string, error) {
	if len(sorts) == 0 {
		return "", nil
	}
	parts := make([]string, 0, len(sorts))
	for _, sort := range sorts {
		if strings.TrimSpace(sort.Column) == "" {
			return "", fmt.Errorf("排序条件缺少列名")
		}
		direction := "ASC"
		if sort.Desc {
			direction = "DESC"
		}
		parts = append(parts, dialect.QuoteIdent(sort.Column)+" "+direction)
	}
	return " ORDER BY " + strings.Join(parts, ", "), nil
}

// quoteLiteral 转义字符串字面量，规则与行编辑的写回转义保持一致：
// 反斜杠、单引号、换行、回车、NUL 与 0x1A。
func quoteLiteral(value string) string {
	var b strings.Builder
	b.Grow(len(value) + 2)
	b.WriteByte('\'')
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case 0:
			b.WriteString(`\0`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\\':
			b.WriteString(`\\`)
		case '\'':
			b.WriteString(`\'`)
		case 0x1A:
			b.WriteString(`\Z`)
		default:
			b.WriteByte(value[i])
		}
	}
	b.WriteByte('\'')
	return b.String()
}
