// Package safety 管理只读连接的临时写权限。
//
// 只读是连接级策略，不是全局设置：解锁只对单条连接生效，且带过期时间，
// 过期后自动回到只读，避免用户忘记重新锁定。
package safety

import (
	"sync"
	"time"
)

// State 是某条连接的当前解锁状态。
type State struct {
	Unlocked bool  `json:"unlocked"`
	// ExpiresAt 是解锁到期的 Unix 毫秒时间戳，未解锁时为 0。
	ExpiresAt int64 `json:"expiresAt"`
	// TTLSeconds 是解锁时长，界面据此显示倒计时。
	TTLSeconds int `json:"ttlSeconds"`
}

// Gate 记录哪些连接当前被临时解锁。
type Gate struct {
	ttl time.Duration

	mu       sync.Mutex
	unlocked map[string]time.Time
	now      func() time.Time
}

// NewGate 创建解锁闸门，ttl 为解锁有效期。
func NewGate(ttl time.Duration) *Gate {
	return &Gate{
		ttl:      ttl,
		unlocked: map[string]time.Time{},
		now:      time.Now,
	}
}

// Unlock 解锁某条连接，返回新的状态。
func (g *Gate) Unlock(connectionID string) State {
	g.mu.Lock()
	defer g.mu.Unlock()
	expires := g.now().Add(g.ttl)
	g.unlocked[connectionID] = expires
	return State{Unlocked: true, ExpiresAt: expires.UnixMilli(), TTLSeconds: int(g.ttl.Seconds())}
}

// Lock 立即恢复只读。
func (g *Gate) Lock(connectionID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.unlocked, connectionID)
}

// IsUnlocked 判断当前是否处于解锁有效期。
func (g *Gate) IsUnlocked(connectionID string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()

	expires, ok := g.unlocked[connectionID]
	if !ok {
		return false
	}
	if g.now().After(expires) {
		delete(g.unlocked, connectionID)
		return false
	}
	return true
}

// State 返回当前状态，已过期则返回未解锁。
func (g *Gate) State(connectionID string) State {
	g.mu.Lock()
	defer g.mu.Unlock()

	expires, ok := g.unlocked[connectionID]
	if !ok || g.now().After(expires) {
		delete(g.unlocked, connectionID)
		return State{TTLSeconds: int(g.ttl.Seconds())}
	}
	return State{Unlocked: true, ExpiresAt: expires.UnixMilli(), TTLSeconds: int(g.ttl.Seconds())}
}
