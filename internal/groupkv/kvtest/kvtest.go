// Package kvtest turns Valkey-style lines into group KV commands for tests only;
// blueprints build commands from structured node config instead.
package kvtest

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/madousho-ai/madoumaki/internal/condexpr"
	"github.com/madousho-ai/madoumaki/internal/groupkv"
)

func Line(line string) (groupkv.Command, [][]byte, error) {
	raw, iss := condexpr.SplitArgs(line)
	if iss != nil || len(raw) == 0 {
		return groupkv.Command{}, nil, fmt.Errorf("kvtest: bad line %q", line)
	}
	cmd, ok := groupkv.Lookup(strings.ToUpper(raw[0].Text))
	n := len(cmd.Params())
	if !ok || len(raw)-1 < n {
		return groupkv.Command{}, nil, fmt.Errorf("kvtest: bad command %q", line)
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
			if i+1 >= len(opts) {
				return groupkv.Command{}, nil, fmt.Errorf("kvtest: %s needs a number", w)
			}
			i++
			v, err := strconv.ParseInt(opts[i].Text, 10, 64)
			if err != nil {
				return groupkv.Command{}, nil, err
			}
			unit := time.Second
			if w == "PX" {
				unit = time.Millisecond
			}
			cmd.TTL = time.Duration(v) * unit
		default:
			return groupkv.Command{}, nil, fmt.Errorf("kvtest: unknown option %q", w)
		}
	}
	return cmd, args, nil
}

var lineOps = map[string]string{
	"GET": "get", "EXISTS": "exists", "TTL": "ttl", "SISMEMBER": "set_has", "SCARD": "set_size",
	"HGET": "hash_get", "HEXISTS": "hash_has", "HLEN": "hash_size",
	"SET": "set", "DEL": "delete", "INCR": "incr", "INCRBY": "incr", "EXPIRE": "expire", "PERSIST": "persist",
	"SADD": "set_add", "SREM": "set_remove", "HSET": "hash_set", "HDEL": "hash_delete", "HINCRBY": "hash_incr",
}

// Config turns a line into a KV node config, so fixtures stay readable.
func Config(line string) map[string]any {
	raw, iss := condexpr.SplitArgs(line)
	if iss != nil || len(raw) == 0 {
		panic(fmt.Sprintf("kvtest: bad line %q", line))
	}
	name := strings.ToUpper(raw[0].Text)
	op, ok := lineOps[name]
	cmd, _ := groupkv.Lookup(name)
	if name == "INCR" {
		cmd, _ = groupkv.Lookup("INCRBY")
	}
	params := cmd.Params()
	if name == "INCR" {
		params = params[:1]
	}
	if !ok || len(raw)-1 < len(params) {
		panic(fmt.Sprintf("kvtest: bad command %q", line))
	}
	out := map[string]any{"op": op}
	for i, p := range params {
		out[p] = raw[i+1].Text
	}
	opts := raw[1+len(params):]
	for i := 0; i < len(opts); i++ {
		switch w := strings.ToUpper(opts[i].Text); w {
		case "NX":
			out["if"] = "absent"
		case "XX":
			out["if"] = "present"
		case "KEEPTTL":
			out["expiry"] = "keep"
		case "EX":
			i++
			out["expiry"], out["expires_in"] = "seconds", opts[i].Text
		default:
			panic(fmt.Sprintf("kvtest: unknown option %q in %q", w, line))
		}
	}
	return out
}
