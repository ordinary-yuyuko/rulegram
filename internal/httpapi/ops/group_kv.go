package ops

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/madousho-ai/madoumaki/internal/authz"
	"github.com/madousho-ai/madoumaki/internal/groupkv"
	"github.com/madousho-ai/madoumaki/internal/records"
)

type GroupKVStatus struct {
	Used     int64 `json:"used" doc:"Items in use, not counting expired keys"`
	Limit    int   `json:"limit" doc:"Item limit; -1 is unlimited"`
	Full     bool  `json:"full"`
	Disabled bool  `json:"disabled"`
}

type GroupKVEntry struct {
	Name      string     `json:"name"`
	Type      string     `json:"type" enum:"string,set,hash"`
	Items     int64      `json:"items"`
	ExpiresAt *time.Time `json:"expires_at" required:"true" nullable:"true" doc:"null when the key does not expire"`
}

type GroupKVEntryDetail struct {
	GroupKVEntry

	Value *string `json:"value,omitempty" required:"false" doc:"The value of a string key; absent for sets and hashes"`
}

type GroupKVMember struct {
	Member string  `json:"member"`
	Value  *string `json:"value" required:"true" nullable:"true" doc:"The field value of a hash; null for a set"`
}

type GroupKVEditBody struct {
	Op         string  `json:"op" doc:"set_string, add_member, remove_member, set_field, remove_field, set_expiry, clear_expiry or delete"`
	Name       string  `json:"name"`
	Value      *string `json:"value,omitempty" required:"false"`
	Member     *string `json:"member,omitempty" required:"false"`
	Field      *string `json:"field,omitempty" required:"false"`
	ExpiresIn  *int64  `json:"expires_in,omitempty" required:"false" doc:"Seconds, a positive integer"`
	KeepExpiry bool    `json:"keep_expiry,omitempty" required:"false" doc:"set_string only: keep the current expiry"`
	IfAbsent   bool    `json:"if_absent,omitempty" required:"false" doc:"set_string only: fail with 409 when the key exists"`
}

type GroupKVEditResponse struct {
	Result records.KVResult `json:"result"`
	Status GroupKVStatus    `json:"status"`
}

type GroupKVClearResponse struct {
	DeletedItems int64         `json:"deleted_items"`
	Status       GroupKVStatus `json:"status"`
}

type GroupKVBusyFailure struct {
	BlueprintID   int64     `json:"blueprint_id"`
	BlueprintName string    `json:"blueprint_name"`
	At            time.Time `json:"at"`
	NodeID        string    `json:"node_id"`
	NodeName      string    `json:"node_name"`
}

type ListGroupKVEntriesInput struct {
	GroupID         int64  `path:"group_id"`
	Prefix          string `query:"prefix" doc:"Only keys starting with this; empty is all"`
	PageNumberInput        //nolint:embeddedstructfieldcheck // field order sets the OpenAPI parameter order
}

type GroupKVNameInput struct {
	GroupID int64  `path:"group_id"`
	Name    string `query:"name"`
}

type ListGroupKVMembersInput struct {
	GroupID         int64  `path:"group_id"`
	Name            string `query:"name"`
	PageNumberInput        //nolint:embeddedstructfieldcheck // field order sets the OpenAPI parameter order
}

type EditGroupKVInput struct {
	GroupID int64 `path:"group_id"`
	Body    GroupKVEditBody
}

type ClearGroupKVInput struct {
	GroupID int64 `path:"group_id"`
	Body    struct{}
}

type GroupKVStatusOutput struct{ Body GroupKVStatus }
type GroupKVEntriesOutput struct{ Body NumberedPage[GroupKVEntry] }
type GroupKVEntryOutput struct{ Body GroupKVEntryDetail }
type GroupKVMembersOutput struct{ Body NumberedPage[GroupKVMember] }
type GroupKVEditOutput struct{ Body GroupKVEditResponse }
type GroupKVClearOutput struct{ Body GroupKVClearResponse }
type GroupKVBusyFailuresOutput struct {
	Body struct {
		Items []GroupKVBusyFailure `json:"items"`
	}
}

func groupKVStatus(st groupkv.Status) GroupKVStatus {
	return GroupKVStatus{Used: st.Used, Limit: st.Limit, Full: st.Full, Disabled: st.Disabled}
}

func groupKVEntry(e groupkv.Entry) GroupKVEntry {
	return GroupKVEntry{Name: e.Name, Type: e.Type, Items: e.Items, ExpiresAt: e.ExpiresAt}
}

func kvResult(r groupkv.Result) records.KVResult {
	f := r.Fields
	out := records.KVResult{Value: f["value"], Number: f["number"], Bool: f["bool"], Full: r.Full}
	if v, ok := f["exists"].(bool); ok {
		out.Exists = &v
	}
	if v, ok := f["ok"].(bool); ok {
		out.OK = &v
	}
	return out
}

func RegisterGroupKV(api huma.API, svc *groupkv.Service) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusServiceUnavailable}
	limited := append(append([]int{}, errs...), http.StatusConflict, http.StatusUnprocessableEntity, http.StatusTooManyRequests)
	op := func(id, method, path, summary, action string, errs []int) huma.Operation {
		return Action(huma.Operation{OperationID: id, Method: method, Path: "/api/groups/{group_id}" + path, Summary: summary,
			Tags: []string{"groups"}, Errors: errs}, action)
	}
	status := func(ctx context.Context, gid int64) (GroupKVStatus, error) {
		st, err := svc.Status(ctx, gid)
		if err != nil {
			return GroupKVStatus{}, mapErr(err)
		}
		return groupKVStatus(st), nil
	}

	huma.Register(api, op("getGroupKV", http.MethodGet, "/kv", "Get how many items the group KV store uses and its limit", authz.ActionGroupKVView, errs),
		func(ctx context.Context, in *GroupPathInput) (*GroupKVStatusOutput, error) {
			st, err := status(ctx, grantedGroupID(ctx, in.GroupID))
			if err != nil {
				return nil, err
			}
			return &GroupKVStatusOutput{Body: st}, nil
		})

	huma.Register(api, op("listGroupKVEntries", http.MethodGet, "/kv/entries", "List the keys of the group KV store in byte order, without expired ones", authz.ActionGroupKVView, limited),
		func(ctx context.Context, in *ListGroupKVEntriesInput) (*GroupKVEntriesOutput, error) {
			gid := grantedGroupID(ctx, in.GroupID)
			if err := svc.AllowView(ctx, gid); err != nil {
				return nil, mapErr(err)
			}
			es, total, err := svc.List(ctx, gid, in.Prefix, in.Offset(), in.Limit)
			if err != nil {
				return nil, mapErr(err)
			}
			out := &GroupKVEntriesOutput{}
			out.Body.Total = total
			out.Body.Items = make([]GroupKVEntry, len(es))
			for i, e := range es {
				out.Body.Items[i] = groupKVEntry(e)
			}
			return out, nil
		})

	huma.Register(api, op("getGroupKVEntry", http.MethodGet, "/kv/entry", "Get one key of the group KV store", authz.ActionGroupKVView, limited),
		func(ctx context.Context, in *GroupKVNameInput) (*GroupKVEntryOutput, error) {
			gid := grantedGroupID(ctx, in.GroupID)
			if err := svc.AllowView(ctx, gid); err != nil {
				return nil, mapErr(err)
			}
			e, err := svc.Get(ctx, gid, in.Name)
			if err != nil {
				return nil, groupKVErr(err, "query")
			}
			return &GroupKVEntryOutput{Body: GroupKVEntryDetail{GroupKVEntry: groupKVEntry(e), Value: e.Value}}, nil
		})

	huma.Register(api, op("listGroupKVMembers", http.MethodGet, "/kv/members", "List the members of a set or the fields of a hash", authz.ActionGroupKVView, limited),
		func(ctx context.Context, in *ListGroupKVMembersInput) (*GroupKVMembersOutput, error) {
			gid := grantedGroupID(ctx, in.GroupID)
			if err := svc.AllowView(ctx, gid); err != nil {
				return nil, mapErr(err)
			}
			ms, total, err := svc.Members(ctx, gid, in.Name, in.Offset(), in.Limit)
			if err != nil {
				return nil, groupKVErr(err, "query")
			}
			out := &GroupKVMembersOutput{}
			out.Body.Total = total
			out.Body.Items = make([]GroupKVMember, len(ms))
			for i, m := range ms {
				out.Body.Items[i] = GroupKVMember{Member: m.Member, Value: m.Value}
			}
			return out, nil
		})

	huma.Register(api, op("editGroupKV", http.MethodPost, "/kv/edit", "Change or delete one key of the group KV store", authz.ActionGroupKVManage, limited),
		func(ctx context.Context, in *EditGroupKVInput) (*GroupKVEditOutput, error) {
			gid := grantedGroupID(ctx, in.GroupID)
			if err := svc.AllowWrite(ctx, gid); err != nil {
				return nil, mapErr(err)
			}
			b := in.Body
			res, err := svc.Edit(ctx, gid, groupkv.Edit{
				Op: b.Op, Name: b.Name, Value: b.Value, Member: b.Member, Field: b.Field,
				ExpiresIn: b.ExpiresIn, KeepExpiry: b.KeepExpiry, IfAbsent: b.IfAbsent,
			})
			if err != nil {
				return nil, mapErr(err)
			}
			st, err := status(ctx, gid)
			if err != nil {
				return nil, err
			}
			return &GroupKVEditOutput{Body: GroupKVEditResponse{Result: kvResult(res), Status: st}}, nil
		})

	huma.Register(api, op("clearGroupKV", http.MethodPost, "/kv/clear", "Delete every key of the group KV store", authz.ActionGroupKVManage, limited),
		func(ctx context.Context, in *ClearGroupKVInput) (*GroupKVClearOutput, error) {
			gid := grantedGroupID(ctx, in.GroupID)
			if err := svc.AllowWrite(ctx, gid); err != nil {
				return nil, mapErr(err)
			}
			n, err := svc.Clear(ctx, gid)
			if err != nil {
				return nil, mapErr(err)
			}
			st, err := status(ctx, gid)
			if err != nil {
				return nil, err
			}
			return &GroupKVClearOutput{Body: GroupKVClearResponse{DeletedItems: n, Status: st}}, nil
		})

	huma.Register(api, op("listGroupKVBusyFailures", http.MethodGet, "/kv-busy-failures", "List the blueprints whose KV node last failed because the group KV store was busy, newest first", authz.ActionGroupBlueprintsView, errs),
		func(ctx context.Context, in *GroupPathInput) (*GroupKVBusyFailuresOutput, error) {
			fs, err := svc.BusyFailures(ctx, grantedGroupID(ctx, in.GroupID))
			if err != nil {
				return nil, mapErr(err)
			}
			out := &GroupKVBusyFailuresOutput{}
			out.Body.Items = make([]GroupKVBusyFailure, len(fs))
			for i, f := range fs {
				out.Body.Items[i] = GroupKVBusyFailure{BlueprintID: f.BlueprintID, BlueprintName: f.BlueprintName, At: f.At.UTC(), NodeID: f.NodeID, NodeName: f.NodeName}
			}
			return out, nil
		})
}
