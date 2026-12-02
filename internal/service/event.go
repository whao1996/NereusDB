package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"nereusdb/internal/design"
	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
	"nereusdb/internal/meta"
	"nereusdb/internal/safety"
	"nereusdb/internal/store"
)

// EventService 提供定时事件的读取、SQL 预览与保存。
// 事件不单独执行，只有按定义重建（ALTER EVENT）一个写路径。
type EventService struct {
	repo     store.Repository
	sessions *meta.Service
	gate     *safety.Gate
}

// NewEventService 创建事件服务。
func NewEventService(repo store.Repository, sessions *meta.Service, gate *safety.Gate) *EventService {
	return &EventService{repo: repo, sessions: sessions, gate: gate}
}

// Get 读取事件的结构化定义。
func (s *EventService) Get(connectionID, database, name string) (*domain.EventDesign, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("事件名不能为空")
	}
	session, err := s.sessions.Session(context.Background(), connectionID)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	design, err := session.Meta().EventDesign(ctx, database, name)
	if err != nil {
		return nil, err
	}
	return &design, nil
}

// Preview 只生成 ALTER EVENT，不执行，供「SQL 预览」标签页展示。
func (s *EventService) Preview(req design.EventRequest, connectionID, database string) (string, error) {
	cfg, err := s.repo.Get(connectionID)
	if err != nil {
		return "", err
	}
	return design.BuildAlterEvent(req, database, dialectFor(cfg))
}

// Apply 生成 ALTER EVENT 并执行，返回实际执行的语句。
func (s *EventService) Apply(req design.EventRequest, connectionID, database string) (string, error) {
	cfg, err := s.repo.Get(connectionID)
	if err != nil {
		return "", err
	}
	unlocked := s.gate != nil && s.gate.IsUnlocked(connectionID)
	if cfg.ReadOnly && !unlocked {
		return "", fmt.Errorf("只读连接不允许执行 DDL，请先临时解锁")
	}

	statement, err := design.BuildAlterEvent(req, database, dialectFor(cfg))
	if err != nil {
		return "", err
	}

	session, err := s.sessions.Session(context.Background(), connectionID)
	if err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if _, err := session.Exec(ctx, driver.Request{
		Database:     database,
		SQL:          statement,
		WriteAllowed: true,
	}); err != nil {
		return statement, err
	}

	// 事件状态与计划都变了，清掉对象树缓存，下次展开重新读。
	_ = s.sessions.Refresh(connectionID)
	return statement, nil
}
