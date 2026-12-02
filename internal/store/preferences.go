package store

// SettingsStore 读写应用设置，键值对形式便于后续扩展。
type SettingsStore interface {
	LoadSettings() (map[string]string, error)
	SaveSettings(values map[string]string) error
}

// HistoryQuery 是历史列表的查询条件。
type HistoryQuery struct {
	// ConnectionID 为空表示查全部连接。
	ConnectionID string
	Limit        int
}

// HistoryStore 读写执行历史。
type HistoryStore interface {
	AppendHistory(entry HistoryEntry) error
	ListHistory(query HistoryQuery) ([]HistoryEntry, error)
	ClearHistory(connectionID string) error
}
