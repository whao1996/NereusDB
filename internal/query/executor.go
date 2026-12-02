// Package query 编排一次 SQL 执行：切分、风险判定、只读拦截、逐条执行、取消。
//
// 这一层不碰 SQL 语法细节，也不碰连接生命周期：
// 语法交给 sqlkit，会话交给 meta，执行交给 driver。
package query

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
	"nereusdb/internal/meta"
	"nereusdb/internal/safety"
	"nereusdb/internal/sqlkit"
	"nereusdb/internal/store"
)

const (
	DefaultMaxRows = 5000
	HardMaxRows    = 50000
)

// Request 是一次执行请求。
type Request struct {
	ConnectionID string
	Database     string
	SQL          string
	MaxRows      int
	ExecutionID  string
}

// StatementResult 是单条语句的执行结果。
type StatementResult struct {
	SQL       string            `json:"sql"`
	Risk      string            `json:"risk"`
	Result    *domain.ResultSet `json:"result,omitempty"`
	Affected  int64             `json:"affected"`
	Error     string            `json:"error,omitempty"`
	ElapsedMS int64             `json:"elapsedMs"`
}

// Response 是一次执行的汇总。
type Response struct {
	ExecutionID string            `json:"executionId"`
	Statements  []StatementResult `json:"statements"`
	ElapsedMS   int64             `json:"elapsedMs"`
	Cancelled   bool              `json:"cancelled"`
}

// HistoryWriter 记录执行历史，失败不影响执行结果。
type HistoryWriter interface {
	AppendHistory(entry store.HistoryEntry) error
}

type runningExecution struct {
	cancel  context.CancelFunc
	session driver.Session
}

// Executor 管理正在执行的语句，以便取消。
type Executor struct {
	repo     store.Repository
	sessions *meta.Service
	history  HistoryWriter
	gate     *safety.Gate

	mu      sync.Mutex
	running map[string]*runningExecution
}

// NewExecutor 创建执行器。
func NewExecutor(repo store.Repository, sessions *meta.Service, history HistoryWriter, gate *safety.Gate) *Executor {
	return &Executor{
		repo:     repo,
		sessions: sessions,
		history:  history,
		gate:     gate,
		running:  map[string]*runningExecution{},
	}
}

// Execute 按顺序执行输入的每一条语句，遇到错误即停止。
func (e *Executor) Execute(ctx context.Context, req Request) (*Response, error) {
	if strings.TrimSpace(req.SQL) == "" {
		return nil, fmt.Errorf("SQL 不能为空")
	}
	if req.ExecutionID == "" {
		req.ExecutionID = fmt.Sprintf("exec-%d", time.Now().UnixNano())
	}

	cfg, err := e.repo.Get(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	if _, err := driver.Get(cfg.Driver); err != nil {
		return nil, err
	}

	statements := sqlkit.Split(req.SQL)
	if len(statements) == 0 {
		return nil, fmt.Errorf("没有可执行的语句")
	}
	unlocked := e.gate != nil && e.gate.IsUnlocked(req.ConnectionID)
	if cfg.ReadOnly && !unlocked {
		for _, statement := range statements {
			if statement.Risk.NeedsUnlock() {
				return nil, fmt.Errorf("只读连接不允许执行%s语句：%.80s", statement.Risk, statement.SQL)
			}
		}
	}

	session, err := e.sessions.Session(ctx, req.ConnectionID)
	if err != nil {
		return nil, err
	}
	return e.executeWithSession(ctx, session, req, statements, normalizeMaxRows(req.MaxRows), unlocked)
}

// executeWithSession 是执行主体，单独拆出便于用假会话测试取消与错误路径。
func (e *Executor) executeWithSession(
	ctx context.Context,
	session driver.Session,
	req Request,
	statements []sqlkit.Statement,
	maxRows int,
	writeAllowed bool,
) (*Response, error) {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	e.register(req.ExecutionID, cancel, session)
	defer e.unregister(req.ExecutionID)

	started := time.Now()
	response := &Response{ExecutionID: req.ExecutionID}

	for _, statement := range statements {
		result := StatementResult{SQL: statement.SQL, Risk: statement.Risk.String()}
		statementStarted := time.Now()

		if statement.Risk == sqlkit.RiskRead {
			set, err := session.Query(runCtx, driver.Request{
				ExecutionID:  req.ExecutionID,
				Database:     req.Database,
				SQL:          statement.SQL,
				MaxRows:      maxRows,
				WriteAllowed: writeAllowed,
			})
			if err != nil {
				response.Cancelled = isCancelled(err)
				result.Error = err.Error()
				result.ElapsedMS = time.Since(statementStarted).Milliseconds()
				response.Statements = append(response.Statements, result)
				e.record(req, statement, "error", result.ElapsedMS, 0)
				break
			}
			result.Result = set
		} else {
			affected, err := session.Exec(runCtx, driver.Request{
				ExecutionID: req.ExecutionID,
				Database:    req.Database,
				SQL:         statement.SQL,
			})
			if err != nil {
				response.Cancelled = isCancelled(err)
				result.Error = err.Error()
				result.ElapsedMS = time.Since(statementStarted).Milliseconds()
				response.Statements = append(response.Statements, result)
				e.record(req, statement, "error", result.ElapsedMS, 0)
				break
			}
			result.Affected = affected
		}

		result.ElapsedMS = time.Since(statementStarted).Milliseconds()
		response.Statements = append(response.Statements, result)
		e.record(req, statement, "ok", result.ElapsedMS, rowCount(result.Result))
	}

	response.ElapsedMS = time.Since(started).Milliseconds()
	return response, nil
}

// Cancel 先尝试服务端 KILL QUERY，再取消本地等待。
func (e *Executor) Cancel(ctx context.Context, executionID string) error {
	e.mu.Lock()
	run, ok := e.running[executionID]
	e.mu.Unlock()
	if !ok {
		return nil
	}

	var firstErr error
	if err := run.session.Cancel(ctx, executionID); err != nil {
		firstErr = err
	}
	run.cancel()
	return firstErr
}

func (e *Executor) register(executionID string, cancel context.CancelFunc, session driver.Session) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.running[executionID] = &runningExecution{cancel: cancel, session: session}
}

func (e *Executor) unregister(executionID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.running, executionID)
}

func (e *Executor) record(req Request, statement sqlkit.Statement, status string, elapsed, rows int64) {
	if e.history == nil {
		return
	}
	_ = e.history.AppendHistory(store.HistoryEntry{
		ConnectionID: req.ConnectionID,
		Database:     req.Database,
		SQL:          statement.SQL,
		Status:       status,
		ElapsedMS:    elapsed,
		RowCount:     rows,
	})
}

func normalizeMaxRows(value int) int {
	if value <= 0 {
		return DefaultMaxRows
	}
	if value > HardMaxRows {
		return HardMaxRows
	}
	return value
}

func rowCount(set *domain.ResultSet) int64 {
	if set == nil {
		return 0
	}
	return int64(len(set.Rows))
}

func isCancelled(err error) bool {
	return driver.ErrorCode(err) == driver.CodeCancelled
}

// PreviewRequest 是表数据预览请求。
type PreviewRequest struct {
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database"`
	Table        string `json:"table"`
	Limit        int    `json:"limit"`
	Offset       int    `json:"offset"`
	// Logic 是多个筛选条件之间的组合方式，取值 and 或 or，默认 and。
	Logic string `json:"logic"`
	// Filters 与 Sorts 只包含启用中的条件。
	Filters []Filter `json:"filters,omitempty"`
	Sorts   []Sort   `json:"sorts,omitempty"`
}

// Preview 读取一张表的前若干行，用于数据页。
// 库名与表名都按方言转义，绝不拼接未校验的标识符。
func (e *Executor) Preview(ctx context.Context, req PreviewRequest) (*domain.ResultSet, error) {
	if strings.TrimSpace(req.Table) == "" {
		return nil, fmt.Errorf("表名不能为空")
	}

	cfg, err := e.repo.Get(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	d, err := driver.Get(cfg.Driver)
	if err != nil {
		return nil, err
	}

	limit := req.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	offset := req.Offset
	if offset < 0 {
		offset = 0
	}

	statement, err := buildPreviewSQL(sqlkit.For(d.Describe().Dialect), req.Database, req.Table, limit, offset, req.Logic, req.Filters, req.Sorts)
	if err != nil {
		return nil, err
	}
	session, err := e.sessions.Session(ctx, req.ConnectionID)
	if err != nil {
		return nil, err
	}

	set, err := session.Query(ctx, driver.Request{
		ExecutionID: fmt.Sprintf("preview-%d", time.Now().UnixNano()),
		Database:    req.Database,
		SQL:         statement,
		MaxRows:     limit,
	})
	if err != nil {
		return nil, err
	}
	set.Kind = domain.ResultTable
	set.Sql = statement
	return set, nil
}

func buildPreviewSQL(
	dialect sqlkit.Dialect,
	database, table string,
	limit, offset int,
	logic string,
	filters []Filter,
	sorts []Sort,
) (string, error) {
	qualified := dialect.QuoteIdent(table)
	if database != "" {
		qualified = dialect.QuoteIdent(database) + "." + qualified
	}
	statement := "SELECT * FROM " + qualified
	where, err := buildWhere(dialect, logic, filters)
	if err != nil {
		return "", err
	}
	statement += where
	orderBy, err := buildOrderBy(dialect, sorts)
	if err != nil {
		return "", err
	}
	statement += orderBy
	if page := dialect.LimitOffset(limit, offset); page != "" {
		statement += " " + page
	}
	return statement, nil
}

// ExplainRequest 是执行计划请求。
type ExplainRequest struct {
	ConnectionID string
	Database     string
	SQL          string
}

// Explain 只对单条读语句生成执行计划，不执行原语句。
func (e *Executor) Explain(ctx context.Context, req ExplainRequest) (*domain.ResultSet, error) {
	statements := sqlkit.Split(req.SQL)
	if len(statements) != 1 {
		return nil, fmt.Errorf("执行计划只支持单条语句")
	}
	if statements[0].Risk != sqlkit.RiskRead {
		return nil, fmt.Errorf("执行计划只支持读语句")
	}

	session, err := e.sessions.Session(ctx, req.ConnectionID)
	if err != nil {
		return nil, err
	}

	set, err := session.Query(ctx, driver.Request{
		ExecutionID: fmt.Sprintf("explain-%d", time.Now().UnixNano()),
		Database:    req.Database,
		SQL:         "EXPLAIN " + statements[0].SQL,
		MaxRows:     200,
	})
	if err != nil {
		return nil, err
	}
	set.Kind = domain.ResultTable
	return set, nil
}
