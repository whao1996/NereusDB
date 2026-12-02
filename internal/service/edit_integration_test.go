//go:build integration

package service

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
	"nereusdb/internal/driver/mysql"
	"nereusdb/internal/edit"
	"nereusdb/internal/meta"
	"nereusdb/internal/platform"
	"nereusdb/internal/safety"
	"nereusdb/internal/store"
)

var registerMySQL sync.Once

func ensureMySQLDriver() { registerMySQL.Do(mysql.Register) }

const editTable = "nereus_it.edit_it"

func editFixture(t *testing.T, readOnly bool) (*EditService, *meta.Service, *safety.Gate) {
	t.Helper()
	ensureMySQLDriver()

	repo := store.NewMemory()
	cfg := domain.ConnConfig{
		ID:       "edit-it",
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
	return NewEditService(repo, sessions, gate), sessions, gate
}

func prepareEditTable(t *testing.T, sessions *meta.Service) {
	t.Helper()
	session, err := sessions.Session(context.Background(), "edit-it")
	if err != nil {
		t.Fatalf("连接失败：%v", err)
	}

	statements := []string{
		"CREATE DATABASE IF NOT EXISTS nereus_it",
		"DROP TABLE IF EXISTS " + editTable,
		`CREATE TABLE ` + editTable + ` (
			id INT PRIMARY KEY,
			name VARCHAR(64) NULL,
			amount DECIMAL(10,2) NOT NULL DEFAULT 0
		)`,
		"INSERT INTO " + editTable + " (id, name, amount) VALUES (1, 'alice', 1.00), (2, 'bob', 2.00)",
	}
	for _, statement := range statements {
		if _, err := session.Exec(context.Background(), driver.Request{SQL: statement}); err != nil {
			t.Fatalf("准备测试表失败（%s）：%v", statement, err)
		}
	}
	t.Cleanup(func() {
		_, _ = session.Exec(context.Background(), driver.Request{SQL: "DROP TABLE IF EXISTS " + editTable})
	})
}

func readRows(t *testing.T, sessions *meta.Service) map[int][]string {
	t.Helper()
	session, err := sessions.Session(context.Background(), "edit-it")
	if err != nil {
		t.Fatal(err)
	}
	set, err := session.Query(context.Background(), driver.Request{
		SQL:     "SELECT id, name FROM " + editTable + " ORDER BY id",
		MaxRows: 100,
	})
	if err != nil {
		t.Fatal(err)
	}

	rows := map[int][]string{}
	for _, row := range set.Rows {
		id := 0
		for _, ch := range row[0].Text {
			id = id*10 + int(ch-'0')
		}
		name := ""
		if row[1].Kind != domain.CellNull {
			name = row[1].Text
		}
		rows[id] = append([]string{}, name)
	}
	return rows
}

func TestApplyUpdateAndInsertAndDelete(t *testing.T) {
	service, sessions, _ := editFixture(t, false)
	prepareEditTable(t, sessions)

	result, err := service.Apply(EditRequest{
		ConnectionID: "edit-it",
		Table:        "edit_it",
		Database:     "nereus_it",
		PrimaryKey:   []string{"id"},
		Updates: []edit.Update{{
			Keys:    map[string]edit.Value{"id": {Text: "1"}},
			Changes: map[string]edit.Value{"name": {Text: "O'Reilly"}},
		}},
		Inserts: []edit.Insert{{
			Values: map[string]edit.Value{
				"id":   {Text: "3"},
				"name": {Text: "carol"},
			},
		}},
		Deletes: []edit.Delete{{
			Keys: map[string]edit.Value{"id": {Text: "2"}},
		}},
	})
	if err != nil {
		t.Fatalf("提交失败：%v", err)
	}
	if result.Updated != 1 || result.Inserted != 1 || result.Deleted != 1 {
		t.Errorf("影响行数不符合预期：%+v", result)
	}

	rows := readRows(t, sessions)
	if len(rows) != 2 {
		t.Fatalf("应有 2 行，实际 %+v", rows)
	}
	if rows[1][0] != "O'Reilly" {
		t.Errorf("更新未生效：%+v", rows)
	}
	if rows[3][0] != "carol" {
		t.Errorf("插入未生效：%+v", rows)
	}
}

func TestApplyRollsBackOnConflict(t *testing.T) {
	service, sessions, _ := editFixture(t, false)
	prepareEditTable(t, sessions)

	_, err := service.Apply(EditRequest{
		ConnectionID: "edit-it",
		Table:        "edit_it",
		Database:     "nereus_it",
		PrimaryKey:   []string{"id"},
		Updates: []edit.Update{
			{
				Keys:    map[string]edit.Value{"id": {Text: "1"}},
				Changes: map[string]edit.Value{"name": {Text: "should-rollback"}},
			},
			{
				Keys:    map[string]edit.Value{"id": {Text: "999"}},
				Changes: map[string]edit.Value{"name": {Text: "missing"}},
			},
		},
	})
	if err == nil {
		t.Fatal("目标行不存在时应报错")
	}
	if !strings.Contains(err.Error(), "已回滚") {
		t.Errorf("错误信息应说明回滚：%v", err)
	}

	rows := readRows(t, sessions)
	if rows[1][0] != "alice" {
		t.Errorf("第一条更新应被回滚，实际 %+v", rows)
	}
}

func TestApplyRejectsReadOnlyConnection(t *testing.T) {
	// 准备数据必须走可写连接；只读连接连 DDL 都会被拒绝，这正是预期行为。
	_, writable, _ := editFixture(t, false)
	prepareEditTable(t, writable)

	service, _, _ := editFixture(t, true)

	_, err := service.Apply(EditRequest{
		ConnectionID: "edit-it",
		Table:        "edit_it",
		Database:     "nereus_it",
		PrimaryKey:   []string{"id"},
		Updates: []edit.Update{{
			Keys:    map[string]edit.Value{"id": {Text: "1"}},
			Changes: map[string]edit.Value{"name": {Text: "x"}},
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "只读连接") {
		t.Fatalf("只读连接应拒绝写回，实际 %v", err)
	}
}

func TestApplyAllowedAfterUnlock(t *testing.T) {
	service, sessions, gate := editFixture(t, true)
	_, writable, _ := editFixture(t, false)
	prepareEditTable(t, writable)

	gate.Unlock("edit-it")

	result, err := service.Apply(EditRequest{
		ConnectionID: "edit-it",
		Table:        "edit_it",
		Database:     "nereus_it",
		PrimaryKey:   []string{"id"},
		Updates: []edit.Update{{
			Keys:    map[string]edit.Value{"id": {Text: "1"}},
			Changes: map[string]edit.Value{"name": {Text: "unlocked"}},
		}},
	})
	if err != nil {
		t.Fatalf("解锁后应允许写回：%v", err)
	}
	if result.Updated != 1 {
		t.Errorf("应有 1 行更新，实际 %d", result.Updated)
	}

	rows := readRows(t, sessions)
	if rows[1][0] != "unlocked" {
		t.Errorf("更新未生效：%+v", rows)
	}
}
