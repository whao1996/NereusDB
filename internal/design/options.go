package design

import (
	"fmt"
	"strings"

	"nereusdb/internal/domain"
)

// 本文件负责表级选项（存储引擎、字符集、排序规则、自增值）的校验与 diff。
// 与列/索引的差异分开，便于单独测试，也让 design.go 保持在行数预算内。

// tableOptions 是校验并去空白后的表级选项。
type tableOptions struct {
	engine        string
	charset       string
	collation     string
	rowFormat     string
	autoIncrement *uint64
}

// tableOptionNames 校验表级选项名。这些值没有引号包裹，会原样写进 DDL，
// 因此只允许字母、数字与下划线，避免被拼进任意语句。
func tableOptionNames(req ApplyRequest) (tableOptions, error) {
	options := tableOptions{autoIncrement: req.AutoIncrement}
	for _, item := range []struct {
		label string
		value string
		dst   *string
	}{
		{"存储引擎", req.Engine, &options.engine},
		{"字符集", req.Charset, &options.charset},
		{"排序规则", req.Collation, &options.collation},
		{"行格式", req.RowFormat, &options.rowFormat},
	} {
		value := strings.TrimSpace(item.value)
		if value == "" {
			continue
		}
		if !validOptionName(value) {
			return tableOptions{}, fmt.Errorf("%s 只能包含字母、数字与下划线：%s", item.label, item.value)
		}
		*item.dst = value
	}
	// 排序规则必须归属某个字符集，单给排序规则无法确定 DEFAULT COLLATE 的上下文。
	if options.collation != "" && options.charset == "" {
		return tableOptions{}, fmt.Errorf("指定排序规则时必须同时指定字符集")
	}
	return options, nil
}

// validOptionName 判断选项名是否只含字母、数字与下划线。
func validOptionName(value string) bool {
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
		default:
			return false
		}
	}
	return true
}

// tableOptionClauses 对比当前表级选项，生成 ENGINE、字符集、排序规则与自增子句。
//
// 字符集与排序规则分开判断：只换排序规则时写 DEFAULT COLLATE，不顺手把字符集
// 也重设一遍。MySQL 语义下 AUTO_INCREMENT 低于现有最大值+1 时会被自动抬高。
func tableOptionClauses(old domain.TableOptions, options tableOptions) []string {
	var clauses []string
	if options.engine != "" && !strings.EqualFold(options.engine, old.Engine) {
		clauses = append(clauses, "ENGINE = "+options.engine)
	}

	charsetChanged := options.charset != "" && !strings.EqualFold(options.charset, old.Charset)
	collationChanged := options.collation != "" && !strings.EqualFold(options.collation, old.Collation)
	switch {
	case charsetChanged && collationChanged:
		clauses = append(clauses,
			"DEFAULT CHARACTER SET = "+options.charset+" COLLATE = "+options.collation)
	case charsetChanged:
		clauses = append(clauses, "DEFAULT CHARACTER SET = "+options.charset)
	case collationChanged:
		clauses = append(clauses, "DEFAULT COLLATE = "+options.collation)
	}

	// 行格式按大写写出：库内读回的是 Dynamic 这类混合大小写，MySQL 关键字两种
	// 写法都接受，统一大写便于阅读与比较。
	if options.rowFormat != "" && !strings.EqualFold(options.rowFormat, old.RowFormat) {
		clauses = append(clauses, "ROW_FORMAT = "+strings.ToUpper(options.rowFormat))
	}

	if options.autoIncrement != nil && *options.autoIncrement != old.AutoIncrement {
		clauses = append(clauses, fmt.Sprintf("AUTO_INCREMENT = %d", *options.autoIncrement))
	}
	return clauses
}
