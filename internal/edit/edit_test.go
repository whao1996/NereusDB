package edit

import (
	"strings"
	"testing"

	"nereusdb/internal/sqlkit"
)

func dialect() sqlkit.Dialect { return sqlkit.For("mysql") }

func TestBuildUpdate(t *testing.T) {
	sql, err := BuildUpdate(dialect(), "shop", "orders", []string{"id"}, Update{
		Keys: map[string]Value{"id": {Text: "42"}},
		Changes: map[string]Value{
			"status": {Text: "paid"},
			"amount": {Text: "99.5"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	want := "UPDATE `shop`.`orders` SET `amount` = '99.5', `status` = 'paid' WHERE `id` = '42'"
	if sql != want {
		t.Errorf("语句不符合预期：\n got %s\nwant %s", sql, want)
	}
}

func TestBuildUpdateWithCompositeKeyAndNull(t *testing.T) {
	sql, err := BuildUpdate(dialect(), "", "t", []string{"a", "b"}, Update{
		Keys:    map[string]Value{"a": {Text: "1"}, "b": {Null: true}},
		Changes: map[string]Value{"note": {Null: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sql, "SET `note` = NULL") {
		t.Errorf("NULL 未正确写入：%s", sql)
	}
	if !strings.Contains(sql, "`a` = '1' AND `b` = NULL") {
		t.Errorf("复合主键条件错误：%s", sql)
	}
}

func TestBuildUpdateEscapesLiteral(t *testing.T) {
	sql, err := BuildUpdate(dialect(), "db", "t", []string{"id"}, Update{
		Keys:    map[string]Value{"id": {Text: "1"}},
		Changes: map[string]Value{"name": {Text: `O'Reilly\path`}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sql, `'O\'Reilly\\path'`) {
		t.Errorf("转义不正确：%s", sql)
	}
}

func TestBuildRejectsMissingPrimaryKeyValue(t *testing.T) {
	_, err := BuildUpdate(dialect(), "db", "t", []string{"id"}, Update{
		Keys:    map[string]Value{},
		Changes: map[string]Value{"a": {Text: "1"}},
	})
	if err == nil {
		t.Fatal("缺少主键值应报错")
	}

	_, err = BuildDelete(dialect(), "db", "t", nil, Delete{Keys: map[string]Value{"id": {Text: "1"}}})
	if err == nil {
		t.Fatal("无主键表应拒绝删除")
	}
}

func TestBuildInsert(t *testing.T) {
	sql, err := BuildInsert(dialect(), "shop", "orders", Insert{
		Values: map[string]Value{
			"status": {Text: "new"},
			"id":     {Text: "7"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "INSERT INTO `shop`.`orders` (`id`, `status`) VALUES ('7', 'new')"
	if sql != want {
		t.Errorf("语句不符合预期：\n got %s\nwant %s", sql, want)
	}
}

func TestEmptyChangesRejected(t *testing.T) {
	if _, err := BuildUpdate(dialect(), "db", "t", []string{"id"}, Update{
		Keys: map[string]Value{"id": {Text: "1"}},
	}); err == nil {
		t.Fatal("空更新应报错")
	}
	if _, err := BuildInsert(dialect(), "db", "t", Insert{}); err == nil {
		t.Fatal("空插入应报错")
	}
}
