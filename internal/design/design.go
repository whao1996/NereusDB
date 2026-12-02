// Package design 把表设计器的列集合差异翻译成 ALTER TABLE 语句。
//
// 只负责生成语句与校验，不负责执行与事务：执行由 service 层编排，
// 这样只读拦截、错误转译与缓存刷新都集中在一处。
package design

import (
	"fmt"
	"sort"
	"strings"

	"nereusdb/internal/domain"
	"nereusdb/internal/sqlkit"
)

// ApplyRequest 是前端提交的期望列集合。
type ApplyRequest struct {
	Table      string          `json:"table"`
	Columns    []domain.Column `json:"columns"`    // 已编辑，含 OrigName
	PrimaryKey []string        `json:"primaryKey"` // 期望主键列，可空
	// Indexes 是期望的二级索引集合，不含 PRIMARY（主键由 PrimaryKey 管理）。
	Indexes []domain.Index `json:"indexes,omitempty"`
	// ForeignKeys 是期望的外键集合。外键的 RefDatabase 为空表示与本表同库。
	ForeignKeys []domain.ForeignKey `json:"foreignKeys,omitempty"`
	// Triggers 是期望的触发器集合。触发器不属于 ALTER TABLE 子句，
	// 由 BuildTriggers 单独生成 DROP/CREATE 语句。
	Triggers []domain.Trigger `json:"triggers,omitempty"`
	// Database 是本表所在库，由 service 层回填，用于归一化外键的引用库。
	Database string `json:"database,omitempty"`
	// AutoIncrement 是期望的下一个自增值（表级 AUTO_INCREMENT），nil 表示不修改。
	AutoIncrement *uint64 `json:"autoIncrement,omitempty"`
	// Engine/Charset/Collation/RowFormat 是期望的表级选项，空串表示不修改。
	// 与新鲜的当前值比较，未变化时不会产生子句。
	Engine    string `json:"engine,omitempty"`
	Charset   string `json:"charset,omitempty"`
	Collation string `json:"collation,omitempty"`
	RowFormat string `json:"rowFormat,omitempty"`
}

// Result 是执行结果。
type Result struct {
	Statements []string `json:"statements"`
	Affected   int64    `json:"affected"`
}

// 无长度/精度参数的类型，生成列定义时不拼括号。
var noLengthTypes = map[string]bool{
	"bigint": true, "int": true, "integer": true, "smallint": true, "tinyint": true,
	"mediumint": true, "date": true, "datetime": true, "timestamp": true, "time": true,
	"year": true, "json": true, "text": true, "tinytext": true, "mediumtext": true,
	"longtext": true, "blob": true, "tinyblob": true, "mediumblob": true, "longblob": true,
	"geometry": true, "point": true, "linestring": true, "polygon": true,
	"multipoint": true, "multilinestring": true, "multipolygon": true, "geometrycollection": true,
}

// BuildAlter 对比旧列与期望列，生成 ALTER TABLE 语句列表。
// 无任何变更时返回空切片。old、oldIndexes 与 oldForeignKeys 是 service 层从数据库
// 新鲜读取的 diff 基线，oldOptions 是当前表级选项，用于判断引擎、字符集、排序规则
// 与自增值是否需要写进语句。
func BuildAlter(dialect sqlkit.Dialect, old []domain.Column, oldIndexes []domain.Index, oldForeignKeys []domain.ForeignKey, oldOptions domain.TableOptions, req ApplyRequest) ([]string, error) {
	if strings.TrimSpace(req.Table) == "" {
		return nil, fmt.Errorf("表名不能为空")
	}
	// 表级选项会原样拼进 DDL，先挡掉非法字符。
	options, err := tableOptionNames(req)
	if err != nil {
		return nil, err
	}

	oldByName := make(map[string]domain.Column, len(old))
	oldByOrig := make(map[string]domain.Column, len(old))
	for _, column := range old {
		oldByName[column.Name] = column
		oldByOrig[column.Name] = column
	}

	// 新列集合（期望列名），与重命名来源集合。
	newNames := make(map[string]bool, len(req.Columns))
	renamedAway := make(map[string]bool)
	for _, column := range req.Columns {
		newNames[column.Name] = true
	}

	clauses := make([]string, 0, len(req.Columns)+len(old)+1)

	// prev 追踪期望顺序中，前一个会在语句执行后仍存在的列名，
	// 用于生成 AFTER 子句把列归位。
	prevExisting := ""

	for _, column := range req.Columns {
		orig := column.OrigName
		if orig == "" {
			orig = column.Name
		}
		oldColumn, existed := oldByOrig[orig]
		def := columnDef(dialect, column)

		switch {
		case !existed:
			// 新增列。
			clauses = append(clauses, "ADD COLUMN "+def+positionClause(dialect, prevExisting))
		case orig != column.Name:
			// 重命名。
			renamedAway[orig] = true
			clauses = append(clauses, fmt.Sprintf("CHANGE COLUMN %s %s%s",
				dialect.QuoteIdent(orig), def, positionClause(dialect, prevExisting)))
		case columnChanged(oldColumn, column) || oldColumn.Position != column.Position:
			// 修改定义或重排位置。
			clauses = append(clauses, "MODIFY COLUMN "+def+positionClause(dialect, prevExisting))
		}
		prevExisting = column.Name
	}

	// 删除：旧列既不在新集合，也不是被重命名走的。
	var dropNames []string
	for _, oldColumn := range old {
		if newNames[oldColumn.Name] || renamedAway[oldColumn.Name] {
			continue
		}
		dropNames = append(dropNames, oldColumn.Name)
	}
	sort.Strings(dropNames)
	for _, name := range dropNames {
		clauses = append(clauses, "DROP COLUMN "+dialect.QuoteIdent(name))
	}

	// 主键变更。
	pkClauses := primaryKeyClauses(dialect, old, req.PrimaryKey)
	clauses = append(clauses, pkClauses...)

	// 二级索引变更。PRIMARY 由主键子句管理，这里跳过。
	// nil 表示调用方不管理索引，不做 diff 以免误删全部索引。
	if req.Indexes != nil {
		clauses = append(clauses, indexClauses(dialect, oldIndexes, req.Indexes)...)
	}

	// 外键变更。外键依赖列与索引，放在列、索引变更之后。
	if req.ForeignKeys != nil {
		clauses = append(clauses, foreignKeyClauses(dialect, oldForeignKeys, req.ForeignKeys, req.Database)...)
	}

	// 表级选项：存储引擎、字符集、排序规则与自增值。
	clauses = append(clauses, tableOptionClauses(oldOptions, options)...)

	if len(clauses) == 0 {
		return nil, nil
	}

	return []string{fmt.Sprintf("ALTER TABLE %s\n  %s", dialect.QuoteIdent(req.Table), strings.Join(clauses, ",\n  "))}, nil
}

// columnDef 生成单列的完整定义片段（不含 ADD/MODIFY 等动词与位置子句）。
func columnDef(dialect sqlkit.Dialect, column domain.Column) string {
	var builder strings.Builder
	builder.WriteString(dialect.QuoteIdent(column.Name))
	builder.WriteByte(' ')

	if column.Generated {
		// 生成列：GENERATED ALWAYS AS (expr) VIRTUAL|STORED。
		builder.WriteString(typeSQL(column))
		if column.Unsigned {
			builder.WriteString(" UNSIGNED")
		}
		builder.WriteString(" GENERATED ALWAYS AS (")
		builder.WriteString(column.GenerationExpr)
		builder.WriteString(") ")
		if column.GenerationType == "stored" {
			builder.WriteString("STORED")
		} else {
			builder.WriteString("VIRTUAL")
		}
		return builder.String()
	}

	builder.WriteString(typeSQL(column))
	if column.Unsigned {
		builder.WriteString(" UNSIGNED")
	}
	// 字符集与排序规则仅对字符串族类型有效，空值表示跟随表默认。
	if hasCharset(column) {
		if column.Charset != "" {
			builder.WriteString(" CHARACTER SET ")
			builder.WriteString(column.Charset)
		}
		if column.Collation != "" {
			builder.WriteString(" COLLATE ")
			builder.WriteString(column.Collation)
		}
	}
	if column.Nullable {
		builder.WriteString(" NULL")
	} else {
		builder.WriteString(" NOT NULL")
	}
	if column.Default != nil {
		builder.WriteString(" DEFAULT ")
		builder.WriteString(defaultSQL(*column.Default))
	}
	extra := strings.ToLower(column.Extra)
	if strings.Contains(extra, "auto_increment") {
		builder.WriteString(" AUTO_INCREMENT")
	}
	if strings.Contains(extra, "on update") {
		builder.WriteString(" ON UPDATE CURRENT_TIMESTAMP")
	}
	if column.Comment != "" {
		builder.WriteString(" COMMENT ")
		builder.WriteString(quoteLiteral(column.Comment))
	}
	return builder.String()
}

// hasCharset 判断该类型是否支持列级字符集。blob 族与二进制族没有字符集，
// 数值/时间类型在列级声明字符集是非法 SQL。
func hasCharset(column domain.Column) bool {
	switch strings.ToLower(column.BaseType) {
	case "char", "varchar", "tinytext", "text", "mediumtext", "longtext", "enum", "set":
		return true
	}
	return false
}

// typeSQL 输出类型名及括号参数。enum/set 等无结构化拆分能力的类型
// 直接回写原始 DataType。
func typeSQL(column domain.Column) string {
	base := strings.ToLower(column.BaseType)
	if base == "" {
		// 无 BaseType 时退化为原始类型串（例如 enum/set）。
		if column.DataType != "" {
			return column.DataType
		}
		return "varchar(255)"
	}
	switch base {
	case "enum", "set":
		return column.DataType
	}
	if noLengthTypes[base] {
		return base
	}
	if column.Length <= 0 {
		return base
	}
	if column.Decimals > 0 {
		return fmt.Sprintf("%s(%d,%d)", base, column.Length, column.Decimals)
	}
	return fmt.Sprintf("%s(%d)", base, column.Length)
}

// defaultSQL 生成 DEFAULT 子句的值部分。关键字默认值裸输出，普通值转义。
func defaultSQL(value string) string {
	upper := strings.ToUpper(strings.TrimSpace(value))
	switch upper {
	case "CURRENT_TIMESTAMP", "CURRENT_TIMESTAMP()", "CURRENT_DATE", "CURRENT_TIME",
		"CURRENT_DATE()", "CURRENT_TIME()", "NULL":
		return upper
	}
	return quoteLiteral(value)
}

// positionClause 生成 FIRST / AFTER prev 子句，prev 为空表示置于首位。
func positionClause(dialect sqlkit.Dialect, prev string) string {
	if prev == "" {
		return " FIRST"
	}
	return " AFTER " + dialect.QuoteIdent(prev)
}

// primaryKeyClauses 对比旧主键与新主键，生成 DROP/ADD PRIMARY KEY 子句。
func primaryKeyClauses(dialect sqlkit.Dialect, old []domain.Column, newPK []string) []string {
	var oldPK []string
	for _, column := range old {
		if column.Key == "PRI" {
			oldPK = append(oldPK, column.Name)
		}
	}
	sort.Strings(oldPK)
	sortedNew := append([]string(nil), newPK...)
	sort.Strings(sortedNew)

	if equalStrings(oldPK, sortedNew) {
		return nil
	}

	clauses := []string{"DROP PRIMARY KEY"}
	if len(sortedNew) > 0 {
		quoted := make([]string, len(sortedNew))
		for index, name := range sortedNew {
			quoted[index] = dialect.QuoteIdent(name)
		}
		clauses = append(clauses, "ADD PRIMARY KEY ("+strings.Join(quoted, ", ")+")")
	}
	return clauses
}

// columnChanged 判断列的定义（除名称、位置外）是否发生变化。
// Extra 通过派生标志比较，避免驱动原始串（如 DEFAULT_GENERATED 前缀）造成误报。
// 生成列的类型/表达式仅在生成列范围内比较：普通列前端会回传默认的
// generationType=virtual，而基线为空串，直接比较会把所有列误判为已变化。
func columnChanged(oldColumn, newColumn domain.Column) bool {
	if oldColumn.Generated != newColumn.Generated {
		return true
	}
	if newColumn.Generated &&
		(oldColumn.GenerationType != newColumn.GenerationType ||
			oldColumn.GenerationExpr != newColumn.GenerationExpr) {
		return true
	}
	return oldColumn.BaseType != newColumn.BaseType ||
		oldColumn.Length != newColumn.Length ||
		oldColumn.Decimals != newColumn.Decimals ||
		oldColumn.Unsigned != newColumn.Unsigned ||
		oldColumn.Nullable != newColumn.Nullable ||
		!equalStringPtr(oldColumn.Default, newColumn.Default) ||
		oldColumn.Comment != newColumn.Comment ||
		oldColumn.Charset != newColumn.Charset ||
		oldColumn.Collation != newColumn.Collation ||
		hasAutoIncrement(oldColumn) != hasAutoIncrement(newColumn) ||
		hasOnUpdateTS(oldColumn) != hasOnUpdateTS(newColumn)
}

// hasAutoIncrement 判断列是否自增。
func hasAutoIncrement(column domain.Column) bool {
	return strings.Contains(strings.ToLower(column.Extra), "auto_increment")
}

// hasOnUpdateTS 判断列是否带 ON UPDATE CURRENT_TIMESTAMP。
func hasOnUpdateTS(column domain.Column) bool {
	return strings.Contains(strings.ToLower(column.Extra), "on update")
}

// indexClauses 对比旧索引与期望索引，生成 DROP/ADD INDEX 子句。
// PRIMARY 由主键子句管理，两侧都跳过。改名按「删旧建新」处理。
func indexClauses(dialect sqlkit.Dialect, old []domain.Index, next []domain.Index) []string {
	oldByName := make(map[string]domain.Index, len(old))
	for _, index := range old {
		if isPrimaryIndex(index.Name) {
			continue
		}
		oldByName[index.Name] = index
	}
	nextByName := make(map[string]bool, len(next))
	for _, index := range next {
		if !isPrimaryIndex(index.Name) {
			nextByName[index.Name] = true
		}
	}

	var drops, adds []string
	for _, index := range next {
		if isPrimaryIndex(index.Name) {
			continue
		}
		previous, existed := oldByName[index.Name]
		if existed && sameIndex(previous, index) {
			continue
		}
		if existed {
			drops = append(drops, "DROP INDEX "+dialect.QuoteIdent(index.Name))
		}
		adds = append(adds, "ADD "+indexDef(dialect, index))
	}
	for _, index := range old {
		if isPrimaryIndex(index.Name) || nextByName[index.Name] {
			continue
		}
		drops = append(drops, "DROP INDEX "+dialect.QuoteIdent(index.Name))
	}
	// 先删后加：同一批 ALTER 里同名的 DROP 与 ADD 才能落到同一个索引名上。
	return append(drops, adds...)
}

// indexDef 生成索引定义片段（不含 ADD 动词）。
func indexDef(dialect sqlkit.Dialect, index domain.Index) string {
	kind := indexKind(index)
	prefix := "INDEX "
	switch kind {
	case "UNIQUE":
		prefix = "UNIQUE INDEX "
	case "FULLTEXT":
		prefix = "FULLTEXT INDEX "
	case "SPATIAL":
		prefix = "SPATIAL INDEX "
	}

	var builder strings.Builder
	builder.WriteString(prefix)
	builder.WriteString(dialect.QuoteIdent(index.Name))
	builder.WriteString(" (")
	for position, column := range index.Columns {
		if position > 0 {
			builder.WriteString(", ")
		}
		builder.WriteString(dialect.QuoteIdent(column))
		if position < len(index.Descending) && index.Descending[position] {
			builder.WriteString(" DESC")
		} else {
			builder.WriteString(" ASC")
		}
	}
	builder.WriteString(")")

	if method := indexMethod(index); method != "" {
		builder.WriteString(" USING ")
		builder.WriteString(method)
	}
	if index.Comment != "" {
		builder.WriteString(" COMMENT ")
		builder.WriteString(quoteLiteral(index.Comment))
	}
	return builder.String()
}

// sameIndex 判断两个索引的对外定义是否一致（忽略 PRIMARY 与大小写差异）。
func sameIndex(previous, next domain.Index) bool {
	if indexKind(previous) != indexKind(next) || previous.Comment != next.Comment {
		return false
	}
	if len(previous.Columns) != len(next.Columns) {
		return false
	}
	for position := range previous.Columns {
		if previous.Columns[position] != next.Columns[position] {
			return false
		}
		before := position < len(previous.Descending) && previous.Descending[position]
		after := position < len(next.Descending) && next.Descending[position]
		if before != after {
			return false
		}
	}
	return indexMethodNormalized(previous) == indexMethodNormalized(next)
}

// indexMethodNormalized 用于比较：普通/唯一索引缺省方法等价于 BTREE。
func indexMethodNormalized(index domain.Index) string {
	if method := indexMethod(index); method != "" {
		return method
	}
	switch indexKind(index) {
	case "FULLTEXT", "SPATIAL":
		return ""
	}
	return "BTREE"
}

// indexKind 归并索引类型，空值按唯一标志回退。
func indexKind(index domain.Index) string {
	kind := strings.ToUpper(strings.TrimSpace(index.Kind))
	if kind == "" {
		if index.Unique {
			return "UNIQUE"
		}
		return "NORMAL"
	}
	return kind
}

// indexMethod 只保留 BTREE/HASH，全文与空间索引没有方法之分。
func indexMethod(index domain.Index) string {
	switch indexKind(index) {
	case "FULLTEXT", "SPATIAL":
		return ""
	}
	method := strings.ToUpper(strings.TrimSpace(index.Type))
	if method == "BTREE" || method == "HASH" {
		return method
	}
	return ""
}

func isPrimaryIndex(name string) bool {
	return strings.EqualFold(name, "PRIMARY")
}

// foreignKeyClauses 对比旧外键与期望外键，生成 DROP/ADD 子句。
// MySQL 不支持给外键改名，改名按「删旧建新」处理。
func foreignKeyClauses(dialect sqlkit.Dialect, old []domain.ForeignKey, next []domain.ForeignKey, database string) []string {
	oldByName := make(map[string]domain.ForeignKey, len(old))
	for _, fk := range old {
		oldByName[fk.Name] = fk
	}
	nextByName := make(map[string]bool, len(next))
	for _, fk := range next {
		nextByName[fk.Name] = true
	}

	var drops, adds []string
	for _, fk := range next {
		previous, existed := oldByName[fk.Name]
		if existed && sameForeignKey(previous, fk, database) {
			continue
		}
		if existed {
			drops = append(drops, "DROP FOREIGN KEY "+dialect.QuoteIdent(fk.Name))
		}
		adds = append(adds, "ADD "+foreignKeyDef(dialect, fk, database))
	}
	for _, fk := range old {
		if nextByName[fk.Name] {
			continue
		}
		drops = append(drops, "DROP FOREIGN KEY "+dialect.QuoteIdent(fk.Name))
	}
	// 先删后加：同名外键的改动必须落在同一个约束名上。
	return append(drops, adds...)
}

// foreignKeyDef 生成外键定义片段（不含 ADD 动词）。
func foreignKeyDef(dialect sqlkit.Dialect, fk domain.ForeignKey, database string) string {
	var builder strings.Builder
	builder.WriteString("CONSTRAINT ")
	builder.WriteString(dialect.QuoteIdent(fk.Name))
	builder.WriteString(" FOREIGN KEY (")
	writeIdentList(&builder, dialect, fk.Columns)
	builder.WriteString(") REFERENCES ")
	// 引用本表所在库时省略库名，生成的 SQL 更干净，也便于跨库外键。
	if refDatabase := normalizeReferenceDatabase(fk.RefDatabase, database); refDatabase != "" {
		builder.WriteString(dialect.QuoteIdent(refDatabase))
		builder.WriteByte('.')
	}
	builder.WriteString(dialect.QuoteIdent(fk.RefTable))
	builder.WriteString(" (")
	writeIdentList(&builder, dialect, fk.RefColumns)
	builder.WriteString(")")
	if rule := normalizedForeignKeyRule(fk.OnDelete); rule != "" {
		builder.WriteString(" ON DELETE ")
		builder.WriteString(rule)
	}
	if rule := normalizedForeignKeyRule(fk.OnUpdate); rule != "" {
		builder.WriteString(" ON UPDATE ")
		builder.WriteString(rule)
	}
	return builder.String()
}

// sameForeignKey 判断两个外键的对外定义是否一致。
// 引用库按「空 = 与本表同库」归一化，动作按 MySQL 等价规则归一化。
func sameForeignKey(previous, next domain.ForeignKey, database string) bool {
	if normalizedForeignKeyRule(previous.OnDelete) != normalizedForeignKeyRule(next.OnDelete) ||
		normalizedForeignKeyRule(previous.OnUpdate) != normalizedForeignKeyRule(next.OnUpdate) {
		return false
	}
	if normalizeReferenceDatabase(previous.RefDatabase, database) !=
		normalizeReferenceDatabase(next.RefDatabase, database) {
		return false
	}
	if !strings.EqualFold(previous.RefTable, next.RefTable) {
		return false
	}
	return equalStrings(previous.Columns, next.Columns) &&
		equalStrings(previous.RefColumns, next.RefColumns)
}

// normalizeReferenceDatabase 把「与本表同库」统一成空串，避免空值与库名被当成两种定义。
func normalizeReferenceDatabase(refDatabase, database string) string {
	value := strings.TrimSpace(refDatabase)
	if value == "" || strings.EqualFold(value, database) {
		return ""
	}
	return value
}

// normalizedForeignKeyRule 归一化外键动作。
// 空、RESTRICT 与 NO ACTION 在 MySQL 里等价，统一视为默认值，生成时省略。
func normalizedForeignKeyRule(rule string) string {
	value := strings.ToUpper(strings.Join(strings.Fields(rule), " "))
	switch value {
	case "", "RESTRICT", "NO ACTION":
		return ""
	}
	return value
}

// BuildTriggers 对比旧触发器与期望触发器，生成 DROP 与 CREATE 语句。
//
// 触发器不属于 ALTER TABLE 子句，必须作为独立语句执行：返回的 drops 应在结构
// 变更之前执行，creates 在结构变更之后执行。这样删列、改列名不会因旧触发器
// 仍引用该列而失败，新触发器也能引用到变更后的列。
// next 为 nil 表示调用方不管理触发器，此时不做任何 diff。
func BuildTriggers(dialect sqlkit.Dialect, table string, old, next []domain.Trigger) (drops, creates []string, err error) {
	if next == nil {
		return nil, nil, nil
	}
	if strings.TrimSpace(table) == "" {
		return nil, nil, fmt.Errorf("表名不能为空")
	}

	desired := make([]domain.Trigger, 0, len(next))
	seenName := make(map[string]bool, len(next))
	// MySQL 限制同一张表的同一时机与事件只能有一个触发器，提前拦下而不是让执行报错。
	seenSlot := make(map[string]string, len(next))
	for _, trigger := range next {
		name := strings.TrimSpace(trigger.Name)
		if name == "" {
			return nil, nil, fmt.Errorf("触发器名称不能为空")
		}
		if len([]rune(name)) > 64 {
			return nil, nil, fmt.Errorf("触发器名称 %s 超过 64 个字符", name)
		}
		key := strings.ToLower(name)
		if seenName[key] {
			return nil, nil, fmt.Errorf("触发器名称重复：%s", name)
		}
		seenName[key] = true

		timing := normalizeTriggerTiming(trigger.Timing)
		if timing == "" {
			return nil, nil, fmt.Errorf("触发器 %s 的时机只能是 BEFORE 或 AFTER", name)
		}
		event := normalizeTriggerEvent(trigger.Event)
		if event == "" {
			return nil, nil, fmt.Errorf("触发器 %s 的事件只能是 INSERT、UPDATE 或 DELETE", name)
		}
		statement := normalizeTriggerStatement(trigger.Statement)
		if statement == "" {
			return nil, nil, fmt.Errorf("触发器 %s 的语句不能为空", name)
		}

		slot := timing + " " + event
		if other, conflict := seenSlot[slot]; conflict {
			return nil, nil, fmt.Errorf("同一时机与事件只能有一个触发器：%s 与 %s 都是 %s %s", other, name, timing, event)
		}
		seenSlot[slot] = name

		desired = append(desired, domain.Trigger{
			Name:      name,
			Timing:    timing,
			Event:     event,
			Statement: statement,
		})
	}

	oldByName := make(map[string]domain.Trigger, len(old))
	for _, trigger := range old {
		oldByName[trigger.Name] = trigger
	}

	nextNames := make(map[string]bool, len(desired))
	for _, trigger := range desired {
		nextNames[trigger.Name] = true
		previous, existed := oldByName[trigger.Name]
		if existed && sameTrigger(previous, trigger) {
			continue
		}
		// MySQL 没有 ALTER TRIGGER，改动只能删旧建新。
		if existed {
			drops = append(drops, "DROP TRIGGER IF EXISTS "+dialect.QuoteIdent(trigger.Name))
		}
		creates = append(creates, createTriggerSQL(dialect, table, trigger))
	}
	for _, trigger := range old {
		if nextNames[trigger.Name] {
			continue
		}
		drops = append(drops, "DROP TRIGGER IF EXISTS "+dialect.QuoteIdent(trigger.Name))
	}
	return drops, creates, nil
}

// createTriggerSQL 生成单条 CREATE TRIGGER 语句。语句体按用户输入的原文写出，
// 多条语句需自行用 BEGIN … END 包裹。
func createTriggerSQL(dialect sqlkit.Dialect, table string, trigger domain.Trigger) string {
	var builder strings.Builder
	builder.WriteString("CREATE TRIGGER ")
	builder.WriteString(dialect.QuoteIdent(trigger.Name))
	builder.WriteByte(' ')
	builder.WriteString(trigger.Timing)
	builder.WriteByte(' ')
	builder.WriteString(trigger.Event)
	builder.WriteString(" ON ")
	builder.WriteString(dialect.QuoteIdent(table))
	builder.WriteString(" FOR EACH ROW\n")
	builder.WriteString(trigger.Statement)
	return builder.String()
}

// sameTrigger 判断两个触发器的对外定义是否一致。
// 语句按归一化文本比较，避免行尾空白、换行风格与末尾分号造成无意义重建。
func sameTrigger(previous, next domain.Trigger) bool {
	return normalizeTriggerTiming(previous.Timing) == normalizeTriggerTiming(next.Timing) &&
		normalizeTriggerEvent(previous.Event) == normalizeTriggerEvent(next.Event) &&
		normalizeTriggerStatement(previous.Statement) == normalizeTriggerStatement(next.Statement)
}

// normalizeTriggerTiming 归一化触发时机，非法值返回空串。
func normalizeTriggerTiming(value string) string {
	timing := strings.ToUpper(strings.TrimSpace(value))
	switch timing {
	case "BEFORE", "AFTER":
		return timing
	}
	return ""
}

// normalizeTriggerEvent 归一化触发事件，非法值返回空串。
func normalizeTriggerEvent(value string) string {
	event := strings.ToUpper(strings.TrimSpace(value))
	switch event {
	case "INSERT", "UPDATE", "DELETE":
		return event
	}
	return ""
}

// normalizeTriggerStatement 统一换行、去掉行尾空白与末尾分号。
func normalizeTriggerStatement(text string) string {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	lines := strings.Split(normalized, "\n")
	for index, line := range lines {
		lines[index] = strings.TrimRight(line, " \t")
	}
	normalized = strings.TrimSpace(strings.Join(lines, "\n"))
	return strings.TrimSpace(strings.TrimSuffix(normalized, ";"))
}

// writeIdentList 按 "a, b" 形式写出一组带引号的标识符。
func writeIdentList(builder *strings.Builder, dialect sqlkit.Dialect, names []string) {
	for position, name := range names {
		if position > 0 {
			builder.WriteString(", ")
		}
		builder.WriteString(dialect.QuoteIdent(name))
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		if a[index] != b[index] {
			return false
		}
	}
	return true
}

func equalStringPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func quoteLiteral(text string) string {
	var builder strings.Builder
	builder.Grow(len(text) + 2)
	builder.WriteByte('\'')

	for _, r := range text {
		switch r {
		case '\\':
			builder.WriteString(`\\`)
		case '\'':
			builder.WriteString(`\'`)
		case 0:
			builder.WriteString(`\0`)
		case '\n':
			builder.WriteString(`\n`)
		case '\r':
			builder.WriteString(`\r`)
		case 0x1a:
			builder.WriteString(`\Z`)
		default:
			builder.WriteRune(r)
		}
	}

	builder.WriteByte('\'')
	return builder.String()
}
