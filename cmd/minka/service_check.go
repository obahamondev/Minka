package main

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"flag"
	"io"
	"net/url"
	"os"
	"strings"
	"syscall"

	"github.com/obahamondev/Minka/internal/console"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
)

func serviceCheck(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("service-check", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	origin := f.String("origin", "", "exact authorized HTTPS intake origin")
	sha := f.String("commit", "", "expected clean controller and frontend SHA")
	cert := f.String("loopback-cert", "", "public leaf of this local console only")
	if f.Parse(args) != nil || f.NArg() != 0 || !domain.SHA(*sha) || portable.ControllerRevision() != *sha {
		return domain.ErrInvalid
	}
	var leaf *x509.Certificate
	if *cert != "" {
		u, e := url.Parse(*origin)
		if e != nil || u.Hostname() != "127.0.0.1" || !strings.HasSuffix(*cert, ".crt") {
			return domain.ErrDenied
		}
		file, e := os.OpenFile(*cert, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if e != nil {
			return domain.ErrDenied
		}
		defer file.Close()
		info, e := file.Stat()
		if e != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > 16384 {
			return domain.ErrDenied
		}
		raw, e := io.ReadAll(io.LimitReader(file, 16385))
		if e != nil || len(raw) > 16384 || !bytes.HasPrefix(raw, []byte("-----BEGIN CERTIFICATE-----")) {
			return domain.ErrDenied
		}
		block, rest := pem.Decode(raw)
		if block == nil || block.Type != "CERTIFICATE" || len(bytes.TrimSpace(rest)) != 0 {
			return domain.ErrDenied
		}
		leaf, e = x509.ParseCertificate(block.Bytes)
		if e != nil {
			return domain.ErrDenied
		}
	}
	report, e := console.CheckService(ctx, *origin, *sha, leaf)
	if e != nil {
		return e
	}
	return json.NewEncoder(out).Encode(report)
}
