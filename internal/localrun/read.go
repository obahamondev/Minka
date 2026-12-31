package localrun

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/pilot"
)

type TicketSummary struct {
	ID       string  `json:"id"`
	Version  int     `json:"version"`
	Revision int     `json:"revision"`
	Title    string  `json:"title"`
	Path     string  `json:"path"`
	Stage    string  `json:"stage"`
	Updated  int64   `json:"updated"`
	Origin   *Origin `json:"origin,omitempty"`
	Expires  int64   `json:"expires,omitempty"`
}
type Snapshot struct {
	Queue        []string        `json:"queue"`
	QueueLimit   int             `json:"queue_limit"`
	QueueBlocked bool            `json:"queue_blocked"`
	Profile      ProfileInfo     `json:"profile"`
	Sequence     int64           `json:"sequence"`
	Tickets      []TicketSummary `json:"tickets"`
	Sources      []Source        `json:"sources"`
	Active       string          `json:"active,omitempty"`
	At           int64           `json:"at"`
}

// This read projection refers to the validated archive for this exact revision.
// It never adds a deployment projection to the approved architecture or its hash.
type sketch struct {
	Graph     design.Graph `json:"graph"`
	Source    string       `json:"source"`
	Stateless bool         `json:"stateless"`
}

func (r review) sketch() (sketch, error) {
	var d phase.Design
	var index design.Manifest
	if r.content.Decode("architecture.json", &d) != nil ||
		r.content.Decode(design.Index, &index) != nil || index.Digest() != r.doc.Manifest ||
		domain.Hash(r.content["architecture.json"]) != index.Source {
		return sketch{}, domain.ErrCorrupt
	}
	return sketch{Graph: d.Review.Architecture, Source: index.Source, Stateless: d.Review.Stateless}, nil
}

type Entry struct {
	Architecture sketch    `json:"architecture"`
	Ticket       Ticket    `json:"ticket"`
	Subject      string    `json:"subject"`
	Events       []Event   `json:"events"`
	Technical    string    `json:"technical"`
	Functional   string    `json:"functional"`
	Data         string    `json:"data_model"`
	Source       string    `json:"source,omitempty"`
	Patch        string    `json:"patch,omitempty"`
	Tests        string    `json:"tests"`
	Current      bool      `json:"current"`
	Delivery     *Delivery `json:"delivery,omitempty"`
}

func (e *engine) snapshot(ctx context.Context) (Snapshot, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.j.db.BeginTx(ctx, nil)
	if err != nil {
		return Snapshot{}, err
	}
	defer tx.Rollback()
	all, err := e.j.heads(tx)
	if err != nil {
		return Snapshot{}, err
	}
	seq, err := cursorOf(tx)
	if err != nil {
		return Snapshot{}, err
	}
	snap := Snapshot{Queue: waitingIDs(all), QueueLimit: queueLimit, QueueBlocked: e.queueBlocked, Profile: e.j.profile, Sequence: seq, At: time.Now().UnixMilli(), Tickets: []TicketSummary{}}
	for _, p := range catalogs {
		state, err := e.j.source(tx, p.Provider, snap.At)
		if err != nil {
			return Snapshot{}, err
		}
		snap.Sources = append(snap.Sources, state)
	}
	for _, t := range all {
		if t.ID == e.busy && active(t.Stage) {
			snap.Active = t.ID
		}
		snap.Tickets = append(snap.Tickets, TicketSummary{t.ID, t.Version, t.Revision, t.Doc.Draft.Title, t.Doc.Draft.Path, t.Stage, t.Updated, t.Doc.Origin, t.Expires})
	}
	return snap, nil
}
func (j *journal) history(q query, id string) ([]Event, error) {
	rows, err := q.Query("SELECT "+fields+" FROM events WHERE ticket=? ORDER BY version", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []Event{}
	last := ""
	for rows.Next() {
		_, ev, err := readRow(rows, j.profile.Workspace)
		if err != nil || ev.Previous != last || ev.Version != len(events)+1 {
			return nil, domain.ErrCorrupt
		}
		events = append(events, ev)
		last = ev.Hash
	}
	return events, rows.Err()
}
func (j *journal) entry(ctx context.Context, id string, version int) (Entry, error) {
	tx, err := j.db.BeginTx(ctx, nil)
	if err != nil {
		return Entry{}, err
	}
	defer tx.Rollback()
	t, _, err := j.head(tx, id)
	if err != nil {
		return Entry{}, err
	}
	current := version == 0 || version == t.Version
	if !current {
		t, _, err = readRow(tx.QueryRow("SELECT "+fields+" FROM events WHERE ticket=? AND version=?", id, version), j.profile.Workspace)
		if err != nil {
			return Entry{}, err
		}
	}
	r, err := t.verifyReview()
	if err != nil {
		return Entry{}, err
	}
	b, err := object(tx, t.Doc.Archive)
	if err != nil || domain.Hash(b) != r.doc.Archive {
		return Entry{}, domain.ErrCorrupt
	}
	events, err := j.history(tx, id)
	if err != nil {
		return Entry{}, err
	}
	tests, err := pilot.LocalTests(r.item)
	if err != nil || domain.Hash(tests) != t.Doc.TestHash {
		return Entry{}, domain.ErrCorrupt
	}
	picture, err := r.sketch()
	if err != nil {
		return Entry{}, err
	}
	result := Entry{Architecture: picture, Ticket: t, Subject: t.subject(), Events: events, Tests: string(tests), Technical: string(r.content["spec.md"]), Functional: string(r.content["functional.md"]), Data: string(r.content["data-model.md"]), Current: current}
	if t.Profile == j.profile {
		d, err := delivery(t, j.hosted)
		if err != nil {
			return Entry{}, err
		}
		result.Delivery = &d
	}
	if t.Candidate != nil {
		patch, err := object(tx, t.Candidate.Diff)
		if err != nil {
			return Entry{}, err
		}
		src, err := pilot.LocalSource(r.plan)
		if err != nil || domain.Hash(src) != t.Candidate.Files["main.go"] {
			return Entry{}, domain.ErrCorrupt
		}
		result.Source = string(src)
		result.Patch = string(patch)
	}
	return result, nil
}

// Require a ticket version as well as the content digest. The private
// object store is never a public digest-to-bytes capability.
func (j *journal) download(ctx context.Context, id string, version int, subject, name string) ([]byte, error) {
	if !ticketPattern.MatchString(id) || version < 1 || !domain.Digest(subject) {
		return nil, domain.ErrInvalid
	}
	tx, err := j.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	t, _, err := readRow(tx.QueryRow("SELECT "+fields+" FROM events WHERE ticket=? AND version=?", id, version), j.profile.Workspace)
	if err != nil {
		return nil, err
	}
	if subject != t.subject() {
		return nil, domain.ErrStale
	}
	switch name {
	case "review.zip":
		return object(tx, t.Doc.Archive)
	case "package.zip", "validation.oci.tar", "service.oci.tar":
		if t.Package == "" || name == "validation.oci.tar" && t.Image == nil || name == "service.oci.tar" && t.Service == nil {
			return nil, sql.ErrNoRows
		}
		if err = (&change{j: j, tx: tx}).verifyRelease(t); err != nil {
			return nil, err
		}
		if name == "validation.oci.tar" {
			return object(tx, t.Image.Archive)
		}
		if name == "service.oci.tar" {
			raw, err := object(tx, t.Service.Archive)
			if err != nil || verifyServiceImage(t.Service, raw) != nil {
				return nil, domain.ErrCorrupt
			}
			return raw, nil
		}
		return object(tx, t.Package)
	case "evidence.json", "aws-review.json", "aws-review.zip", "cd-receipt.json":
		events, err := j.history(tx, id)
		if err != nil {
			return nil, err
		}
		if len(events) < version || events[version-1].Subject != subject {
			return nil, domain.ErrCorrupt
		}
		if err := (&change{j: j, tx: tx}).validArchive(t); err != nil {
			return nil, err
		}
		if t.Package != "" {
			if err = (&change{j: j, tx: tx}).verifyRelease(t); err != nil {
				return nil, err
			}
		} else if t.Approval != nil {
			if err = j.decision(tx, t, t.Approval, awaiting); err != nil {
				return nil, err
			}
		}
		if t.Release != nil {
			if err = j.decision(tx, t, t.Release, staged); err != nil {
				return nil, err
			}
		}
		var plan *Delivery
		if t.Profile == j.profile {
			d, err := delivery(t, j.hosted)
			if err != nil {
				return nil, err
			}
			plan = &d
		}
		doc := exportEvidence{Profile, t, events[:version], usage(), evidenceScope(), plan}
		evidence, err := json.MarshalIndent(doc, "", "  ")
		if err != nil || name == "evidence.json" {
			return evidence, err
		}
		review, err := (&change{j: j, tx: tx}).cloudReview(t, events[version-1], evidence, plan)
		if err != nil || name == "aws-review.json" {
			return review, err
		}
		// Historical JSON remains reproducible. Create a handoff only at the
		// selected head, in the same SQLite snapshot as the two documents.
		if len(events) != version {
			return nil, domain.ErrStale
		}
		if name == "cd-receipt.json" {
			// cloudReview already verified the SERVICE archive from this transaction.
			validated, _, err := verifyDocuments(doc, evidence, review, domain.Hash(review), j.profile.Operator)
			if err != nil {
				return nil, err
			}
			return projectCD(doc, validated)
		}
		return evidenceZip(map[string][]byte{"aws-review.json": review, "evidence.json": evidence})
	}
	return nil, sql.ErrNoRows
}

type exportEvidence struct {
	Mode     string         `json:"mode"`
	Ticket   Ticket         `json:"ticket"`
	Events   []Event        `json:"events"`
	Usage    map[string]any `json:"usage"`
	Scope    string         `json:"scope"`
	Delivery *Delivery      `json:"delivery,omitempty"`
}

func evidenceScope() string {
	return fmt.Sprintf("synthetic principals, local template, %d second loopback limit, no external release", int(releaseTTL.Seconds()))
}

func usage() map[string]any {
	return map[string]any{"model_calls": 0, "tokens": 0, "source": "controller_template", "usd": nil, "price_source": "unmeasured", "additional_cloud_budget_usd": 0}
}
