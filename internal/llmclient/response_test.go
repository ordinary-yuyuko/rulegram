package llmclient

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ordinary-yuyuko/rulegram/internal/testutil/fakellm"
)

func jevTarget(s *fakellm.Server) Target {
	return Target{Protocol: ProtocolJev, BaseURL: s.JevURL(), Key: fakellm.Key}
}

func TestResponseParsedJSON(t *testing.T) {
	s := fakellm.New(t)
	res, err := newClient(time.Second).Decide(context.Background(), jevTarget(s), decision("jev-1"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if res.ResponseTruncated || json.Unmarshal(res.Response, &doc) != nil || doc["answers"] == nil {
		t.Fatalf("response %s", res.Response)
	}
}

func TestResponseNotJSON(t *testing.T) {
	s := fakellm.New(t)
	s.Script(fakellm.Step{Status: 200, Body: "oops <b>not json</b>"})
	res, err := newClient(time.Second).Decide(context.Background(), jevTarget(s), decision("jev-1"))
	if e := asError(t, err); e.Kind != KindUnparseable {
		t.Fatalf("%+v", e)
	}
	var str string
	if json.Unmarshal(res.Response, &str) != nil || str != "oops <b>not json</b>" || res.ResponseTruncated {
		t.Fatalf("response %s", res.Response)
	}
}

func TestResponseTruncated(t *testing.T) {
	s := fakellm.New(t)
	s.Script(fakellm.Step{Status: 200, Body: `{"x":"` + strings.Repeat("é", MaxStoredResponse) + `"}`})
	res, _ := newClient(time.Second).Decide(context.Background(), jevTarget(s), decision("jev-1"))
	var str string
	if err := json.Unmarshal(res.Response, &str); err != nil || !res.ResponseTruncated {
		t.Fatalf("truncated %v %v", err, res.ResponseTruncated)
	}
	if len(str) > MaxStoredResponse || len(str) < MaxStoredResponse-4 || !utf8.ValidString(str) || !strings.HasPrefix(str, `{"x":"é`) {
		t.Fatalf("prefix len %d", len(str))
	}
}

func TestResponseKeyRedacted(t *testing.T) {
	s := fakellm.New(t)
	s.Script(fakellm.Step{Status: 500, Body: `{"error":"bad key ` + fakellm.Key + `"}`})
	res, err := newClient(time.Second).Decide(context.Background(), jevTarget(s), decision("jev-1"))
	if e := asError(t, err); e.Kind != KindUpstreamError {
		t.Fatalf("%+v", e)
	}
	if strings.Contains(string(res.Response), fakellm.Key) || string(res.Response) != `{"error":"bad key [redacted]"}` {
		t.Fatalf("response %s", res.Response)
	}
}

func TestResponseNoneOnTimeout(t *testing.T) {
	s := fakellm.New(t)
	s.Script(fakellm.Step{Delay: time.Second})
	res, err := newClient(50*time.Millisecond).Decide(context.Background(), jevTarget(s), decision("jev-1"))
	if e := asError(t, err); e.Kind != KindTimeoutNetwork || res.Response != nil {
		t.Fatalf("%+v %s", e, res.Response)
	}
}

func TestResponseLastAttemptWithReply(t *testing.T) {
	s := fakellm.New(t)
	s.Script(fakellm.Step{Status: 200, Body: "garbage"}, fakellm.Step{Delay: time.Second})
	res, err := newClient(100*time.Millisecond).Decide(context.Background(), Target{Protocol: ProtocolOpenAI, BaseURL: s.OpenAIURL(), Key: fakellm.Key}, decision("m"))
	if e := asError(t, err); e.Kind != KindTimeoutNetwork || len(res.Records) != 2 || string(res.Response) != `"garbage"` {
		t.Fatalf("%+v %d %s", e, len(res.Records), res.Response)
	}
}
