// Package domain defines stable identities shared by controllers and adapters.
package domain

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrInvalid  = errors.New("invalid contract")
	ErrConflict = errors.New("conflicting revision or delivery")
	ErrStale    = errors.New("stale or expired authority")
	ErrBusy     = errors.New("capacity occupied")
	ErrWait     = errors.New("waiting for evidence")
	ErrBudget   = errors.New("budget exhausted")
	ErrDenied   = errors.New("policy denied")
	ErrUnknown  = errors.New("outcome unknown: inspect before retry")
	ErrCorrupt  = errors.New("invalid artifact")
	idPattern   = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_:.@/-]{0,199}$")
	shaPattern  = regexp.MustCompile("^[a-f0-9]{40}$")
	hashPattern = regexp.MustCompile("^sha256:[a-f0-9]{64}$")
	secret      = regexp.MustCompile("(?i)(-----BEGIN [A-Z ]*PRIVATE KEY|gh[pousr]_[a-z0-9]{20,}|github_pat_[a-z0-9_]{20,}|AKIA[A-Z0-9]{16}|sk-[a-z0-9_-]{20,}|xox[baprs]-[a-z0-9-]{12,}|(password|api[_-]?key|secret|token)[\\x22' ]*[:=][\\x22' ]*[^\\s\\x22]{6,}|bearer +[a-z0-9._-]{10,})")
)

func ID(s string) bool {
	return idPattern.MatchString(s) && !strings.Contains(s, "..") && !strings.Contains(s, "//")
}
func SHA(s string) bool       { return shaPattern.MatchString(s) && s != strings.Repeat("0", 40) }
func Digest(s string) bool    { return hashPattern.MatchString(s) }
func Sensitive(b []byte) bool { return secret.Match(b) }
func Hash(b []byte) string    { h := sha256.Sum256(b); return "sha256:" + hex.EncodeToString(h[:]) }

// Key is only for JSON-safe domain values. Arrays preserve field boundaries.
func Key(v ...any) string {
	b, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	return Hash(b)
}

// Reject duplicate keys before decoding. encoding/json otherwise accepts
// the last value, including mixed-case aliases for struct field names.
func unique(d *json.Decoder, depth int) error {
	if depth > 48 {
		return ErrInvalid
	}
	tok, e := d.Token()
	if e != nil {
		return ErrInvalid
	}
	switch tok {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			k, e := d.Token()
			name, ok := k.(string)
			name = strings.ToLower(name)
			if e != nil || !ok || seen[name] {
				return ErrInvalid
			}
			seen[name] = true
			if e = unique(d, depth+1); e != nil {
				return e
			}
		}
		_, e = d.Token()
	case json.Delim('['):
		for d.More() {
			if e = unique(d, depth+1); e != nil {
				return e
			}
		}
		_, e = d.Token()
	case nil:
		if depth == 0 {
			return ErrInvalid
		}
	}
	return e
}
func Strict(b []byte, v any) error {
	if len(b) == 0 || len(b) > 2<<20 || !utf8.Valid(b) || unique(json.NewDecoder(bytes.NewReader(b)), 0) != nil {
		return ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil || d.Decode(new(any)) != io.EOF {
		return ErrInvalid
	}
	return nil
}

type Ref struct {
	Binding string `json:"binding_id"`
	Native  string `json:"native_id"`
}

func (r Ref) Key() string { return Key(r.Binding, r.Native) }
func (r Ref) Valid() bool { return ID(r.Binding) && ID(r.Native) }

type Item struct {
	Ref
	Project           string    `json:"project_id"`
	External          string    `json:"external_key"`
	Revision          string    `json:"revision"`
	Updated           time.Time `json:"updated_at"`
	Title             string    `json:"title"`
	Body              string    `json:"description"`
	URL               string    `json:"source_url,omitempty"`
	Assignee          string    `json:"assignee,omitempty"`
	Priority          *int      `json:"priority,omitempty"`
	Labels            []string  `json:"labels,omitempty"`
	BlockedBy         []Ref     `json:"blocked_by,omitempty"`
	DependenciesKnown bool      `json:"dependencies_known"`
	SourceState       string    `json:"source_state,omitempty"`
	State             string    `json:"state"`
	Dispatchable      bool      `json:"dispatchable"`
}

// ContentRevision is for providers where unrelated activity also changes
// the update timestamp. All scope, eligibility and requirement fields count.
func (i Item) ContentRevision() string {
	i.Updated = time.Time{}
	i.Revision = ""
	return Key("work-item.content.v1", i)
}

func (i Item) Validate() error {
	if i.External != "" && !ID(i.External) || i.Updated.Year() < 1970 || i.Updated.Year() > 2261 || len(i.Labels) > 256 || !i.Ref.Valid() || !ID(i.Project) || !ID(i.Revision) || i.Updated.IsZero() || len(i.Body) > 65536 || len(i.Title) > 512 || len(i.BlockedBy) > 128 {
		return ErrInvalid
	}
	if i.Priority != nil && (*i.Priority < 0 || *i.Priority > 3) {
		return ErrInvalid
	}
	if i.URL != "" {
		u, e := url.Parse(i.URL)
		if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return ErrInvalid
		}
	}
	refs := map[Ref]bool{}
	for _, b := range i.BlockedBy {
		if !b.Valid() || b == i.Ref || refs[b] {
			return ErrInvalid
		}
		refs[b] = true
	}
	raw, e := json.Marshal(i)
	if e != nil || len(raw) > 256<<10 || Sensitive(raw) {
		return fmt.Errorf("item: %w", ErrDenied)
	}
	return nil
}
func (i Item) Disposition() string {
	switch i.State {
	case "closed", "canceled", "deleted":
		return "canceled"
	case "ready":
		if strings.TrimSpace(i.Title) == "" || strings.TrimSpace(i.Body) == "" {
			return "needs_input"
		}
		if !i.DependenciesKnown {
			return "unknown_dependencies"
		}
		if i.Dispatchable {
			return "ready"
		}
	}
	return "ineligible"
}

type Budget struct {
	Turns    int    `yaml:"max_provider_turns_per_ticket"`
	Attempts int    `yaml:"max_provider_attempts_per_node"`
	Rework   int    `yaml:"max_rework_rounds"`
	Seconds  int    `yaml:"max_wall_seconds_per_ticket"`
	Spend    int64  `yaml:"max_cloud_spend_usd"`
	Tokens   *int64 `yaml:"max_tokens,omitempty"`
}

func (b Budget) Valid() bool {
	return b.Turns > 0 && b.Turns <= 100 && b.Attempts > 0 && b.Attempts <= 5 && b.Rework >= 0 && b.Rework <= 5 && b.Seconds > 0 && b.Seconds <= 86400 && b.Spend >= 0 && b.Spend <= 1000000000 && (b.Tokens == nil || *b.Tokens > 0)
}

type Usage struct {
	Turns, Attempts, Rework     int
	Tokens                      *int64
	Unknown                     bool
	QuotaStopped                bool
	SpentMicros, ReservedMicros int64
}

func (u Usage) Admit(b Budget) error {
	if u.QuotaStopped || u.Turns >= b.Turns || b.Tokens != nil && (u.Unknown || u.Tokens != nil && *u.Tokens >= *b.Tokens) {
		return ErrBudget
	}
	return nil
}
func (u *Usage) Settle(tokens *int64) {
	if tokens == nil || *tokens < 0 {
		u.Unknown = true
		return
	}
	if u.Tokens != nil && *tokens > int64(1<<63-1)-*u.Tokens {
		u.Unknown = true
		return
	}
	if u.Tokens == nil {
		u.Tokens = new(int64)
	}
	*u.Tokens += *tokens
}
