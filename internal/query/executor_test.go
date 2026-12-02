package query

import (
	"context"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
	"nereusdb/internal/meta"
	"nereusdb/internal/platform"
	"nereusdb/internal/safety"
	"nereusdb/internal/sqlkit"
	"nereusdb/internal/store"
)

type fakeDriver struct {
	opens int32
	mu    sync.Mutex
	execs []string
}

func (f *fakeDriver) Type() domain.DriverType { return domain.DriverType("fakeq") }

func (f *fakeDriver) Capabilities() domain.Capabilities { return domain.Capabilities{} }

func (f *fakeDriver) Describe() domain.DriverDescriptor {
	return domain.DriverDescriptor{Type: domain.DriverType("fakeq"), Label: "FakeQ", Order: 1, Dialect: "mysql"}
}

func (f *fakeDriver) Open(context.Context, domain.ConnConfig, domain.Secret) (driver.Session, error) {
	atomic.AddInt32(&f.opens, 1)
	return &fakeSession{driver: f}, nil
}

type fakeSession struct {
	driver *fakeDriver

	blockOnQuery bool
	started      chan struct{}

	queryErr error
	failOn   string
}

func (s *fakeSession) Ping(context.Context) error { return nil }

func (s *fakeSession) Query(ctx context.Context, req driver.Request) (*domain.ResultSet, error) {
	s.driver.mu.Lock()
	s.driver.execs = append(s.driver.execs, req.SQL)
	s.driver.mu.Unlock()

	if s.started != nil {
		select {
		case s.started <- struct{}{}:
		default:
		}
	}
	if s.blockOnQuery {
		<-ctx.Done()
		return nil, driver.Errorf(driver.CodeCancelled, "执行已取消")
	}
	if s.queryErr != nil && strings.Contains(req.SQL, s.failOn) {
		return nil, s.queryErr
	}
	return &domain.ResultSet{
		Kind:    domain.ResultTable,
		Columns: []domain.ColumnMeta{{Name: "n", DataType: "BIGINT", Kind: domain.CellNumber}},
		Rows:    [][]domain.Cell{{{Kind: domain.CellNumber, Text: "1"}}},
	}, nil
}

func (s *fakeSession) Exec(ctx context.Context, req driver.Request) (int64, error) {
	s.driver.mu.Lock()
	s.driver.execs = append(s.driver.execs, req.SQL)
	s.driver.mu.Unlock()
	return 3, nil
}

func (s *fakeSession) Begin(context.Context, driver.TxOptions) (driver.Tx, error) {
	return nil, driver.Errorf(driver.CodeNotImplemented, "事务未实现")
}

func (s *fakeSession) Stream(context.Context, driver.Request, func([]domain.ColumnMeta) error, func([]domain.Cell) error) (int64, error) {
	return 0, nil
}

func (s *fakeSession) Dump(context.Context, driver.Request, func([]driver.DumpColumn) error, func([]any) error) (int64, error) {
	return 0, nil
}

func (s *fakeSession) Cancel(context.Context, string) error { return nil }

func (s *fakeSession) Meta() driver.Metadata { return nil }

func (s *fakeSession) Close() error { return nil }

type shared struct {
	driver *fakeDriver
}

var state shared

func TestMain(m *testing.M) {
	state.driver = &fakeDriver{}
	driver.Register(state.driver)
	os.Exit(m.Run())
}

func fixture(t *testing.T, readOnly bool) (*Executor, *meta.Service) {
	t.Helper()
	repo := store.NewMemory()
	cfg := domain.ConnConfig{
		ID:       "c1",
		Name:     "测试",
		Driver:   domain.DriverType("fakeq"),
		Fields:   map[string]string{"host": "127.0.0.1"},
		ReadOnly: readOnly,
	}
	if err := repo.Save(cfg); err != nil {
		t.Fatal(err)
	}
	service := meta.New(repo, platform.NewMemorySecrets())
	t.Cleanup(func() { _ = service.Close() })
	return NewExecutor(repo, service, nil, safety.NewGate(time.Minute)), service
}

func TestExecuteRunsStatementsInOrder(t *testing.T) {
	state.driver.mu.Lock()
	state.driver.execs = nil
	state.driver.mu.Unlock()

	executor, _ := fixture(t, false)
	response, err := executor.Execute(context.Background(), Request{
		ConnectionID: "c1",
		SQL:          "select 1; update t set a = 1;",
		ExecutionID:  "e1",
	})
	if err != nil {
		t.Fatalf("执行失败：%v", err)
	}
	if len(response.Statements) != 2 {
		t.Fatalf("应有 2 条结果，实际 %d", len(response.Statements))
	}
	if response.Statements[0].Risk != "read" || response.Statements[1].Risk != "write" {
		t.Errorf("风险判定错误：%+v", response.Statements)
	}
	if response.Statements[1].Affected != 3 {
		t.Errorf("影响行数应为 3，实际 %d", response.Statements[1].Affected)
	}
	if response.Statements[0].Result == nil || len(response.Statements[0].Result.Rows) != 1 {
		t.Errorf("读语句未返回结果集：%+v", response.Statements[0])
	}
}

func TestReadOnlyRejectsBeforeConnecting(t *testing.T) {
	before := atomic.LoadInt32(&state.driver.opens)
	executor, _ := fixture(t, true)

	_, err := executor.Execute(context.Background(), Request{
		ConnectionID: "c1",
		SQL:          "update t set a = 1",
		ExecutionID:  "e2",
	})
	if err == nil {
		t.Fatal("只读连接应拒绝写语句")
	}
	if !strings.Contains(err.Error(), "只读连接") {
		t.Errorf("错误信息不明确：%v", err)
	}
	if after := atomic.LoadInt32(&state.driver.opens); after != before {
		t.Error("只读拦截应发生在建连之前")
	}
}

func TestErrorStopsRemainingStatements(t *testing.T) {
	executor, _ := fixture(t, false)

	// 用带错误的会话替换：第二条语句失败后，第三条不应执行。
	session := &fakeSession{
		driver:   state.driver,
		queryErr: driver.Errorf(driver.CodeQueryFailed, "表不存在"),
		failOn:   "select broken",
	}

	response, err := runWithSession(executor, session, Request{
		ConnectionID: "c1",
		SQL:          "select 1; select broken; select 3;",
		ExecutionID:  "e3",
	})
	if err != nil {
		t.Fatalf("执行不应返回顶层错误：%v", err)
	}
	if len(response.Statements) != 2 {
		t.Fatalf("出错后应停止，实际执行 %d 条", len(response.Statements))
	}
	if response.Statements[1].Error == "" {
		t.Error("第二条应记录错误")
	}
}

func TestCancelStopsRunningQuery(t *testing.T) {
	executor, _ := fixture(t, false)

	session := &fakeSession{
		driver:       state.driver,
		blockOnQuery: true,
		started:      make(chan struct{}, 1),
	}

	done := make(chan *Response, 1)
	go func() {
		response, _ := runWithSession(executor, session, Request{
			ConnectionID: "c1",
			SQL:          "select sleep(10)",
			ExecutionID:  "e4",
		})
		done <- response
	}()

	select {
	case <-session.started:
	case <-time.After(2 * time.Second):
		t.Fatal("查询未开始")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := executor.Cancel(ctx, "e4"); err != nil {
		t.Fatalf("取消失败：%v", err)
	}

	select {
	case response := <-done:
		if !response.Cancelled {
			t.Error("取消后响应应标记 Cancelled")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("取消后执行未结束")
	}
}

func runWithSession(executor *Executor, session driver.Session, req Request) (*Response, error) {
	statements := sqlkit.Split(req.SQL)
	return executor.executeWithSession(context.Background(), session, req, statements, normalizeMaxRows(req.MaxRows), false)
}

func TestReadOnlyAllowsWriteAfterUnlock(t *testing.T) {
	repo := store.NewMemory()
	cfg := domain.ConnConfig{
		ID:       "ro",
		Name:     "只读",
		Driver:   domain.DriverType("fakeq"),
		Fields:   map[string]string{"host": "127.0.0.1"},
		ReadOnly: true,
	}
	if err := repo.Save(cfg); err != nil {
		t.Fatal(err)
	}
	sessions := meta.New(repo, platform.NewMemorySecrets())
	t.Cleanup(func() { _ = sessions.Close() })

	gate := safety.NewGate(time.Minute)
	executor := NewExecutor(repo, sessions, nil, gate)

	if _, err := executor.Execute(context.Background(), Request{
		ConnectionID: "ro",
		SQL:          "update t set a = 1",
		ExecutionID:  "ro-1",
	}); err == nil {
		t.Fatal("未解锁时应拒绝写语句")
	}

	gate.Unlock("ro")

	response, err := executor.Execute(context.Background(), Request{
		ConnectionID: "ro",
		SQL:          "update t set a = 1",
		ExecutionID:  "ro-2",
	})
	if err != nil {
		t.Fatalf("解锁后应允许写入：%v", err)
	}
	if len(response.Statements) != 1 || response.Statements[0].Affected != 3 {
		t.Errorf("写语句未执行：%+v", response.Statements)
	}
}
