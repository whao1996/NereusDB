package store

import (
	"path/filepath"
	"testing"
)

func TestSettingsRoundTrip(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	if err := db.SaveSettings(map[string]string{"a": "1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSettings(map[string]string{"a": "2", "b": "3"}); err != nil {
		t.Fatal(err)
	}

	values, err := db.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if values["a"] != "2" || values["b"] != "3" {
		t.Errorf("设置未正确覆盖：%+v", values)
	}
}

func TestHistoryOrderFilterAndClear(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	entries := []HistoryEntry{
		{ConnectionID: "c1", SQL: "select 1", Status: "ok", ExecutedAt: 1000},
		{ConnectionID: "c2", SQL: "select 2", Status: "ok", ExecutedAt: 2000},
		{ConnectionID: "c1", SQL: "select 3", Status: "error", ExecutedAt: 3000},
	}
	for _, entry := range entries {
		if err := db.AppendHistory(entry); err != nil {
			t.Fatal(err)
		}
	}

	all, err := db.ListHistory(HistoryQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 || all[0].SQL != "select 3" {
		t.Fatalf("历史应按时间倒序：%+v", all)
	}

	only, err := db.ListHistory(HistoryQuery{ConnectionID: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(only) != 2 {
		t.Errorf("按连接过滤失败：%+v", only)
	}

	if err := db.ClearHistory("c1"); err != nil {
		t.Fatal(err)
	}
	remaining, _ := db.ListHistory(HistoryQuery{})
	if len(remaining) != 1 || remaining[0].ConnectionID != "c2" {
		t.Errorf("清空指定连接失败：%+v", remaining)
	}

	if err := db.ClearHistory(""); err != nil {
		t.Fatal(err)
	}
	empty, _ := db.ListHistory(HistoryQuery{})
	if len(empty) != 0 {
		t.Errorf("清空全部失败：%+v", empty)
	}
}
