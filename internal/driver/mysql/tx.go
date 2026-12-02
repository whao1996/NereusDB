package mysql

import (
	"context"
	"database/sql"

	"nereusdb/internal/driver"
)

// Begin 在独占连接上开启事务。
// 事务必须绑定同一条连接，所以先把 *sql.Conn 取出来，提交或回滚后再释放。
func (s *session) Begin(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, driver.Errorf(driver.CodeConnectFailed, "获取连接失败：%v", err)
	}

	if opts.ReadOnly {
		// 双重保险：只读连接即使绕过上层校验，写语句也会被数据库拒绝。
		if _, err := conn.ExecContext(ctx, "SET SESSION TRANSACTION READ ONLY"); err != nil {
			_ = conn.Close()
			return nil, driver.Errorf(driver.CodeQueryFailed, "开启只读会话失败：%v", err)
		}
	}

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		_ = conn.Close()
		return nil, driver.Errorf(driver.CodeQueryFailed, "开启事务失败：%v", err)
	}
	return &sessionTx{tx: tx, conn: conn}, nil
}

type sessionTx struct {
	tx   *sql.Tx
	conn *sql.Conn
}

func (t *sessionTx) Exec(ctx context.Context, statement string) (int64, error) {
	result, err := t.tx.ExecContext(ctx, statement)
	if err != nil {
		return 0, driver.Errorf(driver.CodeQueryFailed, "%v", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, nil
	}
	return affected, nil
}

func (t *sessionTx) Commit(context.Context) error {
	err := t.tx.Commit()
	_ = t.conn.Close()
	if err != nil {
		return driver.Errorf(driver.CodeQueryFailed, "提交事务失败：%v", err)
	}
	return nil
}

func (t *sessionTx) Rollback(context.Context) error {
	err := t.tx.Rollback()
	_ = t.conn.Close()
	if err != nil && err != sql.ErrTxDone {
		return driver.Errorf(driver.CodeQueryFailed, "回滚事务失败：%v", err)
	}
	return nil
}
