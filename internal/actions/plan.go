package actions

import (
	"context"
	"strings"
)

func (s *Service) Plan(_ context.Context, req Request) Result {
	if req.Action == ActionDMAdmins {
		return s.planDM(req)
	}
	var out *Composed
	if req.Action == ActionSendMessage {
		var m Message
		if req.Message != nil {
			m = *req.Message
		}
		if len(m.Mentions) == 0 && strings.TrimSpace(m.Text) == "" {
			return Result{Result: ResultFailed, Reason: ReasonEmptyContent}
		}
		c := ComposeGroup(m.Mentions, m.Text)
		out = &c
	}
	isChannel := req.Target != nil && req.Target.IsChannel
	ch := chooseCall(req.Action, isChannel, req.Group.Type, req.Group.MuteChannelAsBan)
	if ch.Reason != "" {
		return Result{Result: ResultFailed, Reason: ch.Reason}
	}
	res := Result{Result: ResultDryRun, Effective: ch.Effective}
	if out != nil {
		res.Text, res.Entities, res.Truncated = out.Text, out.Entities, out.Truncated
	}
	return res
}

func (s *Service) planDM(req Request) Result {
	var dm DM
	if req.DM != nil {
		dm = *req.DM
	}
	if len(dm.Recipients) == 0 {
		return Result{Result: ResultFailed, Reason: ReasonNoRecipient}
	}
	res := Result{Result: ResultDryRun}
	for _, r := range dm.Recipients {
		lang := r.Language
		if lang == "" {
			lang = s.o.DefaultLocale
		}
		out := ComposeDM(DMParts{Lang: lang, GroupTitle: req.Group.Title, BlueprintName: req.Source.BlueprintName, Body: dm.Text,
			AboutURL: dm.AboutURL, AboutDeleted: dm.AboutDeleted, RecordURL: dm.RecordURL})
		res.Truncated = res.Truncated || out.Truncated
		res.Recipients = append(res.Recipients, RecipientResult{Recipient: r, Result: ResultDryRun, Text: out.Text})
	}
	return res
}
