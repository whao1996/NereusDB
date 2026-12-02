package service

import (
	"nereusdb/internal/safety"
	"nereusdb/internal/store"
)

// SafetyService 管理只读连接的临时解锁。
type SafetyService struct {
	repo store.Repository
	gate *safety.Gate
}

// NewSafetyService 创建解锁服务。
func NewSafetyService(repo store.Repository, gate *safety.Gate) *SafetyService {
	return &SafetyService{repo: repo, gate: gate}
}

// Unlock 临时解锁某条只读连接，有效期由闸门决定。
func (s *SafetyService) Unlock(connectionID string) (*safety.State, error) {
	if _, err := s.repo.Get(connectionID); err != nil {
		return nil, err
	}
	state := s.gate.Unlock(connectionID)
	return &state, nil
}

// Lock 立即恢复只读。
func (s *SafetyService) Lock(connectionID string) error {
	s.gate.Lock(connectionID)
	return nil
}

// State 返回当前解锁状态，供界面显示倒计时。
func (s *SafetyService) State(connectionID string) (*safety.State, error) {
	state := s.gate.State(connectionID)
	return &state, nil
}
