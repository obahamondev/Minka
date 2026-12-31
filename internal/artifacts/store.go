// Package artifacts stores only content-addressed data. The controller owns
// the directory. Workers receive scoped copies, never paths to this store.
package artifacts

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"io"
	"io/fs"
	"os"
	"regexp"
	"syscall"
)

const MaxSize = 64 << 20

type Store interface {
	Put(context.Context, []byte) (string, error)
	Get(context.Context, string) ([]byte, error)
}
type Local struct{ root *os.Root }

func Open(dir string) (*Local, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	s, e := os.Lstat(dir)
	if e != nil || !s.IsDir() || s.Mode().Perm()&0077 != 0 {
		return nil, domain.ErrDenied
	}
	r, e := os.OpenRoot(dir)
	if e != nil {
		return nil, e
	}
	return &Local{r}, nil
}
func (s *Local) Close() error { return s.root.Close() }
func (s *Local) Get(ctx context.Context, key string) ([]byte, error) {
	if !domain.Digest(key) {
		return nil, domain.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, e := s.root.OpenFile(key[7:], os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() > MaxSize {
		return nil, domain.ErrCorrupt
	}
	b, e := io.ReadAll(io.LimitReader(f, MaxSize+1))
	if e != nil || len(b) > MaxSize || domain.Hash(b) != key {
		return nil, domain.ErrCorrupt
	}
	return b, nil
}
func (s *Local) Put(ctx context.Context, b []byte) (string, error) {
	if len(b) > MaxSize {
		return "", domain.ErrInvalid
	}
	if e := ctx.Err(); e != nil {
		return "", e
	}
	k := domain.Hash(b)
	if old, e := s.Get(ctx, k); e == nil && bytes.Equal(b, old) {
		return k, nil
	} else if !errors.Is(e, fs.ErrNotExist) {
		return "", domain.ErrCorrupt
	}
	tmp := ".tmp-" + rand.Text()
	f, e := s.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0400)
	if e != nil {
		return "", e
	}
	defer s.root.Remove(tmp)
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return "", e
	}
	if closeErr != nil {
		return "", closeErr
	}
	// link publishes atomically without replacing bytes published by a peer.
	if e = s.root.Link(tmp, k[7:]); errors.Is(e, fs.ErrExist) {
		_, e = s.Get(ctx, k)
	}
	if e != nil {
		return "", e
	}
	dir, e := s.root.Open(".")
	if e != nil {
		return "", e
	}
	defer dir.Close()
	return k, dir.Sync()
}

type File struct {
	Digest string
	Size   int
}
type Manifest struct {
	Schema, Run, Node, Input string
	Epoch                    int64
	Files                    map[string]File
}

var filename = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$")

func (m Manifest) Valid() bool {
	if !domain.ID(m.Schema) || !domain.Digest(m.Run) || !domain.ID(m.Node) || !domain.Digest(m.Input) || m.Epoch < 1 || len(m.Files) == 0 || len(m.Files) > 40 {
		return false
	}
	for name, f := range m.Files {
		if !filename.MatchString(name) || !domain.Digest(f.Digest) || f.Size < 0 || f.Size > MaxSize {
			return false
		}
	}
	return true
}

type Bundle map[string][]byte

func (b Bundle) JSON(name string, v any) error {
	raw, e := json.Marshal(v)
	if e != nil {
		return e
	}
	b[name] = raw
	return nil
}
func (b Bundle) Decode(name string, v any) error { return domain.Strict(b[name], v) }
func Save(ctx context.Context, s Store, m Manifest, b Bundle) (string, error) {
	m.Files = map[string]File{}
	for name, data := range b {
		if !filename.MatchString(name) || len(data) > MaxSize {
			return "", domain.ErrInvalid
		}
		if name != "service" && name != "release.bin" && domain.Sensitive(data) {
			return "", domain.ErrDenied
		}
		k, e := s.Put(ctx, data)
		if e != nil {
			return "", e
		}
		m.Files[name] = File{k, len(data)}
	}
	if !m.Valid() {
		return "", domain.ErrInvalid
	}
	raw, e := json.Marshal(m)
	if e != nil {
		return "", e
	}
	return s.Put(ctx, raw)
}
func Read(ctx context.Context, s Store, digest string, expect Manifest) (Bundle, error) {
	raw, e := s.Get(ctx, digest)
	if e != nil {
		return nil, e
	}
	var m Manifest
	if domain.Hash(raw) != digest || domain.Strict(raw, &m) != nil || !m.Valid() || m.Run != expect.Run || m.Node != expect.Node || m.Input != expect.Input || m.Epoch != expect.Epoch || m.Schema != expect.Schema {
		return nil, domain.ErrCorrupt
	}
	b := Bundle{}
	for name, f := range m.Files {
		data, e := s.Get(ctx, f.Digest)
		if e != nil || len(data) != f.Size || domain.Hash(data) != f.Digest {
			return nil, domain.ErrCorrupt
		}
		b[name] = data
	}
	return b, nil
}
