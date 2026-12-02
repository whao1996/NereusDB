package mysql

import (
	"context"
	"fmt"
	"strings"

	"nereusdb/internal/domain"
)

// routines 读取库下的存储过程与函数。函数用 DTD_IDENTIFIER 作为返回类型详情；
// 列表字段（函数类型、SQL 安全性、创建/修改日期、定义者、注释）放进 Meta。
func (m metadata) routines(ctx context.Context, database string) ([]domain.Node, error) {
	rows, err := m.db.QueryContext(ctx, `
		SELECT ROUTINE_NAME, ROUTINE_TYPE, COALESCE(DTD_IDENTIFIER, ''),
		       COALESCE(SECURITY_TYPE, ''), COALESCE(DEFINER, ''), COALESCE(ROUTINE_COMMENT, ''),
		       COALESCE(DATE_FORMAT(CREATED, '%Y-%m-%d %H:%i:%s'), ''),
		       COALESCE(DATE_FORMAT(LAST_ALTERED, '%Y-%m-%d %H:%i:%s'), '')
		FROM information_schema.ROUTINES
		WHERE ROUTINE_SCHEMA = ?
		ORDER BY ROUTINE_TYPE, ROUTINE_NAME`, database)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	nodes := make([]domain.Node, 0, 4)
	for rows.Next() {
		var (
			name        string
			routineType string
			returns     string
			security    string
			definer     string
			comment     string
			created     string
			altered     string
		)
		if err := rows.Scan(&name, &routineType, &returns, &security, &definer,
			&comment, &created, &altered); err != nil {
			return nil, err
		}
		kind := domain.NodeProcedure
		detail := ""
		if strings.EqualFold(routineType, "FUNCTION") {
			kind = domain.NodeFunction
			detail = returns
		}
		meta := map[string]string{
			"routineType": routineTypeLabel(routineType),
			"sqlSecurity": security,
			"definer":     definer,
		}
		if comment != "" {
			meta["comment"] = comment
		}
		setMetaTime(meta, "created", created)
		setMetaTime(meta, "updated", altered)
		nodes = append(nodes, domain.Node{
			Kind: kind,
			Name: name,
			// 返回类型串可能很长（如 varchar(255)），截断展示。
			Detail: truncateDetail(detail, 18),
			Meta:   meta,
		})
	}
	return nodes, rows.Err()
}

// databaseTriggers 读取库下所有触发器：详情是「时机 + 事件」，
// 列表页还需要触发事件、操作表与匹配条件，一并放进 Meta。
func (m metadata) databaseTriggers(ctx context.Context, database string) ([]domain.Node, error) {
	query := `
		SELECT TRIGGER_NAME, ACTION_TIMING, EVENT_MANIPULATION, EVENT_OBJECT_TABLE,
		       COALESCE(ACTION_CONDITION, ''), COALESCE(ACTION_ORIENTATION, '')
		FROM information_schema.TRIGGERS
		WHERE TRIGGER_SCHEMA = ?
		ORDER BY TRIGGER_NAME`
	rows, err := m.db.QueryContext(ctx, query, database)
	if err != nil {
		// 个别版本没有 ACTION_CONDITION 列，退回空值，列表仍要能打开。
		rows, err = m.db.QueryContext(ctx, `
			SELECT TRIGGER_NAME, ACTION_TIMING, EVENT_MANIPULATION, EVENT_OBJECT_TABLE, '',
			       COALESCE(ACTION_ORIENTATION, '')
			FROM information_schema.TRIGGERS
			WHERE TRIGGER_SCHEMA = ?
			ORDER BY TRIGGER_NAME`, database)
		if err != nil {
			return nil, err
		}
	}
	defer func() { _ = rows.Close() }()

	nodes := make([]domain.Node, 0, 4)
	for rows.Next() {
		var (
			name        string
			timing      string
			event       string
			table       string
			condition   string
			orientation string
		)
		if err := rows.Scan(&name, &timing, &event, &table, &condition, &orientation); err != nil {
			return nil, err
		}
		// 匹配条件是表名之后的子句：MySQL 只有行级触发器，即 FOR EACH ROW。
		condition = triggerMatchClause(condition, orientation)
		nodes = append(nodes, domain.Node{
			Kind:   domain.NodeTrigger,
			Name:   name,
			Detail: fmt.Sprintf("%s %s", timing, event),
			Meta: map[string]string{
				"timing":    timing,
				"event":     event,
				"table":     table,
				"condition": condition,
			},
		})
	}
	return nodes, rows.Err()
}

// triggerMatchClause 归一化「匹配条件」：优先用库内声明的条件，
// 没有条件时按作用粒度给出 FOR EACH ROW（MySQL 目前只支持行级触发器）。
func triggerMatchClause(condition, orientation string) string {
	if clause := strings.TrimSpace(condition); clause != "" {
		return clause
	}
	if orientation = strings.TrimSpace(orientation); orientation != "" {
		return "FOR EACH " + strings.ToUpper(orientation)
	}
	return ""
}

// EventDesign 读取单个事件的结构化定义，供事件编辑页回填表单。
func (m metadata) EventDesign(ctx context.Context, database, name string) (domain.EventDesign, error) {
	var (
		design domain.EventDesign
	)
	err := m.db.QueryRowContext(ctx, `
		SELECT EVENT_NAME, COALESCE(EVENT_TYPE, ''), COALESCE(ON_COMPLETION, ''),
		       COALESCE(STATUS, ''), COALESCE(INTERVAL_VALUE, ''), COALESCE(INTERVAL_FIELD, ''),
		       COALESCE(DATE_FORMAT(STARTS, '%Y-%m-%d %H:%i:%s'), ''),
		       COALESCE(DATE_FORMAT(ENDS, '%Y-%m-%d %H:%i:%s'), ''),
		       COALESCE(EVENT_COMMENT, ''), COALESCE(EVENT_DEFINITION, '')
		FROM information_schema.EVENTS
		WHERE EVENT_SCHEMA = ? AND EVENT_NAME = ?`, database, name).Scan(
		&design.Name, &design.EventType, &design.OnCompletion, &design.Status,
		&design.IntervalValue, &design.IntervalField, &design.Starts, &design.Ends,
		&design.Comment, &design.Body,
	)
	if err != nil {
		return design, err
	}
	return design, nil
}

// events 读取库下的定时事件，详情是调度类型与状态，如 RECURRING ENABLED。
// 列表字段（定义者、类型、状态、创建/修改日期、上次运行时间）放进 Meta。
func (m metadata) events(ctx context.Context, database string) ([]domain.Node, error) {
	rows, err := m.db.QueryContext(ctx, `
		SELECT EVENT_NAME, COALESCE(EVENT_TYPE, ''), COALESCE(STATUS, ''),
		       COALESCE(DEFINER, ''),
		       COALESCE(DATE_FORMAT(CREATED, '%Y-%m-%d %H:%i:%s'), ''),
		       COALESCE(DATE_FORMAT(LAST_ALTERED, '%Y-%m-%d %H:%i:%s'), ''),
		       COALESCE(DATE_FORMAT(LAST_EXECUTED, '%Y-%m-%d %H:%i:%s'), '')
		FROM information_schema.EVENTS
		WHERE EVENT_SCHEMA = ?
		ORDER BY EVENT_NAME`, database)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	nodes := make([]domain.Node, 0, 4)
	for rows.Next() {
		var (
			name      string
			eventType string
			status    string
			definer   string
			created   string
			altered   string
			lastExec  string
		)
		if err := rows.Scan(&name, &eventType, &status, &definer, &created, &altered, &lastExec); err != nil {
			return nil, err
		}
		detail := eventType
		if status != "" {
			if detail != "" {
				detail += " " + status
			} else {
				detail = status
			}
		}
		meta := map[string]string{
			"definer":   definer,
			"eventType": eventTypeLabel(eventType),
			"status":    eventStatusLabel(status),
		}
		setMetaTime(meta, "created", created)
		setMetaTime(meta, "updated", altered)
		setMetaTime(meta, "lastExecuted", lastExec)
		nodes = append(nodes, domain.Node{
			Kind:   domain.NodeEvent,
			Name:   name,
			Detail: truncateDetail(detail, 18),
			Meta:   meta,
		})
	}
	return nodes, rows.Err()
}

// routineTypeLabel 把 ROUTINE_TYPE 转成列表展示的类型名。
func routineTypeLabel(routineType string) string {
	if strings.EqualFold(routineType, "FUNCTION") {
		return "函数"
	}
	return "过程"
}

// eventTypeLabel 把 EVENT_TYPE 转成列表展示的类型名。
func eventTypeLabel(eventType string) string {
	if strings.EqualFold(eventType, "RECURRING") {
		return "重复"
	}
	if strings.EqualFold(eventType, "ONE TIME") {
		return "一次性"
	}
	return eventType
}

// eventStatusLabel 把事件状态转成列表展示值，与常用数据库工具一致。
func eventStatusLabel(status string) string {
	if strings.EqualFold(status, "ENABLED") {
		return "Enable"
	}
	if strings.EqualFold(status, "DISABLED") {
		return "Disable"
	}
	return status
}

// setMetaTime 写入格式化后的时间字段，零值日期（0000-…）与空值都视为未设置。
func setMetaTime(meta map[string]string, key, value string) {
	if value == "" || strings.HasPrefix(value, "0000-") {
		return
	}
	meta[key] = value
}

// truncateDetail 控制树节点详情的展示长度，避免长类型串撑爆侧栏。
func truncateDetail(text string, max int) string {
	if len(text) <= max {
		return text
	}
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return string(runes[:max-1]) + "…"
}
