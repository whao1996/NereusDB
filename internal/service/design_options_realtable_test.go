//go:build integration

package service

import (
	"strings"
	"testing"

	"nereusdb/internal/design"
	"nereusdb/internal/domain"
)

// TestRealTableDesignPreviewTableOptions 用真实表回归表级选项的 diff：
// 前端总是回传引擎、字符集与排序规则，未变化时不能产生任何子句；
// 只换排序规则时不能顺手把字符集也重设一遍。
// 只读：只调 GetDesign、OptionCatalog 与 PreviewDesign，不执行 DDL。
func TestRealTableDesignPreviewTableOptions(t *testing.T) {
	service, _ := designFixture(t, false)

	designInfo, err := service.GetDesign(DesignRequest{
		ConnectionID: "design-it",
		Database:     "devops_service",
		Table:        "devops_app_service",
	})
	if err != nil {
		t.Skipf("真实表不可用：%v", err)
	}
	options := designInfo.Options
	if options.Charset == "" || options.Collation == "" {
		t.Skipf("表 devops_service.devops_app_service 缺少字符集信息，跳过：%+v", options)
	}

	// 前端语义的公共部分：列、主键、索引、外键都按原样回传，只动表级选项。
	base := design.ApplyRequest{
		Table:       "devops_app_service",
		Columns:     realTableColumns(designInfo.Columns),
		PrimaryKey:  primaryKeyColumns(designInfo.Columns),
		Indexes:     secondaryIndexes(designInfo.Indexes),
		ForeignKeys: append([]domain.ForeignKey{}, designInfo.ForeignKeys...),
		Engine:      options.Engine,
		Charset:     options.Charset,
		Collation:   options.Collation,
		RowFormat:   options.RowFormat,
	}

	// 原样回传 → 不应产生语句。
	result, err := service.PreviewDesign(base, "design-it", "devops_service")
	if err != nil {
		t.Fatalf("预览失败：%v", err)
	}
	if len(result.Statements) != 0 {
		t.Errorf("表级选项未变化时应无语句，实际 %d 条：\n%s",
			len(result.Statements), strings.Join(result.Statements, "\n"))
	}

	// 同一字符集下换一个排序规则 → 只写 DEFAULT COLLATE。
	catalog, err := service.OptionCatalog("design-it")
	if err != nil {
		t.Fatalf("读取表选项目录失败：%v", err)
	}
	other := ""
	for _, charset := range catalog.Charsets {
		if charset.Name != options.Charset {
			continue
		}
		for _, collation := range charset.Collations {
			if collation.Name != options.Collation {
				other = collation.Name
				break
			}
		}
	}
	if other == "" {
		t.Skipf("字符集 %s 只有一个排序规则，跳过排序规则用例", options.Charset)
	}
	next := base
	next.Collation = other
	result, err = service.PreviewDesign(next, "design-it", "devops_service")
	if err != nil {
		t.Fatalf("预览失败：%v", err)
	}
	if len(result.Statements) != 1 ||
		!strings.Contains(result.Statements[0], "DEFAULT COLLATE = "+other) {
		t.Fatalf("仅排序规则变化应只生成 DEFAULT COLLATE：\n%s",
			strings.Join(result.Statements, "\n"))
	}
	if statement := result.Statements[0]; strings.Contains(statement, "CHARACTER SET") {
		t.Errorf("字符集未变化不应写 CHARACTER SET：%s", statement)
	}

	// 换行格式 → 只写 ROW_FORMAT。
	nextRowFormat := "COMPRESSED"
	if strings.EqualFold(options.RowFormat, nextRowFormat) {
		nextRowFormat = "DYNAMIC"
	}
	next = base
	next.RowFormat = nextRowFormat
	result, err = service.PreviewDesign(next, "design-it", "devops_service")
	if err != nil {
		t.Fatalf("预览失败：%v", err)
	}
	if len(result.Statements) != 1 ||
		!strings.Contains(result.Statements[0], "ROW_FORMAT = "+nextRowFormat) {
		t.Fatalf("仅行格式变化应只生成 ROW_FORMAT：\n%s", strings.Join(result.Statements, "\n"))
	}

	// 换一个字符集 → 同时写出字符集与该字符集的排序规则。
	var target *domain.CharsetOption
	for index := range catalog.Charsets {
		charset := &catalog.Charsets[index]
		if charset.Name != options.Charset && len(charset.Collations) > 0 {
			target = charset
			break
		}
	}
	if target == nil {
		t.Skip("服务器只有一个字符集，跳过字符集用例")
	}
	next = base
	next.Charset = target.Name
	next.Collation = target.Collations[0].Name
	result, err = service.PreviewDesign(next, "design-it", "devops_service")
	if err != nil {
		t.Fatalf("预览失败：%v", err)
	}
	want := "DEFAULT CHARACTER SET = " + target.Name + " COLLATE = " + target.Collations[0].Name
	if len(result.Statements) != 1 || !strings.Contains(result.Statements[0], want) {
		t.Fatalf("字符集变化应生成 %s：\n%s", want, strings.Join(result.Statements, "\n"))
	}
}

// primaryKeyColumns 取基线里的主键列，模拟前端字段页提交的主键集合。
func primaryKeyColumns(columns []domain.Column) []string {
	var names []string
	for _, column := range columns {
		if column.Key == "PRI" {
			names = append(names, column.Name)
		}
	}
	return names
}
