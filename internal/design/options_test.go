package design

import (
	"strings"
	"testing"

	"nereusdb/internal/domain"
)

// 表级选项（引擎、字符集、排序规则、行格式、自增值）的 diff 与校验。

func TestBuildAlterTableOptions(t *testing.T) {
	old := []domain.Column{
		{Name: "id", BaseType: "bigint", Nullable: false, Position: 1},
	}
	oldOptions := domain.TableOptions{
		Engine: "InnoDB", Charset: "utf8mb4", Collation: "utf8mb4_0900_ai_ci",
	}

	// 三项都变：引擎、字符集与排序规则一起写出。
	req := ApplyRequest{
		Table:     "t",
		Columns:   []domain.Column{{Name: "id", OrigName: "id", BaseType: "bigint", Nullable: false, Position: 1}},
		Engine:    "MyISAM",
		Charset:   "latin1",
		Collation: "latin1_swedish_ci",
	}
	statements, err := BuildAlter(mysql, old, nil, nil, oldOptions, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 1 ||
		!strings.Contains(statements[0], "ENGINE = MyISAM") ||
		!strings.Contains(statements[0], "DEFAULT CHARACTER SET = latin1 COLLATE = latin1_swedish_ci") {
		t.Errorf("表级选项语句不正确：%v", statements)
	}

	// 只换排序规则：走 DEFAULT COLLATE，不重设字符集。
	req = ApplyRequest{
		Table:     "t",
		Columns:   []domain.Column{{Name: "id", OrigName: "id", BaseType: "bigint", Nullable: false, Position: 1}},
		Engine:    "InnoDB",
		Charset:   "utf8mb4",
		Collation: "utf8mb4_bin",
	}
	statements, err = BuildAlter(mysql, old, nil, nil, oldOptions, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 1 || !strings.Contains(statements[0], "DEFAULT COLLATE = utf8mb4_bin") {
		t.Errorf("仅排序规则变更的语句不正确：%v", statements)
	}
	if strings.Contains(statements[0], "CHARACTER SET") || strings.Contains(statements[0], "ENGINE") {
		t.Errorf("未变化的选项不应写出：%v", statements)
	}

	// 只换行格式：库内读回 Dynamic，前端选 DYNAMIC 视为未变，选 COMPRESSED 才写子句。
	req = ApplyRequest{
		Table:     "t",
		Columns:   []domain.Column{{Name: "id", OrigName: "id", BaseType: "bigint", Nullable: false, Position: 1}},
		Engine:    "InnoDB",
		Charset:   "utf8mb4",
		Collation: "utf8mb4_0900_ai_ci",
		RowFormat: "COMPRESSED",
	}
	statements, err = BuildAlter(mysql, old, nil, nil,
		domain.TableOptions{Engine: "InnoDB", Charset: "utf8mb4", Collation: "utf8mb4_0900_ai_ci", RowFormat: "Dynamic"}, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 1 || !strings.Contains(statements[0], "ROW_FORMAT = COMPRESSED") {
		t.Errorf("行格式变更语句不正确：%v", statements)
	}

	req.RowFormat = "dynamic"
	statements, err = BuildAlter(mysql, old, nil, nil,
		domain.TableOptions{Engine: "InnoDB", Charset: "utf8mb4", Collation: "utf8mb4_0900_ai_ci", RowFormat: "Dynamic"}, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 0 {
		t.Errorf("行格式仅大小写不同不应生成语句：%v", statements)
	}

	// 全部未变（值大小写不同也算相同）时不生成语句。
	req = ApplyRequest{
		Table:     "t",
		Columns:   []domain.Column{{Name: "id", OrigName: "id", BaseType: "bigint", Nullable: false, Position: 1}},
		Engine:    "innodb",
		Charset:   "UTF8MB4",
		Collation: "utf8mb4_0900_ai_ci",
	}
	statements, err = BuildAlter(mysql, old, nil, nil, oldOptions, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 0 {
		t.Errorf("表级选项未变化不应生成语句：%v", statements)
	}
}

func TestBuildAlterTableOptionInvalid(t *testing.T) {
	old := []domain.Column{
		{Name: "id", BaseType: "bigint", Nullable: false, Position: 1},
	}
	columns := []domain.Column{
		{Name: "id", OrigName: "id", BaseType: "bigint", Nullable: false, Position: 1},
	}
	cases := map[string]ApplyRequest{
		"引擎含非法字符":  {Table: "t", Columns: columns, Engine: "InnoDB; DROP TABLE x"},
		"字符集含非法字符": {Table: "t", Columns: columns, Charset: "utf8mb4 COLLATE x"},
		"只给排序规则":   {Table: "t", Columns: columns, Collation: "utf8mb4_bin"},
	}
	for name, req := range cases {
		if _, err := BuildAlter(mysql, old, nil, nil, domain.TableOptions{}, req); err == nil {
			t.Errorf("%s 应当报错", name)
		}
	}
}
