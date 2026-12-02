package mysql

import (
	"strings"
	"testing"
	"time"

	"nereusdb/internal/domain"
)

func TestCellKind(t *testing.T) {
	cases := map[string]domain.CellKind{
		"DECIMAL":         domain.CellNumber,
		"BIGINT":          domain.CellNumber,
		"BIGINT UNSIGNED": domain.CellNumber,
		"DOUBLE":          domain.CellNumber,
		"DATETIME":        domain.CellTime,
		"TIMESTAMP":       domain.CellTime,
		"JSON":            domain.CellJSON,
		"BLOB":            domain.CellBinary,
		"VARBINARY":       domain.CellBinary,
		"BIT":             domain.CellBinary,
		"VARCHAR":         domain.CellText,
		"TEXT":            domain.CellText,
	}
	for typeName, want := range cases {
		if got := cellKind(typeName); got != want {
			t.Errorf("%s 的单元格类型应为 %s，实际 %s", typeName, want, got)
		}
	}
}

func TestEncodeValueKeepsDecimalPrecision(t *testing.T) {
	cell := encodeValue([]byte("12345678901234567890.12"), "DECIMAL")
	if cell.Kind != domain.CellNumber {
		t.Errorf("DECIMAL 应渲染为数字，实际 %s", cell.Kind)
	}
	if cell.Text != "12345678901234567890.12" {
		t.Errorf("精度丢失：%q", cell.Text)
	}
}

func TestEncodeValueTypes(t *testing.T) {
	if cell := encodeValue(nil, "VARCHAR"); cell.Kind != domain.CellNull {
		t.Errorf("NULL 应渲染为空值，实际 %s", cell.Kind)
	}

	stamp := time.Date(2026, 11, 19, 9, 30, 0, 0, time.UTC)
	cell := encodeValue(stamp, "DATETIME")
	if cell.Kind != domain.CellTime || !strings.HasPrefix(cell.Text, "2026-11-19T09:30:00") {
		t.Errorf("时间编码错误：%+v", cell)
	}

	if cell := encodeValue(int64(42), "BIGINT"); cell.Kind != domain.CellNumber || cell.Text != "42" {
		t.Errorf("整数编码错误：%+v", cell)
	}

	if cell := encodeValue([]byte(`{"a":1}`), "JSON"); cell.Kind != domain.CellJSON || cell.Text != `{"a":1}` {
		t.Errorf("JSON 编码错误：%+v", cell)
	}
}

func TestEncodeValueTruncatesBinary(t *testing.T) {
	payload := make([]byte, 200)
	for index := range payload {
		payload[index] = 0xAB
	}
	cell := encodeValue(payload, "BLOB")
	if cell.Kind != domain.CellBinary {
		t.Fatalf("BLOB 应渲染为二进制，实际 %s", cell.Kind)
	}
	if !strings.Contains(cell.Text, "200 字节") {
		t.Errorf("截断提示缺失：%q", cell.Text)
	}
	if len(cell.Text) > 200 {
		t.Errorf("预览过长，实际 %d 字符", len(cell.Text))
	}
}

func TestHexPreviewShortValue(t *testing.T) {
	if got := hexPreview([]byte{0x01, 0xFF}); got != "01FF" {
		t.Errorf("十六进制格式错误：%q", got)
	}
}
