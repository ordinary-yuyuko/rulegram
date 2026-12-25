package exportpack

import (
	"archive/zip"
	"compress/flate"
	"encoding/binary"
	"errors"
	"hash"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

const (
	zipExt   = ".zip"
	jsonlExt = ".jsonl.tmp"
)

var tempName = regexp.MustCompile(`^madoumaki-export-[0-9]+-[0-9]+\.[^/\\]+$`)

func TempBase(exportID int64, attempt int) string {
	return "madoumaki-export-" + strconv.FormatInt(exportID, 10) + "-" + strconv.Itoa(attempt)
}

func IsTempFile(name string) bool { return tempName.MatchString(name) }

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

type packWriter struct {
	zipPath, jsonlPath string
	modified           time.Time

	zf   *os.File
	zc   *countingWriter
	zw   *zip.Writer
	jf   *os.File
	jc   *countingWriter
	fw   *flate.Writer
	crc  hash.Hash32
	raw  uint64
	done bool
}

func newPackWriter(dir, base string, modified time.Time) (*packWriter, error) {
	p := &packWriter{zipPath: filepath.Join(dir, base+zipExt), jsonlPath: filepath.Join(dir, base+jsonlExt), modified: modified, crc: crc32.NewIEEE()}
	var err error
	if p.zf, err = os.OpenFile(p.zipPath, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600); err != nil {
		return nil, err
	}
	if p.jf, err = os.OpenFile(p.jsonlPath, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600); err != nil {
		p.remove()
		return nil, err
	}
	p.zc = &countingWriter{w: p.zf}
	p.zw = zip.NewWriter(p.zc)
	p.jc = &countingWriter{w: p.jf}
	p.fw, _ = flate.NewWriter(p.jc, flate.DefaultCompression)
	return p, nil
}

func (p *packWriter) writeImage(name string, data []byte) error {
	w, err := p.zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: p.modified})
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func (p *packWriter) writeLine(b []byte) error {
	if _, err := p.fw.Write(b); err != nil {
		return err
	}
	p.crc.Write(b)
	p.raw += uint64(len(b))
	return nil
}

func (p *packWriter) flush() error {
	if err := p.fw.Flush(); err != nil {
		return err
	}
	return p.zw.Flush()
}

func (p *packWriter) Written() int64 { return p.zc.n + p.jc.n }

// records.jsonl 先压进单独的临时文件，最后用 CreateRaw 原样拷进 zip，看着像多绕了一圈：
// zip 一次只能写一个条目，而每行的 images 要等这一行的图写进 zip 以后才定，图和文字没法交替写进同一个 zip。
func (p *packWriter) finish(manifest []byte) (string, error) {
	if err := p.fw.Close(); err != nil {
		return "", err
	}
	h := &zip.FileHeader{Name: "records.jsonl", Method: zip.Deflate,
		CRC32: p.crc.Sum32(), CompressedSize64: uint64(p.jc.n), UncompressedSize64: p.raw} //nolint:gosec // byte count, never negative
	h.SetModTime(p.modified)        //nolint:staticcheck // CreateRaw ignores Modified, so the MS-DOS fields must still be filled by SetModTime
	ts := uint32(p.modified.Unix()) //nolint:gosec // zip extended timestamp is 32-bit by format, same truncation archive/zip does
	h.Extra = binary.LittleEndian.AppendUint32([]byte{0x55, 0x54, 5, 0, 1}, ts)
	w, err := p.zw.CreateRaw(h)
	if err != nil {
		return "", err
	}
	if _, err := p.jf.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	if _, err := io.Copy(w, p.jf); err != nil {
		return "", err
	}
	mw, err := p.zw.CreateHeader(&zip.FileHeader{Name: "manifest.json", Method: zip.Deflate, Modified: p.modified})
	if err != nil {
		return "", err
	}
	if _, err := mw.Write(manifest); err != nil {
		return "", err
	}
	if err := p.zw.Close(); err != nil {
		return "", err
	}
	if err := p.zf.Close(); err != nil {
		return "", err
	}
	p.done = true
	jerr := p.jf.Close()
	rerr := os.Remove(p.jsonlPath)
	if err := errors.Join(jerr, rerr); err != nil {
		os.Remove(p.zipPath)
		return "", err
	}
	return p.zipPath, nil
}

func (p *packWriter) remove() {
	if p.zf != nil && !p.done {
		p.zf.Close()
	}
	if p.jf != nil && !p.done {
		p.jf.Close()
	}
	os.Remove(p.zipPath)
	os.Remove(p.jsonlPath)
}
