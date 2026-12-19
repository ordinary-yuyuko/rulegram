package nodes

import "encoding/json"

type MessageFacts struct {
	SenderIsAdmin    bool `json:"sender_is_admin"`
	SenderIsBot      bool `json:"sender_is_bot"`
	AutomaticForward bool `json:"automatic_forward"`
}

type JoinFacts struct {
	MemberIsBot  bool `json:"member_is_bot"`
	AddedByAdmin bool `json:"added_by_admin"`
}

type Facts struct {
	Message *MessageFacts
	Join    *JoinFacts
}

func (f Facts) MarshalJSON() ([]byte, error) {
	if f.Join != nil {
		return json.Marshal(f.Join)
	}
	if f.Message != nil {
		return json.Marshal(f.Message)
	}
	return []byte("{}"), nil
}

func (f *Facts) UnmarshalJSON(b []byte) error {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(b, &keys); err != nil {
		return err
	}
	*f = Facts{}
	_, a := keys["member_is_bot"]
	_, c := keys["added_by_admin"]
	if a || c {
		f.Join = &JoinFacts{}
		return json.Unmarshal(b, f.Join)
	}
	if len(keys) == 0 {
		return nil
	}
	f.Message = &MessageFacts{}
	return json.Unmarshal(b, f.Message)
}
