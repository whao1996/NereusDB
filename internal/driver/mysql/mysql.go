// Package mysql 实现 MySQL 驱动。
package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
)

// MySQL 是 MySQL 驱动实例，无状态。
type MySQL struct{}

// Register 把驱动装入注册表。只允许在 main.go 调用。
func Register() {
	driver.Register(&MySQL{})
}

func (m *MySQL) Type() domain.DriverType { return domain.DescriptorMySQL.Type }

func (m *MySQL) Capabilities() domain.Capabilities { return domain.DescriptorMySQL.Capabilities }

func (m *MySQL) Describe() domain.DriverDescriptor { return domain.DescriptorMySQL }

// Open 建立连接池并验证可达性。
// sql.Open 本身不联网，Ping 才真正建连，所以这里把失败统一收敛成 connect_failed。
func (m *MySQL) Open(ctx context.Context, cfg domain.ConnConfig, secret domain.Secret) (driver.Session, error) {
	dsn, err := buildDSN(cfg, secret)
	if err != nil {
		return nil, err
	}

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, driver.Errorf(driver.CodeConnectFailed, "初始化连接失败：%v", err)
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(3 * time.Minute)

	pingCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, driver.Errorf(driver.CodeConnectFailed, "连接 %s 失败：%v", describeTarget(cfg), err)
	}

	return &session{
		db:      db,
		cfg:     cfg,
		running: map[string]int64{},
	}, nil
}

type session struct {
	db  *sql.DB
	cfg domain.ConnConfig

	mu      sync.Mutex
	running map[string]int64 // executionID -> MySQL 连接号
}

func (s *session) Ping(ctx context.Context) error {
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.db.PingContext(pingCtx); err != nil {
		return driver.Errorf(driver.CodeConnectFailed, "连接已断开：%v", err)
	}
	return nil
}

// Query 在独占连接上执行语句并读取结果。
//
// 用 sql.Conn 而不是连接池，是为了让取消能精确落到执行该语句的那条 MySQL 线程上。
func (s *session) Query(ctx context.Context, req driver.Request) (*domain.ResultSet, error) {
	started := time.Now()
	result := &domain.ResultSet{Kind: domain.ResultTable}

	maxRows := req.MaxRows
	if maxRows <= 0 {
		maxRows = defaultMaxRows
	}

	_, truncated, err := s.stream(ctx, req, maxRows,
		func(columns []domain.ColumnMeta) error {
			result.Columns = columns
			return nil
		},
		func(row []domain.Cell) error {
			result.Rows = append(result.Rows, row)
			return nil
		})
	if err != nil {
		return nil, err
	}

	result.Truncated = truncated
	result.ElapsedMS = time.Since(started).Milliseconds()
	return result, nil
}

// Stream 逐行交付结果，不在内存里物化，用于导出。
// req.MaxRows 为 0 表示不设上限。
func (s *session) Stream(
	ctx context.Context,
	req driver.Request,
	onStart func(columns []domain.ColumnMeta) error,
	onRow func(row []domain.Cell) error,
) (int64, error) {
	count, _, err := s.stream(ctx, req, req.MaxRows, onStart, onRow)
	return count, err
}

// Dump 逐行交付原始值，用于 SQL 转储。二进制列拿原始 []byte，
// 其余列拿驱动返回的底层类型，由上层按列类型生成字面量。
func (s *session) Dump(
	ctx context.Context,
	req driver.Request,
	onStart func(columns []driver.DumpColumn) error,
	onRow func(row []any) error,
) (int64, error) {
	maxRows := req.MaxRows
	if maxRows <= 0 {
		maxRows = 0
	}
	return s.dump(ctx, req, maxRows, onStart, onRow)
}

func (s *session) stream(
	ctx context.Context,
	req driver.Request,
	maxRows int,
	onStart func(columns []domain.ColumnMeta) error,
	onRow func(row []domain.Cell) error,
) (int64, bool, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return 0, false, driver.Errorf(driver.CodeConnectFailed, "获取连接失败：%v", err)
	}
	defer func() { _ = conn.Close() }()

	connID, err := s.connectionID(ctx, conn)
	if err != nil {
		return 0, false, err
	}
	if req.ExecutionID != "" {
		s.track(req.ExecutionID, connID)
		defer s.untrack(req.ExecutionID)
	}

	if err := s.prepare(ctx, conn, req.Database, req.WriteAllowed); err != nil {
		return 0, false, err
	}

	rows, err := conn.QueryContext(ctx, req.SQL)
	if err != nil {
		return 0, false, queryError(ctx, err)
	}
	defer func() { _ = rows.Close() }()

	types, err := rows.ColumnTypes()
	if err != nil {
		return 0, false, driver.Errorf(driver.CodeQueryFailed, "读取列类型失败：%v", err)
	}
	names, err := rows.Columns()
	if err != nil {
		return 0, false, driver.Errorf(driver.CodeQueryFailed, "读取列名失败：%v", err)
	}

	columns := make([]domain.ColumnMeta, len(names))
	for index, name := range names {
		typeName := ""
		nullable := true
		if index < len(types) {
			typeName = types[index].DatabaseTypeName()
			if ok, known := types[index].Nullable(); known {
				nullable = ok
			}
		}
		columns[index] = domain.ColumnMeta{
			Name:     name,
			DataType: typeName,
			Nullable: nullable,
			Kind:     cellKind(typeName),
		}
	}
	if onStart != nil {
		if err := onStart(columns); err != nil {
			return 0, false, err
		}
	}

	values := make([]any, len(names))
	pointers := make([]any, len(names))
	for index := range values {
		pointers[index] = &values[index]
	}

	var (
		count     int64
		truncated bool
	)
	for rows.Next() {
		if maxRows > 0 && count >= int64(maxRows) {
			truncated = true
			break
		}
		if err := rows.Scan(pointers...); err != nil {
			return count, truncated, driver.Errorf(driver.CodeQueryFailed, "读取结果失败：%v", err)
		}
		row := make([]domain.Cell, len(values))
		for index, value := range values {
			row[index] = encodeValue(value, columns[index].DataType)
		}
		if onRow != nil {
			if err := onRow(row); err != nil {
				return count, truncated, err
			}
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return count, truncated, queryError(ctx, err)
	}
	return count, truncated, nil
}

// dump 逐行交付原始值，用于 SQL 转储。与 stream 共用扫描逻辑，
// 但跳过 encodeValue，把驱动返回值原样交给上层，让二进制列保留完整字节。
func (s *session) dump(
	ctx context.Context,
	req driver.Request,
	maxRows int,
	onStart func(columns []driver.DumpColumn) error,
	onRow func(row []any) error,
) (int64, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return 0, driver.Errorf(driver.CodeConnectFailed, "获取连接失败：%v", err)
	}
	defer func() { _ = conn.Close() }()

	connID, err := s.connectionID(ctx, conn)
	if err != nil {
		return 0, err
	}
	if req.ExecutionID != "" {
		s.track(req.ExecutionID, connID)
		defer s.untrack(req.ExecutionID)
	}

	if err := s.prepare(ctx, conn, req.Database, req.WriteAllowed); err != nil {
		return 0, err
	}

	rows, err := conn.QueryContext(ctx, req.SQL)
	if err != nil {
		return 0, queryError(ctx, err)
	}
	defer func() { _ = rows.Close() }()

	types, err := rows.ColumnTypes()
	if err != nil {
		return 0, driver.Errorf(driver.CodeQueryFailed, "读取列类型失败：%v", err)
	}
	names, err := rows.Columns()
	if err != nil {
		return 0, driver.Errorf(driver.CodeQueryFailed, "读取列名失败：%v", err)
	}

	columns := make([]driver.DumpColumn, len(names))
	for index, name := range names {
		typeName := ""
		if index < len(types) {
			typeName = types[index].DatabaseTypeName()
		}
		columns[index] = driver.DumpColumn{Name: name, DataType: typeName, Kind: cellKind(typeName)}
	}
	if onStart != nil {
		if err := onStart(columns); err != nil {
			return 0, err
		}
	}

	values := make([]any, len(names))
	pointers := make([]any, len(names))
	for index := range values {
		pointers[index] = &values[index]
	}

	var count int64
	for rows.Next() {
		if maxRows > 0 && count >= int64(maxRows) {
			break
		}
		if err := rows.Scan(pointers...); err != nil {
			return count, driver.Errorf(driver.CodeQueryFailed, "读取结果失败：%v", err)
		}
		if onRow != nil {
			if err := onRow(values); err != nil {
				return count, err
			}
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return count, queryError(ctx, err)
	}
	return count, nil
}

// Exec 执行不返回结果集的语句。
func (s *session) Exec(ctx context.Context, req driver.Request) (int64, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return 0, driver.Errorf(driver.CodeConnectFailed, "获取连接失败：%v", err)
	}
	defer func() { _ = conn.Close() }()

	connID, err := s.connectionID(ctx, conn)
	if err != nil {
		return 0, err
	}
	if req.ExecutionID != "" {
		s.track(req.ExecutionID, connID)
		defer s.untrack(req.ExecutionID)
	}

	if err := s.prepare(ctx, conn, req.Database, req.WriteAllowed); err != nil {
		return 0, err
	}

	result, err := conn.ExecContext(ctx, req.SQL)
	if err != nil {
		return 0, queryError(ctx, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, nil
	}
	return affected, nil
}

// Cancel 用另一条连接执行 KILL QUERY，终止目标线程上正在跑的语句。
// 权限不足时如实报错，不静默降级。
func (s *session) Cancel(ctx context.Context, executionID string) error {
	s.mu.Lock()
	connID, ok := s.running[executionID]
	s.mu.Unlock()
	if !ok {
		// 语句已经结束，无需取消。
		return nil
	}

	if _, err := s.db.ExecContext(ctx, fmt.Sprintf("KILL QUERY %d", connID)); err != nil {
		return driver.Errorf(driver.CodeCancelled, "取消未生效，账号可能缺少 PROCESS 权限：%v", err)
	}
	return nil
}

func (s *session) track(executionID string, connID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running[executionID] = connID
}

func (s *session) untrack(executionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.running, executionID)
}

func (s *session) Meta() driver.Metadata { return metadata{db: s.db} }

func (s *session) Close() error { return s.db.Close() }

// connectionID 读取当前连接的线程号，取消时用它定位 KILL QUERY 目标。
func (s *session) connectionID(ctx context.Context, conn *sql.Conn) (int64, error) {
	var connID int64
	if err := conn.QueryRowContext(ctx, "SELECT CONNECTION_ID()").Scan(&connID); err != nil {
		return 0, driver.Errorf(driver.CodeQueryFailed, "读取连接号失败：%v", err)
	}
	return connID, nil
}

// prepare 绑定库名，并在只读连接上开启会话级只读。
func (s *session) prepare(ctx context.Context, conn *sql.Conn, database string, writeAllowed bool) error {
	if database != "" {
		if _, err := conn.ExecContext(ctx, "USE "+quoteIdent(database)); err != nil {
			return driver.Errorf(driver.CodeQueryFailed, "切换数据库失败：%v", err)
		}
	}
	if s.cfg.ReadOnly && !writeAllowed {
		if _, err := conn.ExecContext(ctx, "SET SESSION TRANSACTION READ ONLY"); err != nil {
			return driver.Errorf(driver.CodeQueryFailed, "开启只读会话失败：%v", err)
		}
	}
	// 服务端超时兜底，只对 SELECT 生效；失败不影响主流程。
	_, _ = conn.ExecContext(ctx, fmt.Sprintf("SET SESSION max_execution_time = %d", 30_000))
	return nil
}

// queryError 区分「用户主动取消」与「真的出错」。
func queryError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return driver.Errorf(driver.CodeCancelled, "执行已取消")
	}
	return driver.Errorf(driver.CodeQueryFailed, "%v", err)
}

type metadata struct {
	db *sql.DB
}
