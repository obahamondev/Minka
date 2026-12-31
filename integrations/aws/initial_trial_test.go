package awstarget

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

// Synthetic keys exist only in tests. The OIDC identity, attestor, safety
// officer, operator, independent observer and final retirement are separate.
type rehearsal struct {
	t       *testing.T
	x       *example
	m       mockOIDC
	j       *initialTrial
	s       initialState
	b       release.Binding
	now     int64
	revoked bool
	key     map[string]ed25519.PrivateKey
	actions []string
	nonce   int
}

func setupFirst(t *testing.T, mode string) *rehearsal {
	t.Helper()
	return setupFirstWith(t, mode, makePublish(t, 0))
}
func setupFirstWith(t *testing.T, mode string, x *example) *rehearsal {
	t.Helper()
	m := trialIssuerFor(t)
	a := &rehearsal{t: t, x: x, m: m, now: time.Now().Unix(), key: map[string]ed25519.PrivateKey{}}
	k := initialKeys{oidc: m.key, review: x.publisher.Custodian.ReviewerKey, attestor: x.publisher.Custodian.AttestorKey}
	a.key[string(k.review)] = x.w.who
	for _, val := range []*ed25519.PublicKey{&k.observer, &k.safety, &k.retirement, &k.registryExpiry} {
		pk, sk, e := ed25519.GenerateKey(nil)
		if e != nil {
			t.Fatal(e)
		}
		*val = pk
		a.key[string(pk)] = sk
	}
	pub := &x.publisher
	g := &pub.Grant
	g.Review.QuoteExpires = g.Review.ApprovedAt + 3600
	g.Review.StopBy = g.Review.ApprovedAt + 900
	*g.Review.CostMicros = 140000
	*g.Review.LimitMicros = 250000
	x.w.sign(g, publishBundle)
	var workload *release.Binding
	if mode == firstECS {
		d := release.Destination{Account: trialAccount, Region: initialRegion, Slot: "minka-test", Resource: "arn:aws:ecs:us-east-1:000000000000:service/minka-test/minka-test-service", Container: "service", ProbeURL: "https://observer.invalid/health"}
		profile := release.Profile{Target: "ecs-fargate", Project: "minka-test", Version: "v1", Environment: "staging", Registry: fakeURI, Policy: domain.Key("policy"), DestinationHash: domain.Key(d), BuildProfile: pub.Registry.BuildProfile, ObservationSeconds: 1, EvidenceAgeSeconds: 120, Required: pub.Registry.Required, CostMicros: g.Review.CostMicros, CapMicros: g.Review.LimitMicros}
		plan, err := release.NewPlan(pub.Registry.Expected, profile, pub.Registry.FinalSHA)
		if err != nil {
			t.Fatal(err)
		}
		a.b = release.Binding{Destination: d, Plan: plan, Revision: ecsPrefix(d) + "task-definition/minka-review-service:1"}
		workload = &a.b
	}
	p, err := prepareInitial(mode, *pub, x.raw, x.sbom, workload, k)
	if err != nil {
		t.Fatal("plan", err)
	}
	a.j, err = openInitial(t.Context(), pub.Custodian.DB, p, k, func(_ context.Context, got initialPlan) error {
		if a.revoked || got != p {
			return domain.ErrDenied
		}
		return nil
	})
	if err != nil {
		t.Fatal("init", err)
	}
	a.j.now = func() int64 { return a.now }
	a.s, err = a.j.replay(t.Context(), a.j.db, p.subject())
	if err != nil {
		t.Fatal("replay", err)
	}
	return a
}
func (a *rehearsal) sign(r initialRequest) initialEvent {
	sig := ed25519.Sign(a.key[string(a.j.principal(r))], []byte(r.subject()))
	return initialEvent{r, sig, ed25519.Sign(a.x.w.inspector, []byte(domain.Key("minka.first.attest.v1", r.subject(), sig)))}
}

func (a *rehearsal) message(verb string, e firstEvidence) ([]byte, initialEvent) {
	a.t.Helper()
	a.nonce++
	p := a.j.p
	raw := a.m.token(a.t, firstRole(a.s.Next, verb), fmt.Sprintf("claim-%d", a.nonce), a.now, map[string]any{"sha": p.Controller, "workflow_sha": p.Controller, "run_id": strconv.FormatInt(p.Run, 10)})
	r, err := a.j.request(a.s, verb, raw, e, a.sts(firstRole(a.s.Next, verb)))
	if err != nil {
		a.t.Fatal(err)
	}
	return raw, a.sign(r)
}
func (a *rehearsal) step(verb string, e firstEvidence) {
	a.t.Helper()
	raw, event := a.message(verb, e)
	s, err := a.j.commit(a.t.Context(), a.s.Tip, raw, event)
	if err != nil {
		a.t.Fatal("step", a.s.Next, verb, err)
	}
	if verb == "reserve" {
		a.actions = append(a.actions, a.s.Next)
	}
	a.s = s
}
func (a *rehearsal) reserve() { a.t.Helper(); a.step("reserve", firstEvidence{}) }

func (a *rehearsal) taskID() string {
	return ecsPrefix(a.b.Destination) + "task/minka-test/" + strings.Repeat("a", 32)
}

// SDK serialization and decoding are real. The transport never opens a socket.
// No mutation is accepted for ECS by this fixture.
func (a *rehearsal) targets(phase, defect string) Targets {
	m := memoryService{t: a.t, next: a.b, onCandidate: true}
	count := 0
	transport := func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "ecs.us-east-1.amazonaws.com" {
			a.t.Fatal("unscoped")
		}
		kind := req.Header.Get("X-Amz-Target")
		kind = kind[strings.LastIndex(kind, ".")+1:]
		if !slices.Contains([]string{"DescribeTaskDefinition", "DescribeServices", "DescribeTasks", "ListTasks"}, kind) {
			a.t.Fatal("mutation", kind)
		}
		r, e := m.send(req)
		if e != nil {
			return nil, e
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		raw := string(b)
		switch kind {
		case "DescribeServices":
			count++
			if defect != "rollback" {
				raw = strings.ReplaceAll(raw, `"rollback":true`, `"rollback":false`)
			}
			if phase == "zero" || phase == "stop" {
				raw = strings.NewReplacer(`"desiredCount":1`, `"desiredCount":0`, `"runningCount":1`, `"runningCount":0`).Replace(raw)
			}
			if defect == "public" {
				raw = strings.ReplaceAll(raw, "DISABLED", "ENABLED")
			}
			if defect == "drift" && count == 2 {
				raw = strings.ReplaceAll(raw, "subnet-11111111111111111", "subnet-22222222222222222")
			}
		case "ListTasks":
			if (phase == "zero" || phase == "stop") && defect != "residual" {
				raw = `{"taskArns":[]}`
			}
		case "DescribeTasks":
			if phase == "stop" {
				raw = strings.ReplaceAll(raw, "RUNNING", "STOPPED")
				raw = strings.Replace(raw, `"group":`, fmt.Sprintf(`"stoppedAt":%d,"group":`, a.now), 1)
			}
			if defect == "digest" {
				raw = strings.ReplaceAll(raw, a.j.p.Service.Manifest, domain.Key("foreign"))
			}
		case "DescribeTaskDefinition":
			if defect == "role" {
				raw = strings.ReplaceAll(raw, "minka-test-execution", "AccountFullAccessRole")
			}
		}
		return resp(raw), nil
	}
	return Targets{ECS: ecs.NewFromConfig(config(transport)), Account: trialAccount, Region: initialRegion}
}
func (a *rehearsal) read() firstEvidence {
	t := a.t
	t.Helper()
	p := a.j.p
	phase := a.s.Next
	x := firstEvidence{Reads: domain.Key("synthetic", a.s.Tip), Prior: a.s.Tip, Resource: p.resource(phase), ReadCount: 2}
	if p.Mode == firstECR && (phase == "registry" || phase == "publish" || phase == "drop-digest") {
		x.RepositoryID = p.registryIdentity(time.Unix(p.From, 0))
	}
	switch phase {
	case "arm":
		x.Observation = "armed-independent"
	case "registry":
		x.Observation = "empty-private-immutable"
	case "publish":
		x.Observation = "sole-verified-digest"
		x.Manifest = p.Service.Manifest
		x.Image = p.Publication
	case "network":
		x.Observation = "private-no-public-route"
	case "zero", "start", "health":
		var err error
		x.Topology, err = p.inspectInitial(t.Context(), a.targets(phase, ""), a.b, phase)
		if err != nil {
			t.Fatal("SDK", phase, err)
		}
		x.Observation = "cold-no-predecessor"
		x.Manifest = p.Service.Manifest
		if phase == "zero" {
			break
		}
		x.Observation = "running"
		x.Desired = 1
		x.Running = 1
		x.Targets = 1
		x.Starts = 1
		x.TaskSet = initialTaskIDs([]string{a.taskID()})
		if phase == "health" {
			x.Observation = "independent-healthy"
			x.Health, err = ObserveRoutes(t.Context(), a.b, p.Publication.Smoke, a.s.Tip, syntheticProbe(func(req *http.Request) (*http.Response, error) { return testRouteAt(req, "", p.Service.Path) }))
			if err != nil {
				t.Fatal(err)
			}
			a.now = x.Health.ObservedAt
		}
	case "stop":
		x.Observation = "drained"
		x.Manifest = p.Service.Manifest
		var err error
		x.Stop, x.TaskSet, err = p.drained(t.Context(), a.targets("stop", ""), a.b, []string{a.taskID()})
		if err != nil {
			t.Fatal("verify stop", err)
		}
		x.Starts = 1
		a.now = x.Stop.Observed
	case "drop-service":
		x.Observation = "service-absent"
	case "drop-network":
		x.Observation = "network-absent"
	case "drop-digest":
		x.Observation = "exact-digest-absent"
		x.Manifest = p.Service.Manifest
	case "drop-registry":
		x.Observation = "empty-registry-absent"
	case "retire":
		x.Observation = "guard-absent"
	case "cost":
		x.Observation = "reconciled"
		x.Settlement = domain.Key("synthetic-settlement", p.subject(), a.s.Tip)
		x.MeasuredMicros = 1
	default:
		t.Fatal(phase)
	}
	return x
}
func (a *rehearsal) advance() {
	a.t.Helper()
	a.reserve()
	if a.s.Next == "publish" {
		r, e := a.upload()
		if e != nil || r != a.j.p.Publication {
			a.t.Fatal("SDK publisher", e)
		}
	}
	a.step("observe", a.read())
}
func (a *rehearsal) until(action string) {
	a.t.Helper()
	for n := 0; n < 16 && a.s.Next != action; n++ {
		a.advance()
	}
	if a.s.Next != action {
		a.t.Fatal("unreachable", action)
	}
}
func (a *rehearsal) resume() {
	a.t.Helper()
	j := a.j
	j.db.Close()
	db := journal(a.t, a.x.path)
	a.x.publisher.Custodian.DB = db
	t := a.t
	reopened, e := openInitial(t.Context(), db, j.p, j.keys, j.live)
	if e != nil {
		t.Fatal(e)
	}
	reopened.now = j.now
	a.j = reopened
	got, e := reopened.replay(t.Context(), db, a.s.Tip)
	if e != nil || got != a.s {
		t.Fatal("restart", e)
	}
	a.s = got
}

func TestFirstUseLedger(t *testing.T) {
	for _, mode := range []string{firstECR, firstECS} {
		t.Run(mode, func(t *testing.T) {
			a := setupFirst(t, mode)
			a.until("publish")
			a.reserve()
			x := a.read()
			raw, event := a.message("observe", x)
			if _, err := a.j.commit(t.Context(), a.s.Tip, raw, event); !errors.Is(err, domain.ErrWait) {
				t.Fatal("unproven upload", err)
			}
			a.x.mr.fail = "lost"
			r, e := a.upload()
			if e != nil || r != x.Image {
				t.Fatal("publish", e)
			}
			attempts := slices.Clone(a.x.mr.attempts)
			a.resume()
			raw, event = a.message("reserve", firstEvidence{})
			if _, e = a.j.commit(t.Context(), a.s.Tip, raw, event); !errors.Is(e, domain.ErrConflict) {
				t.Fatal("replayed", e)
			}
			a.step("observe", x)
			a.until("")
			a.resume()
			want := "arm registry publish drop-digest drop-registry retire cost"
			if mode == firstECS {
				want = "arm registry publish network zero start health stop drop-service drop-network drop-digest drop-registry retire cost"
			}
			if a.s.Result != "rehearsal-clean" || !a.s.Verified || a.s.Failed || a.s.Incident || strings.Join(a.actions, " ") != want || !slices.Equal(attempts, a.x.mr.attempts) {
				t.Fatal("incomplete", a.s.Result, a.actions)
			}
			a.emit("clean-" + mode)
			t.Logf("offline %s: %s; events=%d, SDK ECR calls with synthetic transport=%d, replay writes=0, provider=false, rollback=false", mode, want, a.s.Seq, len(attempts))
		})
	}
}

func (a *rehearsal) upload() (PublicationReceipt, error) {
	s := a.x.publisher
	s.Custodian.Live = a.j.publicationFence(a.s.Tip, s.Custodian.Live)
	return s.Publish(a.t.Context(), a.x.raw, a.x.sbom)
}

// Produce an audit projection of the actual SQLite records, not an input
// fixture. Re-verify the signed chain first. Never export keys, tokens,
// signatures, request payloads, task ARNs, repository contents or log text.
func (a *rehearsal) emit(caseName string) {
	t := a.t
	t.Helper()
	verified, e := a.j.replay(t.Context(), a.j.db, a.s.Tip)
	if e != nil || verified != a.s {
		t.Fatal("unverified history", e)
	}
	p := a.j.p
	rows, e := a.j.db.QueryContext(t.Context(), "SELECT seq,tip,payload FROM minka_first_event_v1 WHERE plan=? ORDER BY seq", p.subject())
	if e != nil {
		t.Fatal(e)
	}
	defer rows.Close()
	chain := []map[string]any{}
	for rows.Next() {
		var n int
		var tip string
		var body []byte
		var ev initialEvent
		if rows.Scan(&n, &tip, &body) != nil || domain.Strict(body, &ev) != nil || tip != ev.digest() || n != len(chain)+1 ||
			bytes.Contains(body, []byte("eyJhbGciOiJSUzI1NiI")) || bytes.Contains(body, []byte("WebIdentityToken")) || bytes.Contains(body, []byte(principalID)) {
			t.Fatal("unexpected journal payload")
		}
		r := ev.Request
		chain = append(chain, map[string]any{"seq": n, "id": tip, "previous": r.Previous, "action": r.Action, "verb": r.Verb, "observation": r.Evidence.Observation, "offset_seconds": r.At - p.From})
	}
	if rows.Err() != nil || len(chain) != verified.Seq {
		t.Fatal("partial journal")
	}
	out, err := json.Marshal(map[string]any{
		"schema": "minka.first.offline.projection.v1", "case": caseName, "mode": p.Mode, "scope": "SYNTHETIC_ISSUER_AND_PROVIDER",
		"provider_calls": 0, "provisioned": false, "deployed": false, "rollback": false, "billed_usd": nil, "authorized_usd": 0,
		"synthetic_candidate": p.Service.Candidate, "synthetic_digest": p.Service.Manifest, "plan": p.subject(), "events": chain, "last": verified.Tip,
		"sdk_upload_writes_in_memory": len(a.x.mr.attempts), "result": verified.Result, "pending": verified.Pending, "next": verified.Next,
		"service_stop_observed": verified.Stopped, "incident": verified.Incident, "chain_checked_locally": true})
	if err != nil {
		t.Fatal(err)
	}
	t.Log("FIRST_USE_TRACE " + string(out))
}
