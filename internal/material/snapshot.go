package material

import "encoding/json"

const SchemaVersion = 1

const (
	EventMessage     = "message"
	EventMemberJoin  = "member_join"
	EventJoinRequest = "join_request"
)

type Snapshot struct {
	V       int      `json:"v"`
	Event   string   `json:"event"`
	Chat    Chat     `json:"chat"`
	Message *Message `json:"message,omitempty"`
	Join    *Join    `json:"join,omitempty"`

	JoinRequest *JoinRequest `json:"join_request,omitempty"`
}

type Person struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	Username  *string `json:"username"`
	IsBot     bool    `json:"is_bot"`
	IsPremium bool    `json:"is_premium"`
}

type Chat struct {
	ID       int64   `json:"id"`
	Type     string  `json:"type"`
	Title    string  `json:"title,omitempty"`
	Username *string `json:"username,omitempty"`
}

type Message struct {
	ID                 int        `json:"id"`
	Date               int        `json:"date"`
	EditDate           int        `json:"edit_date"`
	From               *Person    `json:"from"`
	SenderChat         *Chat      `json:"sender_chat"`
	IsAutomaticForward bool       `json:"is_automatic_forward"`
	Text               OptString  `json:"text"`
	Entities           []Entity   `json:"entities"`
	Caption            OptString  `json:"caption"`
	CaptionEntities    []Entity   `json:"caption_entities"`
	Media              []Media    `json:"media"`
	Buttons            [][]Button `json:"buttons"`
	ForwardOrigin      *Origin    `json:"forward_origin"`
	ViaBot             *Person    `json:"via_bot"`
	Quote              *string    `json:"quote"`
	Reply              *Message   `json:"reply"`
}

type Entity struct {
	Type   string  `json:"type"`
	Offset int     `json:"offset"`
	Length int     `json:"length"`
	URL    string  `json:"url,omitempty"`
	User   *Person `json:"user,omitempty"`

	CustomEmojiID string `json:"custom_emoji_id,omitempty"`
}

type Media struct {
	Type      string `json:"type"`
	FileName  string `json:"file_name,omitempty"`
	Title     string `json:"title,omitempty"`
	Performer string `json:"performer,omitempty"`
	MimeType  string `json:"mime_type,omitempty"`
	Emoji     string `json:"emoji,omitempty"`
	SetName   string `json:"set_name,omitempty"`
	Duration  int    `json:"duration,omitempty"`
	Question  string `json:"question,omitempty"`
	Format    string `json:"format,omitempty"`
	Files     []File `json:"files,omitempty"`
}

const (
	StickerAnimated = "animated"
	StickerVideo    = "video"
)

const (
	RoleOriginal  = "original"
	RoleThumbnail = "thumbnail"
)

type File struct {
	Role         string `json:"role"`
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	Bytes        int64  `json:"bytes"`
}

type Button struct {
	Text string  `json:"text"`
	URL  *string `json:"url"`
}

type Origin struct {
	Type     string  `json:"type"`
	Name     string  `json:"name"`
	Username *string `json:"username,omitempty"`
}

type Join struct {
	Date                    int         `json:"date"`
	Member                  Person      `json:"member"`
	Actor                   Person      `json:"actor"`
	InviteLink              *InviteLink `json:"invite_link"`
	ViaJoinRequest          bool        `json:"via_join_request"`
	ViaChatFolderInviteLink bool        `json:"via_chat_folder_invite_link"`
}

type JoinRequest struct {
	Date       int         `json:"date"`
	Applicant  Person      `json:"applicant"`
	Bio        string      `json:"bio"`
	InviteLink *InviteLink `json:"invite_link"`
}

type InviteLink struct {
	Name    string `json:"name,omitempty"`
	Creator Person `json:"creator"`
}

func (s Snapshot) Sender() (*Person, *Chat) {
	if s.Message == nil {
		return nil, nil
	}
	if s.Message.SenderChat != nil {
		return nil, s.Message.SenderChat
	}
	return s.Message.From, nil
}

type OptString string

func (s OptString) MarshalJSON() ([]byte, error) {
	if s == "" {
		return []byte("null"), nil
	}
	return json.Marshal(string(s))
}

func (s *OptString) UnmarshalJSON(b []byte) error {
	var v *string
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*s = ""
	if v != nil {
		*s = OptString(*v)
	}
	return nil
}
