// Package service 是暴露给前端的唯一门面。
//
// 这一层只做参数校验、编排调用与错误转译，不含数据库语义。
// 它是唯一允许 import wails 的包，由 internal/arch 断言。
package service

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
	"nereusdb/internal/platform"
)

// AppInfo 是前端启动时读取的元信息。
type AppInfo struct {
	platform.Info
	// Secrets 取值 keychain / memory / unavailable，前端据此提示密码能否保存。
	Secrets string                    `json:"secrets"`
	Drivers []domain.DriverDescriptor `json:"drivers"`
}

// AppService 提供应用级信息与健康检查。
type AppService struct {
	version   string
	secrets   string
	closeOnce func() error
}

// NewAppService 创建应用服务。closeOnce 在应用退出时执行，用于释放会话与本地库。
func NewAppService(version, secretsBackend string, closeOnce func() error) *AppService {
	return &AppService{version: version, secrets: secretsBackend, closeOnce: closeOnce}
}

// Info 返回版本、平台、凭据后端与已注册驱动。
// 前端据此渲染驱动选择器，不硬编码任何数据库名称。
func (s *AppService) Info() AppInfo {
	return AppInfo{
		Info:    platform.Describe(s.version),
		Secrets: s.secrets,
		Drivers: driver.Descriptors(),
	}
}

// Ping 用于确认绑定链路可用，前端启动时调用一次。
func (s *AppService) Ping() string { return "ok" }

// SaveText 弹保存对话框把文本写入磁盘，用于把当前查询导出成 .sql 文件。
// 用户取消时返回空路径，不算错误。
func (s *AppService) SaveText(defaultName, content string) (string, error) {
	app := application.Get()
	if app == nil {
		return "", fmt.Errorf("应用未就绪，无法弹出保存对话框")
	}
	name := strings.TrimSpace(defaultName)
	if name == "" {
		name = "query.sql"
	}
	if !strings.HasSuffix(strings.ToLower(name), ".sql") {
		name += ".sql"
	}
	// 文件名里可能带查询标题的非法字符，统一替换成下划线。
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, name)

	path, err := app.Dialog.SaveFile().
		SetFilename(filepath.Base(name)).
		AddFilter("SQL 文件", "*.sql").
		AddFilter("所有文件", "*").
		PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("选择保存路径失败：%w", err)
	}
	if path == "" {
		return "", nil
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", fmt.Errorf("写入文件失败：%w", err)
	}
	return path, nil
}

// ServiceShutdown 由 Wails 在应用退出时调用。
func (s *AppService) ServiceShutdown() error {
	if s.closeOnce == nil {
		return nil
	}
	return s.closeOnce()
}
