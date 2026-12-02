package service

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
	"nereusdb/internal/meta"
	"nereusdb/internal/safety"
	"nereusdb/internal/sqlkit"
	"nereusdb/internal/store"
)

// DatabaseService 提供库级操作：读取默认字符集、新建、修改、删除。
//
// 与表级操作保持同一套语义：写操作走 safety.Gate 的只读拦截，
// 内置系统库可以浏览，但不允许修改与删除。
type DatabaseService struct {
	repo     store.Repository
	sessions *meta.Service
	gate     *safety.Gate
}

// NewDatabaseService 创建库级操作服务。
func NewDatabaseService(repo store.Repository, sessions *meta.Service, gate *safety.Gate) *DatabaseService {
	return &DatabaseService{repo: repo, sessions: sessions, gate: gate}
}

// DatabaseRequest 是一次库级操作请求。Name 是目标库名，新建时即新库名。
type DatabaseRequest struct {
	ConnectionID string `json:"connectionId"`
	Name         string `json:"name"`
	Charset      string `json:"charset,omitempty"`
	Collation    string `json:"collation,omitempty"`
}

// DatabaseResult 返回本次操作对应的语句，执行成功时这些语句已经执行完毕。
type DatabaseResult struct {
	Statements []string `json:"statements"`
}

// 库级操作的动作名，与前端传参一一对应。
const (
	DatabaseCreate = "create"
	DatabaseAlter  = "alter"
	DatabaseDrop   = "drop"
)

// systemDatabases 是 MySQL 系内置库的保留名，禁止新建同名库，也禁止修改与删除。
var systemDatabases = map[string]bool{
	"information_schema": true,
	"mysql":              true,
	"performance_schema": true,
	"sys":                true,
}

// optionToken 限定字符集与排序规则的字符范围。这两个值来自服务器候选列表，
// 仍然做一次白名单校验，避免把用户输入直接拼进 DDL。
var optionToken = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// Options 读取库的默认字符集与排序规则，供「编辑数据库」回填表单。
func (s *DatabaseService) Options(req DatabaseRequest) (*domain.DatabaseOptions, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, fmt.Errorf("库名不能为空")
	}
	session, err := s.sessions.Session(context.Background(), req.ConnectionID)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	options, err := session.Meta().DatabaseOptions(ctx, name)
	if err != nil {
		return nil, err
	}
	return &options, nil
}

// Plan 只生成语句，不执行，供「SQL 预览」标签页展示。
func (s *DatabaseService) Plan(req DatabaseRequest, action string) (*DatabaseResult, error) {
	statements, err := s.statements(req, action)
	if err != nil {
		return nil, err
	}
	return &DatabaseResult{Statements: statements}, nil
}

// Apply 生成语句并执行，成功后清掉对象树缓存，让库列表与分组数量重新读取。
func (s *DatabaseService) Apply(req DatabaseRequest, action string) (*DatabaseResult, error) {
	statements, err := s.statements(req, action)
	if err != nil {
		return nil, err
	}

	cfg, err := s.repo.Get(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	unlocked := s.gate != nil && s.gate.IsUnlocked(req.ConnectionID)
	if cfg.ReadOnly && !unlocked {
		return nil, fmt.Errorf("只读连接不允许%s，请先临时解锁", databaseActionLabel(action))
	}

	session, err := s.sessions.Session(context.Background(), req.ConnectionID)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	for _, statement := range statements {
		if _, err := session.Exec(ctx, driver.Request{
			SQL:          statement,
			WriteAllowed: true,
		}); err != nil {
			return nil, err
		}
	}
	// 库列表变了，清掉元数据缓存，下次展开重新读。
	_ = s.sessions.Refresh(req.ConnectionID)
	return &DatabaseResult{Statements: statements}, nil
}

// statements 取连接对应的方言后生成语句，Plan 与 Apply 共用，保证预览与实际执行一致。
func (s *DatabaseService) statements(req DatabaseRequest, action string) ([]string, error) {
	cfg, err := s.repo.Get(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	d, err := driver.Get(cfg.Driver)
	if err != nil {
		return nil, err
	}
	return buildDatabaseStatements(sqlkit.For(d.Describe().Dialect), req, action)
}

// buildDatabaseStatements 是纯函数，参数校验与语句拼装都在这里，
// 便于在不连数据库的情况下覆盖各种边界。
func buildDatabaseStatements(dialect sqlkit.Dialect, req DatabaseRequest, action string) ([]string, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, fmt.Errorf("库名不能为空")
	}
	// MySQL 的库名上限是 64 个字符。
	if len([]rune(name)) > 64 {
		return nil, fmt.Errorf("库名不能超过 64 个字符")
	}
	charset := strings.TrimSpace(req.Charset)
	collation := strings.TrimSpace(req.Collation)
	if charset != "" && !optionToken.MatchString(charset) {
		return nil, fmt.Errorf("字符集 %s 不合法", charset)
	}
	if collation != "" && !optionToken.MatchString(collation) {
		return nil, fmt.Errorf("排序规则 %s 不合法", collation)
	}

	quoted := dialect.QuoteIdent(name)
	options := optionsClause(charset, collation)

	switch action {
	case DatabaseCreate:
		if systemDatabases[name] {
			return nil, fmt.Errorf("%s 是内置库，不能创建同名库", name)
		}
		return []string{"CREATE DATABASE " + quoted + options}, nil
	case DatabaseAlter:
		if systemDatabases[name] {
			return nil, fmt.Errorf("内置库 %s 不允许修改", name)
		}
		if charset == "" && collation == "" {
			return nil, fmt.Errorf("字符集与排序规则至少要修改一项")
		}
		return []string{"ALTER DATABASE " + quoted + options}, nil
	case DatabaseDrop:
		if systemDatabases[name] {
			return nil, fmt.Errorf("内置库 %s 不允许删除", name)
		}
		return []string{"DROP DATABASE " + quoted}, nil
	default:
		return nil, fmt.Errorf("未知的库操作：%s", action)
	}
}

// optionsClause 拼出 CHARACTER SET / COLLATE 子句，缺省时不加，沿用服务器默认值。
func optionsClause(charset, collation string) string {
	clause := ""
	if charset != "" {
		clause += " CHARACTER SET " + charset
	}
	if collation != "" {
		clause += " COLLATE " + collation
	}
	return clause
}

func databaseActionLabel(action string) string {
	switch action {
	case DatabaseCreate:
		return "新建库"
	case DatabaseAlter:
		return "修改库"
	case DatabaseDrop:
		return "删除库"
	default:
		return "执行库级操作"
	}
}
