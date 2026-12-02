package design

import (
	"strings"
	"testing"

	"nereusdb/internal/sqlkit"
)

func TestBuildAlterEventRecurring(t *testing.T) {
	statement, err := BuildAlterEvent(EventRequest{
		Name:          "ev_purge_old_audit",
		EventType:     "RECURRING",
		IntervalValue: "1",
		IntervalField: "DAY",
		Starts:        "2026-11-19 14:50:44",
		Ends:          "2026-12-31 00:00:00",
		OnCompletion:  "NOT PRESERVE",
		Status:        "DISABLED",
		Comment:       "清理 90 天前的审计日志",
		Body:          "DELETE FROM order_audit WHERE created_at < NOW() - INTERVAL 90 DAY",
	}, "demo", sqlkit.For("mysql"))
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"ALTER EVENT `demo`.`ev_purge_old_audit`",
		"ON SCHEDULE EVERY 1 DAY STARTS '2026-11-19 14:50:44' ENDS '2026-12-31 00:00:00'",
		"ON COMPLETION NOT PRESERVE",
		"DISABLE",
		"COMMENT '清理 90 天前的审计日志'",
		"DO DELETE FROM order_audit",
	} {
		if !strings.Contains(statement, want) {
			t.Errorf("语句缺少 %q：\n%s", want, statement)
		}
	}
}

func TestBuildAlterEventOneTime(t *testing.T) {
	statement, err := BuildAlterEvent(EventRequest{
		Name:         "ev_once",
		EventType:    "ONE TIME",
		Starts:       "2026-12-01 00:00:00",
		OnCompletion: "PRESERVE",
		Status:       "ENABLED",
		Body:         "SELECT 1",
	}, "demo", sqlkit.For("mysql"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(statement, "ON SCHEDULE AT '2026-12-01 00:00:00'") {
		t.Errorf("一次性事件应使用 AT 计划：\n%s", statement)
	}
	if !strings.Contains(statement, "\n  ENABLE\n") {
		t.Errorf("状态未落到 ENABLE：\n%s", statement)
	}
}

func TestBuildAlterEventRejectsBadInput(t *testing.T) {
	cases := []struct {
		name string
		req  EventRequest
	}{
		{"缺少语句体", EventRequest{Name: "ev", Starts: "2026-11-19 14:50:44"}},
		{"间隔值非法", EventRequest{Name: "ev", IntervalValue: "x", IntervalField: "DAY", Starts: "2026-11-19 14:50:44", Body: "SELECT 1"}},
		{"间隔单位非法", EventRequest{Name: "ev", IntervalValue: "1", IntervalField: "FORTNIGHT", Starts: "2026-11-19 14:50:44", Body: "SELECT 1"}},
		{"时间格式非法", EventRequest{Name: "ev", IntervalValue: "1", IntervalField: "DAY", Starts: "2026/11/19", Body: "SELECT 1"}},
	}
	for _, tc := range cases {
		if _, err := BuildAlterEvent(tc.req, "demo", sqlkit.For("mysql")); err == nil {
			t.Errorf("%s：应当报错", tc.name)
		}
	}
}
