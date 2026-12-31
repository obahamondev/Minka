package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"html/template"
	"io"
	"strings"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/loginprovider"
)

//go:embed access_form.html
var accessForm string

// The only deployment input is the HTTPS origin. Never load operator
// registrations, references, account state or credentials in this mode.
func registrationForm(out io.Writer, origin string) error {
	rows, err := loginprovider.Inspect("", origin)
	if err != nil {
		return err
	}
	t, err := template.New("register").Parse(accessForm)
	if err != nil {
		return err
	}
	var b bytes.Buffer
	if err := t.Execute(&b, rows); err != nil {
		return err
	}
	html := b.String()
	// Allow only the exact embedded script and stylesheet, including whitespace.
	for _, tag := range []string{"script", "style"} {
		_, tail, open := strings.Cut(html, "<"+tag+">")
		body, _, close := strings.Cut(tail, "</"+tag+">")
		if !open || !close || body == "" {
			return domain.ErrInvalid
		}
		sum := sha256.Sum256([]byte(body))
		html = strings.Replace(html, "HASH_"+strings.ToUpper(tag), "sha256-"+base64.StdEncoding.EncodeToString(sum[:]), 1)
	}
	_, err = io.WriteString(out, html)
	return err
}
