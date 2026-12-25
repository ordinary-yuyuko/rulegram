package enrich

import (
	"testing"
	"time"
)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time          { return c.now }
func (c *clock) advance(d time.Duration) { c.now = c.now.Add(d) }

func newClock() *clock { return &clock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)} }

var budget8 = Budget{Lookups: 8, Window: 10 * time.Second, PerLookup: 5 * time.Second, Images: 10 * time.Second}

func TestLookupBudgetCount(t *testing.T) {
	c := newClock()
	b := newLookupBudget(DefaultBudget, c.Now)
	for i := 0; i < 12; i++ {
		if d, ok := b.Take(); !ok || d != 5*time.Second {
			t.Fatalf("take %d = %v %v", i, d, ok)
		}
	}
	if _, ok := b.Take(); ok {
		t.Fatal("13th take allowed")
	}
}

func TestLookupBudgetWindowStartsAtFirstTake(t *testing.T) {
	c := newClock()
	s := New(Options{Clock: c.Now}).Session(7001, Limit{})
	c.advance(9 * time.Second)
	if d, ok := s.Lookups().Take(); !ok || d != 5*time.Second {
		t.Fatalf("first = %v %v", d, ok)
	}
	c.advance(7 * time.Second)
	if d, ok := s.Lookups().Take(); !ok || d != 3*time.Second {
		t.Fatalf("second = %v %v", d, ok)
	}
	c.advance(2500 * time.Millisecond)
	if d, ok := s.Lookups().Take(); !ok || d != 500*time.Millisecond {
		t.Fatalf("third = %v %v", d, ok)
	}
	c.advance(500 * time.Millisecond)
	if _, ok := s.Lookups().Take(); ok {
		t.Fatal("take after window")
	}
}

func TestDownloadBudget(t *testing.T) {
	s := New(Options{}).Session(7001, Limit{})
	d := s.Downloads()
	if left, ok := d.Take(); !ok || left != 10*time.Second {
		t.Fatalf("first = %v %v", left, ok)
	}
	d.Spend(4 * time.Second)
	if left, ok := d.Take(); !ok || left != 6*time.Second {
		t.Fatalf("second = %v %v", left, ok)
	}
	d.Spend(6 * time.Second)
	if _, ok := d.Take(); ok {
		t.Fatal("take after budget used")
	}
}
