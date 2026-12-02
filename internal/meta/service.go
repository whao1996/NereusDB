// Package meta 负责对象树与会话生命周期。
//
// 会话按连接懒加载并复用，空闲超时后关闭；元数据按层级缓存，
// 写操作或手动刷新时失效。这一层不实现任何数据库语义，全部委托给驱动。
package meta

import (
	"context"
	"sync"
	"time"

	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
	"nereusdb/internal/platform"
	"nereusdb/internal/store"
)

const (
	openTimeout = 12 * time.Second
	callTimeout = 10 * time.Second
	idleTimeout = 5 * time.Minute
	nodeTTL     = 60 * time.Second
	columnTTL   = 5 * time.Minute
)

type sessionEntry struct {
	session  driver.Session
	lastUsed time.Time
}

type nodeCache struct {
	connID  string
	nodes   []domain.Node
	expires time.Time
}

type columnCache struct {
	connID  string
	columns []domain.Column
	expires time.Time
}

// Service 管理所有连接上的会话与元数据缓存。
type Service struct {
	repo    store.Repository
	secrets platform.SecretStore

	mu       sync.Mutex
	sessions map[string]*sessionEntry
	nodes    map[string]nodeCache
	columns  map[string]columnCache
}

// New 创建元数据服务。
func New(repo store.Repository, secrets platform.SecretStore) *Service {
	return &Service{
		repo:     repo,
		secrets:  secrets,
		sessions: map[string]*sessionEntry{},
		nodes:    map[string]nodeCache{},
		columns:  map[string]columnCache{},
	}
}

// Databases 返回连接下的库列表。
func (s *Service) Databases(ctx context.Context, connectionID string) ([]domain.Node, error) {
	key := "databases:" + connectionID
	if nodes, ok := s.cachedNodes(key); ok {
		return nodes, nil
	}

	session, err := s.session(ctx, connectionID)
	if err != nil {
		return nil, err
	}

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	nodes, err := session.Meta().Databases(callCtx)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	s.nodes[key] = nodeCache{connID: connectionID, nodes: nodes, expires: time.Now().Add(nodeTTL)}
	s.mu.Unlock()
	return nodes, nil
}

// Objects 返回某个库下的表与视图。
func (s *Service) Objects(ctx context.Context, connectionID, database string) ([]domain.Node, error) {
	key := "objects:" + connectionID + "|" + database
	if nodes, ok := s.cachedNodes(key); ok {
		return nodes, nil
	}

	session, err := s.session(ctx, connectionID)
	if err != nil {
		return nil, err
	}

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	nodes, err := session.Meta().Objects(callCtx, database, "")
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	s.nodes[key] = nodeCache{connID: connectionID, nodes: nodes, expires: time.Now().Add(nodeTTL)}
	s.mu.Unlock()
	return nodes, nil
}

// Columns 返回一张表或视图的列。
func (s *Service) Columns(ctx context.Context, connectionID, database, table string) ([]domain.Column, error) {
	key := "columns:" + connectionID + "|" + database + "|" + table
	if columns, ok := s.cachedColumns(key); ok {
		return columns, nil
	}

	session, err := s.session(ctx, connectionID)
	if err != nil {
		return nil, err
	}

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	columns, err := session.Meta().Columns(callCtx, domain.TableRef{Database: database, Table: table})
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	s.columns[key] = columnCache{connID: connectionID, columns: columns, expires: time.Now().Add(columnTTL)}
	s.mu.Unlock()
	return columns, nil
}

// Indexes 返回一张表的索引。
func (s *Service) Indexes(ctx context.Context, connectionID, database, table string) ([]domain.Index, error) {
	session, err := s.session(ctx, connectionID)
	if err != nil {
		return nil, err
	}

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return session.Meta().Indexes(callCtx, domain.TableRef{Database: database, Table: table})
}

// ForeignKeys 返回一张表的外键约束。
func (s *Service) ForeignKeys(ctx context.Context, connectionID, database, table string) ([]domain.ForeignKey, error) {
	session, err := s.session(ctx, connectionID)
	if err != nil {
		return nil, err
	}

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return session.Meta().ForeignKeys(callCtx, domain.TableRef{Database: database, Table: table})
}

// Triggers 返回一张表的触发器。
func (s *Service) Triggers(ctx context.Context, connectionID, database, table string) ([]domain.Trigger, error) {
	session, err := s.session(ctx, connectionID)
	if err != nil {
		return nil, err
	}

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return session.Meta().Triggers(callCtx, domain.TableRef{Database: database, Table: table})
}

// Checks 返回一张表的检查约束。
func (s *Service) Checks(ctx context.Context, connectionID, database, table string) ([]domain.CheckConstraint, error) {
	session, err := s.session(ctx, connectionID)
	if err != nil {
		return nil, err
	}

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return session.Meta().Checks(callCtx, domain.TableRef{Database: database, Table: table})
}

// TableOptions 返回一张表的表级选项。
func (s *Service) TableOptions(ctx context.Context, connectionID, database, table string) (domain.TableOptions, error) {
	session, err := s.session(ctx, connectionID)
	if err != nil {
		return domain.TableOptions{}, err
	}

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return session.Meta().TableOptions(callCtx, domain.TableRef{Database: database, Table: table})
}

// DDL 返回建表或建视图语句。
func (s *Service) DDL(ctx context.Context, connectionID, database, table string) (string, error) {
	session, err := s.session(ctx, connectionID)
	if err != nil {
		return "", err
	}

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return session.Meta().DDL(callCtx, domain.TableRef{Database: database, Table: table})
}

// ObjectDefinition 返回存储过程、函数、触发器或事件的完整定义语句。
func (s *Service) ObjectDefinition(ctx context.Context, connectionID, database, kind, name string) (string, error) {
	session, err := s.session(ctx, connectionID)
	if err != nil {
		return "", err
	}

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return session.Meta().ObjectDefinition(callCtx, database, kind, name)
}

// Refresh 关闭会话并清空该连接的缓存，下次访问重新建连。
func (s *Service) Refresh(connectionID string) error {
	s.mu.Lock()
	entry := s.sessions[connectionID]
	delete(s.sessions, connectionID)
	for key, cached := range s.nodes {
		if cached.connID == connectionID {
			delete(s.nodes, key)
		}
	}
	for key, cached := range s.columns {
		if cached.connID == connectionID {
			delete(s.columns, key)
		}
	}
	s.mu.Unlock()

	if entry != nil {
		return entry.session.Close()
	}
	return nil
}

// Disconnect 关闭某条连接的会话。
func (s *Service) Disconnect(connectionID string) error {
	return s.Refresh(connectionID)
}

// Close 关闭全部会话，应用退出时调用。
func (s *Service) Close() error {
	s.mu.Lock()
	entries := make([]*sessionEntry, 0, len(s.sessions))
	for id, entry := range s.sessions {
		entries = append(entries, entry)
		delete(s.sessions, id)
	}
	s.mu.Unlock()

	var firstErr error
	for _, entry := range entries {
		if err := entry.session.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// Session 返回连接上可复用的会话，供查询执行复用。
// 调用方不得关闭它，生命周期由本服务管理。
func (s *Service) Session(ctx context.Context, connectionID string) (driver.Session, error) {
	return s.session(ctx, connectionID)
}

func (s *Service) session(ctx context.Context, connectionID string) (driver.Session, error) {
	s.mu.Lock()
	if entry, ok := s.sessions[connectionID]; ok && time.Since(entry.lastUsed) < idleTimeout {
		entry.lastUsed = time.Now()
		s.mu.Unlock()
		return entry.session, nil
	}
	s.mu.Unlock()

	cfg, err := s.repo.Get(connectionID)
	if err != nil {
		return nil, err
	}
	d, err := driver.Get(cfg.Driver)
	if err != nil {
		return nil, err
	}
	password, err := s.secrets.Get(connectionID)
	if err != nil {
		return nil, err
	}

	openCtx, cancel := context.WithTimeout(ctx, openTimeout)
	defer cancel()
	session, err := d.Open(openCtx, cfg, domain.Secret{Password: password})
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	// 并发打开时保留先到的那条，后到的关掉，避免会话泄漏。
	if existing, ok := s.sessions[connectionID]; ok {
		existing.lastUsed = time.Now()
		s.mu.Unlock()
		_ = session.Close()
		return existing.session, nil
	}
	s.sessions[connectionID] = &sessionEntry{session: session, lastUsed: time.Now()}
	s.mu.Unlock()
	return session, nil
}

func (s *Service) cachedNodes(key string) ([]domain.Node, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.nodes[key]
	if !ok || time.Now().After(entry.expires) {
		delete(s.nodes, key)
		return nil, false
	}
	return entry.nodes, true
}

func (s *Service) cachedColumns(key string) ([]domain.Column, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.columns[key]
	if !ok || time.Now().After(entry.expires) {
		delete(s.columns, key)
		return nil, false
	}
	return entry.columns, true
}
