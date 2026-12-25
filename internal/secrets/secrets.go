package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	KeySize        = 32
	version   byte = 1
	nonceSize      = 12
)

const CheckOwner = "check"

var CheckPlaintext = []byte("madoumaki secrets check v1")

var (
	ErrKeyNotBase64 = errors.New("secrets: key is not valid base64")
	ErrCorrupt      = errors.New("secrets: ciphertext cannot be opened")
)

type KeyLengthError struct{ Got int }

func (e *KeyLengthError) Error() string {
	return fmt.Sprintf("secrets: key must be exactly %d bytes, got %d bytes", KeySize, e.Got)
}

type Key struct{ aead cipher.AEAD }

func ParseKey(s string) (Key, error) {
	s = strings.TrimSpace(s)
	var raw []byte
	ok := false
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			raw, ok = b, true
			break
		}
	}
	if !ok {
		return Key{}, ErrKeyNotBase64
	}
	if len(raw) != KeySize {
		return Key{}, &KeyLengthError{Got: len(raw)}
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return Key{}, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return Key{}, err
	}
	return Key{aead: aead}, nil
}

func (k Key) Seal(owner string, plaintext []byte) []byte {
	out := make([]byte, 1+nonceSize, 1+nonceSize+len(plaintext)+k.aead.Overhead())
	out[0] = version
	if _, err := rand.Read(out[1:]); err != nil {
		panic(err)
	}
	return k.aead.Seal(out, out[1:], plaintext, []byte(owner))
}

func (k Key) Open(owner string, ct []byte) ([]byte, error) {
	if len(ct) < 1+nonceSize+k.aead.Overhead() || ct[0] != version {
		return nil, ErrCorrupt
	}
	pt, err := k.aead.Open(nil, ct[1:1+nonceSize], ct[1+nonceSize:], []byte(owner)) //nolint:gosec // G602: length is checked above
	if err != nil {
		return nil, ErrCorrupt
	}
	return pt, nil
}

func LLMUpstreamOwner(id int64) string { return "llm_upstream:" + strconv.FormatInt(id, 10) }

func GroupLLMUpstreamOwner(id int64) string { return "group_llm_upstream:" + strconv.FormatInt(id, 10) }

func UserBotOwner(botID int64) string { return "user_bot:" + strconv.FormatInt(botID, 10) }

func Last4(key string) *string {
	r := []rune(key)
	if len(r) < 12 {
		return nil
	}
	s := string(r[len(r)-4:])
	return &s
}
