//go:build integration

package service

import (
	"strings"
	"testing"

	"nereusdb/internal/design"
	"nereusdb/internal/domain"
)

// TestRealTableForeignKeyPreview 用真实库 demo.product_tags 回归验证外键 diff：
// 原样回传不产生语句；改删除动作只出 DROP FOREIGN KEY + ADD CONSTRAINT；
// 新增外键只出 ADD CONSTRAINT。只读：只调 GetDesign 与 PreviewDesign，不执行 DDL。
func TestRealTableForeignKeyPreview(t *testing.T) {
	service, _ := designFixture(t, false)

	designInfo, err := service.GetDesign(DesignRequest{
		ConnectionID: "design-it",
		Database:     "demo",
		Table:        "product_tags",
	})
	if err != nil {
		t.Skipf("真实表不可用：%v", err)
	}
	if len(designInfo.ForeignKeys) < 2 {
		t.Skipf("期望至少两个外键，实际 %d 个", len(designInfo.ForeignKeys))
	}

	// 按前端 toColumn 的语义构造列集合。
	frontend := make([]domain.Column, 0, len(designInfo.Columns))
	for index, column := range designInfo.Columns {
		sent := column
		sent.DataType = ""
		if sent.Default != nil && *sent.Default == "" {
			sent.Default = nil
		}
		sent.GenerationType = "virtual"
		sent.GenerationExpr = ""
		sent.Extra = ""
		sent.Position = index + 1
		sent.OrigName = sent.Name
		frontend = append(frontend, sent)
	}
	var primaryKey []string
	for _, column := range designInfo.Columns {
		if column.Key == "PRI" {
			primaryKey = append(primaryKey, column.Name)
		}
	}

	// 前端把动作归一化成 RESTRICT（下拉里没有 NO ACTION），后端应视作未变化。
	frontendForeignKeys := make([]domain.ForeignKey, 0, len(designInfo.ForeignKeys))
	for _, fk := range designInfo.ForeignKeys {
		sent := fk
		sent.OnDelete = frontendRule(fk.OnDelete)
		sent.OnUpdate = frontendRule(fk.OnUpdate)
		frontendForeignKeys = append(frontendForeignKeys, sent)
	}

	request := func(foreignKeys []domain.ForeignKey) design.ApplyRequest {
		return design.ApplyRequest{
			Table:       "product_tags",
			Columns:     frontend,
			PrimaryKey:  primaryKey,
			Indexes:     secondaryIndexes(designInfo.Indexes),
			ForeignKeys: foreignKeys,
		}
	}

	// 1. 无修改 → 无语句。
	result, err := service.PreviewDesign(request(frontendForeignKeys), "design-it", "demo")
	if err != nil {
		t.Fatalf("预览失败：%v", err)
	}
	if len(result.Statements) != 0 {
		t.Errorf("外键无变化时应无语句，实际 %d 条：\n%s",
			len(result.Statements), strings.Join(result.Statements, "\n"))
	}

	// 2. 把第一个外键的删除动作改成 SET NULL → 只应该外键的 DROP + ADD。
	changed := append([]domain.ForeignKey{}, frontendForeignKeys...)
	changed[0].OnDelete = "SET NULL"
	result, err = service.PreviewDesign(request(changed), "design-it", "demo")
	if err != nil {
		t.Fatalf("预览失败：%v", err)
	}
	if len(result.Statements) != 1 {
		t.Fatalf("仅一个外键变化应只有一条语句，实际 %d 条：\n%s",
			len(result.Statements), strings.Join(result.Statements, "\n"))
	}
	statement := result.Statements[0]
	if !strings.Contains(statement, "DROP FOREIGN KEY `"+changed[0].Name+"`") {
		t.Errorf("缺少删除旧外键：%s", statement)
	}
	if !strings.Contains(statement, "ADD CONSTRAINT `"+changed[0].Name+"`") ||
		!strings.Contains(statement, "ON DELETE SET NULL") {
		t.Errorf("缺少新增外键或删除动作：%s", statement)
	}
	// 另一个外键未改动，不应出现在语句里。
	if strings.Contains(statement, changed[1].Name) {
		t.Errorf("未变化的外键不应出现：%s", statement)
	}

	// 3. 新增一个外键 → 只出 ADD CONSTRAINT。
	added := append([]domain.ForeignKey{}, frontendForeignKeys...)
	added = append(added, domain.ForeignKey{
		Name:        "fk_it_probe",
		Columns:     []string{frontend[0].Name},
		RefDatabase: "demo",
		RefTable:    "products",
		RefColumns:  []string{"id"},
		OnDelete:    "RESTRICT",
		OnUpdate:    "RESTRICT",
	})
	result, err = service.PreviewDesign(request(added), "design-it", "demo")
	if err != nil {
		t.Fatalf("预览失败：%v", err)
	}
	if len(result.Statements) != 1 ||
		!strings.Contains(result.Statements[0], "ADD CONSTRAINT `fk_it_probe`") {
		t.Fatalf("新增外键应只出一条 ADD：%v", result.Statements)
	}
	if strings.Contains(result.Statements[0], "DROP FOREIGN KEY") {
		t.Errorf("新增外键不应删除已有外键：%s", result.Statements[0])
	}
}

// frontendRule 模拟前端下拉的归一化：RESTRICT 与 NO ACTION 在 MySQL 等价，统一显示 RESTRICT。
func frontendRule(rule string) string {
	switch strings.ToUpper(strings.TrimSpace(rule)) {
	case "", "RESTRICT", "NO ACTION":
		return "RESTRICT"
	}
	return strings.ToUpper(strings.TrimSpace(rule))
}
