package sqlkit

import "testing"

func TestSplitBasic(t *testing.T) {
	statements := Split("select 1; select 2;")
	if len(statements) != 2 {
		t.Fatalf("应切成 2 条，实际 %d：%+v", len(statements), statements)
	}
	if statements[0].SQL != "select 1" || statements[1].SQL != "select 2" {
		t.Errorf("切分结果不符合预期：%+v", statements)
	}
}

func TestSplitIgnoresSeparatorsInLiterals(t *testing.T) {
	cases := []string{
		"select ';' as a;",
		"select `a;b` from t;",
		`select "x;y" from t;`,
		"select 'it''s; ok' from t;",
	}
	for _, sql := range cases {
		if got := Split(sql); len(got) != 1 {
			t.Errorf("%q 应切成 1 条，实际 %d：%+v", sql, len(got), got)
		}
	}
}

func TestSplitDropsComments(t *testing.T) {
	cases := []string{
		"-- 只有注释，没有语句\n",
		"/* 块注释 ; 里也有分号 */",
		"# 井号注释 ;\n",
	}
	for _, sql := range cases {
		if got := Split(sql); len(got) != 0 {
			t.Errorf("%q 不应产生语句，实际 %+v", sql, got)
		}
	}

	got := Split("-- 注释 ;\nselect 1; /* 尾注释 ; */")
	if len(got) != 1 || got[0].SQL != "select 1" {
		t.Errorf("注释应被剔除，实际 %+v", got)
	}
}

func TestSplitDelimiterDirective(t *testing.T) {
	input := `DELIMITER $$
CREATE PROCEDURE p()
BEGIN
  SELECT 1;
  SELECT 2;
END$$
DELIMITER ;
SELECT 3;`

	got := Split(input)
	if len(got) != 2 {
		t.Fatalf("应切成 2 条，实际 %d：%+v", len(got), got)
	}
	if got[0].Risk != RiskDDL {
		t.Errorf("存储过程应判为 DDL，实际 %s", got[0].Risk)
	}
	if got[1].SQL != "SELECT 3" || got[1].Risk != RiskRead {
		t.Errorf("第二条语句不符合预期：%+v", got[1])
	}
}

func TestSplitKeepsUnterminatedStatement(t *testing.T) {
	got := Split("select 1")
	if len(got) != 1 || got[0].SQL != "select 1" {
		t.Errorf("末尾无分号的语句应保留：%+v", got)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		sql  string
		want Risk
	}{
		{"select * from t", RiskRead},
		{"  -- 注释\n select 1", RiskRead},
		{"(select 1)", RiskRead},
		{"show tables", RiskRead},
		{"explain select 1", RiskRead},
		{"select * from t into outfile '/tmp/x'", RiskWrite},
		{"select * from t for update", RiskWrite},
		{"select 'for update' from t", RiskRead},
		{"insert into t values (1)", RiskWrite},
		{"update t set a = 1", RiskWrite},
		{"delete from t", RiskWrite},
		{"create table t (id int)", RiskDDL},
		{"alter table t add c int", RiskDDL},
		{"drop table t", RiskDDL},
		{"truncate table t", RiskDDL},
		{"set names utf8mb4", RiskSession},
		{"begin", RiskSession},
		{"call p()", RiskUnknown},
		{"with x as (select 1) select * from x", RiskRead},
		{"with x as (select 1) delete from t", RiskWrite},
		{"select update_time from t", RiskRead},
	}

	for _, tc := range cases {
		if got := Classify(tc.sql); got != tc.want {
			t.Errorf("%q 应判为 %s，实际 %s", tc.sql, tc.want, got)
		}
	}
}

func TestRiskNeedsUnlock(t *testing.T) {
	if RiskRead.NeedsUnlock() || RiskSession.NeedsUnlock() {
		t.Error("读语句与会话语句不应要求解锁")
	}
	if !RiskWrite.NeedsUnlock() || !RiskDDL.NeedsUnlock() || !RiskUnknown.NeedsUnlock() {
		t.Error("写、DDL 与未知语句必须要求解锁")
	}
}

func TestDialect(t *testing.T) {
	d := For("mysql")
	if d.Name() != "mysql" {
		t.Errorf("方言名错误：%s", d.Name())
	}
	if got := d.QuoteIdent("a`b"); got != "`a``b`" {
		t.Errorf("标识符转义错误：%s", got)
	}
	if got := d.LimitOffset(10, 0); got != "LIMIT 10" {
		t.Errorf("分页语句错误：%s", got)
	}
	if got := d.LimitOffset(10, 20); got != "LIMIT 10 OFFSET 20" {
		t.Errorf("分页语句错误：%s", got)
	}
}
