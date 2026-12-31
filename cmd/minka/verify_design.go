package main

import (
	"encoding/json"
	"flag"
	"io"
	"os"

	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
)

func verifyDesign(args []string) error {
	f := flag.NewFlagSet("verify-design", flag.ContinueOnError)
	digest := f.String("manifest", "", "expected review manifest digest from a trusted source")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || !domain.Digest(*digest) {
		return domain.ErrInvalid
	}
	return checkDesign(os.Stdin, os.Stdout, *digest)
}

func checkDesign(input io.Reader, output io.Writer, digest string) error {
	m, err := design.VerifyArchive(input, digest)
	if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(map[string]any{
		"manifest": digest, "spec_digest": m.Source, "verified_files": len(m.Files),
		"status": m.Status, "revision": m.Scope.Revision, "execution_authorized": false,
		"check": "archive_integrity_only",
	})
}
