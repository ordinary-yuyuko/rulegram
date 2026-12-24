package buildinfo

import (
	"runtime/debug"
	"strings"
)

// 由 Makefile 和 deploy/Dockerfile 用 -ldflags -X 写入。镜像构建上下文不带 .git，
// Go 自己的 VCS 戳拿不到，只能从外面传。
var (
	tag        string
	commit     string
	commitTime string
	dirty      string
)

const shortLen = 12

type Info struct {
	Tag        string `json:"tag,omitempty"`
	Commit     string `json:"commit,omitempty"`
	CommitTime string `json:"commit_time,omitempty"`
	Dirty      bool   `json:"dirty"`
}

func Get() Info {
	if commit != "" {
		return Info{Tag: tag, Commit: commit, CommitTime: commitTime, Dirty: dirty == "true"}
	}
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return Info{}
	}
	return fromBuildInfo(bi)
}

func fromBuildInfo(bi *debug.BuildInfo) Info {
	var i Info
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			i.Commit = s.Value
		case "vcs.time":
			i.CommitTime = s.Value
		case "vcs.modified":
			i.Dirty = s.Value == "true"
		}
	}
	// 只有 HEAD 正好在 tag 上时，Go 才写入不带后缀的 vX.Y.Z；伪版本和 +dirty 都带 - 或 +。
	if v := bi.Main.Version; strings.HasPrefix(v, "v") && !strings.ContainsAny(v, "-+") {
		i.Tag = v
	}
	return i
}

func (i Info) Short() string {
	if len(i.Commit) > shortLen {
		return i.Commit[:shortLen]
	}
	return i.Commit
}

// Version 是不带空格的一个词，给 User-Agent 和 OpenAPI 用：有 tag 用 tag，没有用短哈希。
func (i Info) Version() string {
	v := i.Tag
	if v == "" {
		v = i.Short()
	}
	if v == "" {
		return "dev"
	}
	if i.Dirty {
		v += "-dirty"
	}
	return v
}

// Label 是给人看的一行：有 tag 显示 tag 和短哈希，没有只显示短哈希。
func (i Info) Label() string {
	if i.Commit == "" {
		return "dev"
	}
	s := i.Short()
	if i.Tag != "" {
		s = i.Tag + " " + s
	}
	if i.Dirty {
		s += " (dirty)"
	}
	return s
}
