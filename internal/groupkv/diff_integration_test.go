//go:build integration

package groupkv

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/madousho-ai/rulegram/internal/condexpr"
	"github.com/madousho-ai/rulegram/internal/kv"
	"github.com/madousho-ai/rulegram/internal/testutil/testdb"
)

// Steps of the differential script. "~<duration>" moves both clocks forward; every other line is a KV command.
var diffScript = []string{
	// commands #12
	"INCR c", "INCR c", "INCR c",
	"DECR c", "INCRBY c 10", "INCRBY c -4", "DECRBY c 3", "DECR fresh", "INCRBY fresh2 -7",
	// commands #13
	"SET s abc", "INCR s", "INCRBY s 1", "SADD set a", "INCR set", "DECRBY set 1", "GET set", "HGET set f",
	"SET lz 007", "INCR lz", "SET neg0 -0", "INCR neg0", "SET plus +5", "INCR plus", "SET sp \" 5\"", "INCR sp",
	"INCRBY c 007", "INCRBY c -0", "INCRBY c +1", "INCRBY c 1.5", "SET fl 1.5", "INCR fl",
	// commands #14
	"SET big 9223372036854775806", "INCR big", "INCR big", "GET big",
	"SET small -9223372036854775807", "DECR small", "DECR small",
	"DECRBY z -9223372036854775808", "INCRBY z 9223372036854775807", "INCRBY z 1",
	"SET min -9223372036854775808", "DECRBY min 1", "INCRBY min -1", "GET min",
	// commands #15
	"SET once 1 EX 600 NX", "SET once 1 EX 600 NX", "TTL once", "~601s", "SET once 1 EX 600 NX", "GET once",
	"SET xx 1 XX", "SET xx 1", "SET xx 2 XX", "GET xx",
	// commands #16
	"SET ttl1 a EX 100", "SET ttl1 b KEEPTTL", "TTL ttl1", "SET ttl1 c", "TTL ttl1",
	"SET ttl2 a PX 5000", "TTL ttl2", "SET ttl2 b KEEPTTL NX", "SET ttl2 b XX KEEPTTL", "TTL ttl2", "GET ttl2",
	// commands #17
	"SADD over a", "SADD over b", "SADD over c", "SCARD over", "SET over v", "GET over", "SCARD over", "SISMEMBER over a",
	"HSET hover f v", "SET hover v", "HLEN hover", "GET hover",
	// commands #18
	"SET g3 3", "GET g3", "SET g15 1.5", "GET g15", "SET gt true", "GET gt", "SET g0 0", "GET g0", "SET gabc abc", "GET gabc",
	"SET gempty \"\"", "GET gempty", "EXISTS gempty", "GET nope", "EXISTS nope",
	// commands #19
	"SADD st m", "SADD st m", "SCARD st", "SISMEMBER st m", "SISMEMBER st x", "SREM st x", "SREM st m", "EXISTS st", "SCARD st",
	"SADD st \"\"", "SISMEMBER st \"\"", "SREM st \"\"", "EXISTS st",
	"SET str v", "SADD str m", "SREM str m", "SISMEMBER str m", "SCARD str", "SREM missing m",
	// commands #20
	"HSET h f v1", "HSET h f v2", "HGET h f", "HEXISTS h f", "HLEN h", "HINCRBY h n 5", "HINCRBY h n -2", "HGET h n",
	"HINCRBY h f 1", "HINCRBY h n 9223372036854775807", "HDEL h f", "HDEL h f", "HDEL h n", "EXISTS h", "HLEN h", "HGET h f",
	"HSET str f v", "HGET str f", "HEXISTS str f", "HLEN str", "HDEL str f", "HINCRBY str f 1", "HGET missing f", "HEXISTS missing f",
	"HINCRBY h2 n 007",
	// commands #21
	"SET e v", "EXPIRE e 0", "EXISTS e", "SET e v", "EXPIRE e -5", "EXISTS e", "EXPIRE missing 10", "PERSIST missing",
	"SET p v", "PERSIST p", "EXPIRE p 50", "TTL p", "PERSIST p", "TTL p", "PERSIST p",
	"SADD es a", "EXPIRE es 10", "TTL es", "~11s", "EXISTS es", "SCARD es", "SADD es b", "SCARD es", "TTL es",
	"EXPIRE p 1.5", "EXPIRE p abc",
	// commands #22
	"TTL missing", "SET t v", "TTL t", "SET t v EX 600", "~400ms", "TTL t", "~599s", "TTL t", "~1s", "TTL t", "EXISTS t",
	"DEL t", "DEL t", "DEL str", "DEL h2", "EXISTS h2",
}

// Deliberate differences from Valkey, by command: the result shape is compared after normalize(), and the
// remaining ones (full, item sizes, key-name rules) are never sent to Valkey in the script above.
var diffExceptions = map[string]string{
	"result shape": "GET/HGET also return number and bool; EXISTS/SISMEMBER/HEXISTS return booleans; SET returns ok",
	"full":         "every result has full; Valkey has no item limit",
	"item size":    "keys over 256 bytes and values, members and fields over 4096 bytes fail with kv_too_large",
	"key names":    "keys with whitespace, control characters or invalid UTF-8 fail with kv_key_invalid",
}

func diffValkey(t *testing.T) *redis.Client {
	t.Helper()
	url := os.Getenv("RULEGRAM_TEST_VALKEY_URL")
	if url == "miniredis" {
		t.Fatal("the differential test compares against a real Valkey; RULEGRAM_TEST_VALKEY_URL=miniredis is not one")
	}
	if url == "" {
		// Not 15: go test runs packages in parallel and internal/app flushes 15 for every test.
		url = "redis://127.0.0.1:6379/13"
	}
	rdb, err := kv.New(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	if err := kv.Ping(context.Background(), rdb, 2*time.Second); err != nil {
		t.Fatalf("valkey at %s: %v", url, err)
	}
	return rdb
}

func normalizeOurs(cmd Command, res Result, err error) string {
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			return "err:" + e.Reason
		}
		return "err:" + err.Error()
	}
	f := res.Fields
	switch cmd.Name {
	case "GET", "HGET":
		if f["exists"] != true {
			return "nil"
		}
		return "str:" + f["value"].(string)
	case "SET":
		if f["ok"] == true {
			return "ok"
		}
		return "nil"
	case "EXISTS", "SISMEMBER", "HEXISTS":
		if f["value"] == true {
			return "int:1"
		}
		return "int:0"
	}
	return fmt.Sprintf("int:%d", f["value"])
}

func normalizeValkey(v any, err error) string {
	switch {
	case errors.Is(err, redis.Nil):
		return "nil"
	case err != nil:
		msg := err.Error()
		switch {
		case strings.HasPrefix(msg, "WRONGTYPE"):
			return "err:" + ReasonWrongType
		case strings.Contains(msg, "overflow"):
			return "err:" + ReasonOverflow
		case strings.Contains(msg, "not an integer"), strings.Contains(msg, "not a valid float"):
			return "err:" + ReasonNotInteger
		}
		return "err:" + msg
	}
	switch x := v.(type) {
	case string:
		if x == "OK" {
			return "ok"
		}
		return "str:" + x
	case int64:
		return fmt.Sprintf("int:%d", x)
	}
	return fmt.Sprintf("%T:%v", v, v)
}

func advanceValkey(t *testing.T, ctx context.Context, rdb *redis.Client, prefix string, d time.Duration) {
	t.Helper()
	keys, err := rdb.Keys(ctx, prefix+"*").Result()
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		left, err := rdb.PTTL(ctx, k).Result()
		if err != nil {
			t.Fatal(err)
		}
		if left < 0 {
			continue
		}
		if left -= d; left <= 0 {
			err = rdb.Del(ctx, k).Err()
		} else {
			err = rdb.PExpire(ctx, k, left).Err()
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestDiffValkey(t *testing.T) {
	ctx := context.Background()
	rdb := diffValkey(t)
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	prefix := "rg:test:gkvdiff:" + hex.EncodeToString(b) + ":"
	t.Cleanup(func() {
		if keys, _ := rdb.Keys(context.Background(), prefix+"*").Result(); len(keys) > 0 {
			_ = rdb.Del(context.Background(), keys...).Err()
		}
	})

	db := testdb.Open(t)
	clk := newClock()
	s := New(Options{DB: db, Clock: clk.Now})
	gid := newGroupRow(t, db, -1)
	if err := s.SetGroup(ctx, gid, GroupSettings{ItemLimit: ip(Unlimited)}); err != nil {
		t.Fatal(err)
	}
	t.Logf("deliberate differences: %v", diffExceptions)

	for i, line := range diffScript {
		if strings.HasPrefix(line, "~") {
			d, err := time.ParseDuration(line[1:])
			if err != nil {
				t.Fatal(err)
			}
			clk.Add(d)
			advanceValkey(t, ctx, rdb, prefix, d)
			continue
		}
		req := request(t, gid, line)
		var ours string
		if err := CheckArgs(req.Cmd, req.Args); err != nil {
			ours = normalizeOurs(req.Cmd, Result{}, err)
		} else {
			res, err := s.Exec(ctx, req)
			ours = normalizeOurs(req.Cmd, res, err)
		}
		vargs := []any{req.Cmd.Name, prefix + string(req.Args[0])}
		for _, a := range req.Args[1:] {
			vargs = append(vargs, string(a))
		}
		raw, _ := condexpr.SplitArgs(line)
		for _, o := range raw[1+len(req.Args):] {
			vargs = append(vargs, o.Text)
		}
		theirs := normalizeValkey(rdb.Do(ctx, vargs...).Result())
		if ours != theirs {
			t.Errorf("step %d %q: ours %s, valkey %s", i, line, ours, theirs)
		}
	}
}
