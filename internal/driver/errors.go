package driver

import "fmt"

// 错误码供前端按 code 分支处理，不依赖错误文案。
const (
	CodeDriverNotFound = "driver_not_found"
	CodeInvalidConfig  = "invalid_config"
	CodeConnectFailed  = "connect_failed"
	CodeQueryFailed    = "query_failed"
	CodeNotImplemented = "not_implemented"
	CodeCancelled      = "cancelled"
)

// Error 是驱动层统一的错误类型。
// Wails 会把 Error() 的文本传给前端，code 用于 UI 分支。
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

// Errorf 构造一个带错误码的驱动错误。
func Errorf(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// ErrorCode 提取错误码，非驱动错误返回空串。
func ErrorCode(err error) string {
	if e, ok := err.(*Error); ok {
		return e.Code
	}
	return ""
}
