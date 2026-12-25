package imagestore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/madousho-ai/madoumaki/internal/imaging"
	"github.com/madousho-ai/madoumaki/internal/material"
	"github.com/madousho-ai/madoumaki/internal/store"
)

const OversizeTTL = 7 * 24 * time.Hour

var ErrNotFound = store.ErrNotFound

type Options struct {
	Dir   string
	DB    *gorm.DB
	Clock func() time.Time
	Log   *slog.Logger
}

type Store struct {
	dir   string
	db    *gorm.DB
	clock func() time.Time
	log   *slog.Logger

	beforeRowDelete, afterRowDelete func(key string)
}

func New(o Options) *Store {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Store{dir: o.Dir, db: o.DB, clock: o.Clock, log: o.Log}
}

// Not the first characters of the key: a file_unique_id starts with its file type, so nearly all images
// would land in a few directories.
func (s *Store) path(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(s.dir, hex.EncodeToString(sum[:1]), key+".png")
}

// repair is false for dry runs: they run in the http role, whose images dir may be read-only or mounted wrong,
// and there every lookup would look like a lost file and drop a row the workers still use.
func (s *Store) Lookup(ctx context.Context, fileUniqueID string, frames, repair bool) (imgs []imaging.Image, oversize bool) {
	if !material.ValidFileUniqueID(fileUniqueID) {
		return nil, false
	}
	if imgs = s.images(ctx, fileUniqueID, frames, repair); imgs != nil {
		return imgs, false
	}
	oversize, err := store.HasOversizeMark(ctx, s.db, fileUniqueID, s.clock().UTC())
	if err != nil {
		s.log.WarnContext(ctx, "oversize mark lookup failed", "file_unique_id", fileUniqueID, "err", err)
		return nil, false
	}
	return nil, oversize
}

func (s *Store) images(ctx context.Context, fileUniqueID string, frames, repair bool) []imaging.Image {
	kind := material.KindPhoto
	if frames {
		kind = material.KindGIFFirst
	}
	key, _ := material.ImageKey(fileUniqueID, kind)
	img, paired, ok := s.load(ctx, key, repair)
	if !ok {
		return nil
	}
	if !frames || !paired {
		return []imaging.Image{img}
	}
	key, _ = material.ImageKey(fileUniqueID, material.KindGIFLast)
	last, _, ok := s.load(ctx, key, repair)
	if !ok {
		return nil
	}
	return []imaging.Image{img, last}
}

func (s *Store) MarkOversize(ctx context.Context, fileUniqueID string) error {
	if !material.ValidFileUniqueID(fileUniqueID) {
		return nil
	}
	err := store.PutOversizeMark(ctx, s.db, fileUniqueID, s.clock().UTC().Add(OversizeTTL))
	if err != nil {
		s.log.WarnContext(ctx, "oversize mark not saved", "file_unique_id", fileUniqueID, "err", err)
	}
	return err
}

func (s *Store) load(ctx context.Context, key string, repair bool) (img imaging.Image, paired, ok bool) {
	row, err := store.GetPoolImage(ctx, s.db, key)
	if errors.Is(err, store.ErrNotFound) {
		return imaging.Image{}, false, false
	}
	if err != nil {
		s.log.WarnContext(ctx, "pool image lookup failed", "key", key, "err", err)
		return imaging.Image{}, false, false
	}
	b, err := os.ReadFile(s.path(key))
	if errors.Is(err, fs.ErrNotExist) {
		if repair {
			// Only rows older than the grace: Put writes the row before the file, so a recent row may belong to
			// an image another process is still writing, and deleting it would leave a file cleanup never finds.
			if _, err := store.DeletePoolImage(ctx, s.db, key, s.clock().UTC().Add(-unusedGrace), false); err != nil {
				s.log.WarnContext(ctx, "pool image row not removed", "key", key, "err", err)
			}
		}
		return imaging.Image{}, false, false
	}
	if err != nil {
		s.log.WarnContext(ctx, "pool image not readable", "key", key, "err", err)
		return imaging.Image{}, false, false
	}
	return imaging.Image{PNG: b, Width: row.Width, Height: row.Height}, row.Paired, true
}

func (s *Store) Put(ctx context.Context, key string, img imaging.Image, paired bool) error {
	if !material.ValidImageKey(key) {
		return fmt.Errorf("imagestore: invalid image key %q", key)
	}
	// put_at moves on every Put: keeping only the first write time would let cleanup delete an image
	// stored again days later before the caller has written the pool_image_refs row that keeps it.
	err := store.PutPoolImage(ctx, s.db, store.PoolImage{
		Key: key, Bytes: int64(len(img.PNG)), Width: img.Width, Height: img.Height, Paired: paired,
	}, s.clock().UTC())
	if err != nil {
		return err
	}
	p := s.path(key)
	if _, err := os.Stat(p); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".put-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := io.Copy(f, bytes.NewReader(img.PNG))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp, p)
	}
	if werr != nil {
		os.Remove(tmp)
	}
	return werr
}

func (s *Store) Open(ctx context.Context, groupID int64, key string) (io.ReadCloser, int64, error) {
	if !material.ValidImageKey(key) {
		return nil, 0, ErrNotFound
	}
	// Checked per group: serving by key alone would let anyone see another group's image, and a key can be
	// guessed: it is Telegram's file_unique_id, which every bot and client that meets the file knows.
	if err := store.FindImageRef(ctx, s.db, groupID, key, s.clock().UTC()); err != nil {
		return nil, 0, err
	}
	f, err := os.Open(s.path(key))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, fi.Size(), nil
}

func (s *Store) Read(ctx context.Context, groupID int64, key string) ([]byte, error) {
	rc, _, err := s.Open(ctx, groupID, key)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

var probeStat = os.Stat

func CheckDir(dir string, writable bool) error {
	if !writable {
		f, err := os.Open(dir)
		if err != nil {
			return fmt.Errorf("images dir %s is not readable: %w", dir, err)
		}
		defer f.Close()
		if _, err := f.Readdirnames(1); err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("images dir %s is not readable: %w", dir, err)
		}
		return nil
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("images dir %s cannot be created: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, ".probe-*")
	if err != nil {
		return fmt.Errorf("images dir %s is not writable: %w", dir, err)
	}
	name := f.Name()
	f.Close()
	// Image keys are case-sensitive and file names are the keys: where case is ignored, two images would share
	// one file, and a group could be shown another group's image.
	_, serr := probeStat(filepath.Join(dir, strings.ToUpper(filepath.Base(name))))
	if err := os.Remove(name); err != nil {
		return fmt.Errorf("images dir %s is not writable: %w", dir, err)
	}
	if serr == nil {
		return fmt.Errorf("images dir %s is on a case-insensitive file system", dir)
	}
	return nil
}
