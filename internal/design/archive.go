package design

import (
	"archive/zip"
	"bytes"
	"io"
	"maps"
	"slices"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
)

// A review archive carries the exact manifest and its ten fixed artifacts.
// No release records, runtime journals, prompt or operator metadata may
// accompany them. The caller must already have authorized the exact scope.
const ArchiveLimit = 8 << 20
const Download = "review.zip"

func archiveNames() []string {
	return append([]string{Index}, slices.Sorted(maps.Keys(required))...)
}

func Archive(b artifacts.Bundle, scope Scope, manifest string) ([]byte, error) {
	if _, err := Verify(b, scope, manifest); err != nil || len(b) != len(required)+1 {
		return nil, domain.ErrCorrupt
	}
	var dst bytes.Buffer
	w := zip.NewWriter(&dst)
	for _, name := range archiveNames() {
		if len(b[name]) > ArchiveLimit-dst.Len() {
			return nil, domain.ErrInvalid
		}
		// Store in a fixed order, plain bytes and DOS epoch (1980-01-01).
		// Entries carry neither the server's path, user nor timestamp.
		h := &zip.FileHeader{Name: name, Method: zip.Store, ModifiedDate: 33}
		h.SetMode(0600)
		f, err := w.CreateHeader(h)
		if err != nil {
			return nil, err
		}
		if _, err = f.Write(b[name]); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	if dst.Len() > ArchiveLimit {
		return nil, domain.ErrInvalid
	}
	return dst.Bytes(), nil
}

// VerifyArchive never extracts or executes files. An independent, trusted
// manifest pin is required. Matching bytes say nothing about approvals.
func VerifyArchive(r io.Reader, pin string) (Manifest, error) {
	var zero Manifest
	if !domain.Digest(pin) {
		return zero, domain.ErrInvalid
	}
	raw, err := io.ReadAll(io.LimitReader(r, ArchiveLimit+1))
	if err != nil || len(raw) > ArchiveLimit {
		return zero, domain.ErrInvalid
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	names := archiveNames()
	if err != nil || len(z.File) != len(names) || z.Comment != "" {
		return zero, domain.ErrCorrupt
	}
	files := artifacts.Bundle{}
	left := int64(len(raw))
	for i, f := range z.File {
		if f.Name != names[i] || !f.Mode().IsRegular() || f.Method != zip.Store || f.UncompressedSize64 != f.CompressedSize64 || f.UncompressedSize64 > uint64(left) || f.UncompressedSize64 == 0 {
			return zero, domain.ErrCorrupt
		}
		stream, err := f.Open()
		if err != nil {
			return zero, domain.ErrCorrupt
		}
		data, err := io.ReadAll(io.LimitReader(stream, int64(f.UncompressedSize64)+1))
		closed := stream.Close()
		if err != nil || closed != nil || len(data) != int(f.UncompressedSize64) {
			return zero, domain.ErrCorrupt
		}
		if i == 0 && domain.Hash(data) != pin {
			return zero, domain.ErrCorrupt
		}
		left -= int64(len(data))
		files[f.Name] = data
	}
	var m Manifest
	if files.Decode(Index, &m) != nil {
		return zero, domain.ErrCorrupt
	}
	// Canonical reproduction also rejects ambiguous framing, executable
	// prefixes, trailing data and unreviewed entry metadata.
	encoded, err := Archive(files, m.Scope, pin)
	if err != nil || !bytes.Equal(encoded, raw) {
		return zero, domain.ErrCorrupt
	}
	return m, nil
}
