package material

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestSnapshotContractExample(t *testing.T) {
	s := Snapshot{V: SchemaVersion, Event: EventMessage, Chat: Chat{ID: -1001234567890, Type: "supergroup"}, Message: &Message{
		ID: 42, Date: 1766140000,
		From:            &Person{ID: 111, Name: "Alice", Username: new("alice")},
		Text:            "看看 这个",
		Entities:        []Entity{{Type: "text_link", Offset: 3, Length: 2, URL: "https://example.com"}},
		CaptionEntities: []Entity{},
		Media:           []Media{{Type: "document", FileName: "a.pdf", MimeType: "application/pdf"}},
		Buttons:         [][]Button{{{Text: "领取", URL: new("https://t.me/x")}}},
		ForwardOrigin:   &Origin{Type: "channel", Name: "Some Channel", Username: new("somechan")},
	}}
	want := `{"v":1,"event":"message","chat":{"id":-1001234567890,"type":"supergroup"},"message":{"id":42,"date":1766140000,"edit_date":0,"from":{"id":111,"name":"Alice","username":"alice","is_bot":false,"is_premium":false},"sender_chat":null,"is_automatic_forward":false,"text":"看看 这个","entities":[{"type":"text_link","offset":3,"length":2,"url":"https://example.com"}],"caption":null,"caption_entities":[],"media":[{"type":"document","file_name":"a.pdf","mime_type":"application/pdf"}],"buttons":[[{"text":"领取","url":"https://t.me/x"}]],"forward_origin":{"type":"channel","name":"Some Channel","username":"somechan"},"via_bot":null,"quote":null,"reply":null}}`
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != want {
		t.Fatalf("got  %s\nwant %s", raw, want)
	}
	var back Snapshot
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, s) {
		t.Fatalf("round trip = %+v", back.Message)
	}
}

func TestOptStringEmptyText(t *testing.T) {
	raw, err := json.Marshal(Message{})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if string(m["text"]) != "null" || string(m["caption"]) != "null" {
		t.Fatalf("text=%s caption=%s", m["text"], m["caption"])
	}
}

func TestSnapshotJoinRequest(t *testing.T) {
	s := Snapshot{V: SchemaVersion, Event: EventJoinRequest, Chat: Chat{ID: -1001, Type: "supergroup"}, JoinRequest: &JoinRequest{
		Date: 1797650000, Applicant: Person{ID: 201, Name: "张三"},
	}}
	want := `{"v":1,"event":"join_request","chat":{"id":-1001,"type":"supergroup"},"join_request":{"date":1797650000,"applicant":{"id":201,"name":"张三","username":null,"is_bot":false,"is_premium":false},"bio":"","invite_link":null}}`
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != want {
		t.Fatalf("got  %s\nwant %s", raw, want)
	}
	var back Snapshot
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, s) {
		t.Fatalf("round trip = %+v", back.JoinRequest)
	}
}
