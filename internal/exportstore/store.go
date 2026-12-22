package exportstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"time"

	"github.com/ordinary-yuyuko/rulegram/internal/config"
)

var ErrNotFound = errors.New("exportstore: object not found")

type Backend interface {
	Put(ctx context.Context, key string, f *os.File, size int64) error
	Download(ctx context.Context, key string, o DownloadOptions) (Download, error)
	Delete(ctx context.Context, key string) error
}

type DownloadOptions struct {
	FileName string
	TTL      time.Duration
}

type Download struct {
	URL  string
	File *os.File
	Size int64
}

type Registry struct {
	current  string
	backends map[string]Backend
}

func NewRegistry(current string, m map[string]Backend) *Registry {
	return &Registry{current: current, backends: m}
}

func Open(cfg config.Exports) (*Registry, error) {
	r := &Registry{current: cfg.Backend, backends: map[string]Backend{}}
	for id, b := range cfg.Backends {
		switch b.Type {
		case "local":
			r.backends[id] = &local{dir: b.Dir}
		case "s3":
			return nil, fmt.Errorf("exports.backends.%s: type s3 is not supported yet", id)
		default:
			return nil, fmt.Errorf("exports.backends.%s: unknown type %q", id, b.Type)
		}
	}
	return r, nil
}

func (r *Registry) Get(id string) (Backend, bool) {
	b, ok := r.backends[id]
	return b, ok
}

func (r *Registry) Current() (string, Backend, bool) {
	if r.current == "" {
		return "", nil, false
	}
	b, ok := r.backends[r.current]
	if !ok {
		return "", nil, false
	}
	return r.current, b, true
}

var keyPattern = regexp.MustCompile(`^[0-9a-f]{32}/[1-9][0-9]*\.zip$`)

func checkKey(key string) error {
	if !keyPattern.MatchString(key) {
		return fmt.Errorf("exportstore: invalid key %q", key)
	}
	return nil
}
