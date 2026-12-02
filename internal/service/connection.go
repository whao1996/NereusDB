package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
	"nereusdb/internal/platform"
	"nereusdb/internal/store"
)

// TestResult 是一次连接测试的结果。
type TestResult struct {
	OK        bool   `json:"ok"`
	Message   string `json:"message"`
	ElapsedMS int64  `json:"elapsedMs"`
}

// SessionCloser 让连接服务在配置变更后释放旧会话。
type SessionCloser interface {
	Disconnect(connectionID string) error
}

// ConnectionService 管理连接的增删改查与连通性测试。
type ConnectionService struct {
	repo     store.Repository
	secrets  platform.SecretStore
	sessions SessionCloser
}

// NewConnectionService 创建连接服务。
func NewConnectionService(repo store.Repository, secrets platform.SecretStore, sessions SessionCloser) *ConnectionService {
	return &ConnectionService{repo: repo, secrets: secrets, sessions: sessions}
}

// List 返回已保存的连接，最近更新的在前。
func (s *ConnectionService) List() ([]domain.ConnConfig, error) {
	return s.repo.List()
}

// Save 新建或更新一条连接。密码为空时保留原密码。
func (s *ConnectionService) Save(cfg domain.ConnConfig, password string) (domain.ConnConfig, error) {
	cfg.Name = strings.TrimSpace(cfg.Name)
	if cfg.Name == "" {
		return domain.ConnConfig{}, fmt.Errorf("连接名称不能为空")
	}

	desc, err := describeDriver(cfg.Driver)
	if err != nil {
		return domain.ConnConfig{}, err
	}
	if err := validateFields(desc, cfg); err != nil {
		return domain.ConnConfig{}, err
	}

	now := time.Now().UnixMilli()
	isUpdate := cfg.ID != ""
	if cfg.ID == "" {
		cfg.ID = platform.NewID()
		cfg.CreatedAt = now
	} else if existing, err := s.repo.Get(cfg.ID); err == nil {
		cfg.CreatedAt = existing.CreatedAt
	}

	if cfg.Fields == nil {
		cfg.Fields = map[string]string{}
	}
	cfg.UpdatedAt = now

	if err := s.repo.Save(cfg); err != nil {
		return domain.ConnConfig{}, err
	}
	if password != "" {
		if err := s.secrets.Set(cfg.ID, password); err != nil {
			return domain.ConnConfig{}, fmt.Errorf("凭据保存失败：%w", err)
		}
	}
	if isUpdate {
		s.disconnect(cfg.ID)
	}
	return cfg, nil
}

// Delete 删除连接、凭据与残留会话。
func (s *ConnectionService) Delete(id string) error {
	s.disconnect(id)
	if err := s.repo.Delete(id); err != nil {
		return err
	}
	return s.secrets.Delete(id)
}

// disconnect 释放会话失败不阻断主流程，下一次访问会重新建连。
func (s *ConnectionService) disconnect(connectionID string) {
	if s.sessions == nil {
		return
	}
	_ = s.sessions.Disconnect(connectionID)
}

// Test 用给定参数真实建连一次，不写入任何状态。
func (s *ConnectionService) Test(cfg domain.ConnConfig, password string) (TestResult, error) {
	d, err := driver.Get(cfg.Driver)
	if err != nil {
		return TestResult{}, err
	}
	if password == "" && cfg.ID != "" {
		password, _ = s.secrets.Get(cfg.ID)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	started := time.Now()
	session, err := d.Open(ctx, cfg, domain.Secret{Password: password})
	elapsed := time.Since(started).Milliseconds()
	if err != nil {
		return TestResult{
			OK:        false,
			Message:   err.Error(),
			ElapsedMS: elapsed,
		}, nil
	}
	defer func() { _ = session.Close() }()

	return TestResult{
		OK:        true,
		Message:   fmt.Sprintf("%s 连接成功", d.Describe().Label),
		ElapsedMS: elapsed,
	}, nil
}

func describeDriver(t domain.DriverType) (domain.DriverDescriptor, error) {
	d, err := driver.Get(t)
	if err != nil {
		return domain.DriverDescriptor{}, err
	}
	return d.Describe(), nil
}

func validateFields(desc domain.DriverDescriptor, cfg domain.ConnConfig) error {
	for _, field := range desc.Fields {
		if field.Required && strings.TrimSpace(cfg.Field(field.Key)) == "" {
			return fmt.Errorf("%s不能为空", field.Label)
		}
	}
	return nil
}
