package nodes

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"
	"unicode"
	"unicode/utf8"
)

type obj struct {
	path   string
	fields map[string]json.RawMessage
	used   map[string]bool
	errs   *[]FieldError
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "/" + key
}

func isNull(raw json.RawMessage) bool {
	return len(raw) == 0 || string(bytes.TrimSpace(raw)) == "null"
}

func parseObj(raw json.RawMessage, path string, errs *[]FieldError) (*obj, bool) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '{' {
		*errs = append(*errs, FieldError{Path: path, Code: CodeNotObject})
		return nil, false
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(t, &m); err != nil {
		*errs = append(*errs, FieldError{Path: path, Code: CodeNotObject})
		return nil, false
	}
	return &obj{path: path, fields: m, used: map[string]bool{}, errs: errs}, true
}

func (o *obj) fail(key, code string) {
	*o.errs = append(*o.errs, FieldError{Path: join(o.path, key), Code: code})
}

func (o *obj) has(key string) bool {
	_, ok := o.fields[key]
	return ok
}

func (o *obj) get(key string) (json.RawMessage, bool) {
	o.used[key] = true
	v, ok := o.fields[key]
	return v, ok
}

func (o *obj) forbid(key string) {
	if _, ok := o.get(key); ok {
		o.fail(key, CodeNotApplicable)
	}
}

func (o *obj) finish() {
	var extra []string
	for k := range o.fields {
		if !o.used[k] {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	for _, k := range extra {
		o.fail(k, CodeUnknownValue)
	}
}

func (o *obj) bool(key string) bool {
	raw, ok := o.get(key)
	if !ok || isNull(raw) {
		o.fail(key, CodeRequired)
		return false
	}
	var b bool
	if err := json.Unmarshal(raw, &b); err != nil {
		o.fail(key, CodeUnknownValue)
	}
	return b
}

func (o *obj) optBool(key string) bool {
	if raw, ok := o.get(key); !ok || isNull(raw) {
		return false
	}
	return o.bool(key)
}

func (o *obj) str(key string) (string, bool) {
	raw, ok := o.get(key)
	if !ok || isNull(raw) {
		o.fail(key, CodeRequired)
		return "", false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		o.fail(key, CodeUnknownValue)
		return "", false
	}
	return s, true
}

func (o *obj) int(key string) (int64, bool) {
	raw, ok := o.get(key)
	if !ok || isNull(raw) {
		o.fail(key, CodeRequired)
		return 0, false
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err != nil {
		o.fail(key, CodeOutOfRange)
		return 0, false
	}
	if n <= 0 {
		o.fail(key, CodeOutOfRange)
		return 0, false
	}
	return n, true
}

func (o *obj) intIn(key string, min, max int64) (int64, bool) {
	raw, ok := o.get(key)
	if !ok || isNull(raw) {
		o.fail(key, CodeRequired)
		return 0, false
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err != nil || n < min || n > max {
		o.fail(key, CodeOutOfRange)
		return 0, false
	}
	return n, true
}

func (o *obj) array(key string) ([]json.RawMessage, bool) {
	raw, ok := o.get(key)
	if !ok || isNull(raw) {
		o.fail(key, CodeRequired)
		return nil, false
	}
	var a []json.RawMessage
	if err := json.Unmarshal(raw, &a); err != nil {
		o.fail(key, CodeUnknownValue)
		return nil, false
	}
	return a, true
}

func (o *obj) sub(key string) (*obj, bool) {
	raw, ok := o.get(key)
	if !ok || isNull(raw) {
		o.fail(key, CodeRequired)
		return nil, false
	}
	return parseObj(raw, join(o.path, key), o.errs)
}

func idx(i int) string { return strconv.Itoa(i) }

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func IdentProblem(s string) string {
	switch {
	case s == "":
		return CodeRequired
	case !utf8.ValidString(s):
		return CodeInvalidChars
	case utf8.RuneCountInString(s) > MaxName:
		return CodeTooLong
	}
	for i, r := range s {
		if i == 0 && unicode.IsDigit(r) {
			return CodeInvalidChars
		}
		if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return CodeInvalidChars
		}
	}
	return ""
}

func identName(s string) string {
	switch {
	case s == "":
		return CodeRequired
	case !utf8.ValidString(s):
		return CodeInvalidChars
	case utf8.RuneCountInString(s) > MaxName:
		return CodeTooLong
	}
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return CodeInvalidChars
		}
	}
	return ""
}

func labelName(s string) string {
	switch {
	case s == "":
		return CodeRequired
	case !utf8.ValidString(s) || hasControl(s):
		return CodeInvalidChars
	case utf8.RuneCountInString(s) > MaxName:
		return CodeTooLong
	}
	first, _ := utf8.DecodeRuneInString(s)
	last, _ := utf8.DecodeLastRuneInString(s)
	if unicode.IsSpace(first) || unicode.IsSpace(last) {
		return CodeInvalidChars
	}
	return ""
}

func ValidNodeName(s string) bool { return labelName(s) == "" }

func textLen(s string, max int) string {
	if !utf8.ValidString(s) {
		return CodeInvalidChars
	}
	if utf8.RuneCountInString(s) > max {
		return CodeTooLong
	}
	return ""
}
