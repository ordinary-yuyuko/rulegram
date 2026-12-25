package enrich

import "time"

type Budget struct {
	Lookups   int
	Window    time.Duration
	PerLookup time.Duration
	Images    time.Duration
}

var DefaultBudget = Budget{Lookups: 12, Window: 10 * time.Second, PerLookup: 5 * time.Second, Images: 10 * time.Second}

type LookupBudget struct {
	b       Budget
	clock   func() time.Time
	used    int
	start   time.Time
	started bool
}

func newLookupBudget(b Budget, clock func() time.Time) *LookupBudget {
	return &LookupBudget{b: b, clock: clock}
}

func (l *LookupBudget) Limit() (int, time.Duration) { return l.b.Lookups, l.b.Window }

// Take: the window starts at this task's first real lookup, not at the start of the task; counted
// from the task start, a decision node running a few seconds earlier would leave too little budget.
func (l *LookupBudget) Take() (time.Duration, bool) {
	if l.used >= l.b.Lookups {
		return 0, false
	}
	now := l.clock()
	if !l.started {
		l.start, l.started = now, true
	}
	left := l.b.Window - now.Sub(l.start)
	if left <= 0 {
		return 0, false
	}
	l.used++
	return min(l.b.PerLookup, left), true
}

type DownloadBudget struct{ left time.Duration }

func (d *DownloadBudget) Take() (time.Duration, bool) {
	if d.left <= 0 {
		return 0, false
	}
	return d.left, true
}

func (d *DownloadBudget) Spend(spent time.Duration) {
	d.left -= spent
}
