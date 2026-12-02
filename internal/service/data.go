package service

import (
	"context"

	"nereusdb/internal/domain"
	"nereusdb/internal/query"
)

// DataService 提供表数据浏览。
type DataService struct {
	executor *query.Executor
}

// NewDataService 创建数据服务。
func NewDataService(executor *query.Executor) *DataService {
	return &DataService{executor: executor}
}

// Preview 读取一张表的数据，支持筛选与排序。
func (s *DataService) Preview(req query.PreviewRequest) (*domain.ResultSet, error) {
	return s.executor.Preview(context.Background(), req)
}
