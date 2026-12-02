package dump

import (
	"testing"
	"time"

	"nereusdb/internal/domain"
)

func TestLiteralNull(t *testing.T) {
	got := Literal(nil, Column{Kind: domain.CellText})
	if got != "NULL" {
		t.Fatalf("nil 应生成 NULL，得到 %q", got)
	}
}

func TestLiteralString(t *testing.T) {
	cases := []struct {
		input    string
		expected string
	}{
		{"hello", "'hello'"},
		{"it's", `'it\'s'`},
		{`back\slash`, `'back\\slash'`},
		{"line\nbreak", `'line\nbreak'`},
	}
	for _, c := range cases {
		got := Literal(c.input, Column{Kind: domain.CellText})
		if got != c.expected {
			t.Errorf("字符串 %q 期望 %q，得到 %q", c.input, c.expected, got)
		}
	}
}

func TestLiteralNumber(t *testing.T) {
	got := Literal(int64(42), Column{Kind: domain.CellNumber})
	if got != "42" {
		t.Fatalf("数字 42 期望 42，得到 %q", got)
	}
}

func TestLiteralBool(t *testing.T) {
	if got := Literal(true, Column{Kind: domain.CellBool}); got != "true" {
		t.Fatalf("布尔 true 期望 true，得到 %q", got)
	}
	if got := Literal(false, Column{Kind: domain.CellBool}); got != "false" {
		t.Fatalf("布尔 false 期望 false，得到 %q", got)
	}
}

func TestLiteralBinary(t *testing.T) {
	data := []byte{0xDE, 0xAD, 0xBE, 0xEF}
	got := Literal(data, Column{Kind: domain.CellBinary})
	if got != "_binary 0xDEADBEEF" {
		t.Fatalf("二进制应生成十六进制字面量，期望 _binary 0xDEADBEEF，得到 %q", got)
	}
}

func TestLiteralTime(t *testing.T) {
	ts := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	got := Literal(ts, Column{Kind: domain.CellTime})
	if got != "'2026-11-19T12:00:00Z'" {
		t.Fatalf("时间应生成带引号的 RFC3339，得到 %q", got)
	}
}

func TestLiteralBytesAsText(t *testing.T) {
	// 非二进制列的 []byte 应按字符串处理。
	got := Literal([]byte("abc"), Column{Kind: domain.CellText})
	if got != "'abc'" {
		t.Fatalf("文本列 []byte 应生成 'abc'，得到 %q", got)
	}
}
