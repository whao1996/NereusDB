// Package dump 把表结构与行数据转成可重放的 SQL 脚本。
//
// 与 export 的区别：export 产出 CSV/JSON，dump 产出 .sql 文件，
// 目标是能直接回灌数据库还原结构与数据。二进制列用 _binary 0x... 十六进制
// 字面量，保证 BLOB 可以完整还原，不做预览截断。
package dump

import (
	"fmt"
	"strings"
	"time"

	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
	"nereusdb/internal/sqlkit"
)

// Column 是转储视角下的一列，携带原始类型与传输类型。
type Column struct {
	Name     string
	DataType string
	Kind     domain.CellKind
}

// FromDriver 把驱动的 DumpColumn 转成 dump.Column。
func FromDriver(columns []driver.DumpColumn) []Column {
	out := make([]Column, len(columns))
	for index, column := range columns {
		out[index] = Column{Name: column.Name, DataType: column.DataType, Kind: column.Kind}
	}
	return out
}

// InsertPrefix 生成一条 INSERT 语句的列清单前缀，不含行数据。
func InsertPrefix(dialect sqlkit.Dialect, table string, columns []Column) string {
	names := make([]string, len(columns))
	for index, column := range columns {
		names[index] = dialect.QuoteIdent(column.Name)
	}
	return fmt.Sprintf("INSERT INTO %s (%s) VALUES\n",
		dialect.QuoteIdent(table), strings.Join(names, ", "))
}

// Literal 把一个驱动原始值按列类型转成 SQL 字面量。
// 二进制列用 _binary 0x... 十六进制；数字/布尔保持原生；时间用单引号。
func Literal(value any, column Column) string {
	if value == nil {
		return "NULL"
	}
	switch column.Kind {
	case domain.CellBinary:
		if bytes, ok := value.([]byte); ok {
			return hexLiteral(bytes)
		}
		if text, ok := value.(string); ok {
			return hexLiteral([]byte(text))
		}
		return quoteString(fmt.Sprint(value))
	case domain.CellNumber, domain.CellBool:
		return fmt.Sprint(value)
	default:
		switch typed := value.(type) {
		case time.Time:
			return quoteString(typed.Format(time.RFC3339Nano))
		case []byte:
			return quoteString(string(typed))
		case string:
			return quoteString(typed)
		case bool:
			if typed {
				return "1"
			}
			return "0"
		default:
			return quoteString(fmt.Sprint(value))
		}
	}
}

// hexLiteral 生成 MySQL 的十六进制二进制字面量。
func hexLiteral(data []byte) string {
	var builder strings.Builder
	builder.Grow(len(data)*2 + 12)
	builder.WriteString("_binary 0x")
	const hexDigits = "0123456789ABCDEF"
	for _, b := range data {
		builder.WriteByte(hexDigits[b>>4])
		builder.WriteByte(hexDigits[b&0x0F])
	}
	return builder.String()
}

// quoteString 生成单引号包裹的字符串字面量，转义反斜杠、单引号与常见控制字符。
func quoteString(text string) string {
	var builder strings.Builder
	builder.Grow(len(text) + 2)
	builder.WriteByte('\'')
	for _, r := range text {
		switch r {
		case '\\':
			builder.WriteString(`\\`)
		case '\'':
			builder.WriteString(`\'`)
		case 0:
			builder.WriteString(`\0`)
		case '\n':
			builder.WriteString(`\n`)
		case '\r':
			builder.WriteString(`\r`)
		case 0x1a:
			builder.WriteString(`\Z`)
		default:
			builder.WriteRune(r)
		}
	}
	builder.WriteByte('\'')
	return builder.String()
}
