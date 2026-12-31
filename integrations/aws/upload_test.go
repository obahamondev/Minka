package awstarget

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/ecr"
	_ "github.com/mattn/go-sqlite3"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

const fakeAccount = "000000000000"
const fakeRepo = "minka-test-service"
const fakeURI = fakeAccount + ".dkr.ecr.us-east-1.amazonaws.com/" + fakeRepo
const fakeSource = "0123456789abcdef0123456789abcdef01234567"

func journal(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", path+"?_busy_timeout=3000&_synchronous=FULL&_journal_mode=WAL")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := InitializeDeliveryJournal(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	return db
}

type witness struct {
	who, inspector ed25519.PrivateKey
	live           atomic.Bool
}

func newWitness(t *testing.T, db *sql.DB) (*witness, ReleaseCustodian) {
	t.Helper()
	return witnessFor(t, db, 3)
}
func witnessFor(t *testing.T, db *sql.DB, revision int64) (*witness, ReleaseCustodian) {
	t.Helper()
	principal, k, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	verifier, j, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	a := &witness{who: k, inspector: j}
	a.live.Store(true)
	return a, ReleaseCustodian{DB: db, Account: fakeAccount, Controller: strings.Repeat("c", 40), Reviewer: "reviewer", ReviewerKey: principal, AttestorKey: verifier, Live: func(_ context.Context, q LeaseCheck) error {
		if !a.live.Load() || q.Actor != "reviewer" || q.Revision != revision || q.Fence != 4 || q.Account != fakeAccount || q.SpendHold != domain.Key("held") {
			return domain.ErrDenied
		}
		return nil
	}}
}
func (w *witness) sign(g *DeliveryConsent, purpose string) {
	g.Review.Decision = g.Review.Subject()
	g.HumanSignature = ed25519.Sign(w.who, []byte(g.subject(purpose)))
	g.AttestorSignature = ed25519.Sign(w.inspector, []byte(g.attestation(purpose)))
}
func (w *witness) approve(i WriteIntent, a release.Artifact, service, scan, purpose string) DeliveryConsent {
	r := *testFence(i)
	r.Consume = nil
	*r.CostMicros = 1000
	*r.LimitMicros = 2000
	r.Scan = scan
	env := "minka-test-" + map[string]string{publishBundle: "publish", rollForward: "deploy"}[purpose]
	roleName := env
	if purpose == publishBundle {
		roleName = "minka-test-ecr-publisher"
	}
	id := Attestation{
		Profile: "minka.aws.protected-test.v1", RepositoryID: 1515739487, RunID: 42, Principal: fakePrincipal(roleName), Issuer: "https://token.actions.githubusercontent.com", Audience: "sts.amazonaws.com", Repository: "obahamondev/Minka", Ref: "refs/heads/codex/readiness-review",
		Controller: strings.Repeat("c", 40), Environment: env, Role: "arn:aws:iam::" + fakeAccount + ":role/" + roleName,
		Ticket: r.Ticket, Revision: 3, Design: r.Design, Session: domain.Key("test-session"), SpendHold: domain.Key("held"), Watchdog: r.Watchdog, Fence: 4,
		Artifact: i.Artifact, Target: i.Destination, Service: service, SBOM: a.SBOM, Scan: r.Scan,
		CheckedAt: r.ApprovedAt - 1, TicketExpires: r.ApprovedAt + 160, SessionExpires: r.ApprovedAt + 899,
	}
	g := DeliveryConsent{Review: r, Identity: id}
	w.sign(&g, purpose)
	return g
}

const principalID = "AROA00000000000000000:minka"

func principalARN(role string) string {
	return "arn:aws:sts::" + fakeAccount + ":assumed-role/" + role + "/minka"
}
func fakePrincipal(role string) string {
	return domain.Key("minka.sts.principal.v1", fakeAccount, principalARN(role), principalID)
}
func mockCaller(role string) *http.Response {
	return resp(fmt.Sprintf(`<GetCallerIdentityResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><GetCallerIdentityResult><Arn>%s</Arn><UserId>%s</UserId><Account>%s</Account></GetCallerIdentityResult></GetCallerIdentityResponse>`, principalARN(role), principalID, fakeAccount))
}

type memoryRegistry struct {
	mu       sync.Mutex
	t        *testing.T
	material *serviceBytes
	blobs    map[string][]byte
	attempts []string
	current  []byte
	id, tag  string
	fail     string
	revoked  func()
}

func (m *memoryRegistry) send(r *http.Request) (*http.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r.URL.Host == "sts.us-east-1.amazonaws.com" {
		role := "minka-test-ecr-publisher"
		if m.fail == "broad-role" {
			role = "AccountFullAccessRole"
		}
		return mockCaller(role), nil
	}
	act := r.Header.Get("X-Amz-Target")
	act = act[strings.LastIndex(act, ".")+1:]
	var in struct {
		RegistryId, RepositoryName, ImageManifest, ImageDigest, ImageTag, ImageManifestMediaType, UploadId string
		ImageIds                                                                                           []struct{ ImageDigest, ImageTag string }
		LayerDigests, RepositoryNames                                                                      []string
		LayerPartBlob                                                                                      []byte
		PartFirstByte, PartLastByte                                                                        int64
	}
	if r.URL.Host != "api.ecr.us-east-1.amazonaws.com" || json.NewDecoder(r.Body).Decode(&in) != nil || in.RegistryId != fakeAccount ||
		(in.RepositoryName != fakeRepo && !(act == "DescribeRepositories" && len(in.RepositoryNames) == 1 && in.RepositoryNames[0] == fakeRepo)) {
		m.t.Errorf("invalid SDK scope for %s, %s", act, r.URL.Host)
		return nil, domain.ErrDenied
	}
	digest := m.material.facts.Manifest
	switch act {
	case "DescribeRepositories":
		return resp(fmt.Sprintf(`{"repositories":[{"registryId":%q,"repositoryName":%q,"repositoryUri":%q,"imageTagMutability":"IMMUTABLE"}]}`, fakeAccount, fakeRepo, fakeURI)), nil
	case "DescribeImages":
		if m.tag == "" {
			x := resp(`{"__type":"ImageNotFoundException","message":"no such operation"}`)
			x.StatusCode = 400
			return x, nil
		}
		if len(in.ImageIds) != 1 || in.ImageIds[0].ImageTag != m.tag {
			return nil, domain.ErrStale
		}
		return resp(fmt.Sprintf(`{"imageDetails":[{"registryId":%q,"repositoryName":%q,"imageDigest":%q,"imageTags":[%q],"imageStatus":"ACTIVE","imageManifestMediaType":%q,"artifactMediaType":%q}]}`, fakeAccount, fakeRepo, digest, m.tag, ociManifest, ociConfig)), nil
	case "BatchGetImage":
		if len(in.ImageIds) != 1 || in.ImageIds[0].ImageDigest != digest {
			return nil, domain.ErrStale
		}
		manifest := string(m.material.manifest)
		if m.fail == "changed" {
			manifest += " "
		}
		return resp(fmt.Sprintf(`{"images":[{"registryId":%q,"repositoryName":%q,"imageId":{"imageDigest":%q},"imageManifest":%q,"imageManifestMediaType":%q}]}`, fakeAccount, fakeRepo, digest, manifest, ociManifest)), nil
	case "BatchCheckLayerAvailability":
		if len(in.LayerDigests) != 1 || m.fail == "indeterminate" {
			return nil, domain.ErrUnknown
		}
		d := in.LayerDigests[0]
		state := "UNAVAILABLE"
		if _, ok := m.blobs[d]; ok {
			state = "AVAILABLE"
		}
		return resp(fmt.Sprintf(`{"layers":[{"layerDigest":%q,"layerAvailability":%q,"layerSize":%d}]}`, d, state, len(m.blobs[d]))), nil
	}
	m.attempts = append(m.attempts, act)
	switch act {
	case "InitiateLayerUpload":
		m.current = nil
		m.id = fmt.Sprintf("aaaaaaaa-bbbb-cccc-dddd-%012d", len(m.attempts))
		if m.revoked != nil {
			m.revoked()
		}
		return resp(fmt.Sprintf(`{"uploadId":%q,"partSize":5242880}`, m.id)), nil
	case "UploadLayerPart":
		if in.UploadId != m.id || in.PartFirstByte != int64(len(m.current)) || in.PartLastByte != in.PartFirstByte+int64(len(in.LayerPartBlob))-1 {
			m.t.Error("bad byte range")
			return nil, domain.ErrInvalid
		}
		m.current = append(m.current, in.LayerPartBlob...)
		if m.fail == "part" {
			return nil, domain.ErrUnknown
		}
		return resp(fmt.Sprintf(`{"registryId":%q,"repositoryName":%q,"uploadId":%q,"lastByteReceived":%d}`, fakeAccount, fakeRepo, m.id, in.PartLastByte)), nil
	case "CompleteLayerUpload":
		d := domain.Hash(m.current)
		if len(in.LayerDigests) != 1 || d != in.LayerDigests[0] || in.UploadId != m.id {
			return nil, domain.ErrStale
		}
		m.blobs[d] = m.current
		if m.fail == "lost" {
			return nil, domain.ErrUnknown
		}
		return resp(fmt.Sprintf(`{"registryId":%q,"repositoryName":%q,"uploadId":%q,"layerDigest":%q}`, fakeAccount, fakeRepo, m.id, d)), nil
	case "PutImage":
		if in.ImageDigest != digest || in.ImageManifest != string(m.material.manifest) || in.ImageManifestMediaType != ociManifest ||
			!bytes.Equal(m.blobs[m.material.facts.Layer], m.material.blobs[1]) || !bytes.Equal(m.blobs[m.material.facts.Config], m.material.blobs[0]) ||
			!strings.HasPrefix(in.ImageTag, "minka-") || m.tag != "" {
			m.t.Error("wrong or duplicate publication")
			return nil, domain.ErrStale
		}
		m.tag = in.ImageTag
		if m.fail == "lost" {
			return nil, domain.ErrUnknown
		}
		return resp("{}"), nil
	}
	m.t.Error("unexpected call", act)
	return nil, domain.ErrDenied
}

type example struct {
	publisher ServicePublication
	mr        *memoryRegistry
	w         *witness
	raw, sbom []byte
	path      string
}

func makePublish(t *testing.T, padding int) *example {
	t.Helper()
	return publishBytes(t, sampleArchive(t, fakeSource, "http-service", padding), 3)
}
func publishBytes(t *testing.T, raw []byte, revision int64) *example {
	t.Helper()
	path := filepath.Join(t.TempDir(), "authority.sqlite")
	w, c := witnessFor(t, journal(t, path), revision)
	b, err := openService(raw, domain.Hash(raw))
	if err != nil {
		t.Fatal(err)
	}
	f := b.facts
	m := &memoryRegistry{t: t, material: b, blobs: map[string][]byte{}}
	sbom := []byte(`{"bomFormat":"CycloneDX","specVersion":"1.6","metadata":{"component":{"type":"container"}},"components":[{"name":"stdlib","type":"library","version":"1.26.12"}]}`)
	now := time.Now().Unix()
	a := release.Artifact{Type: "oci", Source: f.Candidate, BuildRun: "test-proof", Digest: f.Manifest, RegistryRef: fakeURI + "@" + f.Manifest, BuildProfile: domain.Key("reviewed"),
		Provenance: domain.Key("builder", f), SBOM: domain.Hash(sbom), Scan: "passed", Checks: []release.Check{
			{ID: "build", Status: "passed", At: now - 10, Source: f.Candidate, Proof: domain.Key("compile", f.Candidate)},
			{ID: "qa", Status: "passed", At: now - 9, Source: f.Candidate, Proof: domain.Key("qa", f.Candidate)}}}
	r := Registry{Client: ecr.NewFromConfig(config(m.send)), Account: fakeAccount, Repository: fakeRepo, URI: fakeURI, Operation: domain.Key("submit", f), FinalSHA: f.Candidate, BuildProfile: a.BuildProfile, Required: []string{"build", "qa"}, Expected: a, Manifest: b.manifest}
	report := []byte(fmt.Sprintf(`{"SchemaVersion":2,"ArtifactType":"container_image","Metadata":{"ImageID":%q},"Results":[{"Target":"service","Type":"gobinary","Packages":[{"Name":"stdlib","Version":"1.26.12"}]}]}`, f.Config))
	metadata := dataJSON(t, map[string]any{"Version": 2, "UpdatedAt": time.Unix(now-600, 0).UTC(), "NextUpdate": time.Unix(now+3600, 0).UTC()})
	// Synthetic statement matching the reviewed platform pins. No scanner is run here.
	s := ScanFacts{Target: f.Manifest, Archive: f.Archive, Executable: f.Executable, SBOM: a.SBOM, Scanner: trivyBinaryID, ScannerArchive: trivyArchiveID, Database: domain.Key("db"), CorroboratedDB: domain.Key("db"), DatabaseMetadata: domain.Hash(metadata),
		Report: domain.Hash(report), Smoke: SmokeContract{f.Path, domain.Hash([]byte("{\"status\":\"ready\"}\n")), f.Tests}, Tests: f.Tests, Scanned: now - 5, Expires: now + 120, Passed: true}
	g := w.approve(r.intent(), a, domain.Key(f), s.Subject(), publishBundle)
	g.Review.ScanExpires = s.Expires
	w.sign(&g, publishBundle)
	return &example{ServicePublication{r, g, c, s, NewScanEvidence(report, metadata)}, m, w, raw, sbom, path}
}
func (x *example) submit(t *testing.T) (PublicationReceipt, error) {
	t.Helper()
	return x.publisher.Publish(t.Context(), x.raw, x.sbom)
}

func TestScopedBlobPublication(t *testing.T) {
	x := makePublish(t, 5<<20)
	x.mr.fail = "lost"
	r, e := x.submit(t)
	if e != nil || len(x.mr.attempts) != 8 || r.Manifest != x.mr.material.facts.Manifest {
		t.Fatal(e, x.mr.attempts)
	}
	x.publisher.Custodian.DB.Close()
	x.publisher.Custodian.DB = journal(t, x.path)
	replay, err := x.submit(t)
	if err != nil || r != replay || len(x.mr.attempts) != 8 {
		t.Fatal("restart", err)
	}
	x.mr.fail = "changed"
	if _, e = x.submit(t); e == nil || len(x.mr.attempts) != 8 {
		t.Fatal("drift")
	}
	t.Log("config + two-part layer + manifest, 8 SDK writes under one signed publication, both completion and registration acknowledgements lost, 0 replay writes")
}

func TestPublicationStopsOnUncertainty(t *testing.T) {
	for name, count := range map[string]int{"part": 2, "indeterminate": 0, "revoked": 1} {
		t.Run(name, func(t *testing.T) {
			x := makePublish(t, 0)
			x.mr.fail = name
			if name == "revoked" {
				x.mr.revoked = func() { x.w.live.Store(false) }
			}
			if _, err := x.submit(t); err == nil || len(x.mr.attempts) != count {
				t.Fatal("continued", err, x.mr.attempts)
			}
			x.publisher.Custodian.DB.Close()
			x.publisher.Custodian.DB = journal(t, x.path)
			if _, err := x.submit(t); err == nil || len(x.mr.attempts) != count {
				t.Fatal("blind retry", err)
			}
		})
	}
}

func TestPublicationDeniedBeforeWrite(t *testing.T) {
	for name, change := range map[string]func(*example){
		"expired-ticket":   func(x *example) { x.publisher.Grant.Identity.TicketExpires = time.Now().Unix() },
		"self-review":      func(x *example) { x.publisher.Grant.Review.ApprovedBy = x.publisher.Grant.Review.RequestedBy },
		"sts-broad-role":   func(x *example) { x.mr.fail = "broad-role" },
		"changed-role-id":  func(x *example) { x.publisher.Grant.Identity.Principal = domain.Key("changed") },
		"wrong-controller": func(x *example) { x.publisher.Custodian.Controller = strings.Repeat("e", 40) },
		"wrong-account":    func(x *example) { x.publisher.Custodian.Account = "999999999999" },
		"different-actor": func(x *example) {
			x.publisher.Grant.Identity.Role = "arn:aws:iam::000000000000:role/AccountFullAccessRole"
		},
		"local-decision":      func(x *example) { x.publisher.Grant.Identity.Profile = "local-review-v1" },
		"wrong-repository":    func(x *example) { x.publisher.Grant.Identity.RepositoryID++ },
		"wrong-environment":   func(x *example) { x.publisher.Grant.Identity.Environment = "production" },
		"wrong-branch":        func(x *example) { x.publisher.Grant.Identity.Ref = "refs/heads/main" },
		"unsigned":            func(x *example) { x.publisher.Custodian.AttestorKey = x.publisher.Custodian.ReviewerKey },
		"stale-fence":         func(x *example) { x.publisher.Grant.Identity.Fence-- },
		"no-custody":          func(x *example) { x.publisher.Custodian.Live = nil },
		"missing-db":          func(x *example) { x.publisher.Custodian.DB = nil },
		"invalid-qa":          func(x *example) { x.publisher.Registry.Expected.Checks[1].Source = strings.Repeat("b", 40) },
		"no-cap":              func(x *example) { x.publisher.Grant.Review.LimitMicros = nil },
		"unknown-quote":       func(x *example) { *x.publisher.Grant.Review.CostMicros = 0 },
		"spent":               func(x *example) { *x.publisher.Grant.Review.CostMicros = 2001 },
		"aws-alert-only":      func(x *example) { x.publisher.Grant.Review.Watchdog = "" },
		"archive":             func(x *example) { x.raw[512] ^= 1 },
		"sbom":                func(x *example) { x.sbom = append(x.sbom, ' ') },
		"scan":                func(x *example) { x.publisher.Scan.HighCritical++ },
		"secret-match":        func(x *example) { x.publisher.Scan.Secrets++ },
		"preexisting-unowned": func(x *example) { x.mr.tag = "minka-" + x.publisher.Registry.Operation[7:] },
	} {
		t.Run(name, func(t *testing.T) {
			x := makePublish(t, 0)
			change(x)
			x.w.sign(&x.publisher.Grant, publishBundle)
			if _, e := x.submit(t); e == nil || len(x.mr.attempts) != 0 {
				t.Fatal(name, "accepted")
			}
		})
	}
	for _, field := range []string{"human", "witness"} {
		x := makePublish(t, 0)
		if field == "human" {
			x.publisher.Grant.HumanSignature[0] ^= 1
		} else {
			x.publisher.Grant.AttestorSignature[0] ^= 1
		}
		if _, e := x.submit(t); !errors.Is(e, domain.ErrDenied) || len(x.mr.attempts) != 0 {
			t.Fatal(field, "accepted", e)
		}
	}
}

func TestOneReservation(t *testing.T) {
	x := makePublish(t, 0)
	var wg sync.WaitGroup
	var ok atomic.Int32
	for range 8 {
		wg.Go(func() {
			if _, e := x.submit(t); e == nil {
				ok.Add(1)
			}
		})
	}
	wg.Wait()
	if ok.Load() == 0 || len(x.mr.attempts) != 7 || len(x.mr.blobs) != 2 {
		t.Fatal("duplicate", ok.Load(), x.mr.attempts)
	}
}
