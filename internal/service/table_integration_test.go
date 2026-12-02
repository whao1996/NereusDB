//go:build integration

package service

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
	"nereusdb/internal/meta"
	"nereusdb/internal/platform"
	"nereusdb/internal/safety"
	"nereusdb/internal/store"
)

const tableOpTable = "nereus_it.table_op"

func tableFixture(t *testing.T, readOnly bool) (*TableService, *meta.Service, *safety.Gate) {
	t.Helper()
	ensureMySQLDriver()

	repo := store.NewMemory()
	cfg := domain.ConnConfig{
		ID:       "table-it",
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
	return NewTableService(repo, sessions, gate), sessions, gate
}

func prepareTableOpTable(t *testing.T, sessions *meta.Service) {
	t.Helper()
	session, err := sessions.Session(context.Background(), "table-it")
	if err != nil {
		t.Fatalf("连接失败：%v", err)
	}

	statements := []string{
		"CREATE DATABASE IF NOT EXISTS nereus_it",
		"DROP TABLE IF EXISTS " + tableOpTable,
		`CREATE TABLE ` + tableOpTable + ` (
			id INT PRIMARY KEY,
			name VARCHAR(64) NULL,
			payload BLOB NULL
		)`,
		"INSERT INTO " + tableOpTable + " (id, name, payload) VALUES (1, 'alice', X'DEADBEEF'), (2, 'bob', NULL)",
	}
	for _, statement := range statements {
		if _, err := session.Exec(context.Background(), driver.Request{SQL: statement}); err != nil {
			t.Fatalf("准备测试表失败（%s）：%v", statement, err)
		}
	}
	t.Cleanup(func() {
		_, _ = session.Exec(context.Background(), driver.Request{SQL: "DROP TABLE IF EXISTS " + tableOpTable})
		_, _ = session.Exec(context.Background(), driver.Request{SQL: "DROP TABLE IF EXISTS " + tableOpTable + "_copy"})
	})
}

func tableExists(t *testing.T, sessions *meta.Service, table string) bool {
	t.Helper()
	session, err := sessions.Session(context.Background(), "table-it")
	if err != nil {
		t.Fatal(err)
	}
	set, err := session.Query(context.Background(), driver.Request{
		SQL:     "SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA='nereus_it' AND TABLE_NAME='" + strings.ReplaceAll(table, "nereus_it.", "") + "'",
		MaxRows: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	return set.Rows[0][0].Text == "1"
}

func TestDuplicateStructureAndData(t *testing.T) {
	service, sessions, _ := tableFixture(t, false)
	prepareTableOpTable(t, sessions)

	session, err := sessions.Session(context.Background(), "table-it")
	if err != nil {
		t.Fatal(err)
	}

	// 准备完整结构：二级索引与外键，验证 SHOW CREATE TABLE 改写方案能保留它们。
	// 外键约束名在同一库内必须唯一，副本的约束名应自动加 _copy 后缀。
	statements := []string{
		"CREATE TABLE IF NOT EXISTS nereus_it.table_op_parent (pid INT PRIMARY KEY)",
		"INSERT IGNORE INTO nereus_it.table_op_parent (pid) VALUES (1), (2)",
		"ALTER TABLE " + tableOpTable + " ADD INDEX idx_name (name)",
		"ALTER TABLE " + tableOpTable + " ADD CONSTRAINT fk_table_op_parent FOREIGN KEY (id) REFERENCES nereus_it.table_op_parent (pid)",
	}
	for _, statement := range statements {
		if _, err := session.Exec(context.Background(), driver.Request{SQL: statement}); err != nil {
			t.Fatalf("准备索引与外键失败（%s）：%v", statement, err)
		}
	}
	t.Cleanup(func() {
		// 副本与原表都还引用父表，先关外键检查再删父表。
		_, _ = session.Exec(context.Background(), driver.Request{SQL: "SET FOREIGN_KEY_CHECKS=0"})
		_, _ = session.Exec(context.Background(), driver.Request{SQL: "DROP TABLE IF EXISTS nereus_it.table_op_parent"})
	})

	_, err = service.Duplicate(TableOpRequest{
		ConnectionID: "table-it",
		Database:     "nereus_it",
		Table:        "table_op",
		TargetTable:  "table_op_copy",
		WithData:     true,
	})
	if err != nil {
		t.Fatalf("复制表失败：%v", err)
	}

	if !tableExists(t, sessions, tableOpTable+"_copy") {
		t.Fatal("复制表应存在")
	}

	// Duplicate 成功后会刷新缓存并关闭旧会话，断言要重新取会话。
	session, err = sessions.Session(context.Background(), "table-it")
	if err != nil {
		t.Fatal(err)
	}

	// 验证二级索引被保留。
	if count := metadataCount(t, session, `
		SELECT COUNT(*) FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = 'nereus_it' AND TABLE_NAME = 'table_op_copy'
		  AND INDEX_NAME = 'idx_name'`); count != 1 {
		t.Errorf("复制表应保留二级索引 idx_name，命中 %d 行", count)
	}

	// 验证外键被保留，且约束名已改写为 fk_table_op_parent_copy 避免与原表冲突。
	if count := metadataCount(t, session, `
		SELECT COUNT(*) FROM information_schema.KEY_COLUMN_USAGE
		WHERE TABLE_SCHEMA = 'nereus_it' AND TABLE_NAME = 'table_op_copy'
		  AND CONSTRAINT_NAME = 'fk_table_op_parent_copy'
		  AND REFERENCED_TABLE_NAME = 'table_op_parent'`); count != 1 {
		t.Errorf("复制表应保留外键且约束名为 fk_table_op_parent_copy，命中 %d 行", count)
	}

	// 验证数据也复制了。
	set, err := session.Query(context.Background(), driver.Request{
		SQL:     "SELECT COUNT(*) FROM " + tableOpTable + "_copy",
		MaxRows: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if set.Rows[0][0].Text != "2" {
		t.Errorf("复制表应有 2 行，实际 %s", set.Rows[0][0].Text)
	}
}

// metadataCount 执行一条返回单行单列计数的元数据查询。
func metadataCount(t *testing.T, session driver.Session, sql string) int {
	t.Helper()
	set, err := session.Query(context.Background(), driver.Request{SQL: sql, MaxRows: 1})
	if err != nil {
		t.Fatal(err)
	}
	count, err := strconv.Atoi(set.Rows[0][0].Text)
	if err != nil {
		t.Fatalf("计数不是数字：%s", set.Rows[0][0].Text)
	}
	return count
}

func TestTruncateTable(t *testing.T) {
	service, sessions, _ := tableFixture(t, false)
	prepareTableOpTable(t, sessions)

	_, err := service.Empty(TableOpRequest{
		ConnectionID: "table-it",
		Database:     "nereus_it",
		Table:        "table_op",
	})
	if err != nil {
		t.Fatalf("清空表失败：%v", err)
	}

	session, _ := sessions.Session(context.Background(), "table-it")
	set, err := session.Query(context.Background(), driver.Request{
		SQL:     "SELECT COUNT(*) FROM " + tableOpTable,
		MaxRows: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if set.Rows[0][0].Text != "0" {
		t.Errorf("清空后应无行，实际 %s", set.Rows[0][0].Text)
	}
}

func TestRenameTable(t *testing.T) {
	service, sessions, _ := tableFixture(t, false)
	prepareTableOpTable(t, sessions)

	_, err := service.Rename(TableOpRequest{
		ConnectionID: "table-it",
		Database:     "nereus_it",
		Table:        "table_op",
		NewName:      "table_op_renamed",
	})
	if err != nil {
		t.Fatalf("重命名失败：%v", err)
	}

	if tableExists(t, sessions, tableOpTable) {
		t.Fatal("旧表名应不存在")
	}
	if !tableExists(t, sessions, "nereus_it.table_op_renamed") {
		t.Fatal("新表名应存在")
	}
	// 清理重命名后的表。
	session, _ := sessions.Session(context.Background(), "table-it")
	_, _ = session.Exec(context.Background(), driver.Request{SQL: "DROP TABLE IF EXISTS nereus_it.table_op_renamed"})
}

func TestDropTable(t *testing.T) {
	service, sessions, _ := tableFixture(t, false)
	prepareTableOpTable(t, sessions)

	_, err := service.Drop(TableOpRequest{
		ConnectionID: "table-it",
		Database:     "nereus_it",
		Table:        "table_op",
	})
	if err != nil {
		t.Fatalf("删除表失败：%v", err)
	}

	if tableExists(t, sessions, tableOpTable) {
		t.Fatal("表应被删除")
	}
}

func TestDumpStructureAndData(t *testing.T) {
	service, sessions, _ := tableFixture(t, false)
	prepareTableOpTable(t, sessions)

	path := filepath.Join(t.TempDir(), "table_op.sql")
	result, err := service.Dump(DumpRequest{
		ConnectionID: "table-it",
		Database:     "nereus_it",
		Table:        "table_op",
		WithData:     true,
		Path:         path,
	})
	if err != nil {
		t.Fatalf("转储失败：%v", err)
	}
	if result.Rows != 2 {
		t.Errorf("转储应包含 2 行，实际 %d", result.Rows)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	if !strings.Contains(text, "CREATE TABLE") {
		t.Errorf("转储应包含建表语句")
	}
	if !strings.Contains(text, "INSERT INTO") {
		t.Errorf("转储应包含 INSERT 语句")
	}
	// 二进制列应以十六进制字面量转储。
	if !strings.Contains(text, "_binary 0xDEADBEEF") {
		t.Errorf("二进制列应以 _binary 0x... 转储，实际：%s", text)
	}
	if !strings.Contains(text, "'alice'") {
		t.Errorf("应包含字符串数据 'alice'")
	}
}

func TestRejectsReadOnly(t *testing.T) {
	_, writable, _ := tableFixture(t, false)
	prepareTableOpTable(t, writable)

	service, _, _ := tableFixture(t, true)
	_, err := service.Empty(TableOpRequest{
		ConnectionID: "table-it",
		Database:     "nereus_it",
		Table:        "table_op",
	})
	if err == nil || !strings.Contains(err.Error(), "只读连接") {
		t.Fatalf("只读连接应拒绝清空，实际 %v", err)
	}
}
