// Package edit 把行级修改翻译成 SQL 语句。
//
// 只负责生成语句与校验，不负责事务：事务由 service 层编排，
// 这样冲突检测、回滚与错误提示都集中在一处。
package edit

import (
	"fmt"
	"sort"
	"strings"

	"nereusdb/internal/sqlkit"
)

// Value 是单元格的新值，Null 优先于 Text。
type Value struct {
	Null bool   `json:"null"`
	Text string `json:"text"`
}

// Update 按主键定位一行，只更新 Changes 里的列。
type Update struct {
	Keys    map[string]Value `json:"keys"`
	Changes map[string]Value `json:"changes"`
}

// Insert 插入一行。
type Insert struct {
	Values map[string]Value `json:"values"`
}

// Delete 按主键删除一行。
type Delete struct {
	Keys map[string]Value `json:"keys"`
}

// Request 是一次提交的全部改动。
type Request struct {
	Database   string
	Table      string
	PrimaryKey []string
	Updates    []Update
	Inserts    []Insert
	Deletes    []Delete
}

// Result 是提交后的影响行数。
type Result struct {
	Updated  int64 `json:"updated"`
	Inserted int64 `json:"inserted"`
	Deleted  int64 `json:"deleted"`
}

// BuildUpdate 生成按主键定位的更新语句。
func BuildUpdate(dialect sqlkit.Dialect, database, table string, primaryKey []string, update Update) (string, error) {
	if len(update.Changes) == 0 {
		return "", fmt.Errorf("没有需要更新的列")
	}

	assignments := make([]string, 0, len(update.Changes))
	for _, column := range sortedKeys(update.Changes) {
		assignments = append(assignments, fmt.Sprintf("%s = %s", dialect.QuoteIdent(column), update.Changes[column].literal()))
	}

	where, err := buildKeyPredicate(dialect, primaryKey, update.Keys)
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("UPDATE %s SET %s WHERE %s",
		qualified(dialect, database, table),
		strings.Join(assignments, ", "),
		where,
	), nil
}

// BuildDelete 生成按主键删除的语句。
func BuildDelete(dialect sqlkit.Dialect, database, table string, primaryKey []string, deletion Delete) (string, error) {
	where, err := buildKeyPredicate(dialect, primaryKey, deletion.Keys)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("DELETE FROM %s WHERE %s", qualified(dialect, database, table), where), nil
}

// BuildInsert 生成插入语句，列名排序保证输出稳定。
func BuildInsert(dialect sqlkit.Dialect, database, table string, insert Insert) (string, error) {
	if len(insert.Values) == 0 {
		return "", fmt.Errorf("没有需要写入的列")
	}

	columns := sortedKeys(insert.Values)
	quoted := make([]string, len(columns))
	values := make([]string, len(columns))
	for index, column := range columns {
		quoted[index] = dialect.QuoteIdent(column)
		values[index] = insert.Values[column].literal()
	}

	return fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
		qualified(dialect, database, table),
		strings.Join(quoted, ", "),
		strings.Join(values, ", "),
	), nil
}

func buildKeyPredicate(dialect sqlkit.Dialect, primaryKey []string, keys map[string]Value) (string, error) {
	if len(primaryKey) == 0 {
		return "", fmt.Errorf("没有主键的表不支持行编辑")
	}

	parts := make([]string, 0, len(primaryKey))
	for _, column := range primaryKey {
		value, ok := keys[column]
		if !ok {
			return "", fmt.Errorf("缺少主键列 %s 的原值", column)
		}
		parts = append(parts, fmt.Sprintf("%s = %s", dialect.QuoteIdent(column), value.literal()))
	}
	return strings.Join(parts, " AND "), nil
}

func qualified(dialect sqlkit.Dialect, database, table string) string {
	if database == "" {
		return dialect.QuoteIdent(table)
	}
	return dialect.QuoteIdent(database) + "." + dialect.QuoteIdent(table)
}

func sortedKeys(values map[string]Value) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// literal 生成 MySQL 字符串字面量，转义反斜杠与引号。
// 数字、日期也按字符串传，交给 MySQL 隐式转换，避免各自实现类型解析。
func (v Value) literal() string {
	if v.Null {
		return "NULL"
	}
	return quoteLiteral(v.Text)
}

func quoteLiteral(text string) string {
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
