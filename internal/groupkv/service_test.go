package groupkv

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/rulegram/internal/condexpr"

	"github.com/madousho-ai/rulegram/internal/store"
	"github.com/madousho-ai/rulegram/internal/testutil/testdb"
)

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func newClock() *clock { return &clock{now: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)} }

func request(t testing.TB, gid int64, line string) Request {
	t.Helper()
	cmd, issues := Parse(line, true)
	if len(issues) != 0 && firstCode(issues) == CodeWrongNode {
		cmd, issues = Parse(line, false)
	}
	if len(issues) != 0 && literalOnly(issues) {
		// Literal arguments the parser rejects still have to reach Exec, as an interpolated value would.
		patched := []rune(line)
		for i := len(issues) - 1; i >= 0; i-- {
			patched = append(append(append([]rune{}, patched[:issues[i].From]...), '0'), patched[issues[i].To:]...)
		}
		cmd, issues = Parse(string(patched), table[strings.ToUpper(strings.Fields(line)[0])].write)
		if len(issues) == 0 {
			raw, _ := condexpr.SplitArgs(line)
			for i := range cmd.Args {
				cmd.Args[i].Text = raw[i+1].Text
			}
		}
	}
	if len(issues) != 0 {
		t.Fatalf("%q: %+v", line, issues)
	}
	args := make([][]byte, len(cmd.Args))
	for i, a := range cmd.Args {
		args[i] = []byte(a.Text)
	}
	return Request{GroupID: gid, Cmd: cmd, Args: args}
}

func literalOnly(issues []condexpr.Issue) bool {
	for _, is := range issues {
		if is.Code != CodeNotInteger && is.Code != CodeTooLarge && is.Code != CodeKeyInvalid {
			return false
		}
	}
	return true
}

type svcRig struct {
	t     *testing.T
	db    *gorm.DB
	db2   *gorm.DB
	clk   *clock
	s, s2 *Service
}

func newSvcRig(t *testing.T) *svcRig {
	db, db2 := testdb.OpenPair(t)
	clk := newClock()
	return &svcRig{t: t, db: db, db2: db2, clk: clk, s: New(Options{DB: db, Clock: clk.Now}), s2: New(Options{DB: db2, Clock: clk.Now})}
}

func (r *svcRig) group(chatID int64) int64 { return newGroupRow(r.t, r.db, chatID) }

func (r *svcRig) exec(s *Service, gid int64, line string) (Result, error) {
	r.t.Helper()
	return s.Exec(context.Background(), request(r.t, gid, line))
}

func (r *svcRig) ok(gid int64, line string) Result {
	r.t.Helper()
	res, err := r.exec(r.s, gid, line)
	if err != nil {
		r.t.Fatalf("%q: %v", line, err)
	}
	return res
}

func (r *svcRig) value(gid int64, line string) any {
	r.t.Helper()
	return r.ok(gid, line).Fields["value"]
}

func (r *svcRig) status(gid int64) Status {
	r.t.Helper()
	st, err := r.s.Status(context.Background(), gid)
	if err != nil {
		r.t.Fatal(err)
	}
	return st
}

func (r *svcRig) statsItems(gid int64) int64 {
	r.t.Helper()
	var s store.GroupKVStats
	if err := r.db.Take(&s, "group_id = ?", gid).Error; err != nil {
		r.t.Fatal(err)
	}
	return s.Items
}

func (r *svcRig) limit(gid int64, n int) {
	r.t.Helper()
	if err := r.s.SetGroup(context.Background(), gid, GroupSettings{ItemLimit: &n}); err != nil {
		r.t.Fatal(err)
	}
}

func TestServiceConcurrentIncrPairs(t *testing.T) {
	r := newSvcRig(t)
	gid := r.group(-1)
	for round := 0; round < 20; round++ {
		key := fmt.Sprintf("c:%d", round)
		r.ok(gid, "SET "+key+" 1")
		var wg sync.WaitGroup
		got := make([]any, 2)
		errs := make([]error, 2)
		for i, s := range []*Service{r.s, r.s2} {
			wg.Add(1)
			go func(i int, s *Service) {
				defer wg.Done()
				res, err := s.Exec(context.Background(), request(t, gid, "INCR "+key))
				got[i], errs[i] = res.Fields["value"], err
			}(i, s)
		}
		wg.Wait()
		if errs[0] != nil || errs[1] != nil {
			t.Fatalf("round %d: %v %v", round, errs[0], errs[1])
		}
		a, b := got[0].(int64), got[1].(int64)
		if min(a, b) != 2 || max(a, b) != 3 {
			t.Fatalf("round %d: %d %d", round, a, b)
		}
		if v := r.ok(gid, "GET "+key).Fields["value"]; v != "3" {
			t.Fatalf("round %d final %v", round, v)
		}
	}
}

func TestServiceConcurrentIncrMany(t *testing.T) {
	r := newSvcRig(t)
	gid := r.group(-1)
	const n0, workers, each = 5, 8, 5
	r.ok(gid, fmt.Sprintf("SET k %d", n0))
	var mu sync.Mutex
	seen := map[int64]int{}
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		s := r.s
		if w%2 == 1 {
			s = r.s2
		}
		wg.Add(1)
		go func(s *Service) {
			defer wg.Done()
			for i := 0; i < each; i++ {
				res, err := s.Exec(context.Background(), request(t, gid, "INCR k"))
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				seen[res.Fields["value"].(int64)]++
				mu.Unlock()
			}
		}(s)
	}
	wg.Wait()
	for v := int64(n0 + 1); v <= n0+workers*each; v++ {
		if seen[v] != 1 {
			t.Errorf("value %d seen %d times", v, seen[v])
		}
	}
	if len(seen) != workers*each {
		t.Errorf("%d distinct values", len(seen))
	}
}

func TestServiceGroupsApart(t *testing.T) {
	r := newSvcRig(t)
	a, b := r.group(-1), r.group(-2)
	r.ok(a, "SET warn:42 7")
	if res := r.ok(b, "GET warn:42"); res.Fields["exists"] != false {
		t.Errorf("b sees a's key: %v", res.Fields)
	}
	if v := r.value(b, "INCR warn:42"); v != int64(1) {
		t.Errorf("b INCR %v", v)
	}
	if v := r.value(b, "DEL warn:42"); v != int64(1) {
		t.Errorf("b DEL %v", v)
	}
	if v := r.value(b, "DEL warn:42"); v != int64(0) {
		t.Errorf("b DEL again %v", v)
	}
	if res := r.ok(a, "GET warn:42"); res.Fields["value"] != "7" {
		t.Errorf("a changed: %v", res.Fields)
	}
}

func TestServiceReadAfterWrite(t *testing.T) {
	r := newSvcRig(t)
	gid := r.group(-1)
	for i := 1; i <= 3; i++ {
		r.ok(gid, "INCR k")
		res, err := r.exec(r.s2, gid, "GET k")
		if err != nil || res.Fields["number"] != int64(i) {
			t.Fatalf("other connection read %v %v", res.Fields, err)
		}
	}
}

func TestServiceExpiredSetOnWrite(t *testing.T) {
	r := newSvcRig(t)
	gid := r.group(-1)
	for _, m := range []string{"a", "b", "c"} {
		r.ok(gid, "SADD s "+m)
	}
	r.ok(gid, "EXPIRE s 1")
	r.clk.Add(2 * time.Second)
	if v := r.value(gid, "SADD s z"); v != int64(1) {
		t.Errorf("SADD into an expired set %v", v)
	}
	if v := r.value(gid, "SCARD s"); v != int64(1) {
		t.Errorf("SCARD %v", v)
	}
	if v := r.value(gid, "TTL s"); v != int64(-1) {
		t.Errorf("TTL %v", v)
	}
	var n int64
	r.db.Model(&store.GroupKVItem{}).Where("group_id = ?", gid).Count(&n)
	if n != 1 {
		t.Errorf("member rows %d", n)
	}
	if got := r.statsItems(gid); got != 1 {
		t.Errorf("stats items %d", got)
	}
}

func TestServiceReadsDoNotWaitForWriters(t *testing.T) {
	r := newSvcRig(t)
	gid := r.group(-1)
	r.ok(gid, "SET k v")
	tx := r.db2.Begin()
	if _, err := store.TouchGroupKV(context.Background(), tx, gid); err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	res, err := r.s.Exec(ctx, request(t, gid, "GET k"))
	if err != nil || res.Fields["value"] != "v" {
		t.Fatalf("read while a writer holds the group: %v %v", res.Fields, err)
	}
}

func TestServiceStorageError(t *testing.T) {
	r := newSvcRig(t)
	gid := r.group(-1)
	sqlDB, _ := r.db.DB()
	_ = sqlDB.Close()
	for _, line := range []string{"GET k", "INCR k"} {
		if _, err := r.exec(r.s, gid, line); checkReason(err) != ReasonStorage {
			t.Errorf("%s: %v", line, err)
		}
	}
}

func TestServiceQuota(t *testing.T) {
	r := newSvcRig(t)
	gid := r.group(-1)
	r.limit(gid, 2)
	r.ok(gid, "SET a 1")
	r.ok(gid, "SADD s m")

	t.Run("#6 full and existing keys", func(t *testing.T) {
		res := r.ok(gid, "SET c 1")
		if !res.Full || res.Fields["full"] != true || res.Fields["ok"] != false {
			t.Errorf("SET third %+v", res)
		}
		if res := r.ok(gid, "GET c"); res.Fields["exists"] != false {
			t.Error("third key written")
		}
		if res := r.ok(gid, "SET a 5"); res.Full || res.Fields["ok"] != true {
			t.Errorf("SET existing %+v", res)
		}
		if v := r.value(gid, "INCR a"); v != int64(6) {
			t.Errorf("INCR existing %v", v)
		}
		if v := r.value(gid, "EXPIRE a 100"); v != int64(1) {
			t.Errorf("EXPIRE existing %v", v)
		}
		if res := r.ok(gid, "SADD s m"); res.Full || res.Fields["value"] != int64(0) {
			t.Errorf("SADD existing member %+v", res)
		}
	})
	t.Run("#7 net adds do nothing", func(t *testing.T) {
		for _, line := range []string{"INCR fresh", "SADD s m2", "HSET h f v", "INCRBY fresh 3", "HINCRBY h f 1"} {
			res := r.ok(gid, line)
			if !res.Full || res.Fields["value"] != int64(0) || res.Fields["full"] != true {
				t.Errorf("%s: %+v", line, res)
			}
		}
		if v := r.value(gid, "SCARD s"); v != int64(1) {
			t.Errorf("SCARD %v", v)
		}
		if v := r.value(gid, "EXISTS fresh"); v != false {
			t.Error("fresh written")
		}
		if st := r.status(gid); st.Used != 2 || st.Limit != 2 || !st.Full || st.Disabled {
			t.Errorf("status %+v", st)
		}
	})
	t.Run("DEL frees", func(t *testing.T) {
		if v := r.value(gid, "DEL a"); v != int64(1) {
			t.Errorf("DEL %v", v)
		}
		if res := r.ok(gid, "SADD s m2"); res.Full || res.Fields["value"] != int64(1) {
			t.Errorf("SADD after DEL %+v", res)
		}
	})
}

func TestServiceSetCountsMembers(t *testing.T) {
	r := newSvcRig(t)
	gid := r.group(-1)
	for i := 0; i < 100; i++ {
		r.ok(gid, fmt.Sprintf("SADD s m%d", i))
	}
	if st := r.status(gid); st.Used != 100 || st.Limit != 2000 || st.Full {
		t.Errorf("status %+v", st)
	}
	k, err := store.GetGroupKVKey(context.Background(), r.db, gid, []byte("s"))
	if err != nil || k == nil || k.Items != 100 {
		t.Errorf("key row %+v %v", k, err)
	}
}

func TestServiceExpiredFreesQuota(t *testing.T) {
	r := newSvcRig(t)
	gid := r.group(-1)
	r.limit(gid, 2)
	r.ok(gid, "SET a 1")
	r.ok(gid, "SET t 1 EX 60")
	if res := r.ok(gid, "SET b 1"); !res.Full {
		t.Fatal("not full")
	}
	r.clk.Add(61 * time.Second)
	if res := r.ok(gid, "GET t"); res.Fields["exists"] != false {
		t.Error("expired key readable")
	}
	if st := r.status(gid); st.Used != 1 || st.Full {
		t.Errorf("status %+v", st)
	}
	if res := r.ok(gid, "SET b 1"); res.Full {
		t.Error("still full after expiry")
	}
	if got := r.statsItems(gid); got != 3 {
		t.Errorf("stats items %d (expired key not swept yet)", got)
	}
}

func TestServiceLimitBelowUsed(t *testing.T) {
	r := newSvcRig(t)
	gid := r.group(-1)
	for _, line := range []string{"SET a 1", "SET b 2", "SADD s x", "SADD s y"} {
		r.ok(gid, line)
	}
	r.limit(gid, 2)
	if st := r.status(gid); st.Used != 4 || !st.Full {
		t.Errorf("status %+v", st)
	}
	if res := r.ok(gid, "GET a"); res.Fields["value"] != "1" {
		t.Error("read")
	}
	if v := r.value(gid, "INCR b"); v != int64(3) {
		t.Errorf("INCR %v", v)
	}
	if v := r.value(gid, "SREM s x"); v != int64(1) {
		t.Errorf("SREM %v", v)
	}
	if v := r.value(gid, "DEL a"); v != int64(1) {
		t.Errorf("DEL %v", v)
	}
	for _, line := range []string{"SET c 1", "SADD s z", "HSET h f v"} {
		if res := r.ok(gid, line); !res.Full {
			t.Errorf("%s not full", line)
		}
	}
}

func TestServiceUnlimited(t *testing.T) {
	r := newSvcRig(t)
	gid := r.group(-1)
	r.limit(gid, Unlimited)
	for i := 0; i < 2001; i++ {
		if res := r.ok(gid, fmt.Sprintf("SADD s m%d", i)); res.Full {
			t.Fatalf("full at %d", i)
		}
	}
	if st := r.status(gid); st.Used != 2001 || st.Limit != Unlimited || st.Full {
		t.Errorf("status %+v", st)
	}
	ctx := context.Background()
	cmd, _ := Parse("SET k v", true)
	for name, args := range map[string][][]byte{
		"key 257":    {[]byte(strings.Repeat("k", 257)), []byte("v")},
		"value 4097": {[]byte("k"), []byte(strings.Repeat("v", 4097))},
	} {
		if _, err := r.s.Exec(ctx, Request{GroupID: gid, Cmd: cmd, Args: args}); checkReason(err) != ReasonTooLarge {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestServiceQuotaUnderConcurrency(t *testing.T) {
	r := newSvcRig(t)
	gid := r.group(-1)
	const limit, workers, each = 10, 6, 5
	r.limit(gid, limit)
	var mu sync.Mutex
	written := 0
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		s := r.s
		if w%2 == 1 {
			s = r.s2
		}
		wg.Add(1)
		go func(w int, s *Service) {
			defer wg.Done()
			for i := 0; i < each; i++ {
				res, err := s.Exec(context.Background(), request(t, gid, fmt.Sprintf("SET k:%d:%d 1", w, i)))
				if err != nil {
					t.Error(err)
					return
				}
				if !res.Full {
					mu.Lock()
					written++
					mu.Unlock()
				}
				if st, err := s.Status(context.Background(), gid); err != nil || st.Used > limit {
					t.Errorf("used %d > %d (%v)", st.Used, limit, err)
				}
			}
		}(w, s)
	}
	wg.Wait()
	if written != limit || r.statsItems(gid) != limit {
		t.Errorf("written %d, stats %d", written, r.statsItems(gid))
	}
	var n int64
	r.db.Model(&store.GroupKVKey{}).Where("group_id = ?", gid).Count(&n)
	if n != limit {
		t.Errorf("key rows %d", n)
	}
}

func TestServiceStatusDisabled(t *testing.T) {
	r := newSvcRig(t)
	gid := r.group(-1)
	if st := r.status(gid); st != (Status{Used: 0, Limit: 2000}) {
		t.Errorf("empty %+v", st)
	}
	if err := r.s.SetGroup(context.Background(), gid, GroupSettings{Disabled: true}); err != nil {
		t.Fatal(err)
	}
	if st := r.status(gid); !st.Disabled {
		t.Errorf("disabled %+v", st)
	}
}
