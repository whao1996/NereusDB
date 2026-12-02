package mysql

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"nereusdb/internal/domain"
)

const (
	defaultMaxRows  = 5000
	maxPreviewBytes = 64
)

// cellKind 按数据库类型决定前端渲染方式。
func cellKind(typeName string) domain.CellKind {
	upper := strings.ToUpper(typeName)
	switch {
	case strings.Contains(upper, "DECIMAL"), strings.Contains(upper, "NUMERIC"),
		strings.Contains(upper, "INT"), strings.Contains(upper, "FLOAT"),
		strings.Contains(upper, "DOUBLE"), upper == "YEAR":
		return domain.CellNumber
	case strings.Contains(upper, "DATETIME"), strings.Contains(upper, "TIMESTAMP"),
		upper == "DATE", upper == "TIME":
		return domain.CellTime
	case upper == "JSON":
		return domain.CellJSON
	case strings.Contains(upper, "BLOB"), strings.Contains(upper, "BINARY"),
		upper == "BIT", upper == "GEOMETRY":
		return domain.CellBinary
	default:
		return domain.CellText
	}
}

// encodeValue 把驱动返回值转成可传输的单元格。
//
// 数字一律保留原始文本。DECIMAL 与超过 2^53 的 BIGINT 转成 float64 会在前端被静默改数，
// 这是硬约束，不能用 fmt.Sprint 图省事。
func encodeValue(value any, typeName string) domain.Cell {
	if value == nil {
		return domain.Cell{Kind: domain.CellNull}
	}

	kind := cellKind(typeName)

	switch typed := value.(type) {
	case []byte:
		if kind == domain.CellBinary {
			return domain.Cell{Kind: domain.CellBinary, Text: hexPreview(typed)}
		}
		return domain.Cell{Kind: kind, Text: string(typed)}
	case string:
		return domain.Cell{Kind: kind, Text: typed}
	case time.Time:
		return domain.Cell{Kind: domain.CellTime, Text: typed.Format(time.RFC3339Nano)}
	case int64:
		return domain.Cell{Kind: domain.CellNumber, Text: strconv.FormatInt(typed, 10)}
	case uint64:
		return domain.Cell{Kind: domain.CellNumber, Text: strconv.FormatUint(typed, 10)}
	case float64:
		return domain.Cell{Kind: domain.CellNumber, Text: strconv.FormatFloat(typed, 'g', -1, 64)}
	case bool:
		return domain.Cell{Kind: domain.CellBool, Text: strconv.FormatBool(typed)}
	default:
		return domain.Cell{Kind: kind, Text: fmt.Sprint(typed)}
	}
}

// hexPreview 只传前 64 字节，避免把图片塞进 IPC。
func hexPreview(data []byte) string {
	limit := len(data)
	if limit > maxPreviewBytes {
		limit = maxPreviewBytes
	}

	var builder strings.Builder
	builder.Grow(limit*2 + 16)
	for index := 0; index < limit; index++ {
		fmt.Fprintf(&builder, "%02X", data[index])
	}
	if len(data) > limit {
		fmt.Fprintf(&builder, "… (%d 字节)", len(data))
	}
	return builder.String()
}
