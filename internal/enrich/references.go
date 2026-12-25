package enrich

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/profiles"
	"github.com/madousho-ai/madoumaki/internal/telegram"
	"github.com/madousho-ai/madoumaki/internal/tmepage"
)

const (
	StatusOverBudget  = "over_budget"
	StatusUnsupported = "unsupported"
)

type RefResult struct {
	Target    material.Target
	Status    string
	Source    string
	FetchedAt time.Time
	Profile   *material.RefProfile
}

type part struct {
	done      bool
	status    string
	source    string
	fetchedAt time.Time
	target    string
}

type refEntry struct {
	skipPage bool
	api      part
	ref      profiles.Reference
	page     part
	pg       profiles.PublicPage
}

func (x *Session) References(ctx context.Context, targets []material.Target, pages bool) map[string]RefResult {
	out := map[string]RefResult{}
	queue := make([]material.Target, 0, len(targets))
	for _, t := range targets {
		t.Layer = 1
		queue = append(queue, t)
	}
	queued := map[string]bool{}
	for _, t := range queue {
		queued[t.Key] = true
	}
	links := map[string][]material.Target{}
	for i := 0; i < len(queue); i++ {
		t := queue[i]
		if _, ok := out[t.Key]; ok {
			continue
		}
		r := x.reference(ctx, t, pages)
		out[t.Key] = r
		if t.Layer != 1 || r.Status != profiles.StatusOK || r.Profile == nil {
			continue
		}
		for _, b := range material.BioReferences(r.Profile.About) {
			b.Layer = 2
			links[t.Key] = append(links[t.Key], b)
			if !queued[b.Key] {
				queued[b.Key] = true
				queue = append(queue, b)
			}
		}
	}
	for key, ts := range links {
		p := out[key].Profile
		for _, b := range ts {
			var lp *material.RefProfile
			if q := out[b.Key].Profile; q != nil {
				c := *q
				c.Links = nil
				lp = &c
			}
			p.Links = append(p.Links, material.BioLink{Text: b.Text, Profile: lp})
		}
	}
	return out
}

func (x *Session) reference(ctx context.Context, t material.Target, pages bool) RefResult {
	e, existed := x.refs[t.Key]
	if !existed {
		e = &refEntry{}
		x.refs[t.Key] = e
	}
	apiBefore := e.api.done
	if !e.api.done {
		x.fetchAPI(ctx, t, e)
	}
	x.useOf(profiles.KindReference, e.api, apiBefore)

	usePage := pages && needPage(t, e)
	pageBefore := e.page.done
	if usePage {
		if !e.page.done {
			x.fetchPage(ctx, t, e)
		}
		if e.page.target != "" {
			x.useOf(profiles.KindPublicPage, e.page, pageBefore)
		}
	}

	r := RefResult{Target: t, Status: e.api.status, Source: e.api.source, FetchedAt: e.api.fetchedAt}
	pageOK := usePage && e.page.status == profiles.StatusOK
	if e.api.status == profiles.StatusOK {
		p := &material.RefProfile{Kind: e.ref.Kind, Name: e.ref.Name, About: e.ref.Bio}
		if pageOK && e.pg.Title == e.ref.Name {
			if p.About == "" {
				p.About = e.pg.Description
			}
			p.Audience = e.pg.Extra
		}
		r.Profile = p
	} else if pageOK {
		r.Status, r.Source, r.FetchedAt = profiles.StatusOK, e.page.source, e.page.fetchedAt
		r.Profile = &material.RefProfile{Kind: e.pg.Kind, Name: e.pg.Title, About: e.pg.Description, Audience: e.pg.Extra}
	} else if usePage && e.page.status == StatusOverBudget && e.api.status == StatusUnsupported {
		r.Status = StatusOverBudget
	} else if usePage && e.page.status == profiles.StatusNotFound {
		r.Status, r.Source, r.FetchedAt = profiles.StatusNotFound, e.page.source, e.page.fetchedAt
	}
	if apiBefore && (!usePage || pageBefore) && r.Source != "" {
		r.Source = SourceTask
	}
	return r
}

func needPage(t material.Target, e *refEntry) bool {
	if e.skipPage {
		return false
	}
	if strings.HasPrefix(t.Key, "invite:") {
		return true
	}
	switch e.api.status {
	case profiles.StatusNotFound, profiles.StatusFailed:
		return true
	case profiles.StatusOK:
		return e.ref.Kind == telegram.ReferenceUser && e.ref.Bio == ""
	}
	return false
}

func (x *Session) fetchAPI(ctx context.Context, t material.Target, e *refEntry) {
	e.api.done = true
	if code, ok := strings.CutPrefix(t.Key, "invite:"); ok {
		e.api.status, e.api.target = StatusUnsupported, "invite:"+code
		return
	}
	name := strings.TrimPrefix(t.Key, "username:")
	e.api.target = name
	if len(name) < 4 || x.o.Profiles == nil {
		e.api.status, e.skipPage = profiles.StatusNotFound, true
		return
	}
	res, ran := x.o.Profiles.GetGated(ctx, profiles.KindReference, x.botID, name, x.lookups.Take)
	if !ran {
		e.api.status = StatusOverBudget
		return
	}
	e.api.status, e.api.fetchedAt, e.api.source = res.Status, res.FetchedAt.UTC(), sourceOf(res)
	if res.Status != profiles.StatusOK {
		return
	}
	if json.Unmarshal(res.Data, &e.ref) != nil {
		e.api.status = profiles.StatusFailed
	} else if e.ref.ID == 0 || !strings.EqualFold(e.ref.Username, name) {
		e.api.status = profiles.StatusNotFound
	}
}

func (x *Session) fetchPage(ctx context.Context, t material.Target, e *refEntry) {
	e.page.done = true
	url, ok := tmepage.PageURL(t.Key, t.Text)
	if !ok || x.o.Profiles == nil {
		e.page.status = profiles.StatusFailed
		return
	}
	e.page.target = url
	res, ran := x.o.Profiles.GetGated(ctx, profiles.KindPublicPage, x.botID, url, x.lookups.Take)
	if !ran {
		e.page.status = StatusOverBudget
		return
	}
	e.page.status, e.page.fetchedAt, e.page.source = res.Status, res.FetchedAt.UTC(), sourceOf(res)
	if res.Status == profiles.StatusOK && json.Unmarshal(res.Data, &e.pg) != nil {
		e.page.status = profiles.StatusFailed
	}
}

func sourceOf(r profiles.Result) string {
	if r.FromCache {
		return SourceCache
	}
	return SourceFetched
}

func (x *Session) useOf(kind profiles.Kind, p part, before bool) {
	source := p.source
	if before && source != "" {
		source = SourceTask
	}
	x.use(kind, p.target, source, p.status, p.fetchedAt)
}
