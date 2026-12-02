//go:build integration

package service

import (
	"strings"
	"testing"

	"nereusdb/internal/design"
	"nereusdb/internal/domain"
)

// TestRealTableTriggerPreview 用真实库 demo.orders 上已有触发器回归触发器 diff：
// 原样回传不得产生任何语句；只改一条语句体时只允许出现该触发器的 DROP 与 CREATE，
// 不应牵连 ALTER TABLE。
//
// 只读：只调 GetDesign 与 PreviewDesign。
func TestRealTableTriggerPreview(t *testing.T) {
	service, _ := designFixture(t, false)

	designInfo, err := service.GetDesign(DesignRequest{
		ConnectionID: "design-it",
		Database:     "demo",
		Table:        "orders",
	})
	if err != nil {
		t.Skipf("真实表不可用：%v", err)
	}
	if len(designInfo.Triggers) == 0 {
		t.Skip("demo.orders 上没有触发器，跳过触发器回归")
	}

	columns := realTableColumns(designInfo.Columns)
	var primaryKey []string
	for _, column := range designInfo.Columns {
		if column.Key == "PRI" {
			primaryKey = append(primaryKey, column.Name)
		}
	}
	base := design.ApplyRequest{
		Table:       "orders",
		Columns:     columns,
		PrimaryKey:  primaryKey,
		Indexes:     secondaryIndexes(designInfo.Indexes),
		ForeignKeys: append([]domain.ForeignKey{}, designInfo.ForeignKeys...),
		// 库内读回的触发器带 AFTER/INSERT 原文与语句体，前端原样回传。
		Triggers: append([]domain.Trigger{}, designInfo.Triggers...),
	}

	result, err := service.PreviewDesign(base, "design-it", "demo")
	if err != nil {
		t.Fatalf("预览失败：%v", err)
	}
	if len(result.Statements) != 0 {
		t.Errorf("触发器原样回传时不应有语句，实际 %d 条：\n%s",
			len(result.Statements), strings.Join(result.Statements, "\n"))
	}

	// 只改第一条触发器的语句体：应只重建这一条。
	modified := append([]domain.Trigger{}, base.Triggers...)
	modified[0].Statement = "BEGIN\n  -- regression\nEND"
	next := base
	next.Triggers = modified

	result, err = service.PreviewDesign(next, "design-it", "demo")
	if err != nil {
		t.Fatalf("预览失败：%v", err)
	}
	if len(result.Statements) != 2 {
		t.Fatalf("改动一条触发器应产生 DROP 与 CREATE 共 2 条语句，实际 %d 条：\n%s",
			len(result.Statements), strings.Join(result.Statements, "\n"))
	}
	drops, creates := result.Statements[0], result.Statements[1]
	if !strings.HasPrefix(drops, "DROP TRIGGER IF EXISTS ") || !strings.Contains(drops, modified[0].Name) {
		t.Errorf("第一条语句应是该触发器的 DROP，实际：%s", drops)
	}
	if !strings.HasPrefix(creates, "CREATE TRIGGER ") || !strings.Contains(creates, "FOR EACH ROW") {
		t.Errorf("第二条语句应是 CREATE TRIGGER，实际：%s", creates)
	}
	if !strings.Contains(creates, "-- regression") {
		t.Errorf("CREATE 语句应包含新语句体，实际：%s", creates)
	}
	for _, statement := range result.Statements {
		if strings.Contains(statement, "ALTER TABLE") {
			t.Errorf("触发器改动不应产生 ALTER TABLE：%s", statement)
		}
	}
}

// realTableColumns 按前端 toColumn 的语义构造提交用的列集合：
// dataType 清空、空默认值转 nil、生成列保留类型与表达式、普通列回传默认 virtual、
// Extra 由自增与自动更新两个开关重建。
func realTableColumns(columns []domain.Column) []domain.Column {
	sent := make([]domain.Column, 0, len(columns))
	for index, column := range columns {
		item := column
		item.DataType = ""
		if item.Default != nil && *item.Default == "" {
			item.Default = nil
		}
		if !item.Generated {
			item.GenerationType = "virtual"
			item.GenerationExpr = ""
		} else if item.GenerationType == "" {
			item.GenerationType = "virtual"
		}
		extra := strings.ToLower(column.Extra)
		var parts []string
		if strings.Contains(extra, "auto_increment") {
			parts = append(parts, "auto_increment")
		}
		if strings.Contains(extra, "on update") {
			parts = append(parts, "on update CURRENT_TIMESTAMP")
		}
		item.Extra = strings.Join(parts, " ")
		item.Position = index + 1
		item.OrigName = item.Name
		sent = append(sent, item)
	}
	return sent
}
