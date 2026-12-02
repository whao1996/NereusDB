// Package sqlkit 提供与具体数据库无关的 SQL 文本处理：语句切分、风险分级、方言。
//
// 这一层不做连接、不碰驱动，只处理字符串。
package sqlkit

import "strings"

// Risk 是语句的风险等级。
type Risk int

const (
	RiskRead Risk = iota
	RiskWrite
	RiskDDL
	RiskSession
	RiskUnknown
)

func (r Risk) String() string {
	switch r {
	case RiskRead:
		return "read"
	case RiskWrite:
		return "write"
	case RiskDDL:
		return "ddl"
	case RiskSession:
		return "session"
	default:
		return "unknown"
	}
}

// NeedsUnlock 表示只读连接执行该等级语句前必须先解锁。
func (r Risk) NeedsUnlock() bool {
	return r == RiskWrite || r == RiskDDL || r == RiskUnknown
}

var readKeywords = map[string]bool{
	"SELECT": true, "SHOW": true, "DESCRIBE": true, "DESC": true, "EXPLAIN": true,
}

var writeKeywords = map[string]bool{
	"INSERT": true, "UPDATE": true, "DELETE": true, "REPLACE": true,
	"LOAD": true, "HANDLER": true, "IMPORT": true,
}

var ddlKeywords = map[string]bool{
	"CREATE": true, "ALTER": true, "DROP": true, "TRUNCATE": true, "RENAME": true,
	"COMMENT": true,
}

var sessionKeywords = map[string]bool{
	"SET": true, "USE": true, "BEGIN": true, "START": true, "COMMIT": true,
	"ROLLBACK": true, "SAVEPOINT": true, "RELEASE": true, "LOCK": true, "UNLOCK": true,
}

// riskyReadMarkers 让「读语句」降级为写：这些子句会改数据或加锁。
var riskyReadMarkers = []string{
	"INTO OUTFILE", "INTO DUMPFILE", "FOR UPDATE", "LOCK IN SHARE MODE",
}

// Classify 按首个关键字判定风险。
//
// 这是词法级判定，不是 AST 级证明。已知局限：存储过程内部的行为无法静态判断，
// 所以 CALL 归入 Unknown，需要解锁并二次确认。
func Classify(sql string) Risk {
	cleaned := stripLiterals(sql)
	leading := leadingKeyword(cleaned)

	switch {
	case leading == "WITH":
		// CTE 主体可能是 SELECT、UPDATE 或 DELETE，按是否出现写关键字判定。
		for _, keyword := range []string{"INSERT", "UPDATE", "DELETE", "REPLACE"} {
			if containsWord(cleaned, keyword) {
				return RiskWrite
			}
		}
		for _, marker := range riskyReadMarkers {
			if containsWord(cleaned, marker) {
				return RiskWrite
			}
		}
		return RiskRead
	case readKeywords[leading]:
		upper := strings.ToUpper(cleaned)
		for _, marker := range riskyReadMarkers {
			if strings.Contains(upper, marker) {
				return RiskWrite
			}
		}
		return RiskRead
	case writeKeywords[leading]:
		return RiskWrite
	case ddlKeywords[leading]:
		return RiskDDL
	case sessionKeywords[leading]:
		return RiskSession
	default:
		return RiskUnknown
	}
}

// leadingKeyword 跳过注释、空白与左括号，取第一个单词。
func leadingKeyword(sql string) string {
	i := 0
	n := len(sql)

	for i < n {
		switch {
		case sql[i] == ' ' || sql[i] == '\t' || sql[i] == '\n' || sql[i] == '\r' || sql[i] == '(':
			i++
		case sql[i] == '-' && i+1 < n && sql[i+1] == '-':
			for i < n && sql[i] != '\n' {
				i++
			}
		case sql[i] == '#':
			for i < n && sql[i] != '\n' {
				i++
			}
		case sql[i] == '/' && i+1 < n && sql[i+1] == '*':
			i += 2
			for i+1 < n && !(sql[i] == '*' && sql[i+1] == '/') {
				i++
			}
			i += 2
		default:
			goto scan
		}
	}

scan:
	start := i
	for i < n {
		c := sql[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' {
			i++
			continue
		}
		break
	}
	return strings.ToUpper(sql[start:i])
}

// containsWord 按词边界匹配关键字，避免 update_time 被当成 UPDATE。
func containsWord(sql, keyword string) bool {
	upper := strings.ToUpper(sql)
	target := strings.ToUpper(keyword)
	offset := 0
	for {
		index := strings.Index(upper[offset:], target)
		if index < 0 {
			return false
		}
		index += offset
		startOK := index == 0 || !isWordRune(rune(upper[index-1]))
		end := index + len(target)
		endOK := end == len(upper) || !isWordRune(rune(upper[end]))
		if startOK && endOK {
			return true
		}
		offset = index + len(target)
	}
}

func isWordRune(r rune) bool {
	return r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

// stripLiterals 把引号内容替换成空格，避免字符串里的关键字干扰判定。
// 保留引号字符本身，长度与结构不变，便于定位。
func stripLiterals(sql string) string {
	runes := []rune(sql)
	out := make([]rune, len(runes))
	state := byte(0)

	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		out[i] = ch

		switch state {
		case 0:
			if ch == '\'' || ch == '"' || ch == '`' {
				state = byte(ch)
			}
		case '\'', '"':
			if ch == '\\' && i+1 < len(runes) {
				out[i+1] = ' '
				i++
				continue
			}
			if ch == rune(state) {
				state = 0
				continue
			}
			out[i] = ' '
		case '`':
			if ch == '`' {
				state = 0
				continue
			}
			out[i] = ' '
		}
	}
	return string(out)
}
