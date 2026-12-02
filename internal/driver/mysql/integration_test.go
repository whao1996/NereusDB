//go:build integration

package mysql

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
)

// 默认连本地测试库 127.0.0.1:3306，root/root。
// 可用 NEREUS_TEST_HOST / PORT / USER / PASSWORD / DATABASE 覆盖。
//
//	go test -tags integration ./internal/driver/mysql -v
func integrationConfig() domain.ConnConfig {
	env := func(key, fallback string) string {
		if value := os.Getenv(key); value != "" {
			return value
		}
		return fallback
	}
	return domain.ConnConfig{
		Driver: domain.DriverMySQL,
		Fields: map[string]string{
			"host":     env("NEREUS_TEST_HOST", "127.0.0.1"),
			"port":     env("NEREUS_TEST_PORT", "3306"),
			"user":     env("NEREUS_TEST_USER", "root"),
			"database": os.Getenv("NEREUS_TEST_DATABASE"),
			"tls":      "disabled",
		},
	}
}

func integrationSecret() domain.Secret {
	password := os.Getenv("NEREUS_TEST_PASSWORD")
	if password == "" {
		password = "root"
	}
	return domain.Secret{Password: password}
}

func openIntegrationSession(t *testing.T) driver.Session {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	session, err := (&MySQL{}).Open(ctx, integrationConfig(), integrationSecret())
	if err != nil {
		t.Fatalf("连接测试库失败：%v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// TestMetadataAgainstRealMySQL 不假设库名与表名，直接在现有实例上验证元数据链路。
// 这样换一台机器、换一套测试库也能跑，不需要先造数据。
func TestMetadataAgainstRealMySQL(t *testing.T) {
	session := openIntegrationSession(t)
	meta := session.Meta()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if err := session.Ping(ctx); err != nil {
		t.Fatalf("Ping 失败：%v", err)
	}

	databases, err := meta.Databases(ctx)
	if err != nil {
		t.Fatalf("读取库列表失败：%v", err)
	}
	if len(databases) == 0 {
		t.Skip("实例里没有用户库")
	}
	// 系统库与用户库一起出现在列表里，靠 Detail 区分来源，不再隐藏。
	for _, system := range []string{"mysql", "information_schema", "performance_schema", "sys"} {
		node, ok := findNode(databases, system)
		if !ok {
			t.Errorf("系统库 %s 应出现在列表中", system)
			continue
		}
		if node.Detail != "系统" {
			t.Errorf("系统库 %s 的详情应为「系统」，实际 %q", system, node.Detail)
		}
	}
	for _, node := range databases {
		if !node.HasChildren || node.Kind != domain.NodeDatabase {
			t.Errorf("库节点结构不符合预期：%+v", node)
		}
		if node.Detail != "" && node.Detail != "系统" {
			t.Errorf("库 %s 的详情超出预期：%q", node.Name, node.Detail)
		}
	}

	target := os.Getenv("NEREUS_TEST_DATABASE")
	var objects []domain.Node
	if target != "" {
		objects, err = meta.Objects(ctx, target, "")
		if err != nil {
			t.Fatalf("读取 %s 的对象失败：%v", target, err)
		}
	} else {
		// 选第一个有表的用户库，系统库不参与挑选，避免后续校验落到 information_schema。
		for _, node := range databases {
			if node.Detail == "系统" {
				continue
			}
			candidate, err := meta.Objects(ctx, node.Name, "")
			if err != nil || firstTable(candidate) == "" {
				continue
			}
			target, objects = node.Name, candidate
			break
		}
	}
	if target == "" {
		t.Skip("实例里没有包含表的用户库")
	}

	// 对象列表允许的类型：表、视图与四类程序对象（存储过程/函数/触发器/事件）。
	for _, node := range objects {
		switch node.Kind {
		case domain.NodeTable, domain.NodeView, domain.NodeProcedure,
			domain.NodeFunction, domain.NodeTrigger, domain.NodeEvent:
		default:
			t.Errorf("Objects 返回了未知类型节点：%+v", node)
		}
	}

	table := firstTable(objects)
	if table == "" {
		t.Skipf("库 %s 只有视图，跳过表级校验", target)
	}

	columns, err := meta.Columns(ctx, domain.TableRef{Database: target, Table: table})
	if err != nil {
		t.Fatalf("读取 %s.%s 的列失败：%v", target, table, err)
	}
	if len(columns) == 0 {
		t.Fatalf("%s.%s 没有读到任何列", target, table)
	}
	for index, column := range columns {
		if column.Name == "" || column.DataType == "" {
			t.Errorf("列元数据不完整：%+v", column)
		}
		if column.Position != index+1 {
			t.Errorf("列 %s 的位置应为 %d，实际 %d", column.Name, index+1, column.Position)
		}
	}

	indexes, err := meta.Indexes(ctx, domain.TableRef{Database: target, Table: table})
	if err != nil {
		t.Fatalf("读取 %s.%s 的索引失败：%v", target, table, err)
	}
	for _, index := range indexes {
		if index.Name == "" || len(index.Columns) == 0 {
			t.Errorf("索引元数据不完整：%+v", index)
		}
	}

	ddl, err := meta.DDL(ctx, domain.TableRef{Database: target, Table: table})
	if err != nil {
		t.Fatalf("读取 %s.%s 的 DDL 失败：%v", target, table, err)
	}
	if !strings.Contains(ddl, "CREATE TABLE") || !strings.Contains(ddl, table) {
		t.Errorf("表 DDL 不符合预期：%s", ddl)
	}

	if view := firstView(objects); view != "" {
		viewDDL, err := meta.DDL(ctx, domain.TableRef{Database: target, Table: view})
		if err != nil {
			t.Fatalf("读取视图 %s.%s 的 DDL 失败：%v", target, view, err)
		}
		if !strings.Contains(strings.ToUpper(viewDDL), "VIEW") {
			t.Errorf("视图 DDL 不符合预期：%s", viewDDL)
		}
	}

	// 表设计器新增的元数据读取：外键、触发器、检查约束、表选项。
	if _, err := meta.ForeignKeys(ctx, domain.TableRef{Database: target, Table: table}); err != nil {
		t.Fatalf("读取 %s.%s 的外键失败：%v", target, table, err)
	}
	if _, err := meta.Triggers(ctx, domain.TableRef{Database: target, Table: table}); err != nil {
		t.Fatalf("读取 %s.%s 的触发器失败：%v", target, table, err)
	}
	if _, err := meta.Checks(ctx, domain.TableRef{Database: target, Table: table}); err != nil {
		t.Fatalf("读取 %s.%s 的检查约束失败：%v", target, table, err)
	}
	options, err := meta.TableOptions(ctx, domain.TableRef{Database: target, Table: table})
	if err != nil {
		t.Fatalf("读取 %s.%s 的表选项失败：%v", target, table, err)
	}
	if options.Engine == "" {
		t.Errorf("表 %s.%s 的存储引擎不应为空", target, table)
	}
}

func firstTable(nodes []domain.Node) string {
	for _, node := range nodes {
		if node.Kind == domain.NodeTable {
			return node.Name
		}
	}
	return ""
}

func firstView(nodes []domain.Node) string {
	for _, node := range nodes {
		if node.Kind == domain.NodeView {
			return node.Name
		}
	}
	return ""
}

func hasNode(nodes []domain.Node, name string) bool {
	_, ok := findNode(nodes, name)
	return ok
}

func findNode(nodes []domain.Node, name string) (domain.Node, bool) {
	for _, node := range nodes {
		if node.Name == name {
			return node, true
		}
	}
	return domain.Node{}, false
}

// TestTableOptionCatalogAgainstRealMySQL 验证服务器表选项目录能正确读出，
// 每个字符集的排序规则都属于它自己，且至少有一个被标记为默认。
func TestTableOptionCatalogAgainstRealMySQL(t *testing.T) {
	session := openIntegrationSession(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	catalog, err := session.Meta().TableOptionCatalog(ctx)
	if err != nil {
		t.Fatalf("读取表选项目录失败：%v", err)
	}
	if len(catalog.Engines) == 0 {
		t.Fatal("存储引擎列表不应为空")
	}
	engineNames := make(map[string]bool, len(catalog.Engines))
	for _, engine := range catalog.Engines {
		engineNames[engine.Name] = true
	}
	if !engineNames["InnoDB"] {
		t.Errorf("存储引擎列表应包含 InnoDB：%v", catalog.Engines)
	}

	if len(catalog.Charsets) == 0 {
		t.Fatal("字符集列表不应为空")
	}
	var utf8mb4 *domain.CharsetOption
	for index := range catalog.Charsets {
		charset := &catalog.Charsets[index]
		if len(charset.Collations) == 0 {
			t.Errorf("字符集 %s 没有排序规则", charset.Name)
			continue
		}
		if !charset.Collations[0].Default {
			t.Errorf("字符集 %s 的首个排序规则应是默认：%v", charset.Name, charset.Collations[0])
		}
		for _, collation := range charset.Collations {
			if !strings.HasPrefix(collation.Name, charset.Name) {
				t.Errorf("排序规则 %s 不属于字符集 %s", collation.Name, charset.Name)
			}
		}
		if charset.Name == "utf8mb4" {
			utf8mb4 = charset
		}
	}
	if utf8mb4 == nil {
		t.Fatal("字符集列表应包含 utf8mb4")
	}
	found := false
	for _, collation := range utf8mb4.Collations {
		if collation.Name == "utf8mb4_general_ci" {
			found = true
		}
	}
	if !found {
		t.Errorf("utf8mb4 应包含 utf8mb4_general_ci：%v", utf8mb4.Collations)
	}
}
