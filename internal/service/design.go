package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"nereusdb/internal/design"
	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
	"nereusdb/internal/meta"
	"nereusdb/internal/safety"
	"nereusdb/internal/sqlkit"
	"nereusdb/internal/store"
)

// TableDesignService 提供表设计器能力：读取完整表设计信息，生成 ALTER 并执行。
//
// 写操作（ApplyDesign）走 safety.Gate 的只读拦截，与 TableService 保持同一套语义。
type TableDesignService struct {
	repo     store.Repository
	sessions *meta.Service
	gate     *safety.Gate
}

// NewTableDesignService 创建表设计服务。
func NewTableDesignService(repo store.Repository, sessions *meta.Service, gate *safety.Gate) *TableDesignService {
	return &TableDesignService{repo: repo, sessions: sessions, gate: gate}
}

// DesignRequest 定位一张表。
type DesignRequest struct {
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database"`
	Table        string `json:"table"`
}

// GetDesign 读取完整设计信息：列、索引、外键、触发器、检查约束、表选项与 DDL。
func (s *TableDesignService) GetDesign(req DesignRequest) (*domain.TableDesign, error) {
	if strings.TrimSpace(req.Table) == "" {
		return nil, fmt.Errorf("表名不能为空")
	}
	session, err := s.sessions.Session(context.Background(), req.ConnectionID)
	if err != nil {
		return nil, err
	}

	ref := domain.TableRef{Database: req.Database, Table: req.Table}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	designInfo := &domain.TableDesign{}
	if designInfo.Columns, err = session.Meta().Columns(ctx, ref); err != nil {
		return nil, err
	}
	if designInfo.Indexes, err = session.Meta().Indexes(ctx, ref); err != nil {
		return nil, err
	}
	if designInfo.ForeignKeys, err = session.Meta().ForeignKeys(ctx, ref); err != nil {
		return nil, err
	}
	if designInfo.Triggers, err = session.Meta().Triggers(ctx, ref); err != nil {
		return nil, err
	}
	if designInfo.Checks, err = session.Meta().Checks(ctx, ref); err != nil {
		return nil, err
	}
	if designInfo.Options, err = session.Meta().TableOptions(ctx, ref); err != nil {
		return nil, err
	}
	if designInfo.DDL, err = session.Meta().DDL(ctx, ref); err != nil {
		return nil, err
	}

	// 视图判定：视图无 ENGINE，普通表一定有存储引擎。
	designInfo.IsView = designInfo.Options.Engine == ""
	return designInfo, nil
}

// OptionCatalog 返回服务器支持的存储引擎、字符集与行格式，供「选项」页下拉使用。
func (s *TableDesignService) OptionCatalog(connectionID string) (*domain.TableOptionCatalog, error) {
	session, err := s.sessions.Session(context.Background(), connectionID)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	catalog, err := session.Meta().TableOptionCatalog(ctx)
	if err != nil {
		return nil, err
	}
	return &catalog, nil
}

// ApplyDesign 生成 ALTER 语句并直接执行。
// connectionID 与 database 独立传参，与前端绑定签名的映射在 bindings 里完成。
func (s *TableDesignService) ApplyDesign(req design.ApplyRequest, connectionID, database string) (*design.Result, error) {
	if strings.TrimSpace(req.Table) == "" {
		return nil, fmt.Errorf("表名不能为空")
	}

	cfg, err := s.repo.Get(connectionID)
	if err != nil {
		return nil, err
	}
	unlocked := s.gate != nil && s.gate.IsUnlocked(connectionID)
	if cfg.ReadOnly && !unlocked {
		return nil, fmt.Errorf("只读连接不允许执行 DDL，请先临时解锁")
	}

	session, err := s.sessions.Session(context.Background(), connectionID)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	statements, err := s.planAlter(ctx, session, cfg, database, req)
	if err != nil {
		return nil, err
	}

	result := &design.Result{Statements: statements}
	for _, statement := range statements {
		affected, err := session.Exec(ctx, driver.Request{
			Database:     database,
			SQL:          statement,
			WriteAllowed: true,
		})
		if err != nil {
			return result, err
		}
		result.Affected += affected
	}

	// 表结构变了，清掉对象树缓存，下次展开重新读。
	_ = s.sessions.Refresh(connectionID)
	return result, nil
}

// PreviewDesign 只生成变更 SQL，不执行。供「SQL 预览」标签页展示本次修改产生的 ALTER。
func (s *TableDesignService) PreviewDesign(req design.ApplyRequest, connectionID, database string) (*design.Result, error) {
	if strings.TrimSpace(req.Table) == "" {
		return nil, fmt.Errorf("表名不能为空")
	}

	cfg, err := s.repo.Get(connectionID)
	if err != nil {
		return nil, err
	}
	session, err := s.sessions.Session(context.Background(), connectionID)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	statements, err := s.planAlter(ctx, session, cfg, database, req)
	if err != nil {
		return nil, err
	}
	return &design.Result{Statements: statements}, nil
}

// planAlter 新鲜读取当前列、索引、外键与表选项作为 diff 基线（不走 meta 缓存），生成 ALTER 语句列表。
// ApplyDesign 与 PreviewDesign 共用，保证预览与实际执行严格一致。
func (s *TableDesignService) planAlter(
	ctx context.Context,
	session driver.Session,
	cfg domain.ConnConfig,
	database string,
	req design.ApplyRequest,
) ([]string, error) {
	ref := domain.TableRef{Database: database, Table: req.Table}
	oldColumns, err := session.Meta().Columns(ctx, ref)
	if err != nil {
		return nil, err
	}
	oldIndexes, err := session.Meta().Indexes(ctx, ref)
	if err != nil {
		return nil, err
	}
	oldForeignKeys, err := session.Meta().ForeignKeys(ctx, ref)
	if err != nil {
		return nil, err
	}
	options, err := session.Meta().TableOptions(ctx, ref)
	if err != nil {
		return nil, err
	}
	oldTriggers, err := session.Meta().Triggers(ctx, ref)
	if err != nil {
		return nil, err
	}
	// 回填当前库，供外键引用库归一化使用。
	req.Database = database
	dialect := dialectFor(cfg)

	alter, err := design.BuildAlter(dialect, oldColumns, oldIndexes, oldForeignKeys, options, req)
	if err != nil {
		return nil, err
	}
	triggerDrops, triggerCreates, err := design.BuildTriggers(dialect, req.Table, oldTriggers, req.Triggers)
	if err != nil {
		return nil, err
	}

	// 触发器先删、结构再改、触发器后建，保证被删改的列不会卡在旧触发器上。
	statements := make([]string, 0, len(triggerDrops)+len(alter)+len(triggerCreates))
	statements = append(statements, triggerDrops...)
	statements = append(statements, alter...)
	statements = append(statements, triggerCreates...)
	return statements, nil
}

// dialectFor 按连接驱动取方言。
func dialectFor(cfg domain.ConnConfig) sqlkit.Dialect {
	d, err := driver.Get(cfg.Driver)
	if err != nil {
		return sqlkit.For("mysql")
	}
	return sqlkit.For(d.Describe().Dialect)
}
