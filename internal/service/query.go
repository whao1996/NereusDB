package service

import (
	"context"
	"time"

	"nereusdb/internal/domain"
	"nereusdb/internal/query"
)

// ExecuteRequest 是前端发起的一次执行。
type ExecuteRequest struct {
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database"`
	SQL          string `json:"sql"`
	MaxRows      int    `json:"maxRows"`
	// ExecutionID 由前端生成，便于在返回前就能取消。
	ExecutionID string `json:"executionId"`
}

// QueryService 把执行与取消暴露给前端。
type QueryService struct {
	executor *query.Executor
}

// NewQueryService 创建查询服务。
func NewQueryService(executor *query.Executor) *QueryService {
	return &QueryService{executor: executor}
}

// Execute 执行 SQL。多语句按顺序执行，遇错停止。
func (s *QueryService) Execute(req ExecuteRequest) (*query.Response, error) {
	return s.executor.Execute(context.Background(), query.Request{
		ConnectionID: req.ConnectionID,
		Database:     req.Database,
		SQL:          req.SQL,
		MaxRows:      req.MaxRows,
		ExecutionID:  req.ExecutionID,
	})
}

// Cancel 取消正在执行的语句。先 KILL QUERY，再取消本地等待。
func (s *QueryService) Cancel(executionID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.executor.Cancel(ctx, executionID)
}

// ExplainRequest 是执行计划请求。
type ExplainRequest struct {
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database"`
	SQL          string `json:"sql"`
}

// Explain 对单条读语句生成执行计划，不执行原语句。
func (s *QueryService) Explain(req ExplainRequest) (*domain.ResultSet, error) {
	return s.executor.Explain(context.Background(), query.ExplainRequest{
		ConnectionID: req.ConnectionID,
		Database:     req.Database,
		SQL:          req.SQL,
	})
}
