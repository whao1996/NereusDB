// Package store 负责本地持久化。
//
// M0 只有内存实现；M1 换成 SQLite，Repository 接口不变。
package store

import (
	"errors"
	"fmt"
	"sort"
	"sync"

	"nereusdb/internal/domain"
)

// ErrNotFound 表示连接不存在。
var ErrNotFound = errors.New("连接不存在")

// Repository 是连接的读写接口。
type Repository interface {
	List() ([]domain.ConnConfig, error)
	Get(id string) (domain.ConnConfig, error)
	Save(cfg domain.ConnConfig) error
	Delete(id string) error
}

// Memory 是进程内的连接仓库，按最近更新时间倒序返回。
type Memory struct {
	mu       sync.RWMutex
	items    map[string]domain.ConnConfig
	settings map[string]string
	history  []HistoryEntry
}

// NewMemory 创建一个空的内存仓库。
func NewMemory() *Memory {
	return &Memory{items: map[string]domain.ConnConfig{}}
}

func (m *Memory) List() ([]domain.ConnConfig, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.ConnConfig, 0, len(m.items))
	for _, cfg := range m.items {
		out = append(out, cfg)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt == out[j].UpdatedAt {
			return out[i].Name < out[j].Name
		}
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	return out, nil
}

func (m *Memory) Get(id string) (domain.ConnConfig, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cfg, ok := m.items[id]
	if !ok {
		return domain.ConnConfig{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return cfg, nil
}

// AppendHistory 记录一次执行，供测试与演示使用。
func (m *Memory) AppendHistory(entry HistoryEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.appendHistoryLocked(entry)
	return nil
}

func (m *Memory) Save(cfg domain.ConnConfig) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[cfg.ID] = cfg
	return nil
}

func (m *Memory) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.items[id]; !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	delete(m.items, id)
	return nil
}
