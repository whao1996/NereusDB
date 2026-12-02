package service

import "testing"

func TestRewriteCreateTableHeader(t *testing.T) {
	ddl := "CREATE TABLE `table_op` (\n  `id` int NOT NULL,\n  PRIMARY KEY (`id`)\n) ENGINE=InnoDB"
	got, err := rewriteCreateTable(ddl, "table_op", "nereus_it", "`nereus_it`.`table_op_copy`")
	if err != nil {
		t.Fatal(err)
	}
	want := "CREATE TABLE `nereus_it`.`table_op_copy` (\n  `id` int NOT NULL,\n  PRIMARY KEY (`id`)\n) ENGINE=InnoDB"
	if got != want {
		t.Errorf("头部应改写为新限定名，实际：%s", got)
	}
}

func TestRewriteCreateTableForeignKeyConstraint(t *testing.T) {
	// 外键约束名在同一库内必须唯一，副本应加 _copy 后缀，
	// 引用其他表的 REFERENCES 保持不变。
	ddl := "CREATE TABLE `t1` (\n  `id` int NOT NULL,\n  CONSTRAINT `fk_parent` FOREIGN KEY (`id`) REFERENCES `parent` (`pid`)\n) ENGINE=InnoDB"
	got, err := rewriteCreateTable(ddl, "t1", "db", "`db`.`t1_copy`")
	if err != nil {
		t.Fatal(err)
	}
	want := "CREATE TABLE `db`.`t1_copy` (\n  `id` int NOT NULL,\n  CONSTRAINT `fk_parent_copy` FOREIGN KEY (`id`) REFERENCES `parent` (`pid`)\n) ENGINE=InnoDB"
	if got != want {
		t.Errorf("约束名应加后缀且引用不变，实际：%s", got)
	}
}

func TestRewriteCreateTableSelfReference(t *testing.T) {
	// 自引用外键应改为指向副本自身。
	ddl := "CREATE TABLE `t1` (\n  `id` int NOT NULL,\n  `pid` int NULL,\n  CONSTRAINT `fk_self` FOREIGN KEY (`pid`) REFERENCES `t1` (`id`)\n) ENGINE=InnoDB"
	got, err := rewriteCreateTable(ddl, "t1", "db", "`db`.`t1_copy`")
	if err != nil {
		t.Fatal(err)
	}
	want := "CREATE TABLE `db`.`t1_copy` (\n  `id` int NOT NULL,\n  `pid` int NULL,\n  CONSTRAINT `fk_self_copy` FOREIGN KEY (`pid`) REFERENCES `db`.`t1_copy` (`id`)\n) ENGINE=InnoDB"
	if got != want {
		t.Errorf("自引用应指向副本，实际：%s", got)
	}
}

func TestRewriteCreateTableCrossDatabaseReference(t *testing.T) {
	// 跨库限定的自引用形式同样要改写，指向其他库的引用保持不变。
	ddl := "CREATE TABLE `t1` (\n  CONSTRAINT `a` FOREIGN KEY (`x`) REFERENCES `other`.`t1` (`x`),\n  CONSTRAINT `b` FOREIGN KEY (`id`) REFERENCES `db`.`t1` (`id`)\n) ENGINE=InnoDB"
	got, err := rewriteCreateTable(ddl, "t1", "db", "`db`.`t1_copy`")
	if err != nil {
		t.Fatal(err)
	}
	want := "CREATE TABLE `db`.`t1_copy` (\n  CONSTRAINT `a_copy` FOREIGN KEY (`x`) REFERENCES `other`.`t1` (`x`),\n  CONSTRAINT `b_copy` FOREIGN KEY (`id`) REFERENCES `db`.`t1_copy` (`id`)\n) ENGINE=InnoDB"
	if got != want {
		t.Errorf("跨库限定自引用应改写、他库引用应保留，实际：%s", got)
	}
}

func TestRewriteCreateTableCommentKeepsName(t *testing.T) {
	// 注释与默认值里出现的原表名文本不应被误改。
	ddl := "CREATE TABLE `t1` (\n  `c` varchar(10) DEFAULT 't1' COMMENT 'backup of t1'\n) ENGINE=InnoDB COMMENT='t1'"
	got, err := rewriteCreateTable(ddl, "t1", "db", "`db`.`t1_copy`")
	if err != nil {
		t.Fatal(err)
	}
	want := "CREATE TABLE `db`.`t1_copy` (\n  `c` varchar(10) DEFAULT 't1' COMMENT 'backup of t1'\n) ENGINE=InnoDB COMMENT='t1'"
	if got != want {
		t.Errorf("注释内容不应被改写，实际：%s", got)
	}
}

func TestRewriteCreateTableUnrecognized(t *testing.T) {
	if _, err := rewriteCreateTable("SELECT 1", "t1", "db", "`db`.`t1_copy`"); err == nil {
		t.Fatal("无法识别的语句应报错")
	}
}
