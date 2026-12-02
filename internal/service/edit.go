package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"nereusdb/internal/driver"
	"nereusdb/internal/edit"
	"nereusdb/internal/meta"
	"nereusdb/internal/safety"
	"nereusdb/internal/sqlkit"
	"nereusdb/internal/store"
)

// EditRequest 是一次行改动提交。
type EditRequest struct {
	ConnectionID string        `json:"connectionId"`
	Database     string        `json:"database"`
	Table        string        `json:"table"`
	PrimaryKey   []string      `json:"primaryKey"`
	Updates      []edit.Update `json:"updates"`
	Inserts      []edit.Insert `json:"inserts"`
	Deletes      []edit.Delete `json:"deletes"`
}

// EditService 在单个事务里提交行改动。
type EditService struct {
	repo     store.Repository
	sessions *meta.Service
	gate     *safety.Gate
}

// NewEditService 创建编辑服务。
func NewEditService(repo store.Repository, sessions *meta.Service, gate *safety.Gate) *EditService {
	return &EditService{repo: repo, sessions: sessions, gate: gate}
}

// Apply 把改动逐条执行，任一条失败即整体回滚。
//
// 冲突判定依赖连接启用 clientFoundRows：UPDATE 返回的是匹配行数，
// 值没变化也会返回 1，所以 0 只可能意味着目标行已不存在或被并发删除。
func (s *EditService) Apply(req EditRequest) (*edit.Result, error) {
	if strings.TrimSpace(req.Table) == "" {
		return nil, fmt.Errorf("表名不能为空")
	}
	if len(req.Updates)+len(req.Inserts)+len(req.Deletes) == 0 {
		return nil, fmt.Errorf("没有需要提交的改动")
	}

	cfg, err := s.repo.Get(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	unlocked := s.gate != nil && s.gate.IsUnlocked(req.ConnectionID)
	if cfg.ReadOnly && !unlocked {
		return nil, fmt.Errorf("只读连接不允许写回，请先临时解锁")
	}

	d, err := driver.Get(cfg.Driver)
	if err != nil {
		return nil, err
	}
	dialect := sqlkit.For(d.Describe().Dialect)

	session, err := s.sessions.Session(context.Background(), req.ConnectionID)
	if err != nil {
		return nil, err
	}

	// 表被锁或长事务时不能让界面无限等待。
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	tx, err := session.Begin(ctx, driver.TxOptions{ReadOnly: cfg.ReadOnly && !unlocked})
	if err != nil {
		return nil, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()

	result := &edit.Result{}

	for index, update := range req.Updates {
		statement, err := edit.BuildUpdate(dialect, req.Database, req.Table, req.PrimaryKey, update)
		if err != nil {
			return nil, fmt.Errorf("第 %d 处更新无效：%w", index+1, err)
		}
		affected, err := tx.Exec(ctx, statement)
		if err != nil {
			return nil, fmt.Errorf("第 %d 处更新执行失败，已回滚：%w", index+1, err)
		}
		if affected != 1 {
			return nil, fmt.Errorf("第 %d 处更新未命中目标行，数据可能已被他人修改，本次提交已回滚", index+1)
		}
		result.Updated += affected
	}

	for index, insertion := range req.Inserts {
		statement, err := edit.BuildInsert(dialect, req.Database, req.Table, insertion)
		if err != nil {
			return nil, fmt.Errorf("第 %d 条插入无效：%w", index+1, err)
		}
		affected, err := tx.Exec(ctx, statement)
		if err != nil {
			return nil, fmt.Errorf("第 %d 条插入执行失败，已回滚：%w", index+1, err)
		}
		if affected != 1 {
			return nil, fmt.Errorf("第 %d 条插入未生效，本次提交已回滚", index+1)
		}
		result.Inserted += affected
	}

	for index, deletion := range req.Deletes {
		statement, err := edit.BuildDelete(dialect, req.Database, req.Table, req.PrimaryKey, deletion)
		if err != nil {
			return nil, fmt.Errorf("第 %d 条删除无效：%w", index+1, err)
		}
		affected, err := tx.Exec(ctx, statement)
		if err != nil {
			return nil, fmt.Errorf("第 %d 条删除执行失败，已回滚：%w", index+1, err)
		}
		if affected != 1 {
			return nil, fmt.Errorf("第 %d 条删除未命中目标行，数据可能已被他人修改，本次提交已回滚", index+1)
		}
		result.Deleted += affected
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	committed = true
	return result, nil
}
