package service

import (
	"context"
	"os"
	"testing"

	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
	"nereusdb/internal/platform"
	"nereusdb/internal/store"
)

// fakeDriver 让服务层测试不依赖任何具体驱动包。
type fakeDriver struct{}

func (fakeDriver) Type() domain.DriverType { return domain.DriverType("fake-service") }

func (fakeDriver) Capabilities() domain.Capabilities {
	return domain.DescriptorMySQL.Capabilities
}

func (fakeDriver) Describe() domain.DriverDescriptor {
	descriptor := domain.DescriptorMySQL
	descriptor.Type = domain.DriverType("fake-service")
	descriptor.Label = "Fake"
	return descriptor
}

func (fakeDriver) Open(context.Context, domain.ConnConfig, domain.Secret) (driver.Session, error) {
	return nil, driver.Errorf(driver.CodeConnectFailed, "测试驱动不建连")
}

func TestMain(m *testing.M) {
	driver.Register(fakeDriver{})
	os.Exit(m.Run())
}

func newService() (*ConnectionService, platform.SecretStore) {
	secrets := platform.NewMemorySecrets()
	return NewConnectionService(store.NewMemory(), secrets, nil), secrets
}

// recordingCloser 记录连接服务有没有释放会话。
type recordingCloser struct {
	disconnected string
}

func (r *recordingCloser) Disconnect(connectionID string) error {
	r.disconnected = connectionID
	return nil
}

func validConfig() domain.ConnConfig {
	return domain.ConnConfig{
		Name:   "本地 MySQL",
		Driver: domain.DriverType("fake-service"),
		Fields: map[string]string{
			"host": "127.0.0.1",
			"port": "3306",
			"user": "root",
		},
	}
}

func TestSaveAssignsIdentityAndStoresSecret(t *testing.T) {
	svc, secrets := newService()

	saved, err := svc.Save(validConfig(), "pw-123")
	if err != nil {
		t.Fatalf("保存失败：%v", err)
	}
	if saved.ID == "" {
		t.Error("保存后必须分配 ID")
	}
	if saved.CreatedAt == 0 || saved.UpdatedAt == 0 {
		t.Error("保存后必须写入时间戳")
	}

	password, _ := secrets.Get(saved.ID)
	if password != "pw-123" {
		t.Errorf("密码未写入凭据仓库，实际 %q", password)
	}

	list, err := svc.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != saved.ID {
		t.Errorf("列表结果不符合预期：%+v", list)
	}
}

func TestSaveKeepsPasswordWhenEmpty(t *testing.T) {
	svc, secrets := newService()

	saved, err := svc.Save(validConfig(), "first")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Save(saved, ""); err != nil {
		t.Fatalf("更新失败：%v", err)
	}

	password, _ := secrets.Get(saved.ID)
	if password != "first" {
		t.Errorf("空密码不应覆盖原密码，实际 %q", password)
	}
}

func TestSaveRejectsInvalidConfig(t *testing.T) {
	svc, _ := newService()

	cases := []struct {
		name   string
		mutate func(*domain.ConnConfig)
	}{
		{"名称为空", func(c *domain.ConnConfig) { c.Name = "   " }},
		{"缺少主机", func(c *domain.ConnConfig) { delete(c.Fields, "host") }},
		{"缺少用户名", func(c *domain.ConnConfig) { delete(c.Fields, "user") }},
		{"驱动未注册", func(c *domain.ConnConfig) { c.Driver = domain.DriverMariaDB }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validConfig()
			tc.mutate(&cfg)
			if _, err := svc.Save(cfg, ""); err == nil {
				t.Fatal("预期返回错误，实际通过")
			}
		})
	}
}

func TestDeleteRemovesSecret(t *testing.T) {
	svc, secrets := newService()

	saved, err := svc.Save(validConfig(), "pw")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(saved.ID); err != nil {
		t.Fatalf("删除失败：%v", err)
	}

	if password, _ := secrets.Get(saved.ID); password != "" {
		t.Errorf("删除连接后凭据应被清除，实际 %q", password)
	}
	if list, _ := svc.List(); len(list) != 0 {
		t.Errorf("删除后列表应为空，实际 %d 条", len(list))
	}
}

func TestTestReportsFailureWithoutPanicking(t *testing.T) {
	svc, _ := newService()

	result, err := svc.Test(validConfig(), "")
	if err != nil {
		t.Fatalf("测试连接不应返回错误，应放在结果里：%v", err)
	}
	if result.OK {
		t.Error("测试驱动必然失败，OK 应为 false")
	}
	if result.Message == "" {
		t.Error("失败时必须给出原因")
	}
}

func TestDeleteReleasesSession(t *testing.T) {
	closer := &recordingCloser{}
	svc := NewConnectionService(store.NewMemory(), platform.NewMemorySecrets(), closer)

	saved, err := svc.Save(validConfig(), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(saved.ID); err != nil {
		t.Fatal(err)
	}
	if closer.disconnected != saved.ID {
		t.Errorf("删除连接应释放会话，实际记录 %q", closer.disconnected)
	}
}
