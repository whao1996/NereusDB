package mysql

import (
	"strings"
	"testing"

	mysqldrv "github.com/go-sql-driver/mysql"

	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
)

func baseConfig() domain.ConnConfig {
	return domain.ConnConfig{
		Driver: domain.DriverMySQL,
		Fields: map[string]string{
			"host":     "127.0.0.1",
			"port":     "3307",
			"user":     "app",
			"database": "shop",
			"tls":      "required",
		},
	}
}

func TestBuildDSNTranslatesFields(t *testing.T) {
	dsn, err := buildDSN(baseConfig(), domain.Secret{Password: "s3cret"})
	if err != nil {
		t.Fatalf("构建 DSN 失败：%v", err)
	}

	parsed, err := mysqldrv.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("生成结果不是合法 DSN：%v", err)
	}
	if parsed.User != "app" || parsed.Passwd != "s3cret" {
		t.Errorf("凭据未正确写入：user=%q passwd=%q", parsed.User, parsed.Passwd)
	}
	if parsed.Addr != "127.0.0.1:3307" {
		t.Errorf("地址错误：%q", parsed.Addr)
	}
	if parsed.DBName != "shop" {
		t.Errorf("默认库错误：%q", parsed.DBName)
	}
	if parsed.TLSConfig != "true" {
		t.Errorf("TLS 映射错误：%q", parsed.TLSConfig)
	}
	if !parsed.ParseTime {
		t.Error("ParseTime 必须为 true，否则时间列会退化成字符串")
	}
	// charset 是驱动的专用参数，ParseDSN 不会回填到 Config.Params，只能校验原文。
	if !strings.Contains(dsn, "charset=utf8mb4") {
		t.Errorf("DSN 缺少 utf8mb4 字符集：%s", dsn)
	}
}

func TestBuildDSNDefaultsPort(t *testing.T) {
	cfg := baseConfig()
	delete(cfg.Fields, "port")

	dsn, err := buildDSN(cfg, domain.Secret{})
	if err != nil {
		t.Fatalf("构建 DSN 失败：%v", err)
	}
	parsed, err := mysqldrv.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Addr != "127.0.0.1:3306" {
		t.Errorf("默认端口应为 3306，实际 %q", parsed.Addr)
	}
}

func TestBuildDSNRejectsInvalidInput(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*domain.ConnConfig)
	}{
		{"缺少主机", func(c *domain.ConnConfig) { delete(c.Fields, "host") }},
		{"端口越界", func(c *domain.ConnConfig) { c.Fields["port"] = "70000" }},
		{"端口非数字", func(c *domain.ConnConfig) { c.Fields["port"] = "abc" }},
		{"缺少用户名", func(c *domain.ConnConfig) { delete(c.Fields, "user") }},
		{"未知 TLS", func(c *domain.ConnConfig) { c.Fields["tls"] = "sometimes" }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := baseConfig()
			tc.mutate(&cfg)
			_, err := buildDSN(cfg, domain.Secret{})
			if err == nil {
				t.Fatal("预期返回错误，实际通过")
			}
			if code := driver.ErrorCode(err); code != driver.CodeInvalidConfig {
				t.Errorf("错误码应为 %s，实际 %q", driver.CodeInvalidConfig, code)
			}
		})
	}
}
