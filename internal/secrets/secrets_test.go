package secrets

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func testKey(t *testing.T) Key {
	t.Helper()
	k, err := ParseKey(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestSealOpen(t *testing.T) {
	k := testKey(t)
	pt := []byte("sk-secret-value")
	owner := LLMUpstreamOwner(1)
	ct := k.Seal(owner, pt)

	if got, err := k.Open(owner, ct); err != nil || !bytes.Equal(got, pt) {
		t.Fatalf("round trip = %q, %v", got, err)
	}
	if len(ct) != 1+12+len(pt)+16 {
		t.Errorf("len = %d", len(ct))
	}
	if ct[0] != 1 {
		t.Errorf("version = %d", ct[0])
	}
	if _, err := k.Open(GroupLLMUpstreamOwner(1), ct); !errors.Is(err, ErrCorrupt) {
		t.Errorf("other owner: %v", err)
	}
	for i := range ct {
		bad := bytes.Clone(ct)
		bad[i] ^= 0x01
		if _, err := k.Open(owner, bad); !errors.Is(err, ErrCorrupt) {
			t.Errorf("flipped byte %d: %v", i, err)
		}
	}
	v2 := bytes.Clone(ct)
	v2[0] = 2
	if _, err := k.Open(owner, v2); !errors.Is(err, ErrCorrupt) {
		t.Errorf("version 2: %v", err)
	}
	if _, err := k.Open(owner, []byte{0x00}); !errors.Is(err, ErrCorrupt) {
		t.Errorf("placeholder: %v", err)
	}
	if bytes.Equal(ct, k.Seal(owner, pt)) {
		t.Error("two seals produced identical ciphertext")
	}
}

func TestOwners(t *testing.T) {
	if LLMUpstreamOwner(5) != "llm_upstream:5" || GroupLLMUpstreamOwner(9) != "group_llm_upstream:9" || CheckOwner != "check" {
		t.Error("unexpected owner strings")
	}
	if UserBotOwner(7001) != "user_bot:7001" {
		t.Errorf("user bot owner = %q", UserBotOwner(7001))
	}
	k := testKey(t)
	ct := k.Seal(UserBotOwner(7001), []byte("7001:token"))
	if _, err := k.Open(UserBotOwner(7002), ct); !errors.Is(err, ErrCorrupt) {
		t.Errorf("open with another bot's owner: %v", err)
	}
}

func TestParseKey(t *testing.T) {
	raw := bytes.Repeat([]byte{0xfb}, 32)
	for name, s := range map[string]string{
		"std":        base64.StdEncoding.EncodeToString(raw),
		"raw std":    base64.RawStdEncoding.EncodeToString(raw),
		"url":        base64.URLEncoding.EncodeToString(raw),
		"raw url":    base64.RawURLEncoding.EncodeToString(raw),
		"whitespace": "  " + base64.StdEncoding.EncodeToString(raw) + "\n",
	} {
		if _, err := ParseKey(s); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, n := range []int{31, 33} {
		s := base64.StdEncoding.EncodeToString(make([]byte, n))
		_, err := ParseKey(s)
		var le *KeyLengthError
		if !errors.As(err, &le) || le.Got != n {
			t.Errorf("%d bytes: %v", n, err)
		} else if strings.Contains(err.Error(), s) {
			t.Errorf("error contains input: %v", err)
		}
	}
	in := "not base64 !!!"
	_, err := ParseKey(in)
	if !errors.Is(err, ErrKeyNotBase64) {
		t.Errorf("non-base64: %v", err)
	} else if strings.Contains(err.Error(), in) {
		t.Errorf("error contains input: %v", err)
	}
}

func TestLast4(t *testing.T) {
	if got := Last4("12345678901"); got != nil {
		t.Errorf("11 chars = %q", *got)
	}
	if got := Last4("123456789012"); got == nil || *got != "9012" {
		t.Errorf("12 chars = %v", got)
	}
}
