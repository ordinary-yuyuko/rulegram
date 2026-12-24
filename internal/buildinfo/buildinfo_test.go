package buildinfo

import (
	"runtime/debug"
	"testing"
)

const hash = "9e72890ab12c4d5e6f708192a3b4c5d6e7f80912"

func TestVersionAndLabel(t *testing.T) {
	cases := []struct {
		in             Info
		version, label string
	}{
		{Info{}, "dev", "dev"},
		{Info{Commit: hash}, "9e72890ab12c", "9e72890ab12c"},
		{Info{Commit: hash, Dirty: true}, "9e72890ab12c-dirty", "9e72890ab12c (dirty)"},
		{Info{Tag: "v0.1.0", Commit: hash}, "v0.1.0", "v0.1.0 9e72890ab12c"},
		{Info{Tag: "v0.1.0", Commit: hash, Dirty: true}, "v0.1.0-dirty", "v0.1.0 9e72890ab12c (dirty)"},
	}
	for _, c := range cases {
		if got := c.in.Version(); got != c.version {
			t.Errorf("%+v Version() = %q, want %q", c.in, got, c.version)
		}
		if got := c.in.Label(); got != c.label {
			t.Errorf("%+v Label() = %q, want %q", c.in, got, c.label)
		}
	}
}

func TestFromBuildInfo(t *testing.T) {
	settings := []debug.BuildSetting{
		{Key: "vcs.revision", Value: hash},
		{Key: "vcs.time", Value: "2026-12-24T08:00:00Z"},
		{Key: "vcs.modified", Value: "false"},
	}
	cases := []struct{ mainVersion, wantTag string }{
		{"v0.1.0", "v0.1.0"},
		{"v0.1.1-0.20261224080000-9e72890ab12c", ""},
		{"v0.1.0+dirty", ""},
		{"(devel)", ""},
	}
	for _, c := range cases {
		bi := &debug.BuildInfo{Main: debug.Module{Version: c.mainVersion}, Settings: settings}
		got := fromBuildInfo(bi)
		want := Info{Tag: c.wantTag, Commit: hash, CommitTime: "2026-12-24T08:00:00Z"}
		if got != want {
			t.Errorf("main version %q: got %+v, want %+v", c.mainVersion, got, want)
		}
	}
}
