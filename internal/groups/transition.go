package groups

import (
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/store"
)

type Source int

const (
	// SourceUpdate is a real join notification (my_chat_member) from Telegram.
	SourceUpdate Source = iota
	// SourceProbe is a query to Telegram: a probe of an unregistered group or a sync.
	SourceProbe
)

type Person struct {
	ID   int64
	Name string
}

type MemberChange struct {
	TelegramID  int64
	AdminType   string // empty removes the person from the admin list
	DisplayName string
}

// Observation carries only what one update or one Telegram answer told us; nil fields were not seen.
type Observation struct {
	ChatID   int64
	Type     string
	Title    *string
	Present  *bool
	Source   Source
	AddedBy  *Person
	Admins   []store.GroupAdmin
	HasAdmin bool
	AdminsAt time.Time
	Member   *MemberChange
}

type Effect int

const (
	EffectSync Effect = iota + 1
	EffectLeaveWithNotice
	EffectLeave
)

type Result struct {
	// Group is the registration after the observation; nil means the group stays unregistered.
	Group         *store.Group
	GroupDirty    bool
	Request       *store.AdmissionRequest
	RequestDirty  bool
	ReplaceAdmins bool
	Admins        []store.GroupAdmin
	Member        *MemberChange
	Effects       []Effect
}

func boolPtr(b bool) *bool { return &b }

// Transition applies the registration transition table (data-model.md) to one observation.
// It is pure so the table can be locked by tests; Observe does the reading and writing.
func Transition(cur *store.Group, mode string, allowlisted bool, req *store.AdmissionRequest, obs Observation, now time.Time) Result {
	var r Result
	if cur != nil {
		g := *cur
		r.Group = &g
	}
	if req != nil {
		q := *req
		r.Request = &q
	}
	blocked := mode == store.AccessModeAllowlist && !allowlisted
	registeredPresent := r.Group != nil && r.Group.BotStatus == store.BotStatusPresent

	if obs.Present != nil {
		switch {
		case *obs.Present && !registeredPresent && blocked:
			r.Effects = append(r.Effects, admissionRequest(&r, obs, now))
			return r
		case *obs.Present && !registeredPresent:
			if r.Group == nil {
				r.Group = &store.Group{ChatID: obs.ChatID, Type: obs.Type}
				if obs.Title != nil {
					r.Group.Title = *obs.Title
				}
			}
			r.Group.BotStatus = store.BotStatusPresent
			r.Group.JoinedAt = now
			r.Group.LeftAt = nil
			r.Group.AddedByID, r.Group.AddedByName = nil, nil
			if obs.Source == SourceUpdate && obs.AddedBy != nil {
				id, name := obs.AddedBy.ID, obs.AddedBy.Name
				r.Group.AddedByID, r.Group.AddedByName = &id, &name
			}
			r.GroupDirty = true
			registeredPresent = true
			if !obs.HasAdmin {
				r.Effects = append(r.Effects, EffectSync)
			}
		case *obs.Present && registeredPresent && blocked:
			r.Effects = append(r.Effects, EffectLeave)
		case !*obs.Present && registeredPresent:
			r.Group.BotStatus = store.BotStatusLeft
			t := now
			r.Group.LeftAt = &t
			r.GroupDirty = true
			registeredPresent = false
		}
	}

	if r.Group == nil {
		return r
	}
	if obs.Title != nil && *obs.Title != r.Group.Title {
		r.Group.Title = *obs.Title
		r.GroupDirty = true
	}
	if obs.Type != "" && obs.Type != r.Group.Type {
		r.Group.Type = obs.Type
		r.GroupDirty = true
	}
	if !registeredPresent {
		return r
	}
	if obs.HasAdmin {
		r.ReplaceAdmins = true
		r.Admins = obs.Admins
		t := obs.AdminsAt
		r.Group.AdminsSyncedAt = &t
		r.GroupDirty = true
	}
	if obs.Member != nil {
		r.Member = obs.Member
	}
	return r
}

// admissionRequest records a join blocked by the allowlist. A probe only sends the leave notice
// when it creates the request: otherwise every retry of a failed leave would notify the group again.
func admissionRequest(r *Result, obs Observation, now time.Time) Effect {
	r.RequestDirty = true
	title := ""
	if obs.Title != nil {
		title = *obs.Title
	} else if r.Group != nil {
		title = r.Group.Title
	}
	if r.Request == nil {
		r.Request = &store.AdmissionRequest{
			ChatID: obs.ChatID, Title: title, FirstSeenAt: now, LastSeenAt: now, Count: 1, Status: store.AdmissionPending,
		}
		if obs.Source == SourceUpdate && obs.AddedBy != nil {
			id, name := obs.AddedBy.ID, obs.AddedBy.Name
			r.Request.AddedByID, r.Request.AddedByName = &id, &name
		}
		return EffectLeaveWithNotice
	}
	r.Request.LastSeenAt = now
	if obs.Source == SourceProbe {
		return EffectLeave
	}
	r.Request.Count++
	if title != "" {
		r.Request.Title = title
	}
	if obs.AddedBy != nil {
		id, name := obs.AddedBy.ID, obs.AddedBy.Name
		r.Request.AddedByID, r.Request.AddedByName = &id, &name
	}
	return EffectLeaveWithNotice
}

type MigrationPlan struct {
	Noop bool
	// DeleteID is the row registered under the new chat ID that must go before the old row takes the ID.
	DeleteID  int64
	BotStatus string
}

// PlanMigration follows the migration table: the old row is kept because data hangs off its ID.
func PlanMigration(oldG, newG *store.Group) MigrationPlan {
	if oldG == nil {
		return MigrationPlan{Noop: true}
	}
	p := MigrationPlan{BotStatus: oldG.BotStatus}
	if newG != nil {
		p.DeleteID = newG.ID
		if newG.BotStatus == store.BotStatusPresent {
			p.BotStatus = store.BotStatusPresent
		}
	}
	return p
}
