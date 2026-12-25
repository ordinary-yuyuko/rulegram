package retention_test

import (
	"testing"

	"github.com/madousho-ai/madoumaki/internal/retention"
)

const unl = retention.Unlimited

//go:fix inline
func ip(n int) *int { return new(n) }

func TestEffectiveOf(t *testing.T) {
	cases := []struct {
		name             string
		def              retention.Limits
		exc              *retention.Limits
		own              retention.Own
		want             retention.Limits
		cappedR, cappedD bool
		wantCap          retention.Limits
		wantCapCustom    bool
	}{
		{"defaults", retention.Limits{10000, 90}, nil, retention.Own{}, retention.Limits{10000, 90}, false, false, retention.Limits{10000, 90}, false},
		{"exception", retention.Limits{10000, 90}, &retention.Limits{500, unl}, retention.Own{}, retention.Limits{500, unl}, false, false, retention.Limits{500, unl}, true},
		{"own stricter", retention.Limits{10000, 90}, &retention.Limits{500, unl}, retention.Own{Records: new(200), Days: new(30)}, retention.Limits{200, 30}, false, false, retention.Limits{500, unl}, true},
		{"own capped", retention.Limits{10000, 90}, &retention.Limits{100, unl}, retention.Own{Records: new(200)}, retention.Limits{100, unl}, true, false, retention.Limits{100, unl}, true},
		{"all unlimited", retention.Limits{unl, unl}, nil, retention.Own{}, retention.Limits{unl, unl}, false, false, retention.Limits{unl, unl}, false},
		{"own under unlimited default", retention.Limits{unl, 90}, nil, retention.Own{Records: new(5000)}, retention.Limits{5000, 90}, false, false, retention.Limits{unl, 90}, false},
		{"#2 unlimited exception", retention.Limits{10000, 90}, &retention.Limits{unl, unl}, retention.Own{Records: new(200), Days: new(30)}, retention.Limits{200, 30}, false, false, retention.Limits{unl, unl}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := retention.EffectiveOf(c.def, c.exc, c.own)
			if e.Limits != c.want || e.Capped.Records != c.cappedR || e.Capped.Days != c.cappedD || e.Cap != c.wantCap || e.CapCustom != c.wantCapCustom {
				t.Fatalf("EffectiveOf = %+v", e)
			}
			if e.Own != c.own {
				t.Fatalf("Own = %+v, want %+v", e.Own, c.own)
			}
		})
	}
}
