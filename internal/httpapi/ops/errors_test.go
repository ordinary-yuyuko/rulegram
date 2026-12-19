package ops

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/ordinary-yuyuko/rulegram/internal/channels"
)

func TestMapErrOpError(t *testing.T) {
	cases := []struct {
		in     *channels.OpError
		status int
		locs   []string
		msgs   []string
	}{
		{
			in: &channels.OpError{Reason: channels.ReasonInvalidInput, Fields: []channels.FieldError{
				{Field: "name", Code: channels.CodeRequired},
				{Field: "extra_params.model", Code: channels.CodeProtectedField},
			}},
			status: http.StatusUnprocessableEntity,
			locs:   []string{"body.name", "body.extra_params.model"},
			msgs:   []string{"required", "protected_field"},
		},
		{
			in:     &channels.OpError{Reason: channels.ReasonTemplateInUse, Msg: "used by 3 groups"},
			status: http.StatusConflict,
		},
		{
			in: &channels.OpError{Reason: channels.ReasonInUse, Fields: []channels.FieldError{
				{Field: "blueprints/1/nodes/2", Code: "BP / Node"},
			}},
			status: http.StatusConflict,
			locs:   []string{"blueprints/1/nodes/2"},
			msgs:   []string{"BP / Node"},
		},
	}
	for _, c := range cases {
		err := mapErr(fmt.Errorf("wrapped: %w", c.in))
		var hw huma.HeadersError
		if !errors.As(err, &hw) {
			t.Fatalf("%s: no headers: %T", c.in.Reason, err)
		}
		if got := hw.GetHeaders().Get("X-Rulegram-Reason"); got != c.in.Reason {
			t.Fatalf("%s: reason header = %q", c.in.Reason, got)
		}
		var m *huma.ErrorModel
		if !errors.As(err, &m) {
			t.Fatalf("%s: not ErrorModel: %T", c.in.Reason, err)
		}
		if m.Status != c.status || m.Detail != c.in.Msg {
			t.Fatalf("%s: status=%d detail=%q", c.in.Reason, m.Status, m.Detail)
		}
		var locs, msgs []string
		for _, d := range m.Errors {
			locs = append(locs, d.Location)
			msgs = append(msgs, d.Message)
		}
		if !reflect.DeepEqual(locs, c.locs) || !reflect.DeepEqual(msgs, c.msgs) {
			t.Fatalf("%s: errors = %+v", c.in.Reason, m.Errors)
		}
	}
}
