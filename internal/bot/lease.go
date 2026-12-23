package bot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/madousho-ai/rulegram/internal/kv"
)

const (
	LeaderKey = "rg:bots:leader"
	leaseTTL  = 45 * time.Second
)

type Lease interface {
	Acquire(ctx context.Context) (bool, error)
	Extend(ctx context.Context) (bool, error)
	Release(ctx context.Context) error
}

type kvLease struct {
	kv    *kv.Store
	value string
}

func NewLease(store *kv.Store, host string) Lease {
	var b [8]byte
	_, _ = rand.Read(b[:])
	v, _ := json.Marshal(struct {
		ID    string    `json:"id"`
		Host  string    `json:"host"`
		Since time.Time `json:"since"`
	}{hex.EncodeToString(b[:]), host, time.Now().UTC().Truncate(time.Second)})
	return &kvLease{kv: store, value: string(v)}
}

func (l *kvLease) Acquire(ctx context.Context) (bool, error) {
	return l.kv.SetNXValue(ctx, LeaderKey, l.value, leaseTTL)
}

func (l *kvLease) Extend(ctx context.Context) (bool, error) {
	return l.kv.ExtendIfOwner(ctx, LeaderKey, l.value, leaseTTL)
}

func (l *kvLease) Release(ctx context.Context) error {
	_, err := l.kv.ReleaseIfOwner(ctx, LeaderKey, l.value)
	return err
}
