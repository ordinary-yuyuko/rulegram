package recordexports

import (
	"context"
	"testing"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/exportpack"
)

var (
	InWindow = inWindow
	NextOpen = nextOpen
)

type BuildFunc = func(context.Context, exportpack.Deps, exportpack.Input, func(exportpack.Progress)) (*exportpack.Artifact, error)

func SetTiming(t testing.TB, renew, giveUp, maxAttempt time.Duration) {
	r, g, m := renewEvery, giveUpAfter, attemptLimit
	renewEvery, giveUpAfter, attemptLimit = renew, giveUp, maxAttempt
	t.Cleanup(func() { renewEvery, giveUpAfter, attemptLimit = r, g, m })
}

func SetAfterPut(t testing.TB, f func(s *Service, id int64) (die bool)) {
	old := afterPut
	afterPut = f
	t.Cleanup(func() { afterPut = old })
}

func SetRenewStopped(t testing.TB, f func(s *Service) bool) {
	old := renewStopped
	renewStopped = f
	t.Cleanup(func() { renewStopped = old })
}

func SetBuild(t testing.TB, f BuildFunc) {
	old := build
	build = f
	t.Cleanup(func() { build = old })
}
