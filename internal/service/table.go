package service

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
	"nereusdb/internal/dump"
	"nereusdb/internal/meta"
	"nereusdb/internal/safety"
	"nereusdb/internal/sqlkit"
	"nereusdb/internal/store"
)

// TableService 提供表级操作：清空、删除、重命名、复制、转储。
//
// 写操作（清空/删除/重命名/复制）都走 safety.Gate 的只读拦截，
// 与 EditService 保持同一套语义；转储是读操作，只读连接也允许。
type TableService struct {
	repo     store.Repository
	sessions *meta.Service
	gate     *safety.Gate
}

// NewTableService 创建表操作服务。
func NewTableService(repo store.Repository, sessions *meta.Service, gate *safety.Gate) *TableService {
	return &TableService{repo: repo, sessions: sessions, gate: gate}
}

// TableOpRequest 是一次表级写操作请求。
type TableOpRequest struct {
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database"`
	Table        string `json:"table"`
	// NewName 用于重命名。
	NewName string `json:"newName,omitempty"`
	// TargetTable 用于复制，缺省时自动生成「原表名_copy」。
	TargetTable string `json:"targetTable,omitempty"`
	// WithData 复制时是否连同数据。
	WithData bool `json:"withData"`
}

// TableOpResult 是写操作的结果。
type TableOpResult struct {
	Affected int64 `json:"affected"`
}

// Empty 清空表，采用 TRUNCATE TABLE。
func (s *TableService) Empty(req TableOpRequest) (*TableOpResult, error) {
	if err := s.checkTable(req, "清空"); err != nil {
		return nil, err
	}
	dialect, session, err := s.session(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	statement := fmt.Sprintf("TRUNCATE TABLE %s", qualifiedTable(dialect, req.Database, req.Table))
	return s.exec(session, req, statement)
}

// Drop 删除表。
func (s *TableService) Drop(req TableOpRequest) (*TableOpResult, error) {
	if err := s.checkTable(req, "删除"); err != nil {
		return nil, err
	}
	dialect, session, err := s.session(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	statement := fmt.Sprintf("DROP TABLE %s", qualifiedTable(dialect, req.Database, req.Table))
	return s.exec(session, req, statement)
}

// Rename 重命名表。
func (s *TableService) Rename(req TableOpRequest) (*TableOpResult, error) {
	if err := s.checkTable(req, "重命名"); err != nil {
		return nil, err
	}
	newName := strings.TrimSpace(req.NewName)
	if newName == "" {
		return nil, fmt.Errorf("新表名不能为空")
	}
	dialect, session, err := s.session(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	statement := fmt.Sprintf("RENAME TABLE %s TO %s",
		qualifiedTable(dialect, req.Database, req.Table),
		dialect.QuoteIdent(newName))
	return s.exec(session, req, statement)
}

// Duplicate 复制表：取 SHOW CREATE TABLE 的完整建表语句改写表名后执行，
// 可保留索引、外键、字符集、注释等完整结构；WithData 时连带数据。
func (s *TableService) Duplicate(req TableOpRequest) (*TableOpResult, error) {
	if err := s.checkTable(req, "复制"); err != nil {
		return nil, err
	}
	target := strings.TrimSpace(req.TargetTable)
	if target == "" {
		target = req.Table + "_copy"
	}
	dialect, session, err := s.session(req.ConnectionID)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	ddl, err := session.Meta().DDL(ctx, domain.TableRef{Database: req.Database, Table: req.Table})
	if err != nil {
		return nil, err
	}
	source := qualifiedTable(dialect, req.Database, req.Table)
	destination := qualifiedTable(dialect, req.Database, target)
	statement, err := rewriteCreateTable(ddl, req.Table, req.Database, destination)
	if err != nil {
		return nil, err
	}

	if _, err := session.Exec(ctx, driver.Request{
		Database:     req.Database,
		SQL:          statement,
		WriteAllowed: true,
	}); err != nil {
		return nil, err
	}

	if req.WithData {
		affected, err := session.Exec(ctx, driver.Request{
			Database:     req.Database,
			SQL:          fmt.Sprintf("INSERT INTO %s SELECT * FROM %s", destination, source),
			WriteAllowed: true,
		})
		if err != nil {
			return nil, err
		}
		_ = s.sessions.Refresh(req.ConnectionID)
		return &TableOpResult{Affected: affected}, nil
	}
	_ = s.sessions.Refresh(req.ConnectionID)
	return &TableOpResult{}, nil
}

// DumpRequest 是一次转储请求。
type DumpRequest struct {
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database"`
	Table        string `json:"table"`
	// WithData 为 true 时转储结构加数据，否则只转结构。
	WithData bool `json:"withData"`
	// Path 是目标文件路径。为空时由服务端弹保存对话框让用户选择。
	Path string `json:"path,omitempty"`
}

// DumpResult 是转储结果。
type DumpResult struct {
	Path      string `json:"path"`
	Rows      int64  `json:"rows"`
	Bytes     int64  `json:"bytes"`
	ElapsedMS int64  `json:"elapsedMs"`
}

// Dump 把表结构与数据写成 .sql 文件。
func (s *TableService) Dump(req DumpRequest) (*DumpResult, error) {
	if err := s.checkTable(TableOpRequest{
		ConnectionID: req.ConnectionID,
		Database:     req.Database,
		Table:        req.Table,
	}, "转储"); err != nil {
		return nil, err
	}

	path := strings.TrimSpace(req.Path)
	if path == "" {
		selected, err := s.pickSavePath(req.Table)
		if err != nil {
			return nil, err
		}
		if selected == "" {
			return nil, fmt.Errorf("已取消转储")
		}
		path = selected
	}

	dialect, session, err := s.session(req.ConnectionID)
	if err != nil {
		return nil, err
	}

	started := time.Now()

	// 结构部分：SHOW CREATE TABLE 的 DDL。
	ddl, err := session.Meta().DDL(context.Background(), domain.TableRef{Database: req.Database, Table: req.Table})
	if err != nil {
		return nil, err
	}

	file, err := os.Create(path)
	if err != nil {
		return nil, fmt.Errorf("创建转储文件失败：%w", err)
	}
	cleanup := func(cause error) (*DumpResult, error) {
		_ = file.Close()
		_ = os.Remove(path)
		return nil, cause
	}

	buffered := bufio.NewWriterSize(file, 64*1024)

	// 文件头与结构。
	if _, err := buffered.WriteString("-- NereusDB dump\n"); err != nil {
		return cleanup(err)
	}
	if _, err := buffered.WriteString("-- Table: " + qualifiedTable(dialect, req.Database, req.Table) + "\n\n"); err != nil {
		return cleanup(err)
	}
	if _, err := buffered.WriteString(ddl + ";\n"); err != nil {
		return cleanup(err)
	}

	rows := int64(0)
	if req.WithData {
		if _, err := buffered.WriteString("\n"); err != nil {
			return cleanup(err)
		}
		count, err := s.dumpData(buffered, session, dialect, req, &rows)
		if err != nil {
			return cleanup(err)
		}
		rows = count
	}

	if err := buffered.Flush(); err != nil {
		return cleanup(err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("写入转储文件失败：%w", err)
	}

	stat, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	return &DumpResult{
		Path:      path,
		Rows:      rows,
		Bytes:     stat.Size(),
		ElapsedMS: time.Since(started).Milliseconds(),
	}, nil
}

// dumpData 逐行生成多行 INSERT 语句，不把整表读进内存。
func (s *TableService) dumpData(
	buffered *bufio.Writer,
	session driver.Session,
	dialect sqlkit.Dialect,
	req DumpRequest,
	_ *int64,
) (int64, error) {
	var (
		columns []dump.Column
		prefix  string
		rows    int64
		batch   int64
	)

	statement := "SELECT * FROM " + qualifiedTable(dialect, req.Database, req.Table)

	count, err := session.Dump(
		context.Background(),
		driver.Request{Database: req.Database, SQL: statement, MaxRows: 0},
		func(cols []driver.DumpColumn) error {
			columns = dump.FromDriver(cols)
			prefix = dump.InsertPrefix(dialect, req.Table, columns)
			return nil
		},
		func(values []any) error {
			if batch == 0 {
				if _, err := buffered.WriteString(prefix); err != nil {
					return err
				}
			} else {
				if _, err := buffered.WriteString(",\n"); err != nil {
					return err
				}
			}
			row := make([]string, len(values))
			for index, value := range values {
				row[index] = dump.Literal(value, columns[index])
			}
			if _, err := buffered.WriteString("(" + strings.Join(row, ", ") + ")"); err != nil {
				return err
			}
			batch++
			if batch >= 200 {
				if _, err := buffered.WriteString(";\n"); err != nil {
					return err
				}
				batch = 0
			}
			return nil
		},
	)
	if err != nil {
		return 0, err
	}
	if batch > 0 {
		if _, err := buffered.WriteString(";\n"); err != nil {
			return 0, err
		}
	}
	rows = count
	return rows, nil
}

// checkTable 做参数与只读校验。
func (s *TableService) checkTable(req TableOpRequest, action string) error {
	if strings.TrimSpace(req.Table) == "" {
		return fmt.Errorf("表名不能为空")
	}
	cfg, err := s.repo.Get(req.ConnectionID)
	if err != nil {
		return err
	}
	unlocked := s.gate != nil && s.gate.IsUnlocked(req.ConnectionID)
	if cfg.ReadOnly && !unlocked {
		return fmt.Errorf("只读连接不允许%s，请先临时解锁", action)
	}
	return nil
}

// session 取连接配置对应的方言与会话。
func (s *TableService) session(connectionID string) (sqlkit.Dialect, driver.Session, error) {
	cfg, err := s.repo.Get(connectionID)
	if err != nil {
		return nil, nil, err
	}
	d, err := driver.Get(cfg.Driver)
	if err != nil {
		return nil, nil, err
	}
	dialect := sqlkit.For(d.Describe().Dialect)
	session, err := s.sessions.Session(context.Background(), connectionID)
	if err != nil {
		return nil, nil, err
	}
	return dialect, session, nil
}

// exec 执行一条写语句，成功后刷新对象树缓存。
func (s *TableService) exec(session driver.Session, req TableOpRequest, statement string) (*TableOpResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	affected, err := session.Exec(ctx, driver.Request{
		Database:     req.Database,
		SQL:          statement,
		WriteAllowed: true,
	})
	if err != nil {
		return nil, err
	}
	// 表结构变了，清掉对象树缓存，下次展开重新读。
	_ = s.sessions.Refresh(req.ConnectionID)
	return &TableOpResult{Affected: affected}, nil
}

// pickSavePath 弹保存对话框让用户选择目标路径。
func (s *TableService) pickSavePath(table string) (string, error) {
	app := application.Get()
	if app == nil {
		return "", fmt.Errorf("应用未就绪，无法弹出保存对话框")
	}
	dialog := app.Dialog.SaveFile().
		SetFilename(table + ".sql").
		AddFilter("SQL 文件", "*.sql").
		AddFilter("所有文件", "*")
	path, err := dialog.PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("选择保存路径失败：%w", err)
	}
	return path, nil
}

// qualifiedTable 生成带库名的转义表名。
func qualifiedTable(dialect sqlkit.Dialect, database, table string) string {
	if database == "" {
		return dialect.QuoteIdent(table)
	}
	return dialect.QuoteIdent(database) + "." + dialect.QuoteIdent(table)
}

// createTableHeader 匹配建表语句头部的表名，含可选的库名限定。
// 反引号内的连续非反引号片段当作一段标识符，极端的含反引号表名不支持。
var createTableHeader = regexp.MustCompile(
	"(?i)^\\s*CREATE\\s+TABLE\\s+(`[^`]+`(?:\\.`[^`]+`)?|[A-Za-z0-9_$]+(?:\\.[A-Za-z0-9_$]+)?)")

// foreignKeyConstraint 匹配外键约束名。
var foreignKeyConstraint = regexp.MustCompile("(?i)CONSTRAINT\\s+(`[^`]+`)\\s+FOREIGN\\s+KEY")

// rewriteCreateTable 把 SHOW CREATE TABLE 的语句改写为新表名：
//   - 头部表名替换为新表的限定名；
//   - 外键约束名加 _copy 后缀，因为 MySQL 的外键约束名在同一库内必须唯一，
//     原名会与原表冲突导致建表失败；
//   - 引用原表自身的外键改为引用副本，其余外键的引用目标保持不变。
//
// 这是 MySQL 方言语义，其余方言复制走各自的实现。
func rewriteCreateTable(ddl, oldTable, database, destination string) (string, error) {
	match := createTableHeader.FindStringSubmatchIndex(ddl)
	if match == nil {
		return "", fmt.Errorf("无法识别建表语句头部的表名")
	}
	// match[2] 到 match[3] 是表名分组。
	ddl = ddl[:match[2]] + destination + ddl[match[3]:]

	ddl = foreignKeyConstraint.ReplaceAllStringFunc(ddl, func(item string) string {
		groups := foreignKeyConstraint.FindStringSubmatch(item)
		name := strings.Trim(groups[1], "`")
		return "CONSTRAINT `" + name + "_copy` FOREIGN KEY"
	})

	// 先替换跨库限定的引用形式，再替换同库未限定的引用形式，
	// 顺序不能反，否则限定形式会被部分替换破坏。
	if database != "" {
		ddl = strings.ReplaceAll(ddl,
			"REFERENCES `"+database+"`.`"+oldTable+"`",
			"REFERENCES "+destination)
	}
	ddl = strings.ReplaceAll(ddl,
		"REFERENCES `"+oldTable+"`",
		"REFERENCES "+destination)

	return ddl, nil
}
