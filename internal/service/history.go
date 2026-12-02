package service

import (
	"fmt"

	"nereusdb/internal/store"
)

// HistoryItem 是历史面板一行。
type HistoryItem struct {
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database"`
	SQL          string `json:"sql"`
	Status       string `json:"status"`
	ElapsedMS    int64  `json:"elapsedMs"`
	RowCount     int64  `json:"rowCount"`
	ExecutedAt   int64  `json:"executedAt"`
}

// HistoryService 提供执行历史的读取与清理。
type HistoryService struct {
	repo store.Repository
}

// NewHistoryService 创建历史服务。
func NewHistoryService(repo store.Repository) *HistoryService {
	return &HistoryService{repo: repo}
}

// List 按执行时间倒序返回历史，connectionID 为空表示全部连接。
func (s *HistoryService) List(connectionID string, limit int) ([]HistoryItem, error) {
	backend, ok := s.repo.(store.HistoryStore)
	if !ok {
		return []HistoryItem{}, nil
	}

	entries, err := backend.ListHistory(store.HistoryQuery{
		ConnectionID: connectionID,
		Limit:        limit,
	})
	if err != nil {
		return nil, err
	}

	items := make([]HistoryItem, 0, len(entries))
	for _, entry := range entries {
		items = append(items, HistoryItem{
			ConnectionID: entry.ConnectionID,
			Database:     entry.Database,
			SQL:          entry.SQL,
			Status:       entry.Status,
			ElapsedMS:    entry.ElapsedMS,
			RowCount:     entry.RowCount,
			ExecutedAt:   entry.ExecutedAt,
		})
	}
	return items, nil
}

// Clear 清空历史，connectionID 为空表示全部。
func (s *HistoryService) Clear(connectionID string) error {
	backend, ok := s.repo.(store.HistoryStore)
	if !ok {
		return nil
	}
	if err := backend.ClearHistory(connectionID); err != nil {
		return fmt.Errorf("清空执行历史失败：%w", err)
	}
	return nil
}
