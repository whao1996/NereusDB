//go:build integration

package service

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"nereusdb/internal/domain"
	"nereusdb/internal/meta"
	"nereusdb/internal/platform"
	"nereusdb/internal/safety"
	"nereusdb/internal/store"
)

// databaseFixture 构造库级操作服务，连接参数与其他集成测试保持一致。
func databaseFixture(t *testing.T, readOnly bool) *DatabaseService {
	t.Helper()
	ensureMySQLDriver()

	repo := store.NewMemory()
	cfg := domain.ConnConfig{
		ID:       "database-it",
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
	return NewDatabaseService(repo, sessions, safety.NewGate(time.Minute))
}

// TestDatabaseLifecycle 在真实实例上走一遍新建、改字符集、删除，
// 库名带时间戳，结束时确保清理，不触碰既有业务库。
func TestDatabaseLifecycle(t *testing.T) {
	svc := databaseFixture(t, false)
	name := fmt.Sprintf("nereus_it_db_%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_, _ = svc.Apply(DatabaseRequest{ConnectionID: "database-it", Name: name}, DatabaseDrop)
	})

	created, err := svc.Apply(DatabaseRequest{
		ConnectionID: "database-it",
		Name:         name,
		Charset:      "latin1",
		Collation:    "latin1_swedish_ci",
	}, DatabaseCreate)
	if err != nil {
		t.Fatalf("新建库失败：%v", err)
	}
	if len(created.Statements) != 1 || !strings.HasPrefix(created.Statements[0], "CREATE DATABASE") {
		t.Fatalf("新建语句不符合预期：%v", created.Statements)
	}

	options, err := svc.Options(DatabaseRequest{ConnectionID: "database-it", Name: name})
	if err != nil {
		t.Fatalf("读取库选项失败：%v", err)
	}
	if options.Charset != "latin1" || options.Collation != "latin1_swedish_ci" {
		t.Fatalf("新建后的字符集不符合预期：%+v", options)
	}

	if _, err := svc.Apply(DatabaseRequest{
		ConnectionID: "database-it",
		Name:         name,
		Charset:      "utf8mb4",
		Collation:    "utf8mb4_general_ci",
	}, DatabaseAlter); err != nil {
		t.Fatalf("修改库选项失败：%v", err)
	}

	options, err = svc.Options(DatabaseRequest{ConnectionID: "database-it", Name: name})
	if err != nil {
		t.Fatalf("再次读取库选项失败：%v", err)
	}
	if options.Charset != "utf8mb4" || options.Collation != "utf8mb4_general_ci" {
		t.Fatalf("修改后的字符集不符合预期：%+v", options)
	}

	if _, err := svc.Apply(DatabaseRequest{ConnectionID: "database-it", Name: name}, DatabaseDrop); err != nil {
		t.Fatalf("删除库失败：%v", err)
	}
	if _, err := svc.Options(DatabaseRequest{ConnectionID: "database-it", Name: name}); err == nil {
		t.Fatal("删除后读取库选项应失败")
	}
}

// TestDatabaseWriteGuard 验证只读连接与内置库的拦截在真正执行前生效。
func TestDatabaseWriteGuard(t *testing.T) {
	readOnly := databaseFixture(t, true)
	if _, err := readOnly.Apply(DatabaseRequest{
		ConnectionID: "database-it",
		Name:         "nereus_it_blocked",
	}, DatabaseCreate); err == nil || !strings.Contains(err.Error(), "只读连接") {
		t.Fatalf("只读连接应拒绝建库，实际：%v", err)
	}

	svc := databaseFixture(t, false)
	if _, err := svc.Apply(DatabaseRequest{ConnectionID: "database-it", Name: "mysql"}, DatabaseDrop); err == nil {
		t.Fatal("内置库不应被删除")
	}
}
