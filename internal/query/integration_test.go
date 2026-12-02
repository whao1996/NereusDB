//go:build integration

package query_test

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"nereusdb/internal/domain"
	"nereusdb/internal/driver/mysql"
	"nereusdb/internal/meta"
	"nereusdb/internal/platform"
	"nereusdb/internal/query"
	"nereusdb/internal/safety"
	"nereusdb/internal/store"
)

var registerOnce sync.Once

func realExecutor(t *testing.T) *query.Executor {
	t.Helper()
	registerOnce.Do(mysql.Register)

	env := func(key, fallback string) string {
		if value := os.Getenv(key); value != "" {
			return value
		}
		return fallback
	}
	password := env("NEREUS_TEST_PASSWORD", "root")

	repo := store.NewMemory()
	cfg := domain.ConnConfig{
		ID:     "it",
		Name:   "本地测试库",
		Driver: domain.DriverMySQL,
		Fields: map[string]string{
			"host": env("NEREUS_TEST_HOST", "127.0.0.1"),
			"port": env("NEREUS_TEST_PORT", "3306"),
			"user": env("NEREUS_TEST_USER", "root"),
			"tls":  "disabled",
		},
	}
	if err := repo.Save(cfg); err != nil {
		t.Fatal(err)
	}
	secrets := platform.NewMemorySecrets()
	if err := secrets.Set(cfg.ID, password); err != nil {
		t.Fatal(err)
	}

	sessions := meta.New(repo, secrets)
	t.Cleanup(func() { _ = sessions.Close() })
	return query.NewExecutor(repo, sessions, nil, safety.NewGate(time.Minute))
}

func TestExecuteSelectAgainstRealMySQL(t *testing.T) {
	executor := realExecutor(t)

	response, err := executor.Execute(context.Background(), query.Request{
		ConnectionID: "it",
		SQL:          "select 1 as n, 'nereus' as s",
		ExecutionID:  "it-select",
	})
	if err != nil {
		t.Fatalf("执行失败：%v", err)
	}
	if len(response.Statements) != 1 {
		t.Fatalf("应有 1 条结果，实际 %d", len(response.Statements))
	}

	statement := response.Statements[0]
	if statement.Result == nil || len(statement.Result.Rows) != 1 {
		t.Fatalf("结果集为空：%+v", statement)
	}
	if len(statement.Result.Columns) != 2 {
		t.Errorf("应有 2 列，实际 %d", len(statement.Result.Columns))
	}
	if statement.Result.Rows[0][0].Text != "1" || statement.Result.Rows[0][0].Kind != domain.CellNumber {
		t.Errorf("数字编码错误：%+v", statement.Result.Rows[0][0])
	}
	if statement.Result.Rows[0][1].Text != "nereus" {
		t.Errorf("字符串编码错误：%+v", statement.Result.Rows[0][1])
	}
}

func TestExecuteTruncatesLargeResult(t *testing.T) {
	executor := realExecutor(t)

	response, err := executor.Execute(context.Background(), query.Request{
		ConnectionID: "it",
		SQL: `with recursive seq as (
			select 1 as n union all select n + 1 from seq where n < 500
		) select n from seq`,
		MaxRows:     100,
		ExecutionID: "it-truncate",
	})
	if err != nil {
		t.Fatalf("执行失败：%v", err)
	}

	set := response.Statements[0].Result
	if set == nil {
		t.Fatal("没有结果集")
	}
	if len(set.Rows) != 100 {
		t.Errorf("应截断到 100 行，实际 %d", len(set.Rows))
	}
	if !set.Truncated {
		t.Error("截断标记缺失")
	}
}

func TestCancelStopsRealQuery(t *testing.T) {
	executor := realExecutor(t)

	done := make(chan *query.Response, 1)
	go func() {
		response, _ := executor.Execute(context.Background(), query.Request{
			ConnectionID: "it",
			SQL:          "select sleep(10)",
			ExecutionID:  "it-cancel",
		})
		done <- response
	}()

	time.Sleep(500 * time.Millisecond)

	cancelCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := executor.Cancel(cancelCtx, "it-cancel"); err != nil {
		t.Fatalf("取消失败：%v", err)
	}

	select {
	case response := <-done:
		if !response.Cancelled {
			t.Error("取消后应标记 Cancelled")
		}
		if response.ElapsedMS > 5000 {
			t.Errorf("取消耗时过长：%dms", response.ElapsedMS)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("取消后执行未结束")
	}
}

func TestPreviewAgainstRealMySQL(t *testing.T) {
	executor := realExecutor(t)

	first, err := executor.Preview(context.Background(), query.PreviewRequest{
		ConnectionID: "it",
		Database:     "information_schema",
		Table:        "SCHEMATA",
		Limit:        3,
		Offset:       0,
	})
	if err != nil {
		t.Fatalf("预览失败：%v", err)
	}
	if len(first.Columns) == 0 || len(first.Rows) == 0 {
		t.Fatalf("预览没有返回数据：%+v", first)
	}
	if len(first.Rows) > 3 {
		t.Errorf("应限制为 3 行，实际 %d", len(first.Rows))
	}

	second, err := executor.Preview(context.Background(), query.PreviewRequest{
		ConnectionID: "it",
		Database:     "information_schema",
		Table:        "SCHEMATA",
		Limit:        3,
		Offset:       3,
	})
	if err != nil {
		t.Fatalf("翻页失败：%v", err)
	}
	if len(second.Rows) > 0 && len(first.Rows) > 0 {
		// 首列是 CATALOG_NAME，恒为 def，必须比较整行。
		if rowKey(first.Rows[0]) == rowKey(second.Rows[0]) {
			t.Error("偏移量未生效，两页首行相同")
		}
	}
}

func rowKey(row []domain.Cell) string {
	parts := make([]string, 0, len(row))
	for _, cell := range row {
		parts = append(parts, cell.Text)
	}
	return strings.Join(parts, "|")
}

func TestExplainAgainstRealMySQL(t *testing.T) {
	executor := realExecutor(t)

	set, err := executor.Explain(context.Background(), query.ExplainRequest{
		ConnectionID: "it",
		SQL:          "select 1",
	})
	if err != nil {
		t.Fatalf("执行计划失败：%v", err)
	}
	if len(set.Columns) == 0 || len(set.Rows) == 0 {
		t.Fatalf("执行计划没有返回内容：%+v", set)
	}
}

func TestExplainRejectsWriteStatement(t *testing.T) {
	executor := realExecutor(t)

	if _, err := executor.Explain(context.Background(), query.ExplainRequest{
		ConnectionID: "it",
		SQL:          "delete from t",
	}); err == nil {
		t.Fatal("写语句不应生成执行计划")
	}
}
