// Package export 把结果行写成 CSV 或 JSON。
//
// 只负责格式化，不负责取数：行由驱动流式推进，避免大表把内存吃满。
package export

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"nereusdb/internal/domain"
)

// Format 是导出格式。
type Format string

const (
	CSV  Format = "csv"
	JSON Format = "json"
)

// Writer 是按行写入的导出器。
type Writer interface {
	Start(columns []domain.ColumnMeta) error
	Row(row []domain.Cell) error
	Close() error
}

// New 按格式创建导出器。
func New(format Format, out io.Writer) (Writer, error) {
	switch format {
	case CSV:
		return &csvWriter{out: out}, nil
	case JSON:
		return &jsonWriter{out: out}, nil
	default:
		return nil, fmt.Errorf("不支持的导出格式 %q", format)
	}
}

type csvWriter struct {
	out  io.Writer
	once bool
}

func (w *csvWriter) Start(columns []domain.ColumnMeta) error {
	// 带 BOM，Excel 打开中文表头才不会乱码。
	if _, err := io.WriteString(w.out, "\ufeff"); err != nil {
		return err
	}
	names := make([]string, len(columns))
	for index, column := range columns {
		names[index] = csvField(column.Name)
	}
	_, err := io.WriteString(w.out, strings.Join(names, ",")+"\r\n")
	return err
}

func (w *csvWriter) Row(row []domain.Cell) error {
	fields := make([]string, len(row))
	for index, cell := range row {
		if cell.Kind == domain.CellNull {
			fields[index] = ""
			continue
		}
		fields[index] = csvField(cell.Text)
	}
	_, err := io.WriteString(w.out, strings.Join(fields, ",")+"\r\n")
	return err
}

func (w *csvWriter) Close() error { return nil }

// csvField 按 RFC 4180 转义：含逗号、引号、换行时整体加引号，内部引号双写。
func csvField(value string) string {
	if strings.ContainsAny(value, ",\"\r\n") {
		return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
	}
	return value
}

type jsonWriter struct {
	out   io.Writer
	first bool
	names []string
}

func (w *jsonWriter) Start(columns []domain.ColumnMeta) error {
	w.first = true
	w.names = make([]string, len(columns))
	for index, column := range columns {
		w.names[index] = column.Name
	}
	_, err := io.WriteString(w.out, "[")
	return err
}

func (w *jsonWriter) Row(row []domain.Cell) error {
	// 列名来自数据库，必须先转义再拼进 JSON。
	parts := make([]string, 0, len(row)*2)
	for index, cell := range row {
		key, err := json.Marshal(w.columnName(index))
		if err != nil {
			return err
		}
		value, err := jsonValue(cell)
		if err != nil {
			return err
		}
		parts = append(parts, string(key)+":"+value)
	}

	prefix := ","
	if w.first {
		prefix = ""
		w.first = false
	}
	_, err := fmt.Fprintf(w.out, "%s\n  {%s}", prefix, strings.Join(parts, ","))
	return err
}

func (w *jsonWriter) Close() error {
	_, err := io.WriteString(w.out, "\n]\n")
	return err
}

// columnName 由 Start 缓存的列名按下标取回。
func (w *jsonWriter) columnName(index int) string {
	if index < len(w.names) {
		return w.names[index]
	}
	return strconv.Itoa(index)
}

// jsonValue 数字与布尔按原生类型输出，其余按字符串，NULL 输出 null。
func jsonValue(cell domain.Cell) (string, error) {
	switch cell.Kind {
	case domain.CellNull:
		return "null", nil
	case domain.CellNumber:
		if json.Valid([]byte(cell.Text)) {
			return cell.Text, nil
		}
	case domain.CellBool:
		if cell.Text == "true" || cell.Text == "false" {
			return cell.Text, nil
		}
	}
	encoded, err := json.Marshal(cell.Text)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}
