package service

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"nereusdb/internal/driver"
	"nereusdb/internal/export"
	"nereusdb/internal/meta"
	"nereusdb/internal/sqlkit"
	"nereusdb/internal/store"
)

const (
	defaultExportRows = 1_000_000
	hardExportRows    = 5_000_000
)

// ExportRequest 是一次导出请求。
type ExportRequest struct {
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database"`
	// Table 与 SQL 二选一：给 Table 时导出整表，给 SQL 时导出该查询。
	Table   string `json:"table"`
	SQL     string `json:"sql"`
	Format  string `json:"format"`
	Path    string `json:"path"`
	MaxRows int    `json:"maxRows"`
}

// ExportResult 是导出结果。
type ExportResult struct {
	Path      string `json:"path"`
	Rows      int64  `json:"rows"`
	Bytes     int64  `json:"bytes"`
	ElapsedMS int64  `json:"elapsedMs"`
}

// ExportService 把结果流式写成 CSV 或 JSON 文件。
type ExportService struct {
	repo     store.Repository
	sessions *meta.Service
}

// NewExportService 创建导出服务。
func NewExportService(repo store.Repository, sessions *meta.Service) *ExportService {
	return &ExportService{repo: repo, sessions: sessions}
}

// Export 流式写入目标文件。只允许单条读语句，避免误把写操作当导出。
func (s *ExportService) Export(req ExportRequest) (*ExportResult, error) {
	if strings.TrimSpace(req.Path) == "" {
		return nil, fmt.Errorf("导出路径不能为空")
	}

	cfg, err := s.repo.Get(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	d, err := driver.Get(cfg.Driver)
	if err != nil {
		return nil, err
	}
	dialect := sqlkit.For(d.Describe().Dialect)

	statement := strings.TrimSpace(req.SQL)
	if statement == "" {
		if strings.TrimSpace(req.Table) == "" {
			return nil, fmt.Errorf("表名与 SQL 不能同时为空")
		}
		qualified := dialect.QuoteIdent(req.Table)
		if req.Database != "" {
			qualified = dialect.QuoteIdent(req.Database) + "." + qualified
		}
		statement = "SELECT * FROM " + qualified
	}

	statements := sqlkit.Split(statement)
	if len(statements) != 1 || statements[0].Risk != sqlkit.RiskRead {
		return nil, fmt.Errorf("导出只接受单条读语句")
	}
	statement = statements[0].SQL

	format := export.Format(strings.ToLower(req.Format))
	if format != export.CSV && format != export.JSON {
		return nil, fmt.Errorf("不支持的导出格式 %q，可用 csv 或 json", req.Format)
	}

	maxRows := req.MaxRows
	if maxRows <= 0 {
		maxRows = defaultExportRows
	}
	if maxRows > hardExportRows {
		maxRows = hardExportRows
	}

	started := time.Now()
	file, err := os.Create(req.Path)
	if err != nil {
		return nil, fmt.Errorf("创建导出文件失败：%w", err)
	}

	cleanup := func(cause error) (*ExportResult, error) {
		_ = file.Close()
		_ = os.Remove(req.Path)
		return nil, cause
	}

	buffered := bufio.NewWriterSize(file, 64*1024)
	writer, err := export.New(format, buffered)
	if err != nil {
		return cleanup(err)
	}

	session, err := s.sessions.Session(context.Background(), req.ConnectionID)
	if err != nil {
		return cleanup(err)
	}

	rows, err := session.Stream(
		context.Background(),
		driver.Request{Database: req.Database, SQL: statement, MaxRows: maxRows},
		writer.Start,
		writer.Row,
	)
	if err != nil {
		return cleanup(err)
	}
	if err := writer.Close(); err != nil {
		return cleanup(err)
	}
	if err := buffered.Flush(); err != nil {
		return cleanup(err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(req.Path)
		return nil, fmt.Errorf("写入导出文件失败：%w", err)
	}

	stat, err := os.Stat(req.Path)
	if err != nil {
		return nil, err
	}
	return &ExportResult{
		Path:      req.Path,
		Rows:      rows,
		Bytes:     stat.Size(),
		ElapsedMS: time.Since(started).Milliseconds(),
	}, nil
}
