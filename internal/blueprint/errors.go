package blueprint

import "strings"

const (
	ReasonInvalidInput    = "invalid_input"
	ReasonGraphInvalid    = "graph_invalid"
	ReasonNameTaken       = "name_taken"
	ReasonLimitReached    = "limit_reached"
	ReasonVersionConflict = "version_conflict"
	ReasonLayoutChanged   = "layout_changed"
	ReasonFolderNotEmpty  = "folder_not_empty"
	ReasonFolderIsDefault = "folder_is_default"
	ReasonFolderEmpty     = "folder_empty"
	ReasonFolderNotFound  = "folder_not_found"
)

const CodeMismatch = "mismatch"

type FieldError struct {
	Field  string
	Code   string
	From   *int   `json:"from,omitempty"`
	To     *int   `json:"to,omitempty"`
	Param  string `json:"param,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type OpError struct {
	Reason string
	Fields []FieldError
	Msg    string
}

func (e *OpError) Error() string {
	var b strings.Builder
	b.WriteString(e.Reason)
	if e.Msg != "" {
		b.WriteString(": ")
		b.WriteString(e.Msg)
	}
	for _, f := range e.Fields {
		b.WriteString(" [")
		b.WriteString(f.Field)
		b.WriteString(" ")
		b.WriteString(f.Code)
		b.WriteString("]")
	}
	return b.String()
}
