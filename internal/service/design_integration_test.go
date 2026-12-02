//go:build integration

package service

import (
	"context"
	"testing"
	"time"

	"nereusdb/internal/design"
	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
	"nereusdb/internal/meta"
	"nereusdb/internal/platform"
	"nereusdb/internal/safety"
	"nereusdb/internal/store"
)

// designFixture 构造表设计服务，连接参数与 tableFixture 保持一致。
func designFixture(t *testing.T, readOnly bool) (*TableDesignService, *meta.Service) {
	t.Helper()
	ensureMySQLDriver()

	repo := store.NewMemory()
	cfg := domain.ConnConfig{
		ID:       "design-it",
		Name:     "本地测试库",
		Driver:   domain.DriverMySQL,
		ReadOnly: readOnly,
		Fields: map[string]string{
			"host": "127.0.0.1",
			"port": "3306",
			"user": "root",
			"tls":  "disabled",
		},
	}
	if err := repo.Save(cfg); err != nil {
		t.Fatal(err)
	}
	secrets := platform.NewMemorySecrets()
	if err := secrets.Set(cfg.ID, "root"); err != nil {
		t.Fatal(err)
	}

	sessions := meta.New(repo, secrets)
	t.Cleanup(func() { _ = sessions.Close() })
	gate := safety.NewGate(time.Minute)
	return NewTableDesignService(repo, sessions, gate), sessions
}

// TestGetDesignAndApplyDesign 端到端验证表设计器的读取与结构变更。
func TestGetDesignAndApplyDesign(t *testing.T) {
	service, sessions := designFixture(t, false)
	prepareDesignTable(t, sessions)

	got, err := service.GetDesign(DesignRequest{
		ConnectionID: "design-it",
		Database:     "nereus_it",
		Table:        "table_design",
	})
	if err != nil {
		t.Fatalf("读取设计信息失败：%v", err)
	}
	if got.IsView {
		t.Fatal("普通表不应被判定为视图")
	}
	if len(got.Columns) != 3 {
		t.Fatalf("应读到 3 列，实际 %d", len(got.Columns))
	}
	if got.Options.Engine == "" {
		t.Fatal("表选项的存储引擎不应为空")
	}

	// 应用一次结构变更：新增一列。
	_, err = service.ApplyDesign(design.ApplyRequest{
		Table: "table_design",
		Columns: []domain.Column{
			{Name: "id", OrigName: "id", BaseType: "int", Nullable: false, Position: 1},
			{Name: "name", OrigName: "name", BaseType: "varchar", Length: 64, Nullable: true, Position: 2},
			{Name: "payload", OrigName: "payload", BaseType: "blob", Nullable: true, Position: 3},
			{Name: "extra_col", OrigName: "", BaseType: "varchar", Length: 32, Nullable: true, Position: 4},
		},
		PrimaryKey: []string{"id"},
	}, "design-it", "nereus_it")
	if err != nil {
		t.Fatalf("应用结构变更失败：%v", err)
	}

	after, err := service.GetDesign(DesignRequest{
		ConnectionID: "design-it",
		Database:     "nereus_it",
		Table:        "table_design",
	})
	if err != nil {
		t.Fatalf("重新读取失败：%v", err)
	}
	if len(after.Columns) != 4 {
		t.Fatalf("应用后应有 4 列，实际 %d", len(after.Columns))
	}
}

// TestPreviewDesignMatchesApply 预览应生成与实际执行一致的语句，且不改动表结构。
func TestPreviewDesignMatchesApply(t *testing.T) {
	service, sessions := designFixture(t, false)
	prepareDesignTable(t, sessions)

	request := design.ApplyRequest{
		Table: "table_design",
		Columns: []domain.Column{
			{Name: "id", OrigName: "id", BaseType: "int", Nullable: false, Position: 1},
			{Name: "name", OrigName: "name", BaseType: "varchar", Length: 128, Nullable: true, Position: 2},
			{Name: "payload", OrigName: "payload", BaseType: "blob", Nullable: true, Position: 3},
		},
		PrimaryKey: []string{"id"},
	}

	before, err := service.GetDesign(DesignRequest{
		ConnectionID: "design-it",
		Database:     "nereus_it",
		Table:        "table_design",
	})
	if err != nil {
		t.Fatalf("读取设计信息失败：%v", err)
	}

	result, err := service.PreviewDesign(request, "design-it", "nereus_it")
	if err != nil {
		t.Fatalf("预览失败：%v", err)
	}
	if len(result.Statements) == 0 {
		t.Fatal("修改了 name 长度，预览应生成至少一条 ALTER")
	}
	for _, statement := range result.Statements {
		if statement == "" {
			t.Fatal("预览语句不应为空")
		}
	}

	// 预览不落库：列结构应保持原样。
	after, err := service.GetDesign(DesignRequest{
		ConnectionID: "design-it",
		Database:     "nereus_it",
		Table:        "table_design",
	})
	if err != nil {
		t.Fatalf("预览后读取失败：%v", err)
	}
	if len(after.Columns) != len(before.Columns) {
		t.Fatalf("预览不应改动表结构：之前 %d 列，之后 %d 列", len(before.Columns), len(after.Columns))
	}
	if after.Columns[1].Length != before.Columns[1].Length {
		t.Fatalf("预览不应改动列定义：name 长度之前 %d，之后 %d", before.Columns[1].Length, after.Columns[1].Length)
	}

	// 预览与实际执行应生成同样的语句集合。
	applied, err := service.ApplyDesign(request, "design-it", "nereus_it")
	if err != nil {
		t.Fatalf("应用结构变更失败：%v", err)
	}
	if len(applied.Statements) != len(result.Statements) {
		t.Fatalf("预览与执行的语句数不一致：预览 %d，执行 %d", len(result.Statements), len(applied.Statements))
	}
}

// TestApplyDesignRejectsReadOnly 只读连接应拒绝结构变更。
func TestApplyDesignRejectsReadOnly(t *testing.T) {
	_, writable := designFixture(t, false)
	prepareDesignTable(t, writable)

	service, _ := designFixture(t, true)
	_, err := service.ApplyDesign(design.ApplyRequest{
		Table:      "table_design",
		Columns:    []domain.Column{{Name: "id", OrigName: "id", BaseType: "int", Nullable: false}},
		PrimaryKey: []string{"id"},
	}, "design-it", "nereus_it")
	if err == nil {
		t.Fatal("只读连接应拒绝结构变更")
	}
}

// prepareDesignTable 准备一张带主键的测试表。
func prepareDesignTable(t *testing.T, sessions *meta.Service) {
	t.Helper()
	session, err := sessions.Session(context.Background(), "design-it")
	if err != nil {
		t.Fatalf("连接失败：%v", err)
	}
	statements := []string{
		"CREATE DATABASE IF NOT EXISTS nereus_it",
		"DROP TABLE IF EXISTS nereus_it.table_design",
		"CREATE TABLE nereus_it.table_design (id INT PRIMARY KEY, name VARCHAR(64) NULL, payload BLOB NULL)",
	}
	for _, statement := range statements {
		if _, err := session.Exec(context.Background(), driver.Request{SQL: statement}); err != nil {
			t.Fatalf("准备测试表失败（%s）：%v", statement, err)
		}
	}
	t.Cleanup(func() {
		_, _ = session.Exec(context.Background(), driver.Request{SQL: "DROP TABLE IF EXISTS nereus_it.table_design"})
	})
}
