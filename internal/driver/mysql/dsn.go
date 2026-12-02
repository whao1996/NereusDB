package mysql

import (
	"fmt"
	"net"
	"strconv"
	"time"

	mysqldrv "github.com/go-sql-driver/mysql"

	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
)

const defaultPort = 3306

// buildDSN 把声明层字段翻译成 go-sql-driver 的连接串。
// 不拼接字符串，用驱动自带的 Config 结构，避免用户名或库名里的特殊字符破坏格式。
func buildDSN(cfg domain.ConnConfig, secret domain.Secret) (string, error) {
	host := cfg.Field("host")
	if host == "" {
		return "", driver.Errorf(driver.CodeInvalidConfig, "主机不能为空")
	}

	port := defaultPort
	if raw := cfg.Field("port"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 65535 {
			return "", driver.Errorf(driver.CodeInvalidConfig, "端口必须是 1 到 65535 之间的整数，当前值 %q", raw)
		}
		port = parsed
	}

	user := cfg.Field("user")
	if user == "" {
		return "", driver.Errorf(driver.CodeInvalidConfig, "用户名不能为空")
	}

	c := mysqldrv.NewConfig()
	c.User = user
	c.Passwd = secret.Password
	c.Net = "tcp"
	c.Addr = net.JoinHostPort(host, strconv.Itoa(port))
	c.DBName = cfg.Field("database")
	c.ParseTime = true
	// 返回匹配行数而不是变更行数，编辑冲突检测依赖这个语义。
	c.ClientFoundRows = true
	c.Loc = time.UTC
	c.Timeout = 8 * time.Second
	c.Params = map[string]string{"charset": "utf8mb4"}

	switch mode := cfg.Field("tls"); mode {
	case "", "preferred":
		c.TLSConfig = "preferred"
	case "disabled":
		c.TLSConfig = "false"
	case "required":
		c.TLSConfig = "true"
	case "skip-verify":
		c.TLSConfig = "skip-verify"
	default:
		return "", driver.Errorf(driver.CodeInvalidConfig, "未知的 TLS 模式 %q", mode)
	}

	return c.FormatDSN(), nil
}

// describeTarget 用于错误提示，不含密码。
func describeTarget(cfg domain.ConnConfig) string {
	host := cfg.Field("host")
	port := cfg.Field("port")
	if port == "" {
		port = strconv.Itoa(defaultPort)
	}
	if host == "" {
		return " mysql"
	}
	return fmt.Sprintf("%s:%s", host, port)
}
