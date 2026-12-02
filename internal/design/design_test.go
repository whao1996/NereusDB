package design

import (
	"strings"
	"testing"

	"nereusdb/internal/domain"
	"nereusdb/internal/sqlkit"
)

var mysql = sqlkit.For("mysql")

func col(name string) domain.Column {
	return domain.Column{Name: name, OrigName: name}
}

func TestBuildAlterNoChange(t *testing.T) {
	old := []domain.Column{
		{Name: "id", BaseType: "bigint", Nullable: false, Key: "PRI", Extra: "auto_increment", Position: 1},
		{Name: "name", BaseType: "varchar", Length: 64, Nullable: false, Position: 2},
	}
	req := ApplyRequest{
		Table: "t",
		Columns: []domain.Column{
			{Name: "id", OrigName: "id", BaseType: "bigint", Nullable: false, Extra: "auto_increment", Position: 1},
			{Name: "name", OrigName: "name", BaseType: "varchar", Length: 64, Nullable: false, Position: 2},
		},
		PrimaryKey: []string{"id"},
	}
	statements, err := BuildAlter(mysql, old, nil, nil, domain.TableOptions{}, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 0 {
		t.Errorf("无变更时应返回空，实际：%v", statements)
	}
}

func TestBuildAlterAddColumn(t *testing.T) {
	old := []domain.Column{
		{Name: "id", BaseType: "bigint", Nullable: false, Position: 1},
	}
	req := ApplyRequest{
		Table: "t",
		Columns: []domain.Column{
			{Name: "id", OrigName: "id", BaseType: "bigint", Nullable: false, Position: 1},
			{Name: "email", BaseType: "varchar", Length: 255, Nullable: false, Comment: "邮箱", Position: 2},
		},
		PrimaryKey: []string{"id"},
	}
	statements, err := BuildAlter(mysql, old, nil, nil, domain.TableOptions{}, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 1 {
		t.Fatalf("应生成 1 条语句，实际 %d", len(statements))
	}
	sql := statements[0]
	if !strings.Contains(sql, "ADD COLUMN `email` varchar(255) NOT NULL COMMENT '邮箱' AFTER `id`") {
		t.Errorf("新增列语句不正确：%s", sql)
	}
}

func TestBuildAlterDropColumn(t *testing.T) {
	old := []domain.Column{
		{Name: "id", BaseType: "bigint", Nullable: false, Position: 1},
		{Name: "obsolete", BaseType: "varchar", Length: 32, Position: 2},
	}
	req := ApplyRequest{
		Table: "t",
		Columns: []domain.Column{
			{Name: "id", OrigName: "id", BaseType: "bigint", Nullable: false, Position: 1},
		},
		PrimaryKey: []string{"id"},
	}
	statements, err := BuildAlter(mysql, old, nil, nil, domain.TableOptions{}, req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(statements[0], "DROP COLUMN `obsolete`") {
		t.Errorf("删除列语句不正确：%s", statements[0])
	}
}

func TestBuildAlterRenameColumn(t *testing.T) {
	old := []domain.Column{
		{Name: "id", BaseType: "bigint", Nullable: false, Position: 1},
		{Name: "old_name", BaseType: "varchar", Length: 32, Position: 2},
	}
	req := ApplyRequest{
		Table: "t",
		Columns: []domain.Column{
			{Name: "id", OrigName: "id", BaseType: "bigint", Nullable: false, Position: 1},
			{Name: "new_name", OrigName: "old_name", BaseType: "varchar", Length: 32, Position: 2},
		},
		PrimaryKey: []string{"id"},
	}
	statements, err := BuildAlter(mysql, old, nil, nil, domain.TableOptions{}, req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(statements[0], "CHANGE COLUMN `old_name` `new_name` varchar(32)") {
		t.Errorf("重命名语句不正确：%s", statements[0])
	}
}

func TestBuildAlterModifyColumn(t *testing.T) {
	old := []domain.Column{
		{Name: "id", BaseType: "bigint", Nullable: false, Position: 1},
		{Name: "amount", BaseType: "decimal", Length: 10, Decimals: 2, Nullable: false, Position: 2},
	}
	req := ApplyRequest{
		Table: "t",
		Columns: []domain.Column{
			{Name: "id", OrigName: "id", BaseType: "bigint", Nullable: false, Position: 1},
			{Name: "amount", OrigName: "amount", BaseType: "decimal", Length: 12, Decimals: 2, Nullable: false, Position: 2},
		},
		PrimaryKey: []string{"id"},
	}
	statements, err := BuildAlter(mysql, old, nil, nil, domain.TableOptions{}, req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(statements[0], "MODIFY COLUMN `amount` decimal(12,2) NOT NULL") {
		t.Errorf("修改列语句不正确：%s", statements[0])
	}
}

func TestBuildAlterPrimaryKeyChange(t *testing.T) {
	old := []domain.Column{
		{Name: "id", BaseType: "bigint", Nullable: false, Position: 1},
		{Name: "code", BaseType: "varchar", Length: 32, Nullable: false, Key: "UNI", Position: 2},
	}
	req := ApplyRequest{
		Table: "t",
		Columns: []domain.Column{
			{Name: "id", OrigName: "id", BaseType: "bigint", Nullable: false, Position: 1},
			{Name: "code", OrigName: "code", BaseType: "varchar", Length: 32, Nullable: false, Position: 2},
		},
		PrimaryKey: []string{"code"},
	}
	statements, err := BuildAlter(mysql, old, nil, nil, domain.TableOptions{}, req)
	if err != nil {
		t.Fatal(err)
	}
	sql := statements[0]
	if !strings.Contains(sql, "DROP PRIMARY KEY") || !strings.Contains(sql, "ADD PRIMARY KEY (`code`)") {
		t.Errorf("主键变更语句不正确：%s", sql)
	}
}

// TestBuildAlterPrimaryKeyOnly 未变动列不应因主键变更被连带 MODIFY：
// 复合主键去掉一列时，语句只应包含主键子句。
func TestBuildAlterPrimaryKeyOnly(t *testing.T) {
	old := []domain.Column{
		{Name: "id", BaseType: "bigint", Nullable: false, Position: 1},
		{Name: "project_id", BaseType: "bigint", Nullable: false, Key: "PRI", Position: 2},
		{Name: "name", BaseType: "varchar", Length: 64, Nullable: true, Position: 3},
	}
	req := ApplyRequest{
		Table: "t",
		Columns: []domain.Column{
			{Name: "id", OrigName: "id", BaseType: "bigint", Nullable: false, Position: 1},
			{Name: "project_id", OrigName: "project_id", BaseType: "bigint", Nullable: false, Position: 2},
			{Name: "name", OrigName: "name", BaseType: "varchar", Length: 64, Nullable: true, Position: 3},
		},
		PrimaryKey: []string{"id"},
	}
	statements, err := BuildAlter(mysql, old, nil, nil, domain.TableOptions{}, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 1 {
		t.Fatalf("应只生成一条语句，实际 %d", len(statements))
	}
	sql := statements[0]
	if !strings.Contains(sql, "DROP PRIMARY KEY") || !strings.Contains(sql, "ADD PRIMARY KEY (`id`)") {
		t.Errorf("应包含主键子句：%s", sql)
	}
	if strings.Contains(sql, "MODIFY COLUMN") || strings.Contains(sql, "FIRST") || strings.Contains(sql, " AFTER ") {
		t.Errorf("未变动的列不应生成 MODIFY/位置子句：%s", sql)
	}
}

func TestBuildAlterIndexAddChangeDrop(t *testing.T) {
	old := []domain.Column{
		{Name: "id", BaseType: "bigint", Nullable: false, Key: "PRI", Position: 1},
		{Name: "a", BaseType: "int", Nullable: true, Position: 2},
		{Name: "b", BaseType: "int", Nullable: true, Position: 3},
	}
	columns := []domain.Column{
		{Name: "id", OrigName: "id", BaseType: "bigint", Nullable: false, Position: 1},
		{Name: "a", OrigName: "a", BaseType: "int", Nullable: true, Position: 2},
		{Name: "b", OrigName: "b", BaseType: "int", Nullable: true, Position: 3},
	}
	oldIndexes := []domain.Index{
		{Name: "PRIMARY", Unique: true, Kind: "UNIQUE", Columns: []string{"id"}, Type: "BTREE"},
		{Name: "idx_a", Kind: "NORMAL", Columns: []string{"a"}, Type: "BTREE"},
		{Name: "uk_b", Unique: true, Kind: "UNIQUE", Columns: []string{"b"}, Type: "BTREE"},
		{Name: "idx_old", Kind: "NORMAL", Columns: []string{"a", "b"}, Type: "BTREE"},
	}

	req := ApplyRequest{
		Table:      "t",
		Columns:    columns,
		PrimaryKey: []string{"id"},
		Indexes: []domain.Index{
			// 未变化，不应出现在语句里。
			{Name: "idx_a", Kind: "NORMAL", Columns: []string{"a"}, Type: "BTREE"},
			// 唯一性变化 → DROP + ADD。
			{Name: "uk_b", Kind: "NORMAL", Columns: []string{"b"}, Type: "BTREE"},
			// 新增，带降序与注释。
			{Name: "idx_new", Kind: "NORMAL", Columns: []string{"b", "a"}, Descending: []bool{true, false}, Type: "BTREE", Comment: "新索引"},
		},
	}

	statements, err := BuildAlter(mysql, old, oldIndexes, nil, domain.TableOptions{}, req)
	if err != nil {
		t.Fatal(err)
	}
	sql := statements[0]
	if strings.Contains(sql, "idx_a") {
		t.Errorf("未变化的索引不应出现：%s", sql)
	}
	if !strings.Contains(sql, "DROP INDEX `idx_old`") {
		t.Errorf("缺少删除旧索引：%s", sql)
	}
	if !strings.Contains(sql, "DROP INDEX `uk_b`") || !strings.Contains(sql, "ADD INDEX `uk_b` (`b` ASC) USING BTREE") {
		t.Errorf("索引类型变化应删旧建新：%s", sql)
	}
	if !strings.Contains(sql, "ADD INDEX `idx_new` (`b` DESC, `a` ASC) USING BTREE COMMENT '新索引'") {
		t.Errorf("新增索引定义不正确：%s", sql)
	}
	if strings.Contains(sql, "PRIMARY") {
		t.Errorf("主键索引应由主键子句管理：%s", sql)
	}
}

func TestBuildAlterIndexUnchangedNoStatement(t *testing.T) {
	old := []domain.Column{
		{Name: "id", BaseType: "bigint", Nullable: false, Key: "PRI", Position: 1},
		{Name: "a", BaseType: "int", Nullable: true, Position: 2},
	}
	columns := []domain.Column{
		{Name: "id", OrigName: "id", BaseType: "bigint", Nullable: false, Position: 1},
		{Name: "a", OrigName: "a", BaseType: "int", Nullable: true, Position: 2},
	}
	oldIndexes := []domain.Index{
		{Name: "idx_a", Kind: "NORMAL", Columns: []string{"a"}, Type: "BTREE"},
	}
	req := ApplyRequest{
		Table:      "t",
		Columns:    columns,
		PrimaryKey: []string{"id"},
		// 方法缺省与库内 BTREE 等价，不应产生语句。
		Indexes: []domain.Index{{Name: "idx_a", Kind: "NORMAL", Columns: []string{"a"}}},
	}
	statements, err := BuildAlter(mysql, old, oldIndexes, nil, domain.TableOptions{}, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 0 {
		t.Errorf("索引无变化时不应生成语句：%v", statements)
	}
}

func TestBuildAlterForeignKeyAddChangeDrop(t *testing.T) {
	old := []domain.Column{
		{Name: "id", BaseType: "bigint", Nullable: false, Position: 1},
		{Name: "product_id", BaseType: "bigint", Nullable: true, Position: 2},
		{Name: "tag_id", BaseType: "bigint", Nullable: true, Position: 3},
	}
	columns := []domain.Column{
		{Name: "id", OrigName: "id", BaseType: "bigint", Nullable: false, Position: 1},
		{Name: "product_id", OrigName: "product_id", BaseType: "bigint", Nullable: true, Position: 2},
		{Name: "tag_id", OrigName: "tag_id", BaseType: "bigint", Nullable: true, Position: 3},
	}
	oldForeignKeys := []domain.ForeignKey{
		// 未变化：库内是 NO ACTION，前端给 RESTRICT，MySQL 里等价，不应产生语句。
		{
			Name: "fk_keep", Columns: []string{"product_id"},
			RefDatabase: "demo", RefTable: "products", RefColumns: []string{"id"},
			OnDelete: "NO ACTION", OnUpdate: "NO ACTION",
		},
		// 删除规则变化 → DROP + ADD。
		{
			Name: "fk_change", Columns: []string{"tag_id"},
			RefDatabase: "demo", RefTable: "tags", RefColumns: []string{"id"},
			OnDelete: "RESTRICT", OnUpdate: "RESTRICT",
		},
		// 被移除 → DROP。
		{
			Name: "fk_old", Columns: []string{"tag_id"},
			RefDatabase: "demo", RefTable: "tags", RefColumns: []string{"id"},
		},
	}

	req := ApplyRequest{
		Table:      "t",
		Database:   "demo",
		Columns:    columns,
		PrimaryKey: []string{"id"},
		ForeignKeys: []domain.ForeignKey{
			{
				Name: "fk_keep", Columns: []string{"product_id"},
				RefDatabase: "demo", RefTable: "products", RefColumns: []string{"id"},
				OnDelete: "RESTRICT", OnUpdate: "RESTRICT",
			},
			{
				Name: "fk_change", Columns: []string{"tag_id"},
				RefDatabase: "", RefTable: "tags", RefColumns: []string{"id"},
				OnDelete: "CASCADE", OnUpdate: "RESTRICT",
			},
			{
				Name: "fk_new", Columns: []string{"product_id", "tag_id"},
				RefDatabase: "other", RefTable: "rel", RefColumns: []string{"pid", "tid"},
				OnDelete: "SET NULL", OnUpdate: "CASCADE",
			},
		},
	}

	statements, err := BuildAlter(mysql, old, nil, oldForeignKeys, domain.TableOptions{}, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 1 {
		t.Fatalf("应合并为一条 ALTER：%v", statements)
	}
	sql := statements[0]

	if strings.Contains(sql, "fk_keep") {
		t.Errorf("未变化的外键不应出现：%s", sql)
	}
	if !strings.Contains(sql, "DROP FOREIGN KEY `fk_change`") ||
		!strings.Contains(sql, "DROP FOREIGN KEY `fk_old`") {
		t.Errorf("缺少删除外键子句：%s", sql)
	}
	// 同库引用省略库名，动作只写非默认值。
	if !strings.Contains(sql, "ADD CONSTRAINT `fk_change` FOREIGN KEY (`tag_id`) REFERENCES `tags` (`id`) ON DELETE CASCADE") {
		t.Errorf("外键改动子句不正确：%s", sql)
	}
	if !strings.Contains(sql, "ADD CONSTRAINT `fk_new` FOREIGN KEY (`product_id`, `tag_id`) REFERENCES `other`.`rel` (`pid`, `tid`) ON DELETE SET NULL ON UPDATE CASCADE") {
		t.Errorf("跨库外键子句不正确：%s", sql)
	}
	// 同一批 ALTER 里必须先删后加，否则同名外键会因重名失败。
	if strings.Index(sql, "DROP FOREIGN KEY") > strings.Index(sql, "ADD CONSTRAINT") {
		t.Errorf("外键子句应先 DROP 后 ADD：%s", sql)
	}
}

func TestBuildAlterForeignKeyUnchangedNoStatement(t *testing.T) {
	old := []domain.Column{
		{Name: "id", BaseType: "bigint", Nullable: false, Key: "PRI", Position: 1},
	}
	columns := []domain.Column{
		{Name: "id", OrigName: "id", BaseType: "bigint", Nullable: false, Position: 1},
	}
	// 库内读回带库名与 NO ACTION，前端回传同库空库名与 RESTRICT，都应视为未变化。
	oldForeignKeys := []domain.ForeignKey{
		{
			Name: "fk_pt", Columns: []string{"id"},
			RefDatabase: "demo", RefTable: "products", RefColumns: []string{"id"},
			OnDelete: "NO ACTION", OnUpdate: "NO ACTION",
		},
	}
	req := ApplyRequest{
		Table:      "t",
		Database:   "demo",
		Columns:    columns,
		PrimaryKey: []string{"id"},
		ForeignKeys: []domain.ForeignKey{
			{
				Name: "fk_pt", Columns: []string{"id"},
				RefDatabase: "", RefTable: "products", RefColumns: []string{"id"},
				OnDelete: "RESTRICT", OnUpdate: "RESTRICT",
			},
		},
	}
	statements, err := BuildAlter(mysql, old, nil, oldForeignKeys, domain.TableOptions{}, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 0 {
		t.Errorf("外键无变化时不应生成语句：%v", statements)
	}
}

func TestBuildTriggersAddChangeDrop(t *testing.T) {
	old := []domain.Trigger{
		{
			Name: "trg_keep", Timing: "AFTER", Event: "INSERT",
			Statement: "BEGIN\n  SET NEW.status = 'kept';\nEND",
		},
		{
			Name: "trg_drop", Timing: "BEFORE", Event: "DELETE",
			Statement: "BEGIN\n  SET @deleted = 1;\nEND",
		},
		{
			Name: "trg_change", Timing: "AFTER", Event: "UPDATE",
			Statement: "BEGIN\n  SET @old = 1;\nEND",
		},
	}
	next := []domain.Trigger{
		// 未变化：语句仅有 CRLF 与末尾分号差异，不应重建。
		{
			Name: "trg_keep", Timing: "after", Event: "insert",
			Statement: "BEGIN\r\n  SET NEW.status = 'kept';\r\nEND;",
		},
		// 只改语句体，按删旧建新处理。
		{
			Name: "trg_change", Timing: "AFTER", Event: "UPDATE",
			Statement: "BEGIN\n  SET @old = 2;\nEND",
		},
		// 新增。
		{
			Name: "trg_new", Timing: "BEFORE", Event: "INSERT",
			Statement: "BEGIN\n  SET NEW.amount = 0;\nEND",
		},
	}

	drops, creates, err := BuildTriggers(mysql, "orders", old, next)
	if err != nil {
		t.Fatal(err)
	}

	if len(drops) != 2 {
		t.Fatalf("应生成 2 条 DROP，实际 %d：%v", len(drops), drops)
	}
	if drops[0] != "DROP TRIGGER IF EXISTS `trg_change`" ||
		drops[1] != "DROP TRIGGER IF EXISTS `trg_drop`" {
		t.Errorf("DROP 语句不正确：%v", drops)
	}

	if len(creates) != 2 {
		t.Fatalf("应生成 2 条 CREATE，实际 %d：%v", len(creates), creates)
	}
	if !strings.HasPrefix(creates[0], "CREATE TRIGGER `trg_change` AFTER UPDATE ON `orders` FOR EACH ROW\n") {
		t.Errorf("CREATE 语句头部不正确：%s", creates[0])
	}
	if !strings.Contains(creates[0], "SET @old = 2;") {
		t.Errorf("CREATE 语句体不正确：%s", creates[0])
	}
	if !strings.HasPrefix(creates[1], "CREATE TRIGGER `trg_new` BEFORE INSERT ON `orders` FOR EACH ROW\n") {
		t.Errorf("新增触发器语句不正确：%s", creates[1])
	}
}

func TestBuildTriggersUnchangedNoStatement(t *testing.T) {
	old := []domain.Trigger{
		{
			Name: "trg_audit", Timing: "AFTER", Event: "INSERT",
			Statement: "BEGIN\n  INSERT INTO audit VALUES (NEW.id);\nEND",
		},
	}
	next := []domain.Trigger{
		{
			Name: "trg_audit", Timing: "AFTER", Event: "INSERT",
			Statement: "BEGIN\n  INSERT INTO audit VALUES (NEW.id);\nEND",
		},
	}
	drops, creates, err := BuildTriggers(mysql, "orders", old, next)
	if err != nil {
		t.Fatal(err)
	}
	if len(drops) != 0 || len(creates) != 0 {
		t.Errorf("触发器无变化时不应生成语句：drops=%v creates=%v", drops, creates)
	}
}

func TestBuildTriggersNilSkipsDiff(t *testing.T) {
	old := []domain.Trigger{{Name: "trg", Timing: "AFTER", Event: "INSERT", Statement: "BEGIN\n  SET @a = 1;\nEND"}}
	drops, creates, err := BuildTriggers(mysql, "orders", old, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(drops) != 0 || len(creates) != 0 {
		t.Errorf("未管理触发器时不应删除已有触发器：drops=%v creates=%v", drops, creates)
	}
}

func TestBuildTriggersValidation(t *testing.T) {
	cases := []struct {
		name  string
		next  []domain.Trigger
		wants string
	}{
		{
			name:  "空名称",
			next:  []domain.Trigger{{Name: " ", Timing: "AFTER", Event: "INSERT", Statement: "BEGIN\n  SET @a = 1;\nEND"}},
			wants: "名称不能为空",
		},
		{
			name: "名称重复",
			next: []domain.Trigger{
				{Name: "trg", Timing: "AFTER", Event: "INSERT", Statement: "BEGIN\n  SET @a = 1;\nEND"},
				{Name: "TRG", Timing: "AFTER", Event: "UPDATE", Statement: "BEGIN\n  SET @a = 2;\nEND"},
			},
			wants: "名称重复",
		},
		{
			name:  "非法时机",
			next:  []domain.Trigger{{Name: "trg", Timing: "INSTEAD OF", Event: "INSERT", Statement: "BEGIN\n  SET @a = 1;\nEND"}},
			wants: "BEFORE 或 AFTER",
		},
		{
			name:  "非法事件",
			next:  []domain.Trigger{{Name: "trg", Timing: "AFTER", Event: "TRUNCATE", Statement: "BEGIN\n  SET @a = 1;\nEND"}},
			wants: "INSERT、UPDATE 或 DELETE",
		},
		{
			name:  "空语句",
			next:  []domain.Trigger{{Name: "trg", Timing: "AFTER", Event: "INSERT", Statement: "  ;  "}},
			wants: "语句不能为空",
		},
		{
			name: "同槽位冲突",
			next: []domain.Trigger{
				{Name: "trg_a", Timing: "AFTER", Event: "INSERT", Statement: "BEGIN\n  SET @a = 1;\nEND"},
				{Name: "trg_b", Timing: "AFTER", Event: "INSERT", Statement: "BEGIN\n  SET @a = 2;\nEND"},
			},
			wants: "同一时机与事件只能有一个触发器",
		},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			_, _, err := BuildTriggers(mysql, "orders", nil, item.next)
			if err == nil {
				t.Fatalf("应返回校验错误，实际通过")
			}
			if !strings.Contains(err.Error(), item.wants) {
				t.Errorf("错误信息应包含 %q，实际：%v", item.wants, err)
			}
		})
	}
}

func TestColumnDefCharsetCollation(t *testing.T) {
	column := domain.Column{
		Name: "title", BaseType: "varchar", Length: 128, Nullable: true,
		Charset: "utf8mb4", Collation: "utf8mb4_bin",
	}
	def := columnDef(mysql, column)
	if !strings.Contains(def, "varchar(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NULL") {
		t.Errorf("字符集与排序规则子句不正确：%s", def)
	}

	// 数值类型声明列级字符集是非法 SQL，必须忽略。
	numeric := domain.Column{Name: "id", BaseType: "bigint", Nullable: false, Charset: "utf8mb4"}
	if strings.Contains(columnDef(mysql, numeric), "CHARACTER SET") {
		t.Errorf("数值类型不应生成字符集子句：%s", columnDef(mysql, numeric))
	}
}

func TestColumnDefAutoIncrementAndOnUpdate(t *testing.T) {
	column := domain.Column{
		Name: "created_at", BaseType: "datetime", Nullable: false,
		Default: strPtr("CURRENT_TIMESTAMP"), Extra: "DEFAULT_GENERATED on update CURRENT_TIMESTAMP",
	}
	def := columnDef(mysql, column)
	if !strings.Contains(def, "DEFAULT CURRENT_TIMESTAMP") ||
		!strings.Contains(def, "ON UPDATE CURRENT_TIMESTAMP") {
		t.Errorf("自动更新时间子句不正确：%s", def)
	}

	autoIncr := domain.Column{Name: "id", BaseType: "bigint", Nullable: false, Extra: "auto_increment"}
	if !strings.Contains(columnDef(mysql, autoIncr), " AUTO_INCREMENT") {
		t.Errorf("自增子句不正确：%s", columnDef(mysql, autoIncr))
	}
}

func TestColumnChangedExtraFlags(t *testing.T) {
	base := domain.Column{Name: "id", BaseType: "bigint", Nullable: false}
	withExtra := base
	withExtra.Extra = "auto_increment"
	if !columnChanged(base, withExtra) {
		t.Error("自增标志变化未被识别为变更")
	}
	// 驱动原始 Extra 带 DEFAULT_GENERATED 前缀，派生标志相同则不算变更。
	raw := domain.Column{Name: "created_at", BaseType: "datetime", Nullable: false, Extra: "DEFAULT_GENERATED on update CURRENT_TIMESTAMP"}
	normalized := domain.Column{Name: "created_at", BaseType: "datetime", Nullable: false, Extra: "on update CURRENT_TIMESTAMP"}
	if columnChanged(raw, normalized) {
		t.Error("Extra 前缀差异不应误报为变更")
	}
	// 字符集变化。
	cs := domain.Column{Name: "title", BaseType: "varchar", Length: 32, Nullable: true, Charset: "utf8mb4"}
	plain := domain.Column{Name: "title", BaseType: "varchar", Length: 32, Nullable: true}
	if !columnChanged(plain, cs) {
		t.Error("字符集变化未被识别为变更")
	}
	// 普通列回传前端默认的 generationType=virtual（基线为空串）不应误报。
	virtual := domain.Column{Name: "id", BaseType: "bigint", Nullable: false, GenerationType: "virtual"}
	if columnChanged(base, virtual) {
		t.Error("非生成列的 generationType 默认值不应误报为变更")
	}
	// 生成列的表达式/类型变化仍要识别为变更。
	oldGen := domain.Column{Name: "v", BaseType: "int", Generated: true, GenerationType: "virtual", GenerationExpr: "a+1"}
	newGen := domain.Column{Name: "v", BaseType: "int", Generated: true, GenerationType: "virtual", GenerationExpr: "a+2"}
	if !columnChanged(oldGen, newGen) {
		t.Error("生成列表达式变化未被识别为变更")
	}
}

func TestBuildAlterUnsignedAndDefault(t *testing.T) {
	old := []domain.Column{
		{Name: "id", BaseType: "bigint", Nullable: false, Position: 1},
	}
	req := ApplyRequest{
		Table: "t",
		Columns: []domain.Column{
			{Name: "id", OrigName: "id", BaseType: "bigint", Nullable: false, Position: 1},
			{
				Name: "total", OrigName: "", BaseType: "bigint", Unsigned: true, Nullable: false,
				Default: strPtr("0"), Position: 2,
			},
			{
				Name: "created_at", OrigName: "", BaseType: "datetime", Nullable: false,
				Default: strPtr("CURRENT_TIMESTAMP"), Position: 3,
			},
		},
		PrimaryKey: []string{"id"},
	}
	statements, err := BuildAlter(mysql, old, nil, nil, domain.TableOptions{}, req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(statements[0], "`total` bigint UNSIGNED NOT NULL DEFAULT '0'") {
		t.Errorf("unsigned 与普通默认值语句不正确：%s", statements[0])
	}
	if !strings.Contains(statements[0], "`created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP") {
		t.Errorf("关键字默认值应裸输出：%s", statements[0])
	}
}

func TestBuildAlterGeneratedColumn(t *testing.T) {
	old := []domain.Column{
		{Name: "a", BaseType: "int", Nullable: false, Position: 1},
		{Name: "b", BaseType: "int", Nullable: false, Position: 2},
	}
	req := ApplyRequest{
		Table: "t",
		Columns: []domain.Column{
			{Name: "a", OrigName: "a", BaseType: "int", Nullable: false, Position: 1},
			{Name: "b", OrigName: "b", BaseType: "int", Nullable: false, Position: 2},
			{
				Name: "sum", BaseType: "int", Generated: true, GenerationType: "stored",
				GenerationExpr: "a + b", Position: 3,
			},
		},
		PrimaryKey: nil,
	}
	statements, err := BuildAlter(mysql, old, nil, nil, domain.TableOptions{}, req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(statements[0], "`sum` int GENERATED ALWAYS AS (a + b) STORED") {
		t.Errorf("生成列语句不正确：%s", statements[0])
	}
}

func TestBuildAlterAutoIncrementOnly(t *testing.T) {
	old := []domain.Column{
		{Name: "id", BaseType: "bigint", Nullable: false, Extra: "auto_increment", Position: 1},
	}
	next := uint64(603156213584031745)
	req := ApplyRequest{
		Table: "t",
		Columns: []domain.Column{
			{Name: "id", OrigName: "id", BaseType: "bigint", Nullable: false, Extra: "auto_increment", Position: 1},
		},
		AutoIncrement: &next,
	}
	statements, err := BuildAlter(mysql, old, nil, nil, domain.TableOptions{AutoIncrement: 101}, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 1 || !strings.Contains(statements[0], "AUTO_INCREMENT = 603156213584031745") {
		t.Errorf("仅自增值变更应生成独立语句：%v", statements)
	}

	// 值未变化时不生成任何语句。
	same := uint64(101)
	req.AutoIncrement = &same
	statements, err = BuildAlter(mysql, old, nil, nil, domain.TableOptions{AutoIncrement: 101}, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 0 {
		t.Errorf("自增值未变化不应生成语句：%v", statements)
	}
}

func strPtr(value string) *string {
	return &value
}
