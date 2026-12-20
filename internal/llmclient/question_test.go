package llmclient

import "testing"

func TestAnswerWord(t *testing.T) {
	cases := []struct {
		a    Answer
		want string
	}{
		{Answer{Uncertain: true, Yes: true, Choice: "spam"}, "uncertain"},
		{Answer{Choice: "spam"}, "spam"},
		{Answer{Yes: true}, "yes"},
		{Answer{}, "no"},
	}
	for _, c := range cases {
		if got := c.a.Word(); got != c.want {
			t.Errorf("%+v: got %q, want %q", c.a, got, c.want)
		}
	}
}
