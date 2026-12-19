package logx_test

import (
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/logx"
)

func TestParseLevel(t *testing.T) {
	for in, want := range map[string]bool{"trace": true, "debug": true, "info": true, "warn": true, "error": true, "verbose": false} {
		if _, ok := logx.ParseLevel(in); ok != want {
			t.Errorf("ParseLevel(%q) ok = %v", in, ok)
		}
	}
	if l, _ := logx.ParseLevel("trace"); l != logx.LevelTrace {
		t.Errorf("trace = %v", l)
	}
}
