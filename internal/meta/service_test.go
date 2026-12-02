package meta

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"

	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
	"nereusdb/internal/platform"
	"nereusdb/internal/store"
)

type fakeDriver struct {
	opens     int32
	closes    int32
	databases int32
	objects   int32
	columns   int32
	// extraProcs 模拟外部新建的存储过程，Objects 会多返回对应数量的节点。
	extraProcs int32
}

func (f *fakeDriver) Type() domain.DriverType { return domain.DriverType("fake") }

func (f *fakeDriver) Capabilities() domain.Capabilities { return domain.Capabilities{} }

func (f *fakeDriver) Describe() domain.DriverDescriptor {
	return domain.DriverDescriptor{Type: domain.DriverType("fake"), Label: "Fake", Order: 1}
}

func (f *fakeDriver) Open(context.Context, domain.ConnConfig, domain.Secret) (driver.Session, error) {
	atomic.AddInt32(&f.opens, 1)
	return &fakeSession{driver: f}, nil
}

type fakeSession struct {
	driver *fakeDriver
}

func (s *fakeSession) Ping(context.Context) error { return nil }

func (s *fakeSession) Query(context.Context, driver.Request) (*domain.ResultSet, error) {
	return nil, driver.Errorf(driver.CodeNotImplemented, "not implemented")
}

func (s *fakeSession) Exec(context.Context, driver.Request) (int64, error) {
	return 0, driver.Errorf(driver.CodeNotImplemented, "not implemented")
}

func (s *fakeSession) Begin(context.Context, driver.TxOptions) (driver.Tx, error) {
	return nil, driver.Errorf(driver.CodeNotImplemented, "事务未实现")
}

func (s *fakeSession) Stream(context.Context, driver.Request, func([]domain.ColumnMeta) error, func([]domain.Cell) error) (int64, error) {
	return 0, nil
}

func (s *fakeSession) Dump(context.Context, driver.Request, func([]driver.DumpColumn) error, func([]any) error) (int64, error) {
	return 0, nil
}

func (s *fakeSession) Cancel(context.Context, string) error {
	return driver.Errorf(driver.CodeNotImplemented, "not implemented")
}

func (s *fakeSession) Meta() driver.Metadata { return &fakeMetadata{driver: s.driver} }

func (s *fakeSession) Close() error {
	atomic.AddInt32(&s.driver.closes, 1)
	return nil
}

type fakeMetadata struct {
	driver *fakeDriver
}

func (m *fakeMetadata) Databases(context.Context) ([]domain.Node, error) {
	atomic.AddInt32(&m.driver.databases, 1)
	return []domain.Node{{Kind: domain.NodeDatabase, Name: "shop", HasChildren: true}}, nil
}

func (m *fakeMetadata) Objects(context.Context, string, string) ([]domain.Node, error) {
	atomic.AddInt32(&m.driver.objects, 1)
	nodes := []domain.Node{{Kind: domain.NodeTable, Name: "orders", HasChildren: true}}
	for i := 0; i < int(atomic.LoadInt32(&m.driver.extraProcs)); i++ {
		nodes = append(nodes, domain.Node{
			Kind: domain.NodeProcedure,
			Name: fmt.Sprintf("sp_extra_%d", i+1),
		})
	}
	return nodes, nil
}

func (m *fakeMetadata) Columns(context.Context, domain.TableRef) ([]domain.Column, error) {
	atomic.AddInt32(&m.driver.columns, 1)
	return []domain.Column{{Name: "id", DataType: "bigint"}}, nil
}

func (m *fakeMetadata) Indexes(context.Context, domain.TableRef) ([]domain.Index, error) {
	return nil, nil
}

func (m *fakeMetadata) ForeignKeys(context.Context, domain.TableRef) ([]domain.ForeignKey, error) {
	return nil, nil
}

func (m *fakeMetadata) Triggers(context.Context, domain.TableRef) ([]domain.Trigger, error) {
	return nil, nil
}

func (m *fakeMetadata) Checks(context.Context, domain.TableRef) ([]domain.CheckConstraint, error) {
	return nil, nil
}

func (m *fakeMetadata) TableOptions(context.Context, domain.TableRef) (domain.TableOptions, error) {
	return domain.TableOptions{Engine: "InnoDB"}, nil
}

func (m *fakeMetadata) TableOptionCatalog(context.Context) (domain.TableOptionCatalog, error) {
	return domain.TableOptionCatalog{}, nil
}

func (m *fakeMetadata) DatabaseOptions(context.Context, string) (domain.DatabaseOptions, error) {
	return domain.DatabaseOptions{Name: "shop", Charset: "utf8mb4", Collation: "utf8mb4_general_ci"}, nil
}

func (m *fakeMetadata) DDL(context.Context, domain.TableRef) (string, error) {
	return "CREATE TABLE orders (id bigint)", nil
}

func (m *fakeMetadata) ObjectDefinition(context.Context, string, string, string) (string, error) {
	return "CREATE PROCEDURE demo() BEGIN END", nil
}

func (m *fakeMetadata) EventDesign(context.Context, string, string) (domain.EventDesign, error) {
	return domain.EventDesign{Name: "ev_demo", EventType: "RECURRING"}, nil
}

var fake *fakeDriver

func TestMain(m *testing.M) {
	fake = &fakeDriver{}
	driver.Register(fake)
	os.Exit(m.Run())
}

func newFixture(t *testing.T) *Service {
	t.Helper()
	repo := store.NewMemory()
	cfg := domain.ConnConfig{
		ID:     "conn-1",
		Name:   "测试连接",
		Driver: domain.DriverType("fake"),
		Fields: map[string]string{"host": "127.0.0.1"},
	}
	if err := repo.Save(cfg); err != nil {
		t.Fatal(err)
	}
	return New(repo, platform.NewMemorySecrets())
}

func reset() {
	atomic.StoreInt32(&fake.opens, 0)
	atomic.StoreInt32(&fake.closes, 0)
	atomic.StoreInt32(&fake.databases, 0)
	atomic.StoreInt32(&fake.objects, 0)
	atomic.StoreInt32(&fake.columns, 0)
}

func TestDatabasesReusesSessionAndCache(t *testing.T) {
	reset()
	service := newFixture(t)
	defer func() { _ = service.Close() }()

	for i := 0; i < 2; i++ {
		nodes, err := service.Databases(context.Background(), "conn-1")
		if err != nil {
			t.Fatalf("第 %d 次读取失败：%v", i+1, err)
		}
		if len(nodes) != 1 || nodes[0].Name != "shop" {
			t.Fatalf("结果不符合预期：%+v", nodes)
		}
	}

	if got := atomic.LoadInt32(&fake.opens); got != 1 {
		t.Errorf("同一连接只应建连一次，实际 %d 次", got)
	}
	if got := atomic.LoadInt32(&fake.databases); got != 1 {
		t.Errorf("缓存命中时不应重复查询，实际查询 %d 次", got)
	}
}

func TestRefreshClosesSessionAndDropsCache(t *testing.T) {
	reset()
	service := newFixture(t)
	defer func() { _ = service.Close() }()

	if _, err := service.Databases(context.Background(), "conn-1"); err != nil {
		t.Fatal(err)
	}
	if err := service.Refresh("conn-1"); err != nil {
		t.Fatalf("刷新失败：%v", err)
	}
	if _, err := service.Databases(context.Background(), "conn-1"); err != nil {
		t.Fatal(err)
	}

	if got := atomic.LoadInt32(&fake.opens); got != 2 {
		t.Errorf("刷新后应重新建连，实际 %d 次", got)
	}
	if got := atomic.LoadInt32(&fake.closes); got != 1 {
		t.Errorf("刷新应关闭旧会话，实际关闭 %d 次", got)
	}
	if got := atomic.LoadInt32(&fake.databases); got != 2 {
		t.Errorf("刷新后应重新查询，实际 %d 次", got)
	}
}

// TestObjectsRefreshSeesNewObjects 复现列表页刷新场景：
// 数据库侧新增存储过程后，缓存命中拿不到；Refresh 清缓存后必须能查到。
func TestObjectsRefreshSeesNewObjects(t *testing.T) {
	reset()
	service := newFixture(t)
	defer func() { _ = service.Close() }()

	ctx := context.Background()
	first, err := service.Objects(ctx, "conn-1", "shop")
	if err != nil {
		t.Fatal(err)
	}

	// 外部新建一个存储过程，缓存期内 Objects 仍返回旧列表。
	atomic.AddInt32(&fake.extraProcs, 1)
	cached, err := service.Objects(ctx, "conn-1", "shop")
	if err != nil {
		t.Fatal(err)
	}
	if len(cached) != len(first) {
		t.Errorf("缓存命中期内不应看到新对象，期望 %d 个，实际 %d 个", len(first), len(cached))
	}
	if got := atomic.LoadInt32(&fake.objects); got != 1 {
		t.Errorf("缓存命中时不应重查，实际查询 %d 次", got)
	}

	// 刷新（列表页与对象树共用）清缓存后重新查询，能看到新增对象。
	if err := service.Refresh("conn-1"); err != nil {
		t.Fatalf("刷新失败：%v", err)
	}
	refreshed, err := service.Objects(ctx, "conn-1", "shop")
	if err != nil {
		t.Fatal(err)
	}
	if len(refreshed) != len(first)+1 {
		t.Errorf("刷新后应看到新增的存储过程，期望 %d 个，实际 %d 个", len(first)+1, len(refreshed))
	}
}

func TestCloseReleasesAllSessions(t *testing.T) {
	reset()
	service := newFixture(t)

	if _, err := service.Objects(context.Background(), "conn-1", "shop"); err != nil {
		t.Fatal(err)
	}
	if err := service.Close(); err != nil {
		t.Fatalf("关闭失败：%v", err)
	}
	if got := atomic.LoadInt32(&fake.closes); got != 1 {
		t.Errorf("关闭服务应释放会话，实际 %d 次", got)
	}
}

func TestUnknownConnectionFails(t *testing.T) {
	reset()
	service := newFixture(t)
	defer func() { _ = service.Close() }()

	if _, err := service.Databases(context.Background(), "missing"); err == nil {
		t.Fatal("不存在的连接应返回错误")
	}
}
