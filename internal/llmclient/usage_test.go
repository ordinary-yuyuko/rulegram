package llmclient

import "testing"

func TestUsageTokens(t *testing.T) {
	type want struct{ in, out, cache *int64 }
	n := func(v int64) *int64 { return &v }
	cases := []struct {
		name  string
		parse func([]byte) (decoded, string)
		body  string
		want  want
	}{
		{"openai cached", func(b []byte) (decoded, string) { return openaiParse(b, nil, true) },
			`{"usage":{"prompt_tokens":100,"completion_tokens":7,"prompt_tokens_details":{"cached_tokens":30}}}`, want{n(70), n(7), n(30)}},
		{"openai no details", func(b []byte) (decoded, string) { return openaiParse(b, nil, true) },
			`{"usage":{"prompt_tokens":100,"completion_tokens":7}}`, want{n(100), n(7), nil}},
		{"openai details without cached", func(b []byte) (decoded, string) { return openaiParse(b, nil, true) },
			`{"usage":{"prompt_tokens":100,"completion_tokens":7,"prompt_tokens_details":{"audio_tokens":0}}}`, want{n(100), n(7), nil}},
		{"openai no usage", func(b []byte) (decoded, string) { return openaiParse(b, nil, true) }, `{}`, want{}},
		{"anthropic cache", func(b []byte) (decoded, string) { return anthropicParse(b, nil, true) },
			`{"usage":{"input_tokens":10,"output_tokens":5,"cache_creation_input_tokens":200,"cache_read_input_tokens":300}}`, want{n(210), n(5), n(300)}},
		{"anthropic no cache fields", func(b []byte) (decoded, string) { return anthropicParse(b, nil, true) },
			`{"usage":{"input_tokens":10,"output_tokens":5}}`, want{n(10), n(5), nil}},
		{"anthropic no usage", func(b []byte) (decoded, string) { return anthropicParse(b, nil, true) }, `{}`, want{}},
		{"jev", func(b []byte) (decoded, string) { return jevParse(b, nil) },
			`{"usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":3}}`, want{n(10), n(5), nil}},
	}
	eq := func(a, b *int64) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }
	str := func(p *int64) any {
		if p == nil {
			return nil
		}
		return *p
	}
	for _, c := range cases {
		d, _ := c.parse([]byte(c.body))
		if !eq(d.in, c.want.in) || !eq(d.out, c.want.out) || !eq(d.cache, c.want.cache) {
			t.Errorf("%s: got in=%v out=%v cache=%v", c.name, str(d.in), str(d.out), str(d.cache))
		}
	}
}
