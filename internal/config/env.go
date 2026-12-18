package config

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

func envName(section, key string) string {
	return "RULEGRAM_" + strings.ToUpper(section) + "_" + strings.ToUpper(key)
}

func (c *Config) applyEnv(lookup func(string) (string, bool)) {
	root := reflect.ValueOf(c).Elem()
	for i := 0; i < root.NumField(); i++ {
		sf := root.Type().Field(i)
		section := sf.Tag.Get("toml")
		if section == "" {
			continue
		}
		sv := root.Field(i)
		for j := 0; j < sv.NumField(); j++ {
			key := sv.Type().Field(j).Tag.Get("toml")
			env := envName(section, key)
			raw, ok := lookup(env)
			if !ok {
				continue
			}
			f := sv.Field(j)
			switch f.Interface().(type) {
			case string:
				f.SetString(raw)
			case []string:
				f.Set(reflect.ValueOf(splitList(raw)))
			case []int64:
				var ids []int64
				for _, s := range splitList(raw) {
					n, err := strconv.ParseInt(s, 10, 64)
					if err != nil {
						c.envErrs = append(c.envErrs, fmt.Errorf("config error: %s.%s (%s) invalid integer %q", section, key, env, s))
						continue
					}
					ids = append(ids, n)
				}
				f.Set(reflect.ValueOf(ids))
			}
		}
	}
}

func splitList(raw string) []string {
	out := []string{}
	for _, s := range strings.Split(raw, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}
