package domain

// EventDesign 是定时事件的结构化定义，供事件编辑页回填表单。
// 字段取自 information_schema.EVENTS，Body 是 DO 之后的语句体。
type EventDesign struct {
	Name string `json:"name"`
	// EventType 取 RECURRING（按间隔重复）或 ONE TIME（到点执行一次）。
	EventType string `json:"eventType"`
	// OnCompletion 取 PRESERVE 或 NOT PRESERVE。
	OnCompletion string `json:"onCompletion"`
	// Status 取 ENABLED、DISABLED 或 SLAVESIDE DISABLED。
	Status string `json:"status"`
	// IntervalValue 与 IntervalField 只在 RECURRING 时有意义。
	IntervalValue string `json:"intervalValue"`
	IntervalField string `json:"intervalField"`
	// Starts 与 Ends 是 MySQL 日期时间格式的字符串，Ends 可为空。
	Starts string `json:"starts"`
	Ends   string `json:"ends"`
	// Comment 是事件注释，可为空。
	Comment string `json:"comment"`
	// Body 是事件执行的语句体。
	Body string `json:"body"`
}
