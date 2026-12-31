package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/engine"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/telemetry"
	"github.com/obahamondev/Minka/internal/workflow"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const help = `minka version
minka local -state PRIVATE_DIR [-handoff NEW_PRIVATE_FILE | -presentation-check]
minka aws plan -review SHA256 [-service SERVICE.oci.tar] < aws-review.zip
minka aws status -review SHA256 -service SERVICE.oci.tar < aws-review.zip
minka aws verify -review SHA256 -receipt SHA256 -service SERVICE.oci.tar < aws-review.zip
minka aws apply -review SHA256 -plan SHA256 [-service SERVICE.oci.tar] < aws-review.zip
  Offline integrity review only. Local apply always returns a denial receipt.
minka list|tick|recover [-state DIR]
minka audit|report -id RUN [-state DIR]
minka snapshot create -state STOPPED_CONSOLE -out NEW_DIR
minka snapshot verify -from PRIVATE_SNAPSHOT -digest SHA256
minka snapshot restore -from PRIVATE_SNAPSHOT -digest SHA256 -out NEW_DIR
minka backup -out NEW_DIR [-state DIR]
minka verify-backup -from DIR [-digest SHA256]
minka restore -from DIR -out NEW_DIR -digest SHA256
minka migrate-postgres -from DIR -out NEW_DIR -digest SHA256 -postgres PRIVATE_FILE
minka doctor [-worker PRIVATE_PROFILE [-app]] [-json]
minka codex receipt -id RUN [-request DIGEST] [-state DIR]
minka codex prepare -ticket FILE [-workflow FILE]
minka codex run -worker PROFILE -ticket FILE [-request DIGEST] [-state DIR]
minka codex approve|reject|request-changes [-feedback DIGEST] -worker PROFILE -ticket FILE -id RUN -subject DIGEST -actor ALIAS -decision ID [-state DIR]
minka project -config FILE -workflow FILE
minka plan -design FILE -policy FILE [-workspace ID -ticket FILE] [-out NEW_DIR]
minka evidence [-out NEW.html | -verify-viewer-stdin | -receipt-stdin [-check-actions] [-review-out NEW.zip]]
minka verify-design -manifest DIGEST < review.zip
minka review -binding FILE -policy FILE -pr NUMBER -sha HEAD -base BASE -spec DIGEST [-public-read]
minka ci -repo OWNER/REPO -run ID -sha COMMIT [-branch BRANCH] [-full | -protocol | -suite integration|browser|macos|qualification]
minka poll -binding FILE -base SHA [-state DIR] [-public-read]
minka refresh -binding FILE -id RUN [-state DIR] [-public-read]
minka import-pilot -workspace ID -project ID -owner ID -policy DIGEST -request DIGEST -manifest DIGEST
  (-state PRIVATE_DIR | -packet FILE -packet-sha256 DIGEST) (-console PRIVATE_DIR | -export FILE)
  [-sha COMMIT -run ID -attempt N] [-catalog-state PRIVATE_DIR -inventory DIGEST]
  [-release-run ID -prebuilt-digest DIGEST -stage-zip FILE -smoke-zip FILE]
minka provider-check -provider google|microsoft [-tenant DIRECTORY_UUID]
minka provider-check -provider github-issues -repo PUBLIC_OWNER/REPO -branch BRANCH -sha HEAD
minka access-check -form [-origin HTTPS_ORIGIN] > registration.html
minka access-check [-origin HTTPS_ORIGIN] [-login-providers FILE] [-require-login github|google|microsoft]
  [-tracker-bindings DIR -workspace ID -project ID -actor ID -alias NAME [-require-create]]
minka user init|add -name USER -password-stdin [-state PRIVATE_DIR]
minka user link -name USER -issuer ISSUER -subject-stdin [-state PRIVATE_DIR]
minka user revoke -name USER [-state PRIVATE_DIR]
minka serve [-state PRIVATE_DIR] [-listen 127.0.0.1:8443] [-login-providers FILE] [-observe NEW_FILE]
minka service-check -origin HTTPS -commit SHA [-loopback-cert PUBLIC_LEAF.crt]
minka handoff-review -state STOPPED -tracker-bindings DIR -worker PROFILE -operator-ref DIGEST
  -workspace ID -project ID -ticket ID -actor CREATOR -reviewer ADMIN -revision N
  -revision-digest DIGEST [-expect REVIEW_DIGEST] (Linux, disabled, read only)
minka access-evidence -state STOPPED -workspace ID -project ID -actor ID -digest SHA256 [-login PROVIDER] [-ticket ID -tracker-bindings DIR] < WINDOW
minka service-report -commit SHA [-digest SHA256] [-otlp | -min-success N -p95-ms N -error-bps N] < WINDOW
minka serve -binding FILE -base SHA [-state DIR]
minka demo [-ticket FILE] [-out NEW_DIR]
minka validate [-workflow FILE]
minka run [-ticket FILE] [-state DIR] [-scenario green] [-auto] [-until NODE]
minka status|events|trace|resume|cancel|inspect -id RUN [-state DIR]
minka approve|reject|request-changes -id RUN -subject WAIT_DIGEST [-feedback DIGEST] [-state DIR]
minka revoke -policy-digest DIGEST [-state DIR]
minka wake -id RUN -subject WAIT_DIGEST -source fixture-ci [-state DIR]
minka show -id RUN -node NODE -file FILE [-epoch NUMBER] [-state DIR]
For migrated state, pass -postgres PRIVATE_FILE with -state DIR.
-auto grants only fixture gates. The default state directory is .minka.`

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
func control(ctx context.Context, args []string) error {
	if !slices.Contains([]string{"run", "tick", "recover", "list", "backup", "verify-backup", "restore", "migrate-postgres", "audit", "report", "resume", "status", "trace", "events", "cancel", "inspect", "show", "approve", "reject", "request-changes", "revoke", "wake"}, args[0]) {
		return fmt.Errorf("unknown command, see minka help")
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	pg := f.String("postgres", "", "private TLS connection profile for migrated state")
	from := f.String("from", "", "source backup directory")
	digest := f.String("digest", "", "trusted backup receipt ID")
	dest := f.String("out", "", "new backup directory")
	dir := f.String("state", ".minka", "private state directory")
	manifest := f.String("workflow", "", "trusted workflow")
	ticket := f.String("ticket", "", "ticket file")
	scenario := f.String("scenario", "green", strings.Join(engine.Scenarios, ", "))
	id := f.String("id", "", "run digest")
	auto := f.Bool("auto", false, "approve fixture gates automatically")
	until := f.String("until", "", "stop after a node")
	feedback := f.String("feedback", "", "digest of requested changes")
	policy := f.String("policy-digest", "", "exact policy to revoke")
	subject := f.String("subject", "", "exact wait subject")
	source := f.String("source", "", "wake event source")
	epoch := f.Int64("epoch", 0, "read a historical attempt by epoch")
	node := f.String("node", "", "completed stage name")
	file := f.String("file", "", "text artifact name")
	if e := f.Parse(args[1:]); e != nil {
		return e
	}
	if f.NArg() != 0 || *epoch < 0 || *epoch != 0 && args[0] != "show" {
		return domain.ErrInvalid
	}
	if args[0] == "request-changes" && !domain.Digest(*feedback) || args[0] != "request-changes" && *feedback != "" || args[0] == "revoke" && (!domain.Digest(*policy) || *id != "") || args[0] != "revoke" && *policy != "" {
		return domain.ErrInvalid
	}
	if args[0] == "migrate-postgres" {
		if *from == "" || *dest == "" || *pg == "" || !domain.Digest(*digest) {
			return domain.ErrInvalid
		}
		result, err := store.MigratePostgres(ctx, *from, *dest, *digest, *pg)
		if err != nil {
			return err
		}
		return printJSON(result)
	}
	if args[0] == "verify-backup" || args[0] == "restore" {
		if *from == "" {
			return domain.ErrInvalid
		}
		var b store.BackupReceipt
		var err error
		if args[0] == "restore" {
			b, err = store.Restore(ctx, *from, *dest, *digest)
		} else {
			b, err = store.VerifyBackup(ctx, *from, *digest)
		}
		if err != nil {
			return err
		}
		return printJSON(b)
	}
	if args[0] != "revoke" && args[0] != "run" && args[0] != "recover" && args[0] != "tick" && args[0] != "list" && args[0] != "backup" && !domain.Digest(*id) {
		return fmt.Errorf("supply -id with the full run digest")
	}
	if args[0] == "run" && !slices.Contains(engine.Scenarios, *scenario) {
		return domain.ErrInvalid
	}
	db, e := openState(ctx, *dir, args[0] == "run", *pg)
	if e != nil {
		return e
	}
	defer db.Close()
	objects, e := artifacts.Open(filepath.Join(*dir, "objects"))
	if e != nil {
		return e
	}
	defer objects.Close()
	fixture := &engine.Fixture{State: db, Objects: objects, WorkDir: *dir}
	c := engine.Controller{State: db, Objects: objects, Worker: fixture, Observe: func(step, status string) { fmt.Fprintln(os.Stderr, step, status) }}
	switch args[0] {
	case "revoke":
		return db.Revoke(ctx, *policy)
	case "recover":
		changes, e := db.Recover(ctx, 100)
		if e != nil {
			return e
		}
		return printJSON(changes)
	case "tick":
		r, e := c.Tick(ctx)
		if e != nil || r == nil {
			return e
		}
		return summary(r)
	case "list":
		ids, e := db.List(ctx)
		if e != nil {
			return e
		}
		return printJSON(ids)
	case "backup":
		if *dest == "" {
			return domain.ErrInvalid
		}
		if e = db.BackupLocal(ctx, *dir, *dest); e != nil {
			return e
		}
		b, e := store.VerifyBackup(ctx, *dest, "")
		if e != nil {
			return e
		}
		return printJSON(b)
	case "report":
		r, e := db.Load(ctx, *id)
		if e != nil {
			return e
		}
		events, e := db.Events(ctx, *id)
		if e != nil {
			return e
		}
		attempts, e := db.Attempts(ctx, *id)
		if e != nil {
			return e
		}
		audit, e := db.Audit(ctx, *id, objects)
		if e != nil {
			return e
		}
		report, e := telemetry.Report(r, events, attempts, audit, time.Now())
		if e != nil {
			return e
		}
		report.TicketBudget, e = db.Budget(ctx, r.Item.Ref)
		if e != nil {
			return e
		}
		return printJSON(report)
	case "audit":
		report, e := db.Audit(ctx, *id, objects)
		if e != nil {
			return e
		}
		return printJSON(report)
	case "run":
		b, e := inputFile(*manifest, minka.DeliveryWorkflow)
		if e != nil {
			return e
		}
		w, e := workflow.Parse(b)
		if e != nil {
			return e
		}
		if w.Mode != "fixture" {
			return domain.ErrDenied
		}
		b, e = inputFile(*ticket, minka.SampleTicket)
		if e != nil {
			return e
		}
		var item domain.Item
		if e = domain.Strict(b, &item); e != nil {
			return e
		}
		if !strings.HasPrefix(item.Binding, "local:") {
			return domain.ErrDenied
		}
		a, e := db.Admit(ctx, item, domain.Key(item), w, engine.FixtureProfile(item.Project, *scenario))
		if e != nil {
			return e
		}
		*id = a.ID
		fmt.Fprintln(os.Stderr, "run", a.ID)
	case "resume":
	case "status":
		r, e := db.Load(ctx, *id)
		if e != nil {
			return e
		}
		return summary(r)
	case "trace":
		r, e := db.Load(ctx, *id)
		if e != nil {
			return e
		}
		events, e := db.Events(ctx, *id)
		if e != nil {
			return e
		}
		return telemetry.Write(os.Stdout, r, events)
	case "events":
		events, e := db.Events(ctx, *id)
		if e != nil {
			return e
		}
		return printJSON(events)
	case "cancel":
		return db.Cancel(ctx, *id)
	case "inspect":
		return fixture.Inspect(ctx, *id)
	case "show":
		r, e := db.Load(ctx, *id)
		if e != nil {
			return e
		}
		if *epoch == 0 {
			rec := r.Records[*node]
			if rec.State != "succeeded" {
				return fmt.Errorf("select a historical result with -epoch from minka report: %w", domain.ErrInvalid)
			}
			*epoch = rec.Epoch
		}
		bundle, e := db.ReadAttempt(ctx, r, *node, *epoch, objects)
		if e != nil {
			return e
		}
		raw, ok := bundle[*file]
		if !ok || *file == "service" || *file == "release.bin" {
			return domain.ErrInvalid
		}
		return displayArtifact(raw)
	case "approve", "reject", "request-changes":
		r, e := db.Load(ctx, *id)
		if e != nil {
			return e
		}
		if r.Workflow.Mode != "fixture" {
			return domain.ErrDenied
		}
		if _, e = c.Read(ctx, r); e != nil {
			return e
		}
		return db.Decide(ctx, store.Decision{Run: *id, Subject: *subject, Actor: "local-operator", Delivery: domain.Key(*id, *subject, args[0]), Allow: args[0] == "approve", Changes: *feedback})
	case "wake":
		if *source != "fixture-ci" {
			return domain.ErrDenied
		}
		return db.Wake(ctx, *id, *subject, *source, domain.Key(*subject, *source))
	default:
		return fmt.Errorf("%s", help)
	}
	r, e := c.Advance(ctx, *id, *auto, *until)
	if e != nil {
		return e
	}
	return summary(r)
}
func summary(r *store.Run) error {
	return printJSON(map[string]any{"run_id": r.ID, "policy_digest": r.Profile.Policy, "change_request": r.ChangeRequest, "next_action": nextAction(r), "deadline_unix": r.Deadline, "retry_at_unix": r.RetryAt, "lease_until_unix": r.LeaseUntil, "active_node": r.Active, "mode": r.Workflow.Mode, "scenario": r.Profile.Scenario, "state": r.State, "reason": r.Reason, "wait": r.Wait, "usage": r.Usage, "revision": r.Item.Revision, "version": r.Version, "children": r.Children, "records": r.Records})
}
