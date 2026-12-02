package store

import (
	"path/filepath"
	"testing"

	"nereusdb/internal/domain"
)

func sampleConfig() domain.ConnConfig {
	return domain.ConnConfig{
		ID:        "conn-1",
		Name:      "本地 MySQL",
		Driver:    domain.DriverMySQL,
		Group:     "开发",
		Fields:    map[string]string{"host": "127.0.0.1", "port": "3306", "user": "root"},
		ReadOnly:  true,
		Color:     "#4d8dff",
		CreatedAt: 1000,
		UpdatedAt: 2000,
	}
}

func TestSQLiteRoundTrip(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("打开失败：%v", err)
	}
	defer func() { _ = db.Close() }()

	want := sampleConfig()
	if err := db.Save(want); err != nil {
		t.Fatalf("保存失败：%v", err)
	}

	got, err := db.Get(want.ID)
	if err != nil {
		t.Fatalf("读取失败：%v", err)
	}
	if got.Name != want.Name || got.Driver != want.Driver || !got.ReadOnly {
		t.Errorf("基本字段不一致：%+v", got)
	}
	if got.Fields["host"] != "127.0.0.1" || got.Fields["user"] != "root" {
		t.Errorf("连接字段未正确往返：%+v", got.Fields)
	}
	if got.CreatedAt != want.CreatedAt || got.UpdatedAt != want.UpdatedAt {
		t.Errorf("时间戳不一致：%+v", got)
	}
}

func TestSQLiteSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")

	first, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Save(sampleConfig()); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second, err := OpenSQLite(path)
	if err != nil {
		t.Fatalf("重新打开失败：%v", err)
	}
	defer func() { _ = second.Close() }()

	list, err := second.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "conn-1" {
		t.Errorf("重启后数据丢失：%+v", list)
	}
}

func TestSQLiteUpdateAndDelete(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	cfg := sampleConfig()
	if err := db.Save(cfg); err != nil {
		t.Fatal(err)
	}

	cfg.Name = "改名后的连接"
	cfg.UpdatedAt = 3000
	if err := db.Save(cfg); err != nil {
		t.Fatalf("更新失败：%v", err)
	}
	list, _ := db.List()
	if len(list) != 1 {
		t.Fatalf("更新不应新增记录，实际 %d 条", len(list))
	}
	if list[0].Name != "改名后的连接" {
		t.Errorf("更新未生效：%q", list[0].Name)
	}

	if err := db.Delete(cfg.ID); err != nil {
		t.Fatalf("删除失败：%v", err)
	}
	if _, err := db.Get(cfg.ID); err == nil {
		t.Error("删除后仍能读到记录")
	}
}

func TestSQLiteMigratesOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")

	db, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	// 第二次打开应跳过已执行的迁移。
	again, err := OpenSQLite(path)
	if err != nil {
		t.Fatalf("重复迁移失败：%v", err)
	}
	defer func() { _ = again.Close() }()

	var version int
	if err := again.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != len(migrations) {
		t.Errorf("数据库版本应为 %d，实际 %d", len(migrations), version)
	}
}
