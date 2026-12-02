// Package platform 提供与宿主环境相关的最小能力：平台信息、标识生成、凭据存取。
//
// 这里不做业务，也不依赖任何其他 internal 包。
package platform

import (
	"crypto/rand"
	"encoding/hex"
	"runtime"
)

// Info 是应用自身的运行环境信息，供关于页与状态栏使用。
type Info struct {
	Version   string `json:"version"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	GoVersion string `json:"goVersion"`
}

// Describe 汇总当前进程的运行环境。
func Describe(version string) Info {
	return Info{
		Version:   version,
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		GoVersion: runtime.Version(),
	}
}

// NewID 生成 24 位十六进制标识，用于连接与执行会话。
func NewID() string {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		panic("platform: entropy source unavailable: " + err.Error())
	}
	return hex.EncodeToString(buf)
}
