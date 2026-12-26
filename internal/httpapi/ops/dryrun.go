package ops

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/blueprint"
	"github.com/madousho-ai/madoumaki/internal/dryrun"
	"github.com/madousho-ai/madoumaki/internal/records"
)

const (
	dryRunMaxBody     = 24 << 20
	dryRunReadTimeout = 60 * time.Second
	dryRunTimeout     = 2 * time.Minute
)

type DryRunPerson struct {
	Name      string `json:"name"`
	Username  string `json:"username,omitempty"`
	IsBot     bool   `json:"is_bot,omitempty"`
	IsPremium bool   `json:"is_premium,omitempty"`
	Bio       string `json:"bio,omitempty"`
}

type DryRunReplyPerson struct {
	Name      string `json:"name"`
	Username  string `json:"username,omitempty"`
	IsBot     bool   `json:"is_bot,omitempty"`
	IsPremium bool   `json:"is_premium,omitempty"`
}

type DryRunButton struct {
	Text string `json:"text"`
	URL  string `json:"url,omitempty"`
}

type DryRunMessage struct {
	Text      string         `json:"text,omitempty" doc:"At most 4096 characters"`
	Buttons   []DryRunButton `json:"buttons,omitempty" doc:"At most 20"`
	Forwarded bool           `json:"forwarded,omitempty"`
}

type DryRunReply struct {
	Text   string             `json:"text,omitempty"`
	Sender *DryRunReplyPerson `json:"sender,omitempty"`
}

type DryRunForm struct {
	Event          string         `json:"event" enum:"message,member_join,join_request"`
	Message        *DryRunMessage `json:"message,omitempty"`
	Sender         *DryRunPerson  `json:"sender,omitempty"`
	Reply          *DryRunReply   `json:"reply,omitempty"`
	Member         *DryRunPerson  `json:"member,omitempty"`
	Method         string         `json:"method,omitempty" enum:"self,invite_link,join_request,added"`
	InviteLinkName string         `json:"invite_link_name,omitempty"`
	Applicant      *DryRunPerson  `json:"applicant,omitempty"`
	Bio            string         `json:"bio,omitempty"`
}

type DryRunSample struct {
	RecordID *int64      `json:"record_id,omitempty"`
	TraceID  *string     `json:"trace_id,omitempty"`
	Form     *DryRunForm `json:"form,omitempty"`
}

type DryRunInput struct {
	GroupID     int64 `path:"group_id"`
	BlueprintID int64 `path:"blueprint_id"`
	Body        struct {
		Graph  blueprint.Graph `json:"graph"`
		Sample DryRunSample    `json:"sample" minProperties:"1" maxProperties:"1" doc:"Exactly one of record_id, trace_id, form"`
		Images [][]byte        `json:"images,omitempty" maxItems:"4" doc:"Base64 images, each at most 4 MiB decoded; only with a hand-filled message"`
		RunAt  *int64          `json:"run_at,omitempty" minimum:"1" doc:"Unix seconds for run.at; defaults to the sample's original start time, or now for a hand-filled sample"`
	}
}

type DryRunOutput struct {
	Body struct {
		Trace records.Trace `json:"trace"`
	}
}

func RegisterDryRun(api huma.API, svc *dryrun.Service) {
	huma.Register(api, Action(huma.Operation{
		OperationID: "runBlueprintDryRun", Method: http.MethodPost, Path: "/api/groups/{group_id}/blueprints/{blueprint_id}/dry-run",
		Summary: "Dry-run an unsaved blueprint graph against a sample",
		Tags:    []string{"blueprints"},
		Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusRequestEntityTooLarge,
			http.StatusUnprocessableEntity, http.StatusTooManyRequests, http.StatusServiceUnavailable},
		MaxBodyBytes:    dryRunMaxBody,
		BodyReadTimeout: dryRunReadTimeout,
	}, authz.ActionGroupBlueprintsManage),
		func(ctx context.Context, in *DryRunInput) (*DryRunOutput, error) {
			ctx, cancel := context.WithTimeout(ctx, dryRunTimeout)
			defer cancel()
			tr, err := svc.Run(ctx, grantedGroupID(ctx, in.GroupID), in.BlueprintID, saverInfo(ctx), in.Body.Graph, dryRunSample(in.Body.Sample, in.Body.RunAt), in.Body.Images)
			if err != nil {
				return nil, mapErr(err)
			}
			out := &DryRunOutput{}
			out.Body.Trace = tr
			return out, nil
		})
}

func dryRunSample(s DryRunSample, runAt *int64) dryrun.Sample {
	out := dryrun.Sample{RecordID: s.RecordID, TraceID: s.TraceID, RunAt: runAt}
	if f := s.Form; f != nil {
		out.FormEvent = f.Event
		out.Form = &dryrun.Form{Member: dryRunPerson(f.Member), Sender: dryRunPerson(f.Sender), Applicant: dryRunPerson(f.Applicant),
			Method: f.Method, InviteLinkName: f.InviteLinkName, Bio: f.Bio}
		if m := f.Message; m != nil {
			fm := &dryrun.FormMessage{Text: m.Text, Forwarded: m.Forwarded}
			for _, b := range m.Buttons {
				fm.Buttons = append(fm.Buttons, dryrun.FormButton{Text: b.Text, URL: b.URL})
			}
			out.Form.Message = fm
		}
		if r := f.Reply; r != nil {
			fr := &dryrun.FormReply{Text: r.Text}
			if p := r.Sender; p != nil {
				fr.Sender = &dryrun.FormPerson{Name: p.Name, Username: p.Username, IsBot: p.IsBot, IsPremium: p.IsPremium}
			}
			out.Form.Reply = fr
		}
	}
	return out
}

func dryRunPerson(p *DryRunPerson) *dryrun.FormPerson {
	if p == nil {
		return nil
	}
	return &dryrun.FormPerson{Name: p.Name, Username: p.Username, IsBot: p.IsBot, IsPremium: p.IsPremium, Bio: p.Bio}
}
