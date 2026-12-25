package kv

import (
	"context"
	_ "embed"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const LoginTTL = 300 * time.Second

var (
	//go:embed scripts/create.lua
	createSrc string
	//go:embed scripts/open.lua
	openSrc string
	//go:embed scripts/set_message.lua
	setMessageSrc string
	//go:embed scripts/choose.lua
	chooseSrc string
	//go:embed scripts/check.lua
	checkSrc string
	//go:embed scripts/poll.lua
	pollSrc string
	//go:embed scripts/revert.lua
	revertSrc string
	//go:embed scripts/cancel.lua
	cancelSrc string

	createScript     = redis.NewScript(createSrc)
	openScript       = redis.NewScript(openSrc)
	setMessageScript = redis.NewScript(setMessageSrc)
	chooseScript     = redis.NewScript(chooseSrc)
	checkScript      = redis.NewScript(checkSrc)
	pollScript       = redis.NewScript(pollSrc)
	revertScript     = redis.NewScript(revertSrc)
	cancelScript     = redis.NewScript(cancelSrc)
)

func LoginKey(id string) string           { return "mdm:login:" + id }
func LoginLinkKey(linkHash string) string { return "mdm:login:link:" + linkHash }

type Store struct {
	c *redis.Client
}

func NewStore(c *redis.Client) *Store { return &Store{c: c} }

type NewLogin struct {
	ID          string
	LinkHash    string
	BrowserHash string
	Digits      int
	Decoys      [2]int
	IP          string
	Browser     string
	UserAgent   string
	CreatedAt   time.Time
}

func (s *Store) CreateLogin(ctx context.Context, l NewLogin) error {
	return createScript.Run(ctx, s.c, []string{LoginKey(l.ID), LoginLinkKey(l.LinkHash)},
		int(LoginTTL/time.Second), l.ID,
		"link_hash", l.LinkHash,
		"browser_hash", l.BrowserHash,
		"digits", strconv.Itoa(l.Digits),
		"decoys", strconv.Itoa(l.Decoys[0])+","+strconv.Itoa(l.Decoys[1]),
		"status", "pending",
		"locked_tg_id", "",
		"ip", l.IP,
		"browser", l.Browser,
		"user_agent", l.UserAgent,
		"created_at", strconv.FormatInt(l.CreatedAt.Unix(), 10),
	).Err()
}

func (s *Store) LookupLink(ctx context.Context, linkHash string) (string, error) {
	id, err := s.c.Get(ctx, LoginLinkKey(linkHash)).Result()
	if err == redis.Nil {
		return "", nil
	}
	return id, err
}

type OpenStatus string

const (
	OpenNew      OpenStatus = "ok_new"
	OpenSame     OpenStatus = "ok_same"
	OpenConflict OpenStatus = "conflict"
	OpenInvalid  OpenStatus = "invalid"
)

type MessageRef struct {
	ChatID    int64
	MessageID int64
	Lang      string
}

type OpenOutcome struct {
	Status  OpenStatus
	Digits  int
	Decoys  [2]int
	IP      string
	Browser string
	// MessageID 为 0 表示还没记录到消息，不能去改
	Prev MessageRef
}

func (s *Store) OpenLogin(ctx context.Context, id string, tgID, chatID int64, lang string) (OpenOutcome, error) {
	vals, err := runStrings(ctx, openScript, s.c, []string{LoginKey(id)}, strconv.FormatInt(tgID, 10), strconv.FormatInt(chatID, 10), lang)
	if err != nil {
		return OpenOutcome{}, err
	}
	out := OpenOutcome{Status: OpenStatus(vals[0])}
	if out.Status == OpenInvalid {
		return out, nil
	}
	if len(vals) < 8 {
		return OpenOutcome{}, fmt.Errorf("open.lua: unexpected reply %q", vals)
	}
	if out.Status != OpenConflict {
		out.Digits, _ = strconv.Atoi(vals[1])
		out.Decoys = parseDecoys(vals[2])
		out.IP, out.Browser = vals[3], vals[4]
	}
	out.Prev = parseRef(vals[5], vals[6], vals[7])
	return out, nil
}

func (s *Store) SetLoginMessage(ctx context.Context, id string, chatID, messageID int64, lang string) error {
	return setMessageScript.Run(ctx, s.c, []string{LoginKey(id)}, chatID, messageID, lang).Err()
}

type ChooseStatus string

const (
	ChooseOK          ChooseStatus = "ok"
	ChooseConfirmed   ChooseStatus = "confirmed"
	ChooseNotEligible ChooseStatus = "not_eligible"
	ChooseCancelled   ChooseStatus = "cancelled"
	ChooseNotOwner    ChooseStatus = "not_owner"
	ChooseInvalid     ChooseStatus = "invalid"
)

type Confirmer struct {
	TelegramID  int64
	Username    string
	DisplayName string
	Lang        string
}

// CheckLogin 只读，返回 ChooseOK 或 ChooseLogin 会给出的原因。
func (s *Store) CheckLogin(ctx context.Context, id string, tgID int64, choice string) (ChooseStatus, string, error) {
	vals, err := runStrings(ctx, checkScript, s.c, []string{LoginKey(id)}, strconv.FormatInt(tgID, 10), choice)
	if err != nil {
		return "", "", err
	}
	if len(vals) < 2 {
		return "", "", fmt.Errorf("check.lua: unexpected reply %q", vals)
	}
	return ChooseStatus(vals[0]), vals[1], nil
}

// ChooseLogin 在数字正确时把请求落成 eligible ? confirmed : not_eligible。
func (s *Store) ChooseLogin(ctx context.Context, id string, who Confirmer, choice string, eligible bool) (ChooseStatus, string, error) {
	target := "confirmed"
	if !eligible {
		target = "not_eligible"
	}
	vals, err := runStrings(ctx, chooseScript, s.c, []string{LoginKey(id)},
		strconv.FormatInt(who.TelegramID, 10), choice, who.Username, who.DisplayName, who.Lang, target)
	if err != nil {
		return "", "", err
	}
	if len(vals) < 2 {
		return "", "", fmt.Errorf("choose.lua: unexpected reply %q", vals)
	}
	return ChooseStatus(vals[0]), vals[1], nil
}

type PollStatus string

const (
	PollPending     PollStatus = "pending"
	PollConfirmed   PollStatus = "confirmed"
	PollCancelled   PollStatus = "cancelled"
	PollNotEligible PollStatus = "not_eligible"
	PollExpired     PollStatus = "expired"
)

type Snapshot struct {
	Confirmer
	IP        string
	Browser   string
	UserAgent string
}

func (s *Store) PollLogin(ctx context.Context, id, browserHash string) (PollStatus, Snapshot, error) {
	vals, err := runStrings(ctx, pollScript, s.c, []string{LoginKey(id)}, browserHash)
	if err != nil {
		return "", Snapshot{}, err
	}
	st := PollStatus(vals[0])
	if st != PollConfirmed {
		return st, Snapshot{}, nil
	}
	if len(vals) < 8 {
		return "", Snapshot{}, fmt.Errorf("poll.lua: unexpected reply %q", vals)
	}
	tgID, _ := strconv.ParseInt(vals[1], 10, 64)
	return st, Snapshot{
		Confirmer: Confirmer{TelegramID: tgID, Username: vals[2], DisplayName: vals[3], Lang: vals[4]},
		IP:        vals[5],
		Browser:   vals[6],
		UserAgent: vals[7],
	}, nil
}

func (s *Store) RevertLogin(ctx context.Context, id string) error {
	return revertScript.Run(ctx, s.c, []string{LoginKey(id)}).Err()
}

func (s *Store) CancelLogin(ctx context.Context, id, browserHash string) (MessageRef, bool, error) {
	vals, err := runStrings(ctx, cancelScript, s.c, []string{LoginKey(id)}, browserHash)
	if err != nil {
		return MessageRef{}, false, err
	}
	if vals[0] != "cancelled" || len(vals) < 4 {
		return MessageRef{}, false, nil
	}
	return parseRef(vals[1], vals[2], vals[3]), true, nil
}

func runStrings(ctx context.Context, sc *redis.Script, c *redis.Client, keys []string, args ...any) ([]string, error) {
	raw, err := sc.Run(ctx, c, keys, args...).Slice()
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("lua script returned empty reply")
	}
	out := make([]string, len(raw))
	for i, v := range raw {
		switch t := v.(type) {
		case string:
			out[i] = t
		case int64:
			out[i] = strconv.FormatInt(t, 10)
		}
	}
	return out, nil
}

func parseDecoys(s string) [2]int {
	var d [2]int
	for i, part := range strings.Split(s, ",") {
		if i < 2 {
			d[i], _ = strconv.Atoi(part)
		}
	}
	return d
}

func parseRef(chat, msg, lang string) MessageRef {
	c, _ := strconv.ParseInt(chat, 10, 64)
	m, _ := strconv.ParseInt(msg, 10, 64)
	return MessageRef{ChatID: c, MessageID: m, Lang: lang}
}
