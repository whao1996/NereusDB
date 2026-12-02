package store

import (
	"fmt"
	"time"
)

// LoadSettings 读取全部设置项。
func (s *SQLite) LoadSettings() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return nil, fmt.Errorf("读取设置失败：%w", err)
	}
	defer func() { _ = rows.Close() }()

	values := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, fmt.Errorf("读取设置失败：%w", err)
		}
		values[key] = value
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("读取设置失败：%w", err)
	}
	return values, nil
}

// SaveSettings 覆盖写入多个设置项。
func (s *SQLite) SaveSettings(values map[string]string) error {
	if len(values) == 0 {
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("写入设置失败：%w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for key, value := range values {
		if _, err := tx.Exec(`
			INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			key, value); err != nil {
			return fmt.Errorf("写入设置失败：%w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("写入设置失败：%w", err)
	}
	return nil
}

// ListHistory 按执行时间倒序返回历史。
func (s *SQLite) ListHistory(query HistoryQuery) ([]HistoryEntry, error) {
	limit := query.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	statement := `
		SELECT connection_id, COALESCE(database, ''), sql, status, elapsed_ms, row_count, executed_at
		FROM query_history`
	args := []any{}
	if query.ConnectionID != "" {
		statement += ` WHERE connection_id = ?`
		args = append(args, query.ConnectionID)
	}
	statement += ` ORDER BY executed_at DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.Query(statement, args...)
	if err != nil {
		return nil, fmt.Errorf("读取执行历史失败：%w", err)
	}
	defer func() { _ = rows.Close() }()

	entries := make([]HistoryEntry, 0, limit)
	for rows.Next() {
		var entry HistoryEntry
		if err := rows.Scan(&entry.ConnectionID, &entry.Database, &entry.SQL,
			&entry.Status, &entry.ElapsedMS, &entry.RowCount, &entry.ExecutedAt); err != nil {
			return nil, fmt.Errorf("读取执行历史失败：%w", err)
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("读取执行历史失败：%w", err)
	}
	return entries, nil
}

// ClearHistory 清空历史，connectionID 为空时清空全部。
func (s *SQLite) ClearHistory(connectionID string) error {
	if connectionID == "" {
		if _, err := s.db.Exec(`DELETE FROM query_history`); err != nil {
			return fmt.Errorf("清空执行历史失败：%w", err)
		}
		return nil
	}
	if _, err := s.db.Exec(`DELETE FROM query_history WHERE connection_id = ?`, connectionID); err != nil {
		return fmt.Errorf("清空执行历史失败：%w", err)
	}
	return nil
}

// 以下为内存实现，供测试与演示使用。

func (m *Memory) LoadSettings() (map[string]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	values := make(map[string]string, len(m.settings))
	for key, value := range m.settings {
		values[key] = value
	}
	return values, nil
}

func (m *Memory) SaveSettings(values map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.settings == nil {
		m.settings = map[string]string{}
	}
	for key, value := range values {
		m.settings[key] = value
	}
	return nil
}

func (m *Memory) ListHistory(query HistoryQuery) ([]HistoryEntry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	limit := query.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	entries := make([]HistoryEntry, 0, len(m.history))
	for index := len(m.history) - 1; index >= 0; index-- {
		entry := m.history[index]
		if query.ConnectionID != "" && entry.ConnectionID != query.ConnectionID {
			continue
		}
		entries = append(entries, entry)
		if len(entries) >= limit {
			break
		}
	}
	return entries, nil
}

func (m *Memory) ClearHistory(connectionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if connectionID == "" {
		m.history = nil
		return nil
	}
	kept := m.history[:0]
	for _, entry := range m.history {
		if entry.ConnectionID != connectionID {
			kept = append(kept, entry)
		}
	}
	m.history = kept
	return nil
}

func (m *Memory) appendHistoryLocked(entry HistoryEntry) {
	if entry.ExecutedAt == 0 {
		entry.ExecutedAt = time.Now().UnixMilli()
	}
	m.history = append(m.history, entry)
}
