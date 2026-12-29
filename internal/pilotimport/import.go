// Package pilotimport archives reviewed, read-only pilot observations.
// Both command names use this exact input validation and safe error surface.
package pilotimport

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/console"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
	"github.com/obahamondev/Minka/internal/release"
)

// Run is a local operator command, never an HTTP route. Do not expose file
// names, packet contents or remote errors via the controller's generic CLI.
func Run(ctx context.Context, args []string, out io.Writer) error {
	e := run(ctx, args, out)
	if e == nil || errors.Is(e, flag.ErrHelp) {
		return e
	}
	message := "import failed"
	switch {
	case errors.Is(e, domain.ErrInvalid):
		message = "check paths, destination and required pins"
	case errors.Is(e, domain.ErrDenied):
		message = "operator access or evidence denied"
	case errors.Is(e, domain.ErrWait):
		message = "approved development or independent checks unavailable"
	case errors.Is(e, domain.ErrStale):
		message = "project or journal does not match supplied pins"
	case errors.Is(e, domain.ErrCorrupt):
		message = "inconsistent pilot evidence"
	case errors.Is(e, domain.ErrConflict):
		message = "existing ticket or packet conflicts with import"
	}

	return errors.New(message)
}

func privateDir(path string) bool {
	actual, e := filepath.EvalSymlinks(path)
	if e != nil || !filepath.IsAbs(path) || path == "/" || path != actual {
		return false
	}
	st, e := os.Lstat(path)
	return e == nil && st.IsDir() && st.Mode().Perm() == 0700 && st.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid())
}

func readPacket(path string) ([]byte, error) {
	return privateEvidence(path, portable.MaxTransferBytes)
}
func privateEvidence(path string, limit int) ([]byte, error) {
	if filepath.Clean(path) != path || !privateDir(filepath.Dir(path)) {
		return nil, domain.ErrDenied
	}
	f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return nil, domain.ErrInvalid
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > int64(limit) {
		return nil, domain.ErrInvalid
	}
	if st.Mode().Perm() != 0600 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) || st.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil, domain.ErrDenied
	}
	data, e := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if e != nil || len(data) > limit || int64(len(data)) != st.Size() {
		return nil, domain.ErrInvalid
	}
	return data, nil
}

func save(path string, b []byte) error {
	if !privateDir(filepath.Dir(path)) {
		return domain.ErrDenied
	}
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return domain.ErrConflict
	}
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e != nil || closeErr != nil {
		return domain.ErrUnknown
	}
	return nil
}

// Release observations are optional, but supplying even one delivery flag
// requires the full set. Never silently import only the CI result on error.
type releaseFlags struct {
	stage, smoke, artifact string
	run                    int64
}

func (v *releaseFlags) bind(f *flag.FlagSet) {
	f.StringVar(&v.stage, "stage-zip", "", "original private GitHub stage receipt ZIP (CAT-18)")
	f.StringVar(&v.smoke, "smoke-zip", "", "original private GitHub smoke and access receipt ZIP (CAT-18)")
	f.StringVar(&v.artifact, "prebuilt-digest", "", "approved prebuilt tar SHA-256 digest")
	f.Int64Var(&v.run, "release-run", 0, "protected release workflow run, distinct from candidate CI")
}

func (v releaseFlags) read(f *flag.FlagSet, catalog string, candidate int64) (*console.CatalogStageInput, error) {
	count := 0
	f.Visit(func(p *flag.Flag) {
		switch p.Name {
		case "release-run", "stage-zip", "smoke-zip", "prebuilt-digest":
			count++
		}
	})
	if count == 0 {
		return nil, nil
	}
	if count != 4 || catalog == "" || v.run < 1 || v.run == candidate || candidate < 1 || !domain.Digest(v.artifact) ||
		v.stage == "" || v.stage == v.smoke || v.smoke == "" {
		return nil, domain.ErrInvalid
	}
	a, e := privateEvidence(v.stage, release.MaxCatalogReceiptZIP)
	if e != nil {
		return nil, e
	}
	b, e := privateEvidence(v.smoke, release.MaxCatalogReceiptZIP)
	if e != nil {
		return nil, e
	}
	return &console.CatalogStageInput{Run: v.run, Artifact: v.artifact, StageZIP: a, SmokeZIP: b}, nil
}

// The standard input form keeps the four project-specific values out of
// process arguments. A matching digest only detects a copy error. Import
// still checks the current workspace owner and policy on the destination.
func readDestination(r io.Reader, f *flag.FlagSet) (console.PilotTarget, error) {
	var zero console.PilotTarget
	mixed := false
	f.Visit(func(v *flag.Flag) {
		switch v.Name {
		case "workspace", "owner", "project", "policy":
			mixed = true
		}
	})
	if mixed || r == nil {
		return zero, domain.ErrInvalid
	}
	const limit = 1024
	b, e := io.ReadAll(io.LimitReader(r, limit+1))
	defer clear(b)
	var dst console.EvidenceTarget
	var keys map[string]string
	if e != nil || len(b) > limit || domain.Strict(b, &keys) != nil || len(keys) != 6 || domain.Strict(b, &dst) != nil {
		return zero, domain.ErrInvalid
	}
	for _, key := range []string{"schema", "workspace", "project", "owner", "policy", "digest"} {
		if keys[key] == "" {
			return zero, domain.ErrInvalid
		}
	}
	return dst.Target()
}

func run(ctx context.Context, args []string, out io.Writer) error {
	var in console.PilotImport
	var root, from, to, catalog, inventory string
	f := flag.NewFlagSet("minka-import-pilot", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	var delivery releaseFlags
	delivery.bind(f)
	destination := f.Bool("destination-stdin", false, "read a single owner destination JSON from stdin instead of workspace, project, owner and policy flags")
	f.StringVar(&root, "console", "", "existing private control plane directory")
	f.StringVar(&in.Workspace, "workspace", "", "destination workspace ID")
	f.StringVar(&in.Project, "project", "", "destination project ID")
	f.StringVar(&in.Owner, "owner", "", "existing workspace owner ID")
	f.StringVar(&in.Policy, "policy", "", "current destination plan digest")
	f.StringVar(&in.State, "state", "", "private portable journal on original host")
	f.StringVar(&catalog, "catalog-state", "", "original private CAT-18 journal alongside the pilot in -state")
	f.StringVar(&inventory, "inventory", "", "reviewed CAT-18 release inventory digest (local read-only import)")
	f.StringVar(&in.Request, "request", "", "approved request digest")
	f.StringVar(&in.Manifest, "manifest", "", "approved SPEC manifest digest")
	f.StringVar(&to, "export", "", "create one private, sanitized transfer file only")
	f.StringVar(&from, "packet", "", "private transfer file instead of -state")
	f.StringVar(&in.PacketDigest, "packet-sha256", "", "independent digest printed by the exporting operator")
	f.StringVar(&in.Actions.SHA, "sha", "", "exact candidate commit")
	f.Int64Var(&in.Actions.Run, "run", 0, "public GitHub Actions run ID")
	f.IntVar(&in.Actions.Attempt, "attempt", 0, "exact Actions attempt")
	f.Usage = func() {
		f.SetOutput(out)
		_, _ = io.WriteString(out, "Import a completed PILOT-42 or CAT-18 observation. This command cannot run a worker or approve a revision.\n")
		f.PrintDefaults()
	}
	if e := f.Parse(args); e != nil {
		return e
	}
	if *destination {
		t, e := readDestination(os.Stdin, f)
		if e != nil {
			return e
		}
		in.PilotTarget = t
	}
	ci := in.Actions != (portable.Actions{})
	if f.NArg() != 0 || in.Pin() == "" || !domain.Digest(in.Request) || !domain.Digest(in.Manifest) ||
		(in.State == "") == (from == "") || in.State != "" && (!privateDir(in.State) || in.PacketDigest != "") ||
		from != "" && (!domain.Digest(in.PacketDigest) || !ci) ||
		ci && (!domain.SHA(in.Actions.SHA) || in.Actions.Run < 1 || in.Actions.Attempt < 1) {
		return domain.ErrInvalid
	}
	controller := ""
	if catalog != "" || inventory != "" {
		if !ci || !domain.Digest(inventory) || from != "" || to != "" || !privateDir(catalog) || catalog == in.State || root == catalog || root == in.State {
			return domain.ErrInvalid
		}
		controller = portable.ControllerRevision()
		if !domain.SHA(controller) {
			return domain.ErrDenied
		}
	}
	stage, e := delivery.read(f, catalog, in.Actions.Run)
	if e != nil {
		return e
	}
	in.Ticket = minka.PortableTicket()
	if domain.Hash(in.Ticket) != portable.TicketHash {
		return domain.ErrInvalid
	}
	if to != "" {
		if root != "" || in.State == "" || ci || !filepath.IsAbs(to) || filepath.Clean(to) != to {
			return domain.ErrInvalid
		}
		if rel, e := filepath.Rel(in.State, to); e != nil || filepath.IsLocal(rel) {
			return domain.ErrDenied
		}
		x := portable.Run{State: in.State, Ticket: in.Ticket}
		data, e := x.Export(in.Request, in.Manifest, in.Pin())
		if e != nil {
			return e
		}
		if e = save(to, data); e != nil {
			return e
		}
		return json.NewEncoder(out).Encode(map[string]any{"ticket": "PILOT-42", "packet_sha256": domain.Hash(data), "status": "exported", "ci": "unverified"})
	}
	if !privateDir(root) {
		return domain.ErrDenied
	}
	if st, e := os.Lstat(filepath.Join(root, "console.sqlite")); e != nil || !st.Mode().IsRegular() {
		return domain.ErrDenied
	}
	if from != "" {
		in.Packet, e = readPacket(from)
		if e != nil {
			return e
		}
	}
	db, e := console.Open(ctx, root)
	if e != nil {
		return e
	}
	defer db.Close()
	var receipt map[string]any
	if catalog != "" {
		receipt, e = db.ImportCatalog(ctx, console.CatalogImport{
			PilotTarget: in.PilotTarget, PilotState: in.State, State: catalog, Stage: stage, Request: in.Request,
			Manifest: in.Manifest, Inventory: inventory, ControllerSHA: controller, PilotTicket: in.Ticket, Actions: in.Actions,
		})
	} else {
		receipt, e = db.ImportPilot(ctx, in)
	}
	if e != nil {
		return e
	}
	return json.NewEncoder(out).Encode(receipt)
}
