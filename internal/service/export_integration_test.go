//go:build integration

package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nereusdb/internal/domain"
	"nereusdb/internal/meta"
	"nereusdb/internal/platform"
	"nereusdb/internal/store"
)

func exportFixture(t *testing.T) *ExportService {
	t.Helper()
	ensureMySQLDriver()

	repo := store.NewMemory()
	cfg := domain.ConnConfig{
		ID:     "export-it",
		Name:   "本地测试库",
		Driver: domain.DriverMySQL,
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
	return NewExportService(repo, sessions)
}

func TestExportQueryToCSV(t *testing.T) {
	service := exportFixture(t)
	path := filepath.Join(t.TempDir(), "out.csv")

	result, err := service.Export(ExportRequest{
		ConnectionID: "export-it",
		SQL:          "select 1 as id, 'a,b' as name",
		Format:       "csv",
		Path:         path,
	})
	if err != nil {
		t.Fatalf("导出失败：%v", err)
	}
	if result.Rows != 1 {
		t.Errorf("应导出 1 行，实际 %d", result.Rows)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	if !strings.HasPrefix(text, "\ufeff") {
		t.Error("CSV 缺少 BOM")
	}
	if !strings.Contains(text, "id,name\r\n") {
		t.Errorf("表头不符合预期：%q", text)
	}
	if !strings.Contains(text, `1,"a,b"`) {
		t.Errorf("逗号未转义：%q", text)
	}
}

func TestExportQueryToJSON(t *testing.T) {
	service := exportFixture(t)
	path := filepath.Join(t.TempDir(), "out.json")

	if _, err := service.Export(ExportRequest{
		ConnectionID: "export-it",
		SQL:          "select 7 as id, null as note, 1 as flag",
		Format:       "json",
		Path:         path,
	}); err != nil {
		t.Fatalf("导出失败：%v", err)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(content, &rows); err != nil {
		t.Fatalf("输出不是合法 JSON：%v\n%s", err, content)
	}
	if len(rows) != 1 {
		t.Fatalf("应有 1 行，实际 %d", len(rows))
	}
	if rows[0]["id"] != float64(7) {
		t.Errorf("数字类型未保持：%+v", rows[0])
	}
	if rows[0]["note"] != nil {
		t.Errorf("NULL 未输出 null：%+v", rows[0])
	}
	// MySQL 没有独立布尔类型，true 落库即 TINYINT 1，导出为数字是正确的。
	if rows[0]["flag"] != float64(1) {
		t.Errorf("TINYINT 应按数字导出：%+v", rows[0])
	}
}

func TestExportRejectsWriteStatement(t *testing.T) {
	service := exportFixture(t)
	path := filepath.Join(t.TempDir(), "bad.csv")

	_, err := service.Export(ExportRequest{
		ConnectionID: "export-it",
		SQL:          "delete from orders",
		Format:       "csv",
		Path:         path,
	})
	if err == nil {
		t.Fatal("写语句应被拒绝")
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Error("被拒绝时不应留下文件")
	}
}
