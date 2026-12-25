package dryrun_test

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/madousho-ai/madoumaki/internal/dryrun"
	"github.com/madousho-ai/madoumaki/internal/imaging"
	"github.com/madousho-ai/madoumaki/internal/material"
)

var (
	now  = time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	chat = material.Chat{ID: -1001, Type: "supergroup", Title: "群", Username: new("grp")}
)

//go:fix inline
func sp(s string) *string { return new(s) }

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestFormSnapshotMessage(t *testing.T) {
	f := dryrun.Form{
		Message: &dryrun.FormMessage{Text: "进 @somechannel 领福利", Forwarded: true,
			Buttons: []dryrun.FormButton{{Text: "领取", URL: "https://t.me/+AbCd"}, {Text: "无链接"}}},
		Sender: &dryrun.FormPerson{Name: "张三", Username: "@zs", IsBot: true, IsPremium: true, Bio: "代发"},
		Reply:  &dryrun.FormReply{Text: "原消息", Sender: &dryrun.FormPerson{Name: "李四"}},
	}
	got, err := dryrun.FormSnapshot(material.EventMessage, f, nil, chat, now)
	if err != nil {
		t.Fatal(err)
	}
	s := got.Snapshot
	if s.V != material.SchemaVersion || s.Event != material.EventMessage || !reflect.DeepEqual(s.Chat, chat) || s.Join != nil || s.JoinRequest != nil {
		t.Fatalf("snapshot %+v", s)
	}
	m := s.Message
	if m.ID != 0 || m.Date != int(now.Unix()) || m.SenderChat != nil || m.Text != "进 @somechannel 领福利" || len(m.Entities) != 0 || len(m.Media) != 0 {
		t.Fatalf("message %+v", m)
	}
	want := &material.Person{ID: 0, Name: "张三", Username: new("zs"), IsBot: true, IsPremium: true}
	if !reflect.DeepEqual(m.From, want) {
		t.Fatalf("from %+v", m.From)
	}
	if !reflect.DeepEqual(m.Buttons, [][]material.Button{{{Text: "领取", URL: new("https://t.me/+AbCd")}}, {{Text: "无链接"}}}) {
		t.Fatalf("buttons %+v", m.Buttons)
	}
	if m.ForwardOrigin == nil {
		t.Fatal("forwarded lost")
	}
	if m.Reply == nil || m.Reply.Text != "原消息" || m.Reply.ID != 0 || !reflect.DeepEqual(m.Reply.From, &material.Person{Name: "李四"}) {
		t.Fatalf("reply %+v", m.Reply)
	}
	if got.Bio != "代发" || len(got.Uploads) != 0 {
		t.Fatalf("bio %q uploads %v", got.Bio, got.Uploads)
	}

	f.Message.Forwarded = false
	f.Reply = nil
	got, err = dryrun.FormSnapshot(material.EventMessage, f, nil, chat, now)
	if err != nil || got.Snapshot.Message.ForwardOrigin != nil || got.Snapshot.Message.Reply != nil {
		t.Fatalf("plain %+v %v", got.Snapshot.Message, err)
	}
}

func TestFormSnapshotImages(t *testing.T) {
	raw := [][]byte{pngBytes(t, 1024, 256), []byte("not an image")}
	f := dryrun.Form{Message: &dryrun.FormMessage{Text: "看图"}, Sender: &dryrun.FormPerson{Name: "张三"}}
	got, err := dryrun.FormSnapshot(material.EventMessage, f, raw, chat, now)
	if err != nil {
		t.Fatal(err)
	}
	m := got.Snapshot.Message
	if m.Text != "" || m.Caption != "看图" || len(m.Media) != 2 {
		t.Fatalf("media %+v", m.Media)
	}
	for i, md := range m.Media {
		id := []string{"upload:0", "upload:1"}[i]
		if md.Type != "photo" || len(md.Files) != 1 {
			t.Fatalf("media %d %+v", i, md)
		}
		fl := md.Files[0]
		if fl.Role != material.RoleOriginal || fl.FileID != id || fl.FileUniqueID != id || fl.Bytes != int64(len(raw[i])) {
			t.Fatalf("file %d %+v", i, fl)
		}
	}
	if len(got.Uploads) != 2 || got.Uploads[0].FileUniqueID != "upload:0" || got.Uploads[0].Status != imaging.StatusOK ||
		got.Uploads[0].Image.Width != 512 || got.Uploads[0].Image.Height != 128 || len(got.Uploads[0].Image.PNG) == 0 {
		t.Fatalf("upload 0 %+v", got.Uploads[0].Status)
	}
	if got.Uploads[1].FileUniqueID != "upload:1" || got.Uploads[1].Status != imaging.StatusDecodeFailed {
		t.Fatalf("upload 1 %+v", got.Uploads[1].Status)
	}
}

func TestFormSnapshotMemberJoin(t *testing.T) {
	cases := []struct {
		method string
		check  func(j *material.Join) bool
	}{
		{material.JoinBySelf, func(j *material.Join) bool { return j.InviteLink == nil && !j.ViaJoinRequest }},
		{material.JoinByInviteLink, func(j *material.Join) bool { return j.InviteLink != nil && j.InviteLink.Name == "春节活动" }},
		{material.JoinByRequest, func(j *material.Join) bool { return j.ViaJoinRequest }},
		{material.JoinByAdded, func(j *material.Join) bool { return j.InviteLink == nil && !j.ViaJoinRequest }},
	}
	for _, c := range cases {
		t.Run(c.method, func(t *testing.T) {
			f := dryrun.Form{Member: &dryrun.FormPerson{Name: "王五", Username: "ww", IsPremium: true, Bio: "简介"},
				Method: c.method, InviteLinkName: "春节活动"}
			got, err := dryrun.FormSnapshot(material.EventMemberJoin, f, nil, chat, now)
			if err != nil {
				t.Fatal(err)
			}
			s := got.Snapshot
			j := s.Join
			if s.Event != material.EventMemberJoin || s.Message != nil || j == nil || j.Date != int(now.Unix()) || !reflect.DeepEqual(s.Chat, chat) {
				t.Fatalf("snapshot %+v", s)
			}
			if !reflect.DeepEqual(j.Member, material.Person{Name: "王五", Username: new("ww"), IsPremium: true}) {
				t.Fatalf("member %+v", j.Member)
			}
			if material.JoinMethod(*j) != c.method || !c.check(j) {
				t.Fatalf("join %+v", j)
			}
			if got.Bio != "简介" {
				t.Fatalf("bio %q", got.Bio)
			}
		})
	}
}

func TestFormSnapshotJoinRequest(t *testing.T) {
	f := dryrun.Form{Applicant: &dryrun.FormPerson{Name: "赵六", Username: "zl"}, Bio: "想进群", InviteLinkName: "链接"}
	got, err := dryrun.FormSnapshot(material.EventJoinRequest, f, nil, chat, now)
	if err != nil {
		t.Fatal(err)
	}
	s := got.Snapshot
	r := s.JoinRequest
	if s.Event != material.EventJoinRequest || s.Message != nil || s.Join != nil || r == nil || r.Date != int(now.Unix()) ||
		r.Bio != "想进群" || r.InviteLink == nil || r.InviteLink.Name != "链接" {
		t.Fatalf("snapshot %+v", s)
	}
	if !reflect.DeepEqual(r.Applicant, material.Person{Name: "赵六", Username: new("zl")}) {
		t.Fatalf("applicant %+v", r.Applicant)
	}
	if got.Bio != "想进群" {
		t.Fatalf("bio %q", got.Bio)
	}
	f.InviteLinkName = ""
	got, _ = dryrun.FormSnapshot(material.EventJoinRequest, f, nil, chat, now)
	if got.Snapshot.JoinRequest.InviteLink != nil {
		t.Fatal("empty invite link name kept")
	}
}

func TestFormSnapshotInvalid(t *testing.T) {
	sender := &dryrun.FormPerson{Name: "张三"}
	buttons := make([]dryrun.FormButton, 21)
	for i := range buttons {
		buttons[i] = dryrun.FormButton{Text: "b"}
	}
	img := []byte{1}
	cases := []struct {
		name   string
		event  string
		f      dryrun.Form
		images [][]byte
		field  string
		code   string
	}{
		{"text too long", material.EventMessage, dryrun.Form{Message: &dryrun.FormMessage{Text: strings.Repeat("字", 4097)}, Sender: sender}, nil, "message.text", "too_long"},
		{"too many buttons", material.EventMessage, dryrun.Form{Message: &dryrun.FormMessage{Buttons: buttons}, Sender: sender}, nil, "message.buttons", "too_many"},
		{"no sender name", material.EventMessage, dryrun.Form{Message: &dryrun.FormMessage{Text: "x"}, Sender: &dryrun.FormPerson{}}, nil, "sender.name", "required"},
		{"no message", material.EventMessage, dryrun.Form{Sender: sender}, nil, "message", "required"},
		{"too many images", material.EventMessage, dryrun.Form{Message: &dryrun.FormMessage{Text: "x"}, Sender: sender}, [][]byte{img, img, img, img, img}, "images", "too_many"},
		{"image too large", material.EventMessage, dryrun.Form{Message: &dryrun.FormMessage{Text: "x"}, Sender: sender}, [][]byte{img, make([]byte, 4<<20+1)}, "images[1]", "too_large"},
		{"member join images", material.EventMemberJoin, dryrun.Form{Member: sender, Method: material.JoinBySelf}, [][]byte{img}, "images", "not_allowed"},
		{"join request images", material.EventJoinRequest, dryrun.Form{Applicant: sender}, [][]byte{img}, "images", "not_allowed"},
		{"bad method", material.EventMemberJoin, dryrun.Form{Member: sender, Method: "teleport"}, nil, "method", "invalid_value"},
		{"no member name", material.EventMemberJoin, dryrun.Form{Member: &dryrun.FormPerson{}, Method: material.JoinBySelf}, nil, "member.name", "required"},
		{"no applicant", material.EventJoinRequest, dryrun.Form{}, nil, "applicant", "required"},
		{"bad event", "edited", dryrun.Form{}, nil, "event", "invalid_value"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := dryrun.FormSnapshot(c.event, c.f, c.images, chat, now)
			var fe *dryrun.FormError
			if !errors.As(err, &fe) || len(fe.Fields) == 0 || fe.Fields[0].Field != c.field || fe.Fields[0].Code != c.code {
				t.Fatalf("err %v", err)
			}
		})
	}
	_, err := dryrun.FormSnapshot(material.EventMessage, dryrun.Form{Message: &dryrun.FormMessage{Text: strings.Repeat("字", 4096)}, Sender: sender}, nil, chat, now)
	if err != nil {
		t.Fatalf("4096: %v", err)
	}
}
