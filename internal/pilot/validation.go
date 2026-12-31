package pilot

import (
	"bytes"
	"context"
	"debug/elf"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

// ValidationBinary packages the independent acceptance tests for a one-shot
// Linux ARM64 task. No service listener or locally supplied test binary enters
// the image. The controller never runs this cross-compiled output.
func (c *LocalCheckout) ValidationBinary(ctx context.Context, pin Candidate, item domain.Item, expected string) (Receipt, []byte, error) {
	if err := c.verify(ctx, pin); err != nil {
		return Receipt{}, nil, err
	}
	tests, err := LocalTests(item)
	if err != nil || domain.Hash(tests) != expected {
		return Receipt{}, nil, domain.ErrCorrupt
	}
	path := filepath.Join(c.r.Dir, "acceptance_test.go")
	if err = os.WriteFile(path, tests, 0600); err != nil {
		return Receipt{}, nil, err
	}
	// Always use a named file list. Never discover packages via a supplied module.
	args := []string{"test", "-c", "-p=2", "-trimpath", "-buildvcs=false", "-mod=readonly", "-ldflags=-s -w -buildid=", "-o", "verify", "main.go", "acceptance_test.go"}
	return c.staticARM(ctx, pin, args, "verify", path, tests)
}

// Only controller-defined argument lists and an already verified checkout
// reach this compiler. Check the inputs again before accepting the static ELF.
func (c *LocalCheckout) staticARM(ctx context.Context, pin Candidate, args []string, output, path string, input []byte) (Receipt, []byte, error) {
	cmd, err := c.r.tool(ctx, "go", args...)
	if err != nil {
		return Receipt{}, nil, err
	}
	target := []string{"GOOS=linux", "GOARCH=arm64", "GOARM64=v8.0"}
	cmd.Env = append(cmd.Env, target...)
	started := time.Now()
	log, err := cmd.CombinedOutput()
	rec := Receipt{SHA: pin.Head, Toolchain: runtime.Version(), CommandHash: domain.Key("go", args, target, runtime.Version()), LogDigest: domain.Hash(log), DurationMS: time.Since(started).Milliseconds()}
	if err != nil {
		rec.Exit = -1
		return rec, nil, err
	}
	if err = c.verify(ctx, pin); err != nil {
		return rec, nil, err
	}
	checked, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(checked, input) {
		return rec, nil, domain.ErrCorrupt
	}
	b, err := os.ReadFile(filepath.Join(c.r.Dir, output))
	if err != nil || len(b) < 1000 || len(b) > 32<<20 {
		return rec, nil, domain.ErrCorrupt
	}
	exe, err := elf.NewFile(bytes.NewReader(b))
	if err != nil || exe.Machine != elf.EM_AARCH64 || exe.Type != elf.ET_EXEC || exe.Class != elf.ELFCLASS64 {
		return rec, nil, domain.ErrCorrupt
	}
	defer exe.Close()
	for _, p := range exe.Progs {
		if p.Type == elf.PT_INTERP || p.Type == elf.PT_DYNAMIC {
			return rec, nil, domain.ErrCorrupt
		}
	}
	return rec, b, nil
}
