package platform

import (
	"errors"
	"fmt"

	"github.com/zalando/go-keyring"
)

const keyringService = "NereusDB"

// KeyringSecrets 把密码存进操作系统凭证库。
//
// 明确约束：不存在明文落盘兜底，也不存在「用固定密钥加密后放在同目录」的伪加密。
// 钥匙串不可用时，Save 直接报错，让用户选择不保存密码。
type KeyringSecrets struct {
	backend string
}

// NewKeyringSecrets 探测一次钥匙串可用性，结果缓存在实例上。
func NewKeyringSecrets() *KeyringSecrets {
	k := &KeyringSecrets{backend: "keychain"}
	if _, err := keyring.Get(keyringService, "__probe__"); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		k.backend = "unavailable"
	}
	return k
}

func (k *KeyringSecrets) Backend() string { return k.backend }

func (k *KeyringSecrets) Set(connectionID, password string) error {
	if k.backend == "unavailable" {
		return fmt.Errorf("系统钥匙串不可用，无法保存密码")
	}
	if err := keyring.Set(keyringService, connectionID, password); err != nil {
		return fmt.Errorf("写入系统钥匙串失败：%w", err)
	}
	return nil
}

func (k *KeyringSecrets) Get(connectionID string) (string, error) {
	if k.backend == "unavailable" {
		return "", nil
	}
	value, err := keyring.Get(keyringService, connectionID)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("读取系统钥匙串失败：%w", err)
	}
	return value, nil
}

func (k *KeyringSecrets) Delete(connectionID string) error {
	if k.backend == "unavailable" {
		return nil
	}
	if err := keyring.Delete(keyringService, connectionID); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return fmt.Errorf("删除钥匙串条目失败：%w", err)
	}
	return nil
}
