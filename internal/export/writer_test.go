package export

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"nereusdb/internal/domain"
)

func columns() []domain.ColumnMeta {
	return []domain.ColumnMeta{
		{Name: "id", Kind: domain.CellNumber},
		{Name: "name", Kind: domain.CellText},
		{Name: "note", Kind: domain.CellText},
	}
}

func TestCSVEscapesAndNull(t *testing.T) {
	var buffer bytes.Buffer
	writer, err := New(CSV, &buffer)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Start(columns()); err != nil {
		t.Fatal(err)
	}
	if err := writer.Row([]domain.Cell{
		{Kind: domain.CellNumber, Text: "1"},
		{Kind: domain.CellText, Text: `say "hi", ok`},
		{Kind: domain.CellNull},
	}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	output := buffer.String()
	if !strings.HasPrefix(output, "\ufeff") {
		t.Error("CSV 应带 UTF-8 BOM")
	}
	if !strings.Contains(output, "id,name,note\r\n") {
		t.Errorf("表头不符合预期：%q", output)
	}
	if !strings.Contains(output, `"say ""hi"", ok",`) {
		t.Errorf("引号与逗号未正确转义：%q", output)
	}
	if !strings.Contains(output, "1,") || !strings.HasSuffix(output, "\r\n") {
		t.Errorf("行格式不符合预期：%q", output)
	}
}

func TestJSONStreamsValidArray(t *testing.T) {
	var buffer bytes.Buffer
	writer, err := New(JSON, &buffer)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Start(columns()); err != nil {
		t.Fatal(err)
	}
	_ = writer.Row([]domain.Cell{
		{Kind: domain.CellNumber, Text: "12345678901234567890"},
		{Kind: domain.CellText, Text: `he said "hi"`},
		{Kind: domain.CellNull},
	})
	_ = writer.Row([]domain.Cell{
		{Kind: domain.CellNumber, Text: "2"},
		{Kind: domain.CellBool, Text: "true"},
		{Kind: domain.CellText, Text: "x"},
	})
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	var rows []map[string]any
	if err := json.Unmarshal(buffer.Bytes(), &rows); err != nil {
		t.Fatalf("输出不是合法 JSON：%v\n%s", err, buffer.String())
	}
	if len(rows) != 2 {
		t.Fatalf("应有 2 行，实际 %d", len(rows))
	}
	if rows[0]["note"] != nil {
		t.Errorf("NULL 应输出 null：%+v", rows[0])
	}
	if rows[0]["name"] != `he said "hi"` {
		t.Errorf("字符串转义错误：%+v", rows[0])
	}
	if rows[1]["name"] != true {
		t.Errorf("布尔值应输出原生类型：%+v", rows[1])
	}
}

func TestUnsupportedFormat(t *testing.T) {
	if _, err := New("xml", &bytes.Buffer{}); err == nil {
		t.Fatal("未知格式应返回错误")
	}
}
