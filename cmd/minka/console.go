package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/obahamondev/Minka/internal/console"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/loginprovider"
	"github.com/obahamondev/Minka/internal/portable"
)

const defaultConsole = ".minka/console"

func userCommand(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return domain.ErrInvalid
	}
	f := flag.NewFlagSet("user "+args[0], flag.ContinueOnError)
	state := f.String("state", defaultConsole, "private control-plane directory")
	name := f.String("name", "", "local account name")
	pass := f.Bool("password-stdin", false, "read exactly one password line from a private pipe")
	issuer := f.String("issuer", "", "verified provider issuer for link")
	subject := f.Bool("subject-stdin", false, "read verified provider subject from a private pipe")
	if e := f.Parse(args[1:]); e != nil {
		return e
	}
	if f.NArg() != 0 || *name == "" {
		return domain.ErrInvalid
	}
	switch args[0] {
	case "init", "add":
		if !*pass || *subject || *issuer != "" {
			return domain.ErrInvalid
		}
	case "link":
		if *pass || !*subject || *issuer == "" {
			return domain.ErrInvalid
		}
	case "revoke":
		if *pass || *subject || *issuer != "" {
			return domain.ErrInvalid
		}
	default:
		return domain.ErrInvalid
	}
	var input []byte
	if *pass || *subject {
		st, e := os.Stdin.Stat()
		if e != nil || st.Mode()&os.ModeCharDevice != 0 {
			return errors.New("supply a private, non-interactive stdin pipe")
		}
		input, e = io.ReadAll(io.LimitReader(os.Stdin, 1027))
		defer clear(input)
		input = bytes.TrimSuffix(input, []byte("\n"))
		input = bytes.TrimSuffix(input, []byte("\r"))
		if e != nil || len(input) == 0 || len(input) > 1024 || bytes.ContainsAny(input, "\r\n\x00") {
			return domain.ErrInvalid
		}
	}
	db, e := console.Open(ctx, *state)
	if e != nil {
		return e
	}
	defer db.Close()
	switch args[0] {
	case "init", "add":
		u, e := db.CreateUser(ctx, *name, input, args[0] == "init")
		if e != nil {
			return e
		}
		return printJSON(u)
	case "link":
		e = db.Link(ctx, *name, loginprovider.Identity{Issuer: *issuer, Subject: string(input)})
	case "revoke":
		e = db.Revoke(ctx, *name)
	}
	if e != nil {
		return e
	}
	return printJSON(map[string]bool{"ok": true})
}

// Keep the existing signed tracker-ingress form of serve distinct.
func legacyIngress(args []string) bool {
	for _, arg := range args {
		a := strings.TrimPrefix(arg, "-")
		if a == "-binding" || a == "binding" || strings.HasPrefix(a, "-binding=") || strings.HasPrefix(a, "binding=") {
			return true
		}
	}
	return false
}

func serveConsole(ctx context.Context, args []string) (result error) {
	f := flag.NewFlagSet("serve", flag.ContinueOnError)
	state := f.String("state", defaultConsole, "private control-plane directory")
	observe := f.String("observe", "", "record a bounded local HTTP window to a new private file")
	mode := f.String("mode", "local", "local or hosted")
	openBrowser := f.Bool("open-browser", false, "open the local embedded console using the system browser")
	listen := f.String("listen", "127.0.0.1:8443", "explicit IP and port, use 127.0.0.1:0 for a free port")
	origin := f.String("origin", "", "exact hosted HTTPS origin, no trailing slash")
	cert := f.String("tls-cert", "", "operator TLS chain")
	key := f.String("tls-key", "", "private operator TLS key")
	reader := f.Bool("github-reader-stdin", false, "use one private, expiring issue registration and a new fine-grained reader from an anonymous pipe")
	bindings := f.String("tracker-bindings", "", "private directory of per-actor tracker grants and references")
	providers := f.String("login-providers", "", "private operator registration file for OIDC and GitHub login")
	if e := f.Parse(args); e != nil {
		return e
	}
	host, port, err := net.SplitHostPort(*listen)
	if err != nil || net.ParseIP(host) == nil || f.NArg() != 0 || (*cert == "") != (*key == "") {
		return domain.ErrInvalid
	}
	var dns string
	switch *mode {
	case "local":
		if host != "127.0.0.1" || *origin != "" {
			return domain.ErrDenied
		}
		dns = host
	case "hosted":
		if *openBrowser {
			return domain.ErrDenied
		}
		u, e := url.Parse(*origin)
		if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || *origin != "https://"+u.Host || *cert == "" || port == "0" {
			return domain.ErrDenied
		}
		dns = u.Hostname()
	default:
		return domain.ErrInvalid
	}
	var registered *console.TrackerBindings
	var e error
	if *reader {
		if *mode != "local" || *listen != "127.0.0.1:0" || *openBrowser || *providers != "" || *cert != "" || *bindings == "" || *observe == "" || *state == defaultConsole {
			return domain.ErrDenied
		}
		if _, err := console.LocalAssets(portable.ControllerRevision()); err != nil {
			return errors.New("reader needs a clean binary and matching UI")
		}
		var until time.Time
		registered, until, e = console.OpenSessionReader(*bindings, os.Stdin)
		if e != nil {
			return errors.New("single-issue reader unavailable")
		}
		defer registered.CloseSessionReader()
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, until)
		defer cancel()
	} else {
		registered, e = console.OpenTrackerBindings(*bindings)
		if e != nil {
			return errors.New("operator tracker settings unavailable")
		}
	}
	var db *console.Store
	if *reader {
		db, e = registered.OpenReaderStore(ctx, *state)
	} else {
		db, e = console.Open(ctx, *state)
	}
	if e != nil {
		return e
	}
	defer db.Close()
	if *reader {
		defer func() { result = errors.Join(result, registered.EndReaderStore(db)) }()
	}
	var pair tls.Certificate
	if *cert != "" {
		pair, e = console.LoadTLS(*cert, *key, dns)
	} else if *reader {
		pair, e = console.EphemeralLoopbackTLS()
	} else {
		pair, _, e = db.LoopbackTLS()
	}
	if e != nil {
		return errors.New("operator TLS preparation failed")
	}
	ln, e := net.Listen("tcp", *listen)
	if e != nil {
		return e
	}
	defer ln.Close()
	if *mode == "local" {
		*origin = "https://" + ln.Addr().String()
	}
	identities, e := loginprovider.Open(ctx, *providers, *origin)
	if e != nil {
		return errors.New("operator login settings unavailable")
	}
	service, e := console.NewWithBindings(db, *origin, identities, registered)
	if e != nil {
		return e
	}
	// Redeliver committed local intents only. No agent, network, or deployment.
	if _, e = service.RecoverAdmissions(ctx); e != nil {
		return errors.New("unable to reconcile committed local tickets")
	}
	var handler http.Handler = service
	if *observe != "" {
		file, window, err := observeFile(*observe)
		if err != nil {
			return err
		}
		defer func() {
			if errors.Join(window.Close(), file.Sync(), file.Close()) != nil {
				result = errors.Join(result, errors.New("HTTP observation incomplete"))
			}
		}()
		handler = window.Handler(service)
	}
	server := http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 16 << 10, ErrorLog: log.New(io.Discard, "", 0),
		BaseContext: func(net.Listener) context.Context { return ctx },
		TLSConfig:   &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{pair}}}
	done := make(chan struct{})
	defer close(done)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-ctx.Done():
		case <-done:
			return
		}
		grace, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if server.Shutdown(grace) != nil {
			_ = server.Close()
		}
	}()
	if *reader {
		// Private pipe to the native window. No session, launch grant or reader secret.
		if !service.HasUI() || len(pair.Certificate) != 1 {
			return domain.ErrDenied
		}
		if e := json.NewEncoder(os.Stdout).Encode(map[string]any{"origin": *origin, "leaf": pair.Certificate[0]}); e != nil {
			return e
		}
	} else {
		fmt.Fprintf(os.Stdout, "Minka console %s · worker unavailable · ui=%t\n", *origin, service.HasUI())
	}
	if *openBrowser {
		if service.HasUI() {
			go openLocalBrowser(ln.Addr())
		} else {
			fmt.Fprintln(os.Stderr, "No embedded UI. Install a console build to open the browser.")
		}
	}
	e = server.ServeTLS(ln, "", "")
	if errors.Is(e, http.ErrServerClosed) {
		<-stopped
		return nil
	}
	return e
}
