package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/botmsg"
	"github.com/madousho-ai/madoumaki/internal/clientinfo"
	"github.com/madousho-ai/madoumaki/internal/kv"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const (
	LoginTTL        = kv.LoginTTL
	LoginRateLimit  = 5
	LoginRateWindow = 60 * time.Second

	linkTokenBytes    = 32
	browserKeyBytes   = 32
	loginIDBytes      = 16
	ChoiceNotMe       = "x"
	StatusPending     = "pending"
	StatusConfirmed   = "confirmed"
	StatusCancelled   = "cancelled"
	StatusNotEligible = "not_eligible"
	StatusExpired     = "expired"
)

var ErrUnavailable = errors.New("service unavailable")

type RateLimitedError struct {
	RetryAfter time.Duration
}

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("rate limited, retry after %s", e.RetryAfter)
}

func unavailable(err error) error {
	return fmt.Errorf("%w: %w", ErrUnavailable, err)
}

type LoginRequestView struct {
	DeepLink  string
	Digits    int
	ExpiresAt time.Time
}

type TelegramUser struct {
	ID           int64
	Username     string
	FirstName    string
	LastName     string
	LanguageCode string
}

func (u TelegramUser) DisplayName() string {
	return strings.TrimSpace(u.FirstName + " " + u.LastName)
}

type MessageRef = kv.MessageRef

type OpenResult struct {
	Kind          botmsg.MessageKind
	RequestID     string
	IP            string
	Browser       string
	Buttons       [3]int
	EditFirst     *MessageRef
	EditFirstKind botmsg.MessageKind
}

type ChooseResult struct {
	ShowToast   bool
	Toast       botmsg.MessageKind
	EditMessage bool
	// KindSuccess 含 {public_url}，Notifier 填不了参数，由 bot 自己渲染
	Message   botmsg.MessageKind
	Confirmed bool
	// Send 非零时另发一条新消息，原消息和按钮不动
	Send botmsg.MessageKind
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func (s *Service) randToken(n int) string {
	return base64.RawURLEncoding.EncodeToString(s.random.Bytes(n))
}

func parseLoginCookie(v string) (id, key string, ok bool) {
	id, key, ok = strings.Cut(v, ".")
	if !ok || id == "" || key == "" {
		return "", "", false
	}
	return id, key, true
}

func (s *Service) CreateLoginRequest(ctx context.Context, info clientinfo.Info, oldCookie string) (LoginRequestView, string, error) {
	ok, retry, err := s.kv.Allow(ctx, clientinfo.Bucket(info.IP), LoginRateLimit, LoginRateWindow)
	if err != nil {
		return LoginRequestView{}, "", unavailable(err)
	}
	if !ok {
		return LoginRequestView{}, "", &RateLimitedError{RetryAfter: retry}
	}

	if oldID, oldKey, ok := parseLoginCookie(oldCookie); ok {
		ref, cancelled, err := s.kv.CancelLogin(ctx, oldID, sha256Hex(oldKey))
		if err != nil {
			return LoginRequestView{}, "", unavailable(err)
		}
		if cancelled {
			s.notify(ctx, ref, botmsg.KindCancelledByRestart)
		}
	}

	linkToken := s.randToken(linkTokenBytes)
	browserKey := s.randToken(browserKeyBytes)
	id := s.randToken(loginIDBytes)
	digits := 10 + s.random.Intn(90)
	d1 := 10 + s.random.Intn(89)
	if d1 >= digits {
		d1++
	}
	lo, hi := min(digits, d1), max(digits, d1)
	d2 := 10 + s.random.Intn(88)
	if d2 >= lo {
		d2++
	}
	if d2 >= hi {
		d2++
	}

	ip := ""
	if info.IP.IsValid() {
		ip = info.IP.String()
	}
	now := s.clock.Now().UTC()
	err = s.kv.CreateLogin(ctx, kv.NewLogin{
		ID:          id,
		LinkHash:    sha256Hex(linkToken),
		BrowserHash: sha256Hex(browserKey),
		Digits:      digits,
		Decoys:      [2]int{d1, d2},
		IP:          ip,
		Browser:     info.Browser,
		UserAgent:   clientinfo.TruncateUserAgent(info.UserAgent),
		CreatedAt:   now,
	})
	if err != nil {
		return LoginRequestView{}, "", unavailable(err)
	}
	return LoginRequestView{
		DeepLink:  "https://t.me/" + s.botUsername + "?start=" + linkToken,
		Digits:    digits,
		ExpiresAt: now.Add(LoginTTL),
	}, id + "." + browserKey, nil
}

func (s *Service) notify(ctx context.Context, ref MessageRef, kind botmsg.MessageKind) {
	if s.notifier == nil || ref.ChatID == 0 || ref.MessageID == 0 {
		return
	}
	// 改旧消息只是提示，Telegram 失败不能让登录流程本身失败。
	_ = s.notifier.EditLoginMessage(ctx, ref.ChatID, ref.MessageID, ref.Lang, kind)
}

func (s *Service) OpenLink(ctx context.Context, token string, tg TelegramUser, chatID int64) (OpenResult, error) {
	invalid := OpenResult{Kind: botmsg.KindInvalid}
	if token == "" {
		return invalid, nil
	}
	id, err := s.kv.LookupLink(ctx, sha256Hex(token))
	if err != nil {
		return OpenResult{}, unavailable(err)
	}
	if id == "" {
		return invalid, nil
	}
	out, err := s.kv.OpenLogin(ctx, id, tg.ID, chatID, tg.LanguageCode)
	if err != nil {
		return OpenResult{}, unavailable(err)
	}
	switch out.Status {
	case kv.OpenConflict:
		s.notify(ctx, out.Prev, botmsg.KindCancelledByOther)
		return OpenResult{Kind: botmsg.KindInvalidatedOther, RequestID: id}, nil
	case kv.OpenNew, kv.OpenSame:
		res := OpenResult{
			Kind:      botmsg.KindConfirm,
			RequestID: id,
			IP:        out.IP,
			Browser:   out.Browser,
			Buttons:   [3]int{out.Digits, out.Decoys[0], out.Decoys[1]},
		}
		for i := len(res.Buttons) - 1; i > 0; i-- {
			j := s.random.Intn(i + 1)
			res.Buttons[i], res.Buttons[j] = res.Buttons[j], res.Buttons[i]
		}
		if out.Status == kv.OpenSame && out.Prev.MessageID != 0 {
			prev := out.Prev
			res.EditFirst = &prev
			res.EditFirstKind = botmsg.KindContinued
		}
		return res, nil
	case kv.OpenInvalid:
		return invalid, nil
	default:
		return invalid, nil
	}
}

func (s *Service) RecordLoginMessage(ctx context.Context, id string, chatID, messageID int64, lang string) error {
	if err := s.kv.SetLoginMessage(ctx, id, chatID, messageID, lang); err != nil {
		return unavailable(err)
	}
	return nil
}

func validChoice(c string) bool {
	if c == ChoiceNotMe {
		return true
	}
	n, err := strconv.Atoi(c)
	return err == nil && len(c) == 2 && n >= 10 && n <= 99
}

func confirmer(tg TelegramUser) kv.Confirmer {
	return kv.Confirmer{TelegramID: tg.ID, Username: tg.Username, DisplayName: tg.DisplayName(), Lang: tg.LanguageCode}
}

var chooseExpired = ChooseResult{ShowToast: true, Toast: botmsg.KindExpiredToast, EditMessage: true, Message: botmsg.KindExpired}

// PreCheck 只在点对数字时返回 proceed=true，调用方应答回调后再调 Decide；
// 其他情况直接落状态并返回最终结果。
func (s *Service) PreCheck(ctx context.Context, id string, tg TelegramUser, choice string) (ChooseResult, bool, error) {
	if id == "" || !validChoice(choice) {
		return chooseExpired, false, nil
	}
	st, _, err := s.kv.CheckLogin(ctx, id, tg.ID, choice)
	if err != nil {
		return ChooseResult{}, false, unavailable(err)
	}
	if st == kv.ChooseOK {
		return ChooseResult{}, true, nil
	}
	res, err := s.choose(ctx, id, tg, choice, true)
	return res, false, err
}

func (s *Service) Decide(ctx context.Context, id string, tg TelegramUser, choice string) (ChooseResult, error) {
	verdict := EligibleYes
	if s.eligibility != nil {
		v, err := s.eligibility.Eligible(ctx, tg.ID, true)
		if err != nil {
			return ChooseResult{}, unavailable(err)
		}
		verdict = v
	}
	if verdict == EligibleUnknown {
		return ChooseResult{Send: botmsg.KindEligibilityUnknown}, nil
	}
	return s.choose(ctx, id, tg, choice, verdict == EligibleYes || verdict == EligibleBotsOnly)
}

func (s *Service) Choose(ctx context.Context, id string, tg TelegramUser, choice string) (ChooseResult, error) {
	res, proceed, err := s.PreCheck(ctx, id, tg, choice)
	if err != nil || !proceed {
		return res, err
	}
	return s.Decide(ctx, id, tg, choice)
}

func (s *Service) choose(ctx context.Context, id string, tg TelegramUser, choice string, eligible bool) (ChooseResult, error) {
	st, current, err := s.kv.ChooseLogin(ctx, id, confirmer(tg), choice, eligible)
	if err != nil {
		return ChooseResult{}, unavailable(err)
	}
	switch st {
	case kv.ChooseConfirmed:
		return ChooseResult{EditMessage: true, Message: botmsg.KindSuccess, Confirmed: true}, nil
	case kv.ChooseNotEligible:
		return ChooseResult{EditMessage: true, Message: botmsg.KindNotEligible}, nil
	case kv.ChooseCancelled:
		if choice == ChoiceNotMe {
			return ChooseResult{EditMessage: true, Message: botmsg.KindNotMe}, nil
		}
		return ChooseResult{EditMessage: true, Message: botmsg.KindWrongDigits}, nil
	case kv.ChooseNotOwner:
		return ChooseResult{ShowToast: true, Toast: botmsg.KindNotOwner}, nil
	case kv.ChooseOK, kv.ChooseInvalid:
		fallthrough
	default:
		if current == "" {
			return chooseExpired, nil
		}
		// 已处理过的请求，消息早已改成对应结果；这里只提示，避免把「登录成功」覆盖成「已过期」。
		return ChooseResult{ShowToast: true, Toast: botmsg.KindExpiredToast}, nil
	}
}

func (s *Service) Poll(ctx context.Context, cookieValue string) (string, string, error) {
	id, key, ok := parseLoginCookie(cookieValue)
	if !ok {
		return StatusExpired, "", nil
	}
	st, snap, err := s.kv.PollLogin(ctx, id, sha256Hex(key))
	if err != nil {
		return "", "", unavailable(err)
	}
	if st != kv.PollConfirmed {
		return string(st), "", nil
	}

	var token string
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p := store.Profile{TelegramID: snap.TelegramID, DisplayName: snap.DisplayName}
		if snap.Username != "" {
			p.Username = &snap.Username
		}
		if snap.Lang != "" {
			p.LanguageCode = &snap.Lang
		}
		u, err := store.UpsertUserByTelegramID(ctx, tx, p, s.clock.Now())
		if err != nil {
			return err
		}
		ip, _ := netip.ParseAddr(snap.IP)
		token, _, err = s.IssueSession(ctx, tx, u.ID, clientinfo.Info{IP: ip, UserAgent: snap.UserAgent, Browser: snap.Browser})
		return err
	})
	if err != nil {
		// 状态已被 poll.lua 改成 used；改回 confirmed，浏览器下次轮询才能重试。
		_ = s.kv.RevertLogin(context.WithoutCancel(ctx), id)
		return "", "", unavailable(err)
	}
	return StatusConfirmed, token, nil
}
