package condexpr

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/expr-lang/expr/file"
)

// 归类靠 expr 错误文字的开头，换个版本措辞就可能变：所以 go.mod 锁精确版本，升级 expr 时先看表格测试。
func classify(err error, src string) Issue {
	var fe *file.Error
	if !errors.As(err, &fe) {
		whole := Issue{From: 0, To: utf8.RuneCountInString(src)}
		if strings.HasPrefix(err.Error(), "error parsing regexp") {
			whole.Code = CodeRegex
			whole.Detail = err.Error()
			return whole
		}
		if strings.HasPrefix(err.Error(), "expected bool, but got") {
			whole.Code = CodeNotBool
			return whole
		}
		whole.Code = CodeOther
		whole.Detail = err.Error()
		return whole
	}
	msg := fe.Message
	is := Issue{From: fe.From, To: fe.To}
	switch {
	case strings.HasPrefix(msg, "compilation failed: expression exceeds maximum allowed"),
		strings.HasPrefix(msg, "memory budget exceeded"):
		is.Code = CodeTooComplex
	case strings.HasPrefix(msg, "error parsing regexp"):
		is.Code = CodeRegex
		is.Detail = msg
	case strings.HasPrefix(msg, "unknown name "):
		is.Code = CodeUnknownName
		is.Param = strings.TrimPrefix(msg, "unknown name ")
	case strings.HasPrefix(msg, "unknown field "):
		is.Code = CodeUnknownField
		is.Param = strings.TrimPrefix(msg, "unknown field ")
	case strings.HasPrefix(msg, "type ") && strings.Contains(msg, " has no field "):
		is.Code = CodeUnknownField
		is.Param = msg[strings.LastIndex(msg, " has no field ")+len(" has no field "):]
	case strings.HasPrefix(msg, "invalid operation: "), strings.Contains(msg, "mismatched types"):
		is.Code = CodeTypeMismatch
	case strings.HasPrefix(msg, "expected bool, but got"):
		is.Code = CodeNotBool
		is.From, is.To = 0, utf8.RuneCountInString(src)
	default:
		is.Code = CodeOther
		is.Detail = msg
	}
	return is
}

func classifyParse(err error, src string) Issue {
	is := classify(err, src)
	if is.Code == CodeOther {
		is.Code = CodeSyntax
		is.Detail = ""
	}
	return is
}

// expr 的位置按 Unicode 码点数，浏览器（CodeMirror、JS 字符串下标）按 UTF-16 码元；两者在基本平面之外的字上不同。
func toUTF16(src string, issues []Issue) []Issue {
	for i := range issues {
		issues[i].From = utf16At(src, issues[i].From)
		issues[i].To = utf16At(src, issues[i].To)
	}
	return issues
}

func utf16At(src string, cp int) int {
	n, i := 0, 0
	for _, r := range src {
		if i == cp {
			break
		}
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
		i++
	}
	return n
}
