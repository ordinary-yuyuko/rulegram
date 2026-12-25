package groupkv

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/condexpr"
)

func lineCmd(t testing.TB, line string) (Command, [][]byte) {
	t.Helper()
	raw, iss := condexpr.SplitArgs(line)
	if iss != nil || len(raw) == 0 {
		t.Fatalf("%q: %+v", line, iss)
	}
	cmd, ok := Lookup(strings.ToUpper(raw[0].Text))
	n := len(cmd.spec().params)
	if !ok || len(raw)-1 < n {
		t.Fatalf("%q: bad command", line)
	}
	args := make([][]byte, n)
	for i := range args {
		args[i] = []byte(raw[i+1].Text)
	}
	opts := raw[1+n:]
	for i := 0; i < len(opts); i++ {
		switch w := strings.ToUpper(opts[i].Text); w {
		case "NX":
			cmd.NX = true
		case "XX":
			cmd.XX = true
		case "KEEPTTL":
			cmd.KeepTTL = true
		case "EX", "PX":
			i++
			v, err := strconv.ParseInt(opts[i].Text, 10, 64)
			if err != nil {
				t.Fatalf("%q: %v", line, err)
			}
			unit := time.Second
			if w == "PX" {
				unit = time.Millisecond
			}
			cmd.TTL = time.Duration(v) * unit
		default:
			t.Fatalf("%q: unknown option %s", line, w)
		}
	}
	return cmd, args
}
