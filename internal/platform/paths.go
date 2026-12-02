package platform

import (
	"fmt"
	"os"
	"path/filepath"
)

// DataDir 返回应用数据目录，不存在时创建。
// macOS 在 ~/Library/Application Support，Windows 在 %AppData%，Linux 在 XDG 配置目录。
func DataDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("无法定位用户配置目录：%w", err)
	}
	dir := filepath.Join(base, "NereusDB")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("创建数据目录 %s 失败：%w", dir, err)
	}
	return dir, nil
}
