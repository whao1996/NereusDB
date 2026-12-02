package service

import (
	"context"

	"nereusdb/internal/domain"
	"nereusdb/internal/meta"
)

// MetadataService 把对象树能力暴露给前端。
// 方法不带 context，超时与生命周期由 meta.Service 统一管理。
type MetadataService struct {
	service *meta.Service
}

// NewMetadataService 创建元数据服务。
func NewMetadataService(service *meta.Service) *MetadataService {
	return &MetadataService{service: service}
}

// Databases 返回连接下的库列表，首次调用会建立连接。
func (s *MetadataService) Databases(connectionID string) ([]domain.Node, error) {
	return s.service.Databases(context.Background(), connectionID)
}

// Objects 返回某个库下的表与视图。
func (s *MetadataService) Objects(connectionID, database string) ([]domain.Node, error) {
	return s.service.Objects(context.Background(), connectionID, database)
}

// Columns 返回一张表或视图的列。
func (s *MetadataService) Columns(connectionID, database, table string) ([]domain.Column, error) {
	return s.service.Columns(context.Background(), connectionID, database, table)
}

// Indexes 返回一张表的索引。
func (s *MetadataService) Indexes(connectionID, database, table string) ([]domain.Index, error) {
	return s.service.Indexes(context.Background(), connectionID, database, table)
}

// DDL 返回建表或建视图语句。
func (s *MetadataService) DDL(connectionID, database, table string) (string, error) {
	return s.service.DDL(context.Background(), connectionID, database, table)
}

// ObjectDefinition 返回存储过程、函数、触发器或事件的完整定义语句。
func (s *MetadataService) ObjectDefinition(connectionID, database, kind, name string) (string, error) {
	return s.service.ObjectDefinition(context.Background(), connectionID, database, kind, name)
}

// PrimaryKey 返回表的主键列，没有主键时返回空切片。
// 行编辑必须依赖主键定位，界面据此决定是否允许编辑。
func (s *MetadataService) PrimaryKey(connectionID, database, table string) ([]string, error) {
	indexes, err := s.service.Indexes(context.Background(), connectionID, database, table)
	if err != nil {
		return nil, err
	}
	for _, index := range indexes {
		if index.Name == "PRIMARY" {
			return index.Columns, nil
		}
	}
	return []string{}, nil
}

// Refresh 关闭会话并清空缓存，下次访问重新建连。
func (s *MetadataService) Refresh(connectionID string) error {
	return s.service.Refresh(connectionID)
}

// Disconnect 断开连接，关闭该连接的会话，对象树回到未连接状态。
func (s *MetadataService) Disconnect(connectionID string) error {
	return s.service.Disconnect(connectionID)
}
