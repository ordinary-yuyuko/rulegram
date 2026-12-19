package logx

import (
	"io"
	"log/slog"
	"strings"
)

// LevelTrace sits below slog's Debug, which has no trace level of its own.
const LevelTrace = slog.Level(-8)

func ParseLevel(s string) (slog.Level, bool) {
	if strings.EqualFold(s, "trace") {
		return LevelTrace, true
	}
	var l slog.Level
	if err := l.UnmarshalText([]byte(s)); err != nil {
		return 0, false
	}
	return l, true
}

func New(level string, w io.Writer) *slog.Logger {
	l, _ := ParseLevel(level)
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: l,
		// Without this slog prints LevelTrace as "DEBUG-4".
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.LevelKey && a.Value.Any() == LevelTrace {
				a.Value = slog.StringValue("TRACE")
			}
			return a
		},
	}))
}
