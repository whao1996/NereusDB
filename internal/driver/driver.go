// Package driver 定义数据库驱动的契约与注册表。
//
// 这个包不认识任何具体数据库。具体实现放在子包里，只允许在 main.go 注册。
package driver

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"nereusdb/internal/domain"
)

// Driver 创建会话。Open 接收已解密的凭据，驱动不接触钥匙串。
type Driver interface {
	Type() domain.DriverType
	Capabilities() domain.Capabilities
	Describe() domain.DriverDescriptor
	Open(ctx context.Context, cfg domain.ConnConfig, secret domain.Secret) (Session, error)
}

// TxOptions 是开启事务时的选项。
type TxOptions struct {
	ReadOnly bool
}

// Tx 是显式事务，只支持按语句执行。
type Tx interface {
	Exec(ctx context.Context, statement string) (affected int64, err error)
	Commit(ctx context.Context) error
	Rollback(ctx context.Context) error
}

// DumpColumn 是一列在转储视角下的元信息，额外携带驱动端的原始类型，
// 供上层决定二进制列用十六进制字面量还是普通字符串。
type DumpColumn struct {
	Name     string
	DataType string
	Kind     domain.CellKind
}

// Session 是一条连接上的操作集合。
//
// 方法集刻意保持窄：每多一个方法，都要有一个已实现的驱动证明它成立。
type Session interface {
	Ping(ctx context.Context) error
	Query(ctx context.Context, req Request) (*domain.ResultSet, error)
	Exec(ctx context.Context, req Request) (affected int64, err error)
	// Begin 开启事务，调用方必须提交或回滚。
	Begin(ctx context.Context, opts TxOptions) (Tx, error)
	// Stream 逐行交付结果，用于导出；MaxRows 为 0 表示不设上限。
	Stream(ctx context.Context, req Request, onStart func([]domain.ColumnMeta) error, onRow func([]domain.Cell) error) (int64, error)
	// Dump 逐行交付原始值，用于 SQL 转储。onRow 收到的 []any 是驱动返回值
	// 的未编码形式：二进制列拿原始 []byte，其余列拿 []byte/string/time.Time 等，
	// 由上层按列类型生成 SQL 字面量。MaxRows 为 0 表示不设上限。
	Dump(ctx context.Context, req Request, onStart func([]DumpColumn) error, onRow func([]any) error) (int64, error)
	Cancel(ctx context.Context, executionID string) error
	Meta() Metadata
	Close() error
}

// Request 是一条待执行语句。
type Request struct {
	ExecutionID string
	Database    string
	SQL         string
	MaxRows     int
	// WriteAllowed 表示本次执行已获得只读连接的临时解锁。
	WriteAllowed bool
}

// Metadata 读取对象树与表结构。
type Metadata interface {
	Databases(ctx context.Context) ([]domain.Node, error)
	Objects(ctx context.Context, database, schema string) ([]domain.Node, error)
	Columns(ctx context.Context, ref domain.TableRef) ([]domain.Column, error)
	Indexes(ctx context.Context, ref domain.TableRef) ([]domain.Index, error)
	ForeignKeys(ctx context.Context, ref domain.TableRef) ([]domain.ForeignKey, error)
	Triggers(ctx context.Context, ref domain.TableRef) ([]domain.Trigger, error)
	Checks(ctx context.Context, ref domain.TableRef) ([]domain.CheckConstraint, error)
	TableOptions(ctx context.Context, ref domain.TableRef) (domain.TableOptions, error)
	// TableOptionCatalog 返回服务器支持的存储引擎、字符集与行格式，供表选项下拉使用。
	TableOptionCatalog(ctx context.Context) (domain.TableOptionCatalog, error)
	// DatabaseOptions 返回库的默认字符集与排序规则，供「编辑数据库」回填表单。
	DatabaseOptions(ctx context.Context, database string) (domain.DatabaseOptions, error)
	DDL(ctx context.Context, ref domain.TableRef) (string, error)
	// ObjectDefinition 返回存储过程、函数、触发器或事件的完整定义语句。
	// kind 为 domain.NodeKind 的 procedure/function/trigger/event。
	ObjectDefinition(ctx context.Context, database, kind, name string) (string, error)
	// EventDesign 读取定时事件的结构化定义：调度、起止时间、状态、注释与语句体。
	EventDesign(ctx context.Context, database, name string) (domain.EventDesign, error)
}

var (
	mu       sync.RWMutex
	registry = map[domain.DriverType]Driver{}
)

// Register 由具体驱动的 Register 函数调用，只允许发生在 main.go。
func Register(d Driver) {
	mu.Lock()
	defer mu.Unlock()
	if _, exists := registry[d.Type()]; exists {
		panic(fmt.Sprintf("driver %q registered twice", d.Type()))
	}
	registry[d.Type()] = d
}

// Get 按类型取驱动。
func Get(t domain.DriverType) (Driver, error) {
	mu.RLock()
	defer mu.RUnlock()
	d, ok := registry[t]
	if !ok {
		return nil, Errorf(CodeDriverNotFound, "未注册的数据库类型 %q", t)
	}
	return d, nil
}

// All 返回已注册的驱动，按声明顺序排序，供前端渲染类型选择器。
func All() []Driver {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Driver, 0, len(registry))
	for _, d := range registry {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Describe().Order == out[j].Describe().Order {
			return out[i].Type() < out[j].Type()
		}
		return out[i].Describe().Order < out[j].Describe().Order
	})
	return out
}

// Descriptors 返回所有驱动的声明，供前端生成连接表单。
func Descriptors() []domain.DriverDescriptor {
	all := All()
	out := make([]domain.DriverDescriptor, 0, len(all))
	for _, d := range all {
		out = append(out, d.Describe())
	}
	return out
}
