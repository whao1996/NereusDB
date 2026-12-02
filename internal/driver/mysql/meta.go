package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"nereusdb/internal/domain"
	"nereusdb/internal/driver"
)

// systemSchemas 是 MySQL 自带的系统库。它们照常出现在库列表里，只是额外标注来源，
// 让用户一眼能分清哪些是内置库，而不是像早期版本那样直接隐藏。
var systemSchemas = []string{"information_schema", "mysql", "performance_schema", "sys"}

func isSystemSchema(name string) bool {
	for _, schema := range systemSchemas {
		if schema == name {
			return true
		}
	}
	return false
}

func (m metadata) Databases(ctx context.Context) ([]domain.Node, error) {
	rows, err := m.db.QueryContext(ctx, `
		SELECT SCHEMA_NAME
		FROM information_schema.SCHEMATA
		ORDER BY SCHEMA_NAME`)
	if err != nil {
		return nil, driver.Errorf(driver.CodeQueryFailed, "读取数据库列表失败：%v", err)
	}
	defer func() { _ = rows.Close() }()

	nodes := make([]domain.Node, 0, 12)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, driver.Errorf(driver.CodeQueryFailed, "读取数据库列表失败：%v", err)
		}
		detail := ""
		if isSystemSchema(name) {
			detail = "系统"
		}
		nodes = append(nodes, domain.Node{
			Kind:        domain.NodeDatabase,
			Name:        name,
			Detail:      detail,
			HasChildren: true,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, driver.Errorf(driver.CodeQueryFailed, "读取数据库列表失败：%v", err)
	}
	return nodes, nil
}

// DatabaseOptions 读取库的默认字符集与排序规则。库不存在时给出明确错误，
// 「编辑数据库」据此提示目标已被删除，而不是展示一份空表单。
func (m metadata) DatabaseOptions(ctx context.Context, database string) (domain.DatabaseOptions, error) {
	var options domain.DatabaseOptions
	err := m.db.QueryRowContext(ctx, `
		SELECT SCHEMA_NAME, DEFAULT_CHARACTER_SET_NAME, DEFAULT_COLLATION_NAME
		FROM information_schema.SCHEMATA
		WHERE SCHEMA_NAME = ?`, database).
		Scan(&options.Name, &options.Charset, &options.Collation)
	if errors.Is(err, sql.ErrNoRows) {
		return options, driver.Errorf(driver.CodeQueryFailed, "库 %s 不存在", database)
	}
	if err != nil {
		return options, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的库选项失败：%v", database, err)
	}
	return options, nil
}

func (m metadata) Objects(ctx context.Context, database, _ string) ([]domain.Node, error) {
	rows, err := m.db.QueryContext(ctx, `
		SELECT TABLE_NAME, TABLE_TYPE, COALESCE(ENGINE, ''), COALESCE(TABLE_COMMENT, ''),
		       TABLE_ROWS, DATA_LENGTH, CREATE_TIME, UPDATE_TIME, COALESCE(TABLE_COLLATION, '')
		FROM information_schema.TABLES
		WHERE TABLE_SCHEMA = ?
		ORDER BY TABLE_TYPE, TABLE_NAME`, database)
	if err != nil {
		return nil, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的对象失败：%v", database, err)
	}
	defer func() { _ = rows.Close() }()

	nodes := make([]domain.Node, 0, 32)
	for rows.Next() {
		var (
			name      string
			kind      string
			engine    string
			comment   string
			tableRows sql.NullInt64
			dataLen   sql.NullInt64
			created   sql.NullTime
			updated   sql.NullTime
			collation string
		)
		if err := rows.Scan(&name, &kind, &engine, &comment, &tableRows, &dataLen,
			&created, &updated, &collation); err != nil {
			return nil, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的对象失败：%v", database, err)
		}
		node := domain.Node{
			Kind:        domain.NodeTable,
			Name:        name,
			Detail:      engine,
			HasChildren: true,
			Meta:        map[string]string{"database": database},
		}
		if kind == "VIEW" {
			node.Kind = domain.NodeView
			node.Detail = "视图"
		} else {
			// 系统视图（information_schema 里的对象）没有存储引擎，用表类型占位，
			// 免得列表页的引擎列整列空着。
			if engine == "" {
				node.Detail = kind
			}
			// 表的列表字段：行数与数据长度对 InnoDB 是估算值，空值交给前端显示占位。
			if tableRows.Valid {
				node.Meta["rows"] = strconv.FormatInt(tableRows.Int64, 10)
			}
			if dataLen.Valid {
				node.Meta["dataLength"] = strconv.FormatInt(dataLen.Int64, 10)
			}
			if created.Valid {
				node.Meta["created"] = created.Time.Format("2006-01-02 15:04:05")
			}
			if updated.Valid {
				node.Meta["updated"] = updated.Time.Format("2006-01-02 15:04:05")
			}
			node.Meta["collation"] = collation
		}
		if comment != "" {
			node.Meta["comment"] = comment
		}
		nodes = append(nodes, node)
	}
	if err := rows.Err(); err != nil {
		return nil, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的对象失败：%v", database, err)
	}

	m.attachViewOptions(ctx, database, nodes)

	// 存储过程、函数、触发器、事件：低权限或旧版本可能读不到对应表，
	// 出错时降级为空列表，不让整个库的树打不开。
	if routines, err := m.routines(ctx, database); err == nil {
		nodes = append(nodes, routines...)
	}
	if triggers, err := m.databaseTriggers(ctx, database); err == nil {
		nodes = append(nodes, triggers...)
	}
	if events, err := m.events(ctx, database); err == nil {
		nodes = append(nodes, events...)
	}
	return nodes, nil
}

// attachViewOptions 给视图节点补充列表字段：SQL 安全性、检查选项、可更新、定义者。
// VIEWS 表读取失败时静默跳过，视图列表退化为只有名称。
func (m metadata) attachViewOptions(ctx context.Context, database string, nodes []domain.Node) {
	rows, err := m.db.QueryContext(ctx, `
		SELECT TABLE_NAME, COALESCE(SECURITY_TYPE, ''), COALESCE(CHECK_OPTION, ''),
		       IS_UPDATABLE, COALESCE(DEFINER, '')
		FROM information_schema.VIEWS
		WHERE TABLE_SCHEMA = ?`, database)
	if err != nil {
		return
	}
	defer func() { _ = rows.Close() }()

	byName := make(map[string]*domain.Node, 8)
	for i := range nodes {
		if nodes[i].Kind == domain.NodeView {
			byName[nodes[i].Name] = &nodes[i]
		}
	}
	for rows.Next() {
		var (
			name      string
			security  string
			check     string
			updatable string
			definer   string
		)
		if err := rows.Scan(&name, &security, &check, &updatable, &definer); err != nil {
			return
		}
		node, ok := byName[name]
		if !ok {
			continue
		}
		node.Meta["sqlSecurity"] = security
		// 检查选项 NONE 在列表里留空，与常用数据库工具的展示一致。
		if !strings.EqualFold(check, "NONE") {
			node.Meta["checkOption"] = check
		}
		if strings.EqualFold(updatable, "YES") {
			node.Meta["updatable"] = "是"
		} else {
			node.Meta["updatable"] = "否"
		}
		node.Meta["definer"] = definer
	}
}

func (m metadata) Columns(ctx context.Context, ref domain.TableRef) ([]domain.Column, error) {
	rows, err := m.db.QueryContext(ctx, `
		SELECT COLUMN_NAME, COLUMN_TYPE, COALESCE(DATA_TYPE, ''), IS_NULLABLE, COLUMN_DEFAULT,
		       COALESCE(COLUMN_KEY, ''), COALESCE(EXTRA, ''), COALESCE(COLUMN_COMMENT, ''),
		       ORDINAL_POSITION, COALESCE(CHARACTER_MAXIMUM_LENGTH, 0),
		       COALESCE(NUMERIC_PRECISION, 0), COALESCE(NUMERIC_SCALE, 0),
		       COALESCE(GENERATION_EXPRESSION, ''),
		       COALESCE(CHARACTER_SET_NAME, ''), COALESCE(COLLATION_NAME, '')
		FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
		ORDER BY ORDINAL_POSITION`, ref.Database, ref.Table)
	if err != nil {
		return nil, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的列失败：%v", ref.Table, err)
	}
	defer func() { _ = rows.Close() }()

	columns := make([]domain.Column, 0, 16)
	for rows.Next() {
		var (
			column     domain.Column
			nullable   string
			def        sql.NullString
			charLength int64
			precision  int64
			scale      int64
			generation string
			charset    string
			collation  string
		)
		if err := rows.Scan(&column.Name, &column.DataType, &column.BaseType, &nullable, &def,
			&column.Key, &column.Extra, &column.Comment, &column.Position,
			&charLength, &precision, &scale, &generation, &charset, &collation); err != nil {
			return nil, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的列失败：%v", ref.Table, err)
		}
		column.Charset = charset
		column.Collation = collation
		column.Nullable = nullable == "YES"
		if def.Valid {
			value := def.String
			column.Default = &value
		}
		column.Unsigned = strings.Contains(strings.ToLower(column.DataType), "unsigned")
		// 长度与精度：字符串族用字符长度，decimal 族用数值精度（复用 Length 字段）。
		if charLength > 0 {
			column.Length = int(charLength)
		} else if precision > 0 {
			column.Length = int(precision)
		}
		column.Decimals = int(scale)
		// 生成列：EXTRA 里含 STORED GENERATED / VIRTUAL GENERATED。
		column.Generated = generation != ""
		column.GenerationExpr = generation
		if column.Generated {
			extra := strings.ToUpper(column.Extra)
			if strings.Contains(extra, "STORED") {
				column.GenerationType = "stored"
			} else {
				column.GenerationType = "virtual"
			}
		}
		columns = append(columns, column)
	}
	if err := rows.Err(); err != nil {
		return nil, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的列失败：%v", ref.Table, err)
	}
	return columns, nil
}

func (m metadata) Indexes(ctx context.Context, ref domain.TableRef) ([]domain.Index, error) {
	rows, err := m.db.QueryContext(ctx, `
		SELECT INDEX_NAME, NON_UNIQUE, SEQ_IN_INDEX, COALESCE(COLUMN_NAME, ''),
		       COALESCE(INDEX_TYPE, ''), COALESCE(COLLATION, ''), COALESCE(INDEX_COMMENT, '')
		FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
		ORDER BY INDEX_NAME, SEQ_IN_INDEX`, ref.Database, ref.Table)
	if err != nil {
		return nil, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的索引失败：%v", ref.Table, err)
	}
	defer func() { _ = rows.Close() }()

	var (
		indexes []domain.Index
		current *domain.Index
	)
	for rows.Next() {
		var (
			name        string
			nonUnique   int
			sequence    int
			column      string
			indexType   string
			collation   string
			commentText string
		)
		if err := rows.Scan(&name, &nonUnique, &sequence, &column, &indexType, &collation, &commentText); err != nil {
			return nil, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的索引失败：%v", ref.Table, err)
		}
		if current == nil || current.Name != name {
			indexes = append(indexes, domain.Index{
				Name:    name,
				Unique:  nonUnique == 0,
				Kind:    indexKind(indexType, nonUnique),
				Columns: []string{},
				Type:    indexMethod(indexType),
				Comment: commentText,
			})
			current = &indexes[len(indexes)-1]
		}
		if column != "" {
			current.Columns = append(current.Columns, column)
			// COLLATION 为 A/D 表示升/降序；HASH 等无排序概念的索引为空。
			current.Descending = append(current.Descending, strings.EqualFold(collation, "D"))
		}
	}
	if err := rows.Err(); err != nil {
		return nil, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的索引失败：%v", ref.Table, err)
	}
	return indexes, nil
}

// indexKind 把 INDEX_TYPE 与唯一性归并成界面展示的索引类型。
func indexKind(indexType string, nonUnique int) string {
	switch strings.ToUpper(indexType) {
	case "FULLTEXT":
		return "FULLTEXT"
	case "SPATIAL":
		return "SPATIAL"
	}
	if nonUnique == 0 {
		return "UNIQUE"
	}
	return "NORMAL"
}

// indexMethod 只保留可编辑的索引方法，全文/空间索引没有 BTREE/HASH 之分。
func indexMethod(indexType string) string {
	switch strings.ToUpper(indexType) {
	case "BTREE", "HASH":
		return strings.ToUpper(indexType)
	}
	return ""
}

func (m metadata) DDL(ctx context.Context, ref domain.TableRef) (string, error) {
	var tableType string
	err := m.db.QueryRowContext(ctx, `
		SELECT TABLE_TYPE FROM information_schema.TABLES
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?`, ref.Database, ref.Table).Scan(&tableType)
	if err != nil {
		return "", driver.Errorf(driver.CodeQueryFailed, "读取 %s 的 DDL 失败：%v", ref.Table, err)
	}

	qualified := fmt.Sprintf("%s.%s", quoteIdent(ref.Database), quoteIdent(ref.Table))
	if tableType == "VIEW" {
		var (
			name      string
			ddl       string
			charset   string
			collation string
		)
		if err := m.db.QueryRowContext(ctx, "SHOW CREATE VIEW "+qualified).
			Scan(&name, &ddl, &charset, &collation); err != nil {
			return "", driver.Errorf(driver.CodeQueryFailed, "读取视图 %s 的定义失败：%v", ref.Table, err)
		}
		return ddl, nil
	}

	var (
		name string
		ddl  string
	)
	if err := m.db.QueryRowContext(ctx, "SHOW CREATE TABLE "+qualified).Scan(&name, &ddl); err != nil {
		return "", driver.Errorf(driver.CodeQueryFailed, "读取 %s 的 DDL 失败：%v", ref.Table, err)
	}
	return ddl, nil
}

// ForeignKeys 读取表的外键约束，按约束名分组组装列与引用列。
func (m metadata) ForeignKeys(ctx context.Context, ref domain.TableRef) ([]domain.ForeignKey, error) {
	rows, err := m.db.QueryContext(ctx, `
		SELECT rc.CONSTRAINT_NAME, kcu.COLUMN_NAME,
		       COALESCE(kcu.REFERENCED_TABLE_SCHEMA, ''), COALESCE(kcu.REFERENCED_TABLE_NAME, ''),
		       COALESCE(kcu.REFERENCED_COLUMN_NAME, ''), kcu.ORDINAL_POSITION,
		       rc.UPDATE_RULE, rc.DELETE_RULE
		FROM information_schema.REFERENTIAL_CONSTRAINTS rc
		JOIN information_schema.KEY_COLUMN_USAGE kcu
		  ON rc.CONSTRAINT_SCHEMA = kcu.CONSTRAINT_SCHEMA
		 AND rc.CONSTRAINT_NAME   = kcu.CONSTRAINT_NAME
		 AND rc.TABLE_NAME        = kcu.TABLE_NAME
		WHERE kcu.TABLE_SCHEMA = ? AND kcu.TABLE_NAME = ?
		  AND kcu.REFERENCED_TABLE_NAME IS NOT NULL
		ORDER BY rc.CONSTRAINT_NAME, kcu.ORDINAL_POSITION`, ref.Database, ref.Table)
	if err != nil {
		return nil, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的外键失败：%v", ref.Table, err)
	}
	defer func() { _ = rows.Close() }()

	var (
		fks     []domain.ForeignKey
		current *domain.ForeignKey
	)
	for rows.Next() {
		var (
			name      string
			column    string
			refDB     string
			refTable  string
			refColumn string
			position  int
			onUpdate  string
			onDelete  string
		)
		if err := rows.Scan(&name, &column, &refDB, &refTable, &refColumn, &position,
			&onUpdate, &onDelete); err != nil {
			return nil, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的外键失败：%v", ref.Table, err)
		}
		if current == nil || current.Name != name {
			fks = append(fks, domain.ForeignKey{
				Name:        name,
				Columns:     []string{},
				RefDatabase: refDB,
				RefTable:    refTable,
				RefColumns:  []string{},
				OnUpdate:    onUpdate,
				OnDelete:    onDelete,
			})
			current = &fks[len(fks)-1]
		}
		current.Columns = append(current.Columns, column)
		if refColumn != "" {
			current.RefColumns = append(current.RefColumns, refColumn)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的外键失败：%v", ref.Table, err)
	}
	return fks, nil
}

// ObjectDefinition 返回存储过程、函数、触发器或事件的完整定义语句。
// SHOW CREATE 系列在不同对象上的列数不同，按列数动态扫描后取目标列。
func (m metadata) ObjectDefinition(ctx context.Context, database, kind, name string) (string, error) {
	qualified := fmt.Sprintf("%s.%s", quoteIdent(database), quoteIdent(name))
	var (
		query   string
		ddlCol  int
		kindLoc string
	)
	switch kind {
	case string(domain.NodeProcedure):
		query, ddlCol, kindLoc = "SHOW CREATE PROCEDURE "+qualified, 2, "存储过程"
	case string(domain.NodeFunction):
		query, ddlCol, kindLoc = "SHOW CREATE FUNCTION "+qualified, 2, "函数"
	case string(domain.NodeTrigger):
		query, ddlCol, kindLoc = "SHOW CREATE TRIGGER "+qualified, 2, "触发器"
	case string(domain.NodeEvent):
		query, ddlCol, kindLoc = "SHOW CREATE EVENT "+qualified, 3, "事件"
	default:
		return "", driver.Errorf(driver.CodeQueryFailed, "不支持的对象类型：%s", kind)
	}

	rows, err := m.db.QueryContext(ctx, query)
	if err != nil {
		return "", driver.Errorf(driver.CodeQueryFailed, "读取%s %s 的定义失败：%v", kindLoc, name, err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return "", driver.Errorf(driver.CodeQueryFailed, "读取%s %s 的定义失败：%v", kindLoc, name, err)
		}
		return "", driver.Errorf(driver.CodeQueryFailed, "%s %s 不存在", kindLoc, name)
	}
	// Scan 按实际列数展开，DDL 列的位置由对象类型决定。
	names, err := rows.Columns()
	if err != nil {
		return "", driver.Errorf(driver.CodeQueryFailed, "读取%s %s 的定义失败：%v", kindLoc, name, err)
	}
	values := make([]sql.NullString, len(names))
	ptrs := make([]any, len(values))
	for i := range values {
		ptrs[i] = &values[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return "", driver.Errorf(driver.CodeQueryFailed, "读取%s %s 的定义失败：%v", kindLoc, name, err)
	}
	if ddlCol >= len(values) || !values[ddlCol].Valid {
		return "", driver.Errorf(driver.CodeQueryFailed, "读取%s %s 的定义失败：返回内容不完整", kindLoc, name)
	}
	return values[ddlCol].String, nil
}

// Triggers 读取表的触发器。
func (m metadata) Triggers(ctx context.Context, ref domain.TableRef) ([]domain.Trigger, error) {
	rows, err := m.db.QueryContext(ctx, `
		SELECT TRIGGER_NAME, ACTION_TIMING, EVENT_MANIPULATION, ACTION_STATEMENT
		FROM information_schema.TRIGGERS
		WHERE EVENT_OBJECT_SCHEMA = ? AND EVENT_OBJECT_TABLE = ?
		ORDER BY TRIGGER_NAME`, ref.Database, ref.Table)
	if err != nil {
		return nil, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的触发器失败：%v", ref.Table, err)
	}
	defer func() { _ = rows.Close() }()

	triggers := make([]domain.Trigger, 0, 4)
	for rows.Next() {
		var trigger domain.Trigger
		if err := rows.Scan(&trigger.Name, &trigger.Timing, &trigger.Event, &trigger.Statement); err != nil {
			return nil, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的触发器失败：%v", ref.Table, err)
		}
		triggers = append(triggers, trigger)
	}
	if err := rows.Err(); err != nil {
		return nil, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的触发器失败：%v", ref.Table, err)
	}
	return triggers, nil
}

// Checks 读取表的检查约束。MySQL 5.7 没有 CHECK_CONSTRAINTS 表，
// 查询报错时降级为空切片，不让整个设计页打不开。
func (m metadata) Checks(ctx context.Context, ref domain.TableRef) ([]domain.CheckConstraint, error) {
	rows, err := m.db.QueryContext(ctx, `
		SELECT tc.CONSTRAINT_NAME, cc.CHECK_CLAUSE
		FROM information_schema.TABLE_CONSTRAINTS tc
		JOIN information_schema.CHECK_CONSTRAINTS cc
		  ON tc.CONSTRAINT_SCHEMA = cc.CONSTRAINT_SCHEMA
		 AND tc.CONSTRAINT_NAME   = cc.CONSTRAINT_NAME
		WHERE tc.TABLE_SCHEMA = ? AND tc.TABLE_NAME = ?
		  AND tc.CONSTRAINT_TYPE = 'CHECK'
		ORDER BY tc.CONSTRAINT_NAME`, ref.Database, ref.Table)
	if err != nil {
		// 低版本 MySQL 不支持检查约束元数据，视为无检查约束。
		return []domain.CheckConstraint{}, nil
	}
	defer func() { _ = rows.Close() }()

	checks := make([]domain.CheckConstraint, 0, 4)
	for rows.Next() {
		var check domain.CheckConstraint
		if err := rows.Scan(&check.Name, &check.Expression); err != nil {
			return nil, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的检查约束失败：%v", ref.Table, err)
		}
		checks = append(checks, check)
	}
	if err := rows.Err(); err != nil {
		return nil, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的检查约束失败：%v", ref.Table, err)
	}
	return checks, nil
}

// TableOptions 读取表级选项，字符集由排序规则反查 COLLATIONS 表。
func (m metadata) TableOptions(ctx context.Context, ref domain.TableRef) (domain.TableOptions, error) {
	var options domain.TableOptions
	err := m.db.QueryRowContext(ctx, `
		SELECT COALESCE(ENGINE, ''), COALESCE(TABLE_COLLATION, ''),
		       COALESCE(AUTO_INCREMENT, 0), COALESCE(TABLE_COMMENT, ''),
		       COALESCE(ROW_FORMAT, '')
		FROM information_schema.TABLES
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?`, ref.Database, ref.Table).
		Scan(&options.Engine, &options.Collation, &options.AutoIncrement, &options.Comment, &options.RowFormat)
	if err != nil {
		return options, driver.Errorf(driver.CodeQueryFailed, "读取 %s 的表选项失败：%v", ref.Table, err)
	}
	if options.Collation != "" {
		var charset string
		if err := m.db.QueryRowContext(ctx, `
			SELECT CHARACTER_SET_NAME FROM information_schema.COLLATIONS
			WHERE COLLATION_NAME = ?`, options.Collation).Scan(&charset); err == nil {
			options.Charset = charset
		}
	}
	return options, nil
}

// TableOptionCatalog 读取服务器支持的存储引擎与字符集/排序规则，并附上
// 行格式的固定取值。字符集顺序按 CHARACTER_SETS 给出，排序规则挂在所属字符集下。
func (m metadata) TableOptionCatalog(ctx context.Context) (domain.TableOptionCatalog, error) {
	catalog := domain.TableOptionCatalog{
		Engines:    make([]domain.EngineOption, 0, 4),
		Charsets:   make([]domain.CharsetOption, 0, 16),
		RowFormats: []string{"DEFAULT", "DYNAMIC", "COMPRESSED", "REDUNDANT", "COMPACT", "FIXED"},
	}

	engineRows, err := m.db.QueryContext(ctx, `
		SELECT ENGINE, SUPPORT = 'DEFAULT'
		FROM information_schema.ENGINES
		WHERE SUPPORT IN ('YES', 'DEFAULT')
		ORDER BY SUPPORT = 'DEFAULT' DESC, ENGINE`)
	if err != nil {
		return catalog, driver.Errorf(driver.CodeQueryFailed, "读取存储引擎列表失败：%v", err)
	}
	defer func() { _ = engineRows.Close() }()
	for engineRows.Next() {
		var engine domain.EngineOption
		if err := engineRows.Scan(&engine.Name, &engine.Default); err != nil {
			return catalog, driver.Errorf(driver.CodeQueryFailed, "读取存储引擎列表失败：%v", err)
		}
		catalog.Engines = append(catalog.Engines, engine)
	}
	if err := engineRows.Err(); err != nil {
		return catalog, driver.Errorf(driver.CodeQueryFailed, "读取存储引擎列表失败：%v", err)
	}

	charsetRows, err := m.db.QueryContext(ctx, `
		SELECT CHARACTER_SET_NAME, DEFAULT_COLLATE_NAME
		FROM information_schema.CHARACTER_SETS
		ORDER BY CHARACTER_SET_NAME = 'utf8mb4' DESC, CHARACTER_SET_NAME`)
	if err != nil {
		return catalog, driver.Errorf(driver.CodeQueryFailed, "读取字符集列表失败：%v", err)
	}
	defer func() { _ = charsetRows.Close() }()
	indexByCharset := make(map[string]int, 16)
	for charsetRows.Next() {
		var name, defaultCollation string
		if err := charsetRows.Scan(&name, &defaultCollation); err != nil {
			return catalog, driver.Errorf(driver.CodeQueryFailed, "读取字符集列表失败：%v", err)
		}
		indexByCharset[name] = len(catalog.Charsets)
		catalog.Charsets = append(catalog.Charsets, domain.CharsetOption{
			Name:       name,
			Collations: []domain.CollationOption{{Name: defaultCollation, Default: true}},
		})
	}
	if err := charsetRows.Err(); err != nil {
		return catalog, driver.Errorf(driver.CodeQueryFailed, "读取字符集列表失败：%v", err)
	}

	collationRows, err := m.db.QueryContext(ctx, `
		SELECT COLLATION_NAME, CHARACTER_SET_NAME
		FROM information_schema.COLLATIONS
		ORDER BY CHARACTER_SET_NAME, COLLATION_NAME`)
	if err != nil {
		return catalog, driver.Errorf(driver.CodeQueryFailed, "读取排序规则列表失败：%v", err)
	}
	defer func() { _ = collationRows.Close() }()
	for collationRows.Next() {
		var name, charset string
		if err := collationRows.Scan(&name, &charset); err != nil {
			return catalog, driver.Errorf(driver.CodeQueryFailed, "读取排序规则列表失败：%v", err)
		}
		position, known := indexByCharset[charset]
		if !known {
			continue
		}
		charsets := &catalog.Charsets[position]
		// 默认排序规则已由 CHARACTER_SETS 预置在首位，这里跳过去重。
		if charsets.Collations[0].Name == name {
			continue
		}
		charsets.Collations = append(charsets.Collations, domain.CollationOption{Name: name})
	}
	if err := collationRows.Err(); err != nil {
		return catalog, driver.Errorf(driver.CodeQueryFailed, "读取排序规则列表失败：%v", err)
	}
	return catalog, nil
}
