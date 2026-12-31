// Command minka-inspect-service compares the historical receipt with an
// already-built SERVICE archive. It cannot accept credentials or write to AWS.
package main

import (
	"encoding/json"
	"fmt"
	"github.com/obahamondev/Minka/integrations/aws"
	"github.com/obahamondev/Minka/internal/domain"
	"io"
	"os"
)

func read(path string, limit int64) ([]byte, error) {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > limit {
		return nil, domain.ErrInvalid
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, domain.ErrInvalid
	}
	defer f.Close()
	now, err := f.Stat()
	if err != nil || !os.SameFile(st, now) || !now.Mode().IsRegular() {
		return nil, domain.ErrCorrupt
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(raw)) != st.Size() {
		return nil, domain.ErrCorrupt
	}
	return raw, nil
}
func inspect(args []string, out io.Writer) error {
	if len(args) != 2 {
		return domain.ErrInvalid
	}
	proof, err := read(args[1], 2<<20)
	if err != nil {
		return err
	}
	raw, err := read(args[0], 48<<20)
	if err != nil {
		return err
	}
	result, err := awstarget.CompareLab(raw, proof)
	if err != nil {
		return err
	}
	e := json.NewEncoder(out)
	e.SetIndent("", "  ")
	return e.Encode(result)
}
func main() {
	if err := inspect(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "Expected the exact LAB-1 r2 SERVICE.tar and its qualification receipt. No release attempted.")
		os.Exit(1)
	}
}
