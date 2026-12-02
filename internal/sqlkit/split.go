package sqlkit

import "strings"

// Statement 是一条切分后的语句。
type Statement struct {
	SQL  string
	Risk Risk
}

// Split 把输入切成独立语句，处理引号、注释与 DELIMITER 指令。
//
// 必须处理的情况：单引号内的分号、反引号内的分号、-- 与 # 行注释、
// /* */ 块注释、DELIMITER $$、存储过程体。少处理一种，用户就会遇到
// 一条建表语句被切成三条。
func Split(input string) []Statement {
	src := []rune(input)
	var (
		out       []Statement
		buf       []rune
		delimiter = ";"
		i         = 0
	)

	flush := func() {
		statement := strings.TrimSpace(string(buf))
		buf = buf[:0]
		if statement == "" {
			return
		}
		out = append(out, Statement{SQL: statement, Risk: Classify(statement)})
	}

	for i < len(src) {
		if isLineStart(src, i) && len(strings.TrimSpace(string(buf))) == 0 {
			if next, delim, ok := parseDelimiter(src, i); ok {
				delimiter = delim
				buf = buf[:0]
				i = next
				continue
			}
		}

		switch {
		case src[i] == '\'' || src[i] == '"' || src[i] == '`':
			next := skipQuoted(src, i)
			buf = append(buf, src[i:next]...)
			i = next

		case src[i] == '-' && i+1 < len(src) && src[i+1] == '-':
			i = skipLine(src, i)
			buf = append(buf, ' ')

		case src[i] == '#':
			i = skipLine(src, i)
			buf = append(buf, ' ')

		case src[i] == '/' && i+1 < len(src) && src[i+1] == '*':
			if i+2 < len(src) && src[i+2] == '!' {
				next := skipBlockComment(src, i)
				buf = append(buf, src[i:next]...)
				i = next
			} else {
				i = skipBlockComment(src, i)
				buf = append(buf, ' ')
			}

		case hasPrefix(src, i, delimiter):
			flush()
			i += len([]rune(delimiter))

		default:
			buf = append(buf, src[i])
			i++
		}
	}

	flush()
	return out
}

func isLineStart(src []rune, i int) bool {
	if i == 0 {
		return true
	}
	return src[i-1] == '\n'
}

// parseDelimiter 识别 DELIMITER 指令，返回指令结束后的下标与新分隔符。
func parseDelimiter(src []rune, i int) (int, string, bool) {
	j := i
	for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
		j++
	}

	const keyword = "DELIMITER"
	if j+len(keyword) > len(src) {
		return 0, "", false
	}
	if !strings.EqualFold(string(src[j:j+len(keyword)]), keyword) {
		return 0, "", false
	}
	j += len(keyword)
	if j < len(src) && src[j] != ' ' && src[j] != '\t' {
		return 0, "", false
	}
	for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
		j++
	}

	start := j
	for j < len(src) && src[j] != '\n' && src[j] != '\r' {
		j++
	}
	delimiter := strings.TrimSpace(string(src[start:j]))
	if delimiter == "" {
		return 0, "", false
	}
	for j < len(src) && (src[j] == '\n' || src[j] == '\r') {
		j++
	}
	return j, delimiter, true
}

func hasPrefix(src []rune, i int, prefix string) bool {
	target := []rune(prefix)
	if i+len(target) > len(src) {
		return false
	}
	for offset, want := range target {
		if src[i+offset] != want {
			return false
		}
	}
	return true
}

// skipQuoted 跳到闭合引号之后，处理反斜杠转义与连续两个引号。
func skipQuoted(src []rune, i int) int {
	quote := src[i]
	j := i + 1
	for j < len(src) {
		if src[j] == '\\' && quote != '`' && j+1 < len(src) {
			j += 2
			continue
		}
		if src[j] == quote {
			if j+1 < len(src) && src[j+1] == quote {
				j += 2
				continue
			}
			return j + 1
		}
		j++
	}
	return len(src)
}

func skipLine(src []rune, i int) int {
	for i < len(src) && src[i] != '\n' {
		i++
	}
	return i
}

func skipBlockComment(src []rune, i int) int {
	j := i + 2
	for j+1 < len(src) {
		if src[j] == '*' && src[j+1] == '/' {
			return j + 2
		}
		j++
	}
	return len(src)
}
