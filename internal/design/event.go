package design

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"nereusdb/internal/sqlkit"
)

// EventRequest 是事件编辑页提交的结构化定义。
// 与表设计一样，数据库名由调用方单独传入，避免前端把两处写得不一致。
type EventRequest struct {
	Name string `json:"name"`
	// EventType 取 RECURRING 或 ONE TIME。
	EventType string `json:"eventType"`
	// IntervalValue / IntervalField 只在 RECURRING 时使用。
	IntervalValue string `json:"intervalValue"`
	IntervalField string `json:"intervalField"`
	// Starts 必填，Ends 可为空，格式均为 YYYY-MM-DD HH:mm:ss。
	Starts string `json:"starts"`
	Ends   string `json:"ends"`
	// OnCompletion 取 PRESERVE 或 NOT PRESERVE。
	OnCompletion string `json:"onCompletion"`
	// Status 取 ENABLED、DISABLED 或 SLAVESIDE DISABLED。
	Status string `json:"status"`
	// Comment 是事件注释，可为空。
	Comment string `json:"comment"`
	// Body 是 DO 之后的语句体。
	Body string `json:"body"`
	// Create 为 true 时生成 CREATE EVENT（新建事件），否则生成 ALTER EVENT。
	Create bool `json:"create"`
}

// 事件间隔只接受 SQL 允许的简单单位，复合单位（如 DAY_HOUR）取值形态不同，先不做。
var eventIntervalFields = map[string]bool{
	"YEAR": true, "QUARTER": true, "MONTH": true, "WEEK": true,
	"DAY": true, "HOUR": true, "MINUTE": true, "SECOND": true,
}

var eventTimePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$`)

// BuildAlterEvent 生成事件的写库语句：新建走 CREATE EVENT，已存在的走 ALTER EVENT。
// 计划、完成策略、状态与注释都按结构化字段重新拼装，语句体原样放在 DO 之后。
func BuildAlterEvent(req EventRequest, database string, dialect sqlkit.Dialect) (string, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return "", fmt.Errorf("事件名不能为空")
	}
	body := strings.TrimSpace(req.Body)
	if body == "" {
		return "", fmt.Errorf("事件语句不能为空")
	}

	eventType := strings.ToUpper(strings.TrimSpace(req.EventType))
	if eventType == "" {
		eventType = "RECURRING"
	}
	if eventType != "RECURRING" && eventType != "ONE TIME" {
		return "", fmt.Errorf("未知的事件计划类型：%s", req.EventType)
	}

	starts := strings.TrimSpace(req.Starts)
	if starts == "" {
		return "", fmt.Errorf("开始时间不能为空")
	}
	if !eventTimePattern.MatchString(starts) {
		return "", fmt.Errorf("开始时间格式应为 YYYY-MM-DD HH:mm:ss")
	}
	ends := strings.TrimSpace(req.Ends)
	if ends != "" && !eventTimePattern.MatchString(ends) {
		return "", fmt.Errorf("结束时间格式应为 YYYY-MM-DD HH:mm:ss")
	}

	schedule := ""
	if eventType == "ONE TIME" {
		schedule = "AT " + quoteLiteral(starts)
	} else {
		field := strings.ToUpper(strings.TrimSpace(req.IntervalField))
		if !eventIntervalFields[field] {
			return "", fmt.Errorf("未知的间隔单位：%s", req.IntervalField)
		}
		value := strings.TrimSpace(req.IntervalValue)
		number, err := strconv.Atoi(value)
		if err != nil || number <= 0 {
			return "", fmt.Errorf("间隔值必须是正整数")
		}
		schedule = fmt.Sprintf("EVERY %d %s STARTS %s", number, field, quoteLiteral(starts))
		if ends != "" {
			schedule += " ENDS " + quoteLiteral(ends)
		}
	}

	onCompletion := strings.ToUpper(strings.TrimSpace(req.OnCompletion))
	switch onCompletion {
	case "", "PRESERVE":
		onCompletion = "PRESERVE"
	case "NOT PRESERVE":
		onCompletion = "NOT PRESERVE"
	default:
		return "", fmt.Errorf("未知的完成策略：%s", req.OnCompletion)
	}

	status := ""
	switch strings.ToUpper(strings.TrimSpace(req.Status)) {
	case "ENABLED", "ENABLE", "":
		status = "ENABLE"
	case "DISABLED", "DISABLE":
		status = "DISABLE"
	case "SLAVESIDE DISABLED", "DISABLE ON SLAVE":
		status = "DISABLE ON SLAVE"
	default:
		return "", fmt.Errorf("未知的事件状态：%s", req.Status)
	}

	target := dialect.QuoteIdent(name)
	if database != "" {
		target = dialect.QuoteIdent(database) + "." + target
	}

	verb := "ALTER EVENT"
	if req.Create {
		verb = "CREATE EVENT"
	}
	lines := []string{
		verb + " " + target,
		"  ON SCHEDULE " + schedule,
		"  ON COMPLETION " + onCompletion,
		"  " + status,
		"  COMMENT " + quoteLiteral(req.Comment),
		"  DO " + body,
	}
	return strings.Join(lines, "\n"), nil
}
