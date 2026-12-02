package safety

import (
	"testing"
	"time"
)

func TestUnlockAndLock(t *testing.T) {
	gate := NewGate(5 * time.Minute)

	if gate.IsUnlocked("c1") {
		t.Fatal("默认应为只读")
	}

	state := gate.Unlock("c1")
	if !state.Unlocked || state.ExpiresAt == 0 {
		t.Errorf("解锁状态不正确：%+v", state)
	}
	if !gate.IsUnlocked("c1") {
		t.Error("解锁后应允许写入")
	}

	gate.Lock("c1")
	if gate.IsUnlocked("c1") {
		t.Error("重新锁定后应拒绝写入")
	}
}

func TestUnlockExpires(t *testing.T) {
	gate := NewGate(10 * time.Millisecond)
	gate.Unlock("c1")

	time.Sleep(25 * time.Millisecond)

	if gate.IsUnlocked("c1") {
		t.Error("过期后应自动回到只读")
	}
	if state := gate.State("c1"); state.Unlocked {
		t.Errorf("过期后状态应为未解锁：%+v", state)
	}
}

func TestUnlockIsPerConnection(t *testing.T) {
	gate := NewGate(time.Minute)
	gate.Unlock("c1")

	if gate.IsUnlocked("c2") {
		t.Error("解锁不应影响其它连接")
	}
}
