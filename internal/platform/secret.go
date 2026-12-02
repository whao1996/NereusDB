package platform

import "sync"

// SecretStore 保管连接密码。
//
// M0 只有内存实现；M1 换成系统钥匙串，接口不变。
// 明确约束：不提供明文落盘实现，也不提供固定密钥加密后同目录存放的实现。
type SecretStore interface {
	Set(connectionID, password string) error
	Get(connectionID string) (string, error)
	Delete(connectionID string) error
	// Backend 返回 "keychain" | "memory" | "unavailable"，前端据此提示用户。
	Backend() string
}

// MemorySecrets 把密码留在进程内存里，进程退出即丢。
type MemorySecrets struct {
	mu      sync.RWMutex
	entries map[string]string
}

// NewMemorySecrets 创建一个内存凭据仓库。
func NewMemorySecrets() *MemorySecrets {
	return &MemorySecrets{entries: map[string]string{}}
}

func (m *MemorySecrets) Set(connectionID, password string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries[connectionID] = password
	return nil
}

func (m *MemorySecrets) Get(connectionID string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.entries[connectionID], nil
}

func (m *MemorySecrets) Delete(connectionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.entries, connectionID)
	return nil
}

func (m *MemorySecrets) Backend() string { return "memory" }
