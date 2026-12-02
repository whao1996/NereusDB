//go:build integration

package service

import (
	"strings"
	"testing"

	"nereusdb/internal/design"
	"nereusdb/internal/domain"
)

// TestRealTableDesignPreviewNoFalseModify 用真实库的 devops_service.devops_app_service
// 回归验证设计器预览不误报：前端回传的 payload 语义（dataType 清空、default 空串转
// nil、generationType 回传默认 virtual、extra 由自增/自动更新重建、position 为草稿
// 序号）下，无修改应无语句，仅去掉复合主键的一列应只产生主键子句。
// 只读：只调 GetDesign 与 PreviewDesign，不执行任何 DDL。
func TestRealTableDesignPreviewNoFalseModify(t *testing.T) {
	service, _ := designFixture(t, false)

	designInfo, err := service.GetDesign(DesignRequest{
		ConnectionID: "design-it",
		Database:     "devops_service",
		Table:        "devops_app_service",
	})
	if err != nil {
		t.Skipf("真实表不可用：%v", err)
	}

	var oldPK []string
	for _, c := range designInfo.Columns {
		if c.Key == "PRI" {
			oldPK = append(oldPK, c.Name)
		}
	}
	if len(oldPK) < 2 {
		t.Fatalf("期望复合主键，实际 %v", oldPK)
	}

	// 按前端 toColumn 的语义构造提交 payload。
	frontend := make([]domain.Column, 0, len(designInfo.Columns))
	for index, c := range designInfo.Columns {
		sent := c
		sent.DataType = ""
		if sent.Default != nil && *sent.Default == "" {
			sent.Default = nil
		}
		sent.GenerationType = "virtual"
		sent.GenerationExpr = ""
		sent.Extra = ""
		if strings.Contains(strings.ToLower(c.Extra), "auto_increment") {
			sent.Extra = "auto_increment"
		}
		sent.Position = index + 1
		sent.OrigName = sent.Name
		frontend = append(frontend, sent)
	}

	// 未做任何修改、主键与索引保持原样 → 应无语句。
	result, err := service.PreviewDesign(design.ApplyRequest{
		Table:      "devops_app_service",
		Columns:    frontend,
		PrimaryKey: oldPK,
		Indexes:    secondaryIndexes(designInfo.Indexes),
		// 外键按前端原样回传（含库名与动作），不得被判成变更。
		ForeignKeys: append([]domain.ForeignKey{}, designInfo.ForeignKeys...),
	}, "design-it", "devops_service")
	if err != nil {
		t.Fatalf("预览失败：%v", err)
	}
	if len(result.Statements) != 0 {
		t.Errorf("无修改时应无语句，实际 %d 条：\n%s", len(result.Statements), strings.Join(result.Statements, "\n"))
	}

	// 仅去掉主键中除第一列外的其他列 → 应只有主键子句。
	result, err = service.PreviewDesign(design.ApplyRequest{
		Table:       "devops_app_service",
		Columns:     frontend,
		PrimaryKey:  oldPK[:1],
		Indexes:     secondaryIndexes(designInfo.Indexes),
		ForeignKeys: append([]domain.ForeignKey{}, designInfo.ForeignKeys...),
	}, "design-it", "devops_service")
	if err != nil {
		t.Fatalf("预览失败：%v", err)
	}
	if len(result.Statements) != 1 {
		t.Fatalf("仅主键变化应只有一条语句，实际 %d 条：\n%s", len(result.Statements), strings.Join(result.Statements, "\n"))
	}
	statement := result.Statements[0]
	if !strings.Contains(statement, "DROP PRIMARY KEY") || !strings.Contains(statement, "ADD PRIMARY KEY") {
		t.Errorf("应包含主键子句：%s", statement)
	}
	for _, forbidden := range []string{"MODIFY COLUMN", " FIRST", " AFTER "} {
		if strings.Contains(statement, forbidden) {
			t.Errorf("仅主键变化不应包含 %s：%s", forbidden, statement)
		}
	}
}

// secondaryIndexes 取二级索引（去掉 PRIMARY），模拟前端索引页提交的集合。
func secondaryIndexes(indexes []domain.Index) []domain.Index {
	result := make([]domain.Index, 0, len(indexes))
	for _, index := range indexes {
		if strings.EqualFold(index.Name, "PRIMARY") {
			continue
		}
		result = append(result, index)
	}
	return result
}
