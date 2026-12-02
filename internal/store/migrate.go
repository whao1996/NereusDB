package store

import (
	"fmt"
)

// migrations 按顺序执行，用 PRAGMA user_version 记录进度。
// 桌面应用的迁移只前进不回滚，所以不引入迁移框架。
var migrations = []string{
	`CREATE TABLE connections (
		id          TEXT PRIMARY KEY,
		name        TEXT NOT NULL,
		driver      TEXT NOT NULL,
		group_id    TEXT,
		config_json TEXT NOT NULL,
		read_only   INTEGER NOT NULL DEFAULT 0,
		color       TEXT,
		created_at  INTEGER NOT NULL,
		updated_at  INTEGER NOT NULL
	);
	CREATE INDEX idx_connections_updated ON connections(updated_at DESC);`,

	`CREATE TABLE query_history (
		id            INTEGER PRIMARY KEY AUTOINCREMENT,
		connection_id TEXT NOT NULL,
		database      TEXT,
		sql           TEXT NOT NULL,
		status        TEXT NOT NULL,
		elapsed_ms    INTEGER NOT NULL DEFAULT 0,
		row_count     INTEGER NOT NULL DEFAULT 0,
		executed_at   INTEGER NOT NULL
	);
	CREATE INDEX idx_history_connection ON query_history(connection_id, executed_at DESC);`,

	`CREATE TABLE settings (
		key   TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);
	CREATE TABLE snippets (
		id         TEXT PRIMARY KEY,
		name       TEXT NOT NULL,
		sql        TEXT NOT NULL,
		created_at INTEGER NOT NULL
	);`,
}

func (s *SQLite) migrate() error {
	var version int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("读取数据库版本失败：%w", err)
	}
	if version >= len(migrations) {
		return nil
	}

	for index := version; index < len(migrations); index++ {
		if err := s.applyMigration(index); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLite) applyMigration(index int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("开启迁移事务失败：%w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(migrations[index]); err != nil {
		return fmt.Errorf("执行第 %d 个迁移失败：%w", index+1, err)
	}
	// PRAGMA 不接受占位符，这里的 index 来自内部切片下标，不涉及外部输入。
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, index+1)); err != nil {
		return fmt.Errorf("写入数据库版本失败：%w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交迁移失败：%w", err)
	}
	return nil
}
