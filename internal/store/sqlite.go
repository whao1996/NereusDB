package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	_ "modernc.org/sqlite"

	"nereusdb/internal/domain"
)

// SQLite 是本地元数据仓库。
// 单写连接加 WAL，避免并发写出现 database is locked。
type SQLite struct {
	db *sql.DB
}

// OpenSQLite 打开数据库文件并执行迁移。
func OpenSQLite(path string) (*SQLite, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("打开本地数据库失败：%w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	for _, pragma := range []string{
		"PRAGMA journal_mode = WAL",
		"PRAGMA busy_timeout = 5000",
		"PRAGMA foreign_keys = ON",
	} {
		if _, err := db.Exec(pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("执行 %s 失败：%w", pragma, err)
		}
	}

	s := &SQLite{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close 关闭底层连接。
func (s *SQLite) Close() error { return s.db.Close() }

func (s *SQLite) List() ([]domain.ConnConfig, error) {
	rows, err := s.db.Query(`
		SELECT id, name, driver, COALESCE(group_id, ''), config_json,
		       read_only, COALESCE(color, ''), created_at, updated_at
		FROM connections
		ORDER BY updated_at DESC, name ASC`)
	if err != nil {
		return nil, fmt.Errorf("读取连接列表失败：%w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.ConnConfig, 0, 16)
	for rows.Next() {
		cfg, err := scanConnection(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, cfg)
	}
	return out, rows.Err()
}

func (s *SQLite) Get(id string) (domain.ConnConfig, error) {
	row := s.db.QueryRow(`
		SELECT id, name, driver, COALESCE(group_id, ''), config_json,
		       read_only, COALESCE(color, ''), created_at, updated_at
		FROM connections WHERE id = ?`, id)

	cfg, err := scanConnection(row)
	if err == sql.ErrNoRows {
		return domain.ConnConfig{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if err != nil {
		return domain.ConnConfig{}, err
	}
	return cfg, nil
}

func (s *SQLite) Save(cfg domain.ConnConfig) error {
	fields := cfg.Fields
	if fields == nil {
		fields = map[string]string{}
	}
	payload, err := json.Marshal(fields)
	if err != nil {
		return fmt.Errorf("序列化连接配置失败：%w", err)
	}

	_, err = s.db.Exec(`
		INSERT INTO connections
			(id, name, driver, group_id, config_json, read_only, color, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			driver = excluded.driver,
			group_id = excluded.group_id,
			config_json = excluded.config_json,
			read_only = excluded.read_only,
			color = excluded.color,
			updated_at = excluded.updated_at`,
		cfg.ID, cfg.Name, string(cfg.Driver), nullIfEmpty(cfg.Group), string(payload),
		boolToInt(cfg.ReadOnly), nullIfEmpty(cfg.Color), cfg.CreatedAt, cfg.UpdatedAt)
	if err != nil {
		return fmt.Errorf("保存连接失败：%w", err)
	}
	return nil
}

func (s *SQLite) Delete(id string) error {
	result, err := s.db.Exec(`DELETE FROM connections WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("删除连接失败：%w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return nil
}

// AppendHistory 记录一次执行，供历史面板使用。
func (s *SQLite) AppendHistory(entry HistoryEntry) error {
	executedAt := entry.ExecutedAt
	if executedAt == 0 {
		executedAt = time.Now().UnixMilli()
	}
	_, err := s.db.Exec(`
		INSERT INTO query_history (connection_id, database, sql, status, elapsed_ms, row_count, executed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		entry.ConnectionID, nullIfEmpty(entry.Database), entry.SQL, entry.Status,
		entry.ElapsedMS, entry.RowCount, executedAt)
	if err != nil {
		return fmt.Errorf("写入执行历史失败：%w", err)
	}
	return nil
}

// HistoryEntry 是一条执行历史。
type HistoryEntry struct {
	ConnectionID string
	Database     string
	SQL          string
	Status       string
	ElapsedMS    int64
	RowCount     int64
	ExecutedAt   int64
}

type scanner interface {
	Scan(dest ...any) error
}

func scanConnection(row scanner) (domain.ConnConfig, error) {
	var (
		cfg       domain.ConnConfig
		driver    string
		payload   string
		readOnly  int
		createdAt int64
		updatedAt int64
	)
	if err := row.Scan(&cfg.ID, &cfg.Name, &driver, &cfg.Group, &payload,
		&readOnly, &cfg.Color, &createdAt, &updatedAt); err != nil {
		return domain.ConnConfig{}, err
	}

	cfg.Driver = domain.DriverType(driver)
	cfg.ReadOnly = readOnly != 0
	cfg.CreatedAt = createdAt
	cfg.UpdatedAt = updatedAt
	if err := json.Unmarshal([]byte(payload), &cfg.Fields); err != nil {
		return domain.ConnConfig{}, fmt.Errorf("解析连接 %s 的配置失败：%w", cfg.ID, err)
	}
	return cfg, nil
}

func nullIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
