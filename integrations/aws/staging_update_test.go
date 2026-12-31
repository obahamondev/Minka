package awstarget

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

// Use the real SDK codecs on in-memory responses, never an HTTP listener,
// an AWS credential chain, a cloud task or generated code.
type memoryService struct {
	t                                                                                                *testing.T
	next, old                                                                                        release.Binding
	onCandidate, missing, degraded, initializing, loseReply, noTransition, monitorGap, foreignCaller bool
	updates, smokes                                                                                  int
}

func (m *memoryService) active() release.Binding {
	if m.onCandidate {
		return m.next
	}
	return m.old
}
func (m *memoryService) send(req *http.Request) (*http.Response, error) {
	if req.URL.Host == "sts.us-east-1.amazonaws.com" {
		if m.foreignCaller {
			return mockCaller("minka-test-ecr-publisher"), nil
		}
		return mockCaller("minka-test-deploy"), nil
	}
	a := req.Header.Get("X-Amz-Target")
	act := a[strings.LastIndex(a, ".")+1:]
	active := m.active()
	var q struct{ TaskDefinition, Service, Cluster string }
	if req.URL.Host != "ecs.us-east-1.amazonaws.com" || json.NewDecoder(req.Body).Decode(&q) != nil {
		m.t.Error("off-target ECS")
		return nil, domain.ErrDenied
	}
	id := ecsPrefix(m.next.Destination) + "task/minka-test/" + strings.Repeat("a", 32)
	adjust := strings.NewReplacer("cluster/test", "cluster/minka-test", "service:sample", "service:minka-test-service",
		"role/minka-review", "role/minka-test-execution", `"api"`, `"service"`, "targetgroup/minka-test/", "targetgroup/minka-test-service/")
	switch act {
	case "DescribeTaskDefinition":
		b := m.old
		if q.TaskDefinition == m.next.Revision {
			b = m.next
		}
		if q.TaskDefinition != b.Revision {
			return nil, domain.ErrStale
		}
		return resp(adjust.Replace(fmt.Sprintf(taskResponse, b.Revision, b.Plan.Artifact.RegistryRef))), nil
	case "DescribeServices":
		if m.missing {
			return resp(fmt.Sprintf(`{"failures":[{"arn":%q,"reason":"MISSING"}]}`, active.Destination.Resource)), nil
		}
		raw := adjust.Replace(fmt.Sprintf(primaryResponse, active.Destination.Resource, active.Revision, active.Revision))
		if m.initializing {
			raw = strings.ReplaceAll(raw, "COMPLETED", "IN_PROGRESS")
		}
		return resp(raw), nil
	case "ListTasks":
		return resp(fmt.Sprintf(`{"taskArns":[%q]}`, id)), nil
	case "DescribeTasks":
		return resp(adjust.Replace(fmt.Sprintf(runningResponse, id, active.Revision, id, active.Plan.Artifact.RegistryRef, active.Plan.Artifact.Digest))), nil
	case "UpdateService":
		if q.Service != m.next.Destination.Resource || q.Cluster != m.next.Destination.Slot || q.TaskDefinition != m.next.Revision || m.updates != 0 {
			m.t.Error("unexpected activation")
			return nil, domain.ErrDenied
		}
		m.updates++
		if !m.noTransition {
			m.onCandidate = true
		}
		if m.loseReply {
			return nil, domain.ErrUnknown
		}
		return resp("{}"), nil
	}
	m.t.Error("unexpected operation", act)
	return nil, domain.ErrDenied
}

func (m *memoryService) probe(q *http.Request) (*http.Response, error) {
	b := m.active()
	if q.URL.String() != b.Destination.ProbeURL || q.Method != "GET" || q.Header.Get("Cache-Control") != "no-store, no-cache" {
		m.t.Error("off-target probe")
		return nil, domain.ErrDenied
	}
	m.smokes++
	return resp(fmt.Sprintf(`{"Source":%q,"Digest":%q,"Ready":true,"Healthy":true,"Smoke":%t}`, b.Plan.Artifact.Source, b.Plan.Artifact.Digest, !m.degraded)), nil
}
func (m *memoryService) monitor(_ context.Context, b release.Binding, r release.Receipt) (release.Observation, error) {
	now := time.Now().Unix()
	if m.monitorGap || now <= r.At {
		return release.Observation{}, domain.ErrWait
	}
	if b.Key() != m.active().Key() {
		return release.Observation{}, domain.ErrStale
	}
	return release.Observation{Subject: domain.Key(r), Proof: domain.Key("independent-minimum", r), Start: now - 1, End: now, Healthy: !m.degraded}, nil
}

func sampleStaging(t *testing.T) (*example, *memoryService, StagingUpdate, DeliveryConsent) {
	t.Helper()
	return sampleStagingWith(t, makePublish(t, 0))
}
func sampleStagingWith(t *testing.T, x *example) (*example, *memoryService, StagingUpdate, DeliveryConsent) {
	t.Helper()
	receipt, e := x.submit(t)
	if e != nil {
		t.Fatal(e)
	}
	pub := x.publisher
	d := release.Destination{Account: fakeAccount, Region: "us-east-1", Slot: "minka-test", Resource: "arn:aws:ecs:us-east-1:000000000000:service/minka-test/minka-test-service",
		Container: "service", ProbeURL: "https://observer.invalid/health"}
	p := release.Profile{Target: "ecs-fargate", Project: "minka-test", Version: "v1", Environment: "staging",
		Registry: fakeURI, Policy: domain.Key("policy"), DestinationHash: domain.Key(d), BuildProfile: pub.Registry.BuildProfile,
		ObservationSeconds: 1, EvidenceAgeSeconds: 130, Required: pub.Registry.Required, PermitRollback: true, SchemaCompatible: true,
		CostMicros: pub.Grant.Review.CostMicros, CapMicros: pub.Grant.Review.LimitMicros}
	bind := func(a release.Artifact, n string) release.Binding {
		plan, err := release.NewPlan(a, p, a.Source)
		if err != nil {
			t.Fatal(err)
		}
		return release.Binding{Destination: d, Plan: plan, Revision: ecsPrefix(d) + "task-definition/minka-review-service:" + n}
	}
	next := bind(pub.Registry.Expected, "2")
	raw := sampleArchive(t, strings.Repeat("b", 40), "http-service", 256)
	prev, err := openService(raw, domain.Hash(raw))
	if err != nil {
		t.Fatal(err)
	}
	old := pub.Registry
	old.Expected.Checks = append([]release.Check{}, old.Expected.Checks...)
	for i := range old.Expected.Checks {
		old.Expected.Checks[i].Source = prev.facts.Candidate
		old.Expected.Checks[i].Proof = domain.Key("earlier", i)
	}
	old.Operation = domain.Key("prior-op")
	old.Expected.RegistryRef = fakeURI + "@" + prev.facts.Manifest
	old.Expected.Source = prev.facts.Candidate
	old.Expected.Digest = prev.facts.Manifest
	old.FinalSHA = prev.facts.Candidate
	old.Manifest = prev.manifest
	priorMR := &memoryRegistry{t: t, material: prev, tag: "minka-" + old.Operation[7:]}
	old.Client = ecr.NewFromConfig(config(priorMR.send))
	previous := bind(old.Expected, "1")
	m := &memoryService{t: t, next: next, old: previous}
	stage := StagingUpdate{Service: next, Previous: previous, ECS: ecs.NewFromConfig(config(m.send)), Registry: pub.Registry, PreviousRegistry: old,
		Custodian: pub.Custodian, Published: receipt, Probe: syntheticProbe(m.probe), Monitor: m.monitor}
	observer, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	stage.PreviousSmoke = receipt.Smoke
	stage.PreviousSmoke.Path = prev.facts.Path
	stage.PreviousSmoke.Tests = prev.facts.Tests
	stage.Independent = IndependentProbe{Key: observer, Read: func(ctx context.Context, key, challenge string) (ProbeReport, []byte, error) {
		active := m.active()
		if active.Key() != key {
			return ProbeReport{}, nil, domain.ErrStale
		}
		route := receipt.Smoke
		if active.Key() == previous.Key() {
			route = stage.PreviousSmoke
		}
		r, e := ObserveRoutes(ctx, active, route, challenge, syntheticProbe(func(req *http.Request) (*http.Response, error) { return testRouteAt(req, "", route.Path) }))
		if e != nil {
			return ProbeReport{}, nil, e
		}
		sig := ed25519.Sign(signer, []byte(r.Subject()))
		return r, sig, nil
	}}
	broker := stage.observer(true)
	r, e := broker.Inspect(t.Context(), previous.Key())
	if e != nil {
		t.Fatal("previous inspection", e)
	}
	r.At = time.Now().Unix() - 4
	stage.KnownGood, e = broker.Verify(t.Context(), r)
	if e != nil || !stage.KnownGood.Valid(previous.Plan) {
		t.Fatal("previous health", e)
	}
	i, service, e := stage.Plan(t.Context(), domain.Key("switch", receipt))
	if e != nil {
		t.Fatal("plan", e)
	}
	g := x.w.approve(i, pub.Registry.Expected, service, pub.Scan.Subject(), rollForward)
	g.Review.ScanExpires = pub.Grant.Review.ScanExpires
	g.Review.QuoteExpires = pub.Grant.Review.QuoteExpires
	g.Review.StopBy = pub.Grant.Review.StopBy
	g.Identity.TicketExpires = pub.Grant.Identity.TicketExpires
	g.Identity.Controller = pub.Grant.Identity.Controller
	g.Identity.Revision = pub.Grant.Identity.Revision
	g.Identity.Design = pub.Grant.Identity.Design
	g.Review.Design = pub.Grant.Review.Design
	g.Review.CheckDigest = pub.Grant.Review.CheckDigest
	g.Review.Template = pub.Grant.Review.Template
	x.w.sign(&g, rollForward)
	return x, m, stage, g
}

func observed(t *testing.T, s StagingUpdate, g DeliveryConsent, state string) RolloutObservation {
	t.Helper()
	for attempt := 0; attempt < 2; attempt++ {
		r, e := s.Observe(t.Context(), g)
		if e == nil && r.State == state && domain.Digest(r.Proof) {
			return r
		}
		if !errors.Is(e, domain.ErrWait) {
			t.Fatal("readback", r, e)
		}
		if attempt == 0 {
			time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second)) + 5*time.Millisecond)
		}
	}
	t.Fatal("missing proof", state)
	return RolloutObservation{}
}

func TestProtectedServicePath(t *testing.T) {
	x, m, s, g := sampleStaging(t)
	if err := s.Begin(t.Context(), x.publisher.Grant); err == nil || m.updates != 0 {
		t.Fatal("publisher changed service")
	}
	m.loseReply = true
	if err := s.Begin(t.Context(), g); !errors.Is(err, domain.ErrUnknown) || m.updates != 1 {
		t.Fatal("ambiguous update", err)
	}
	s.Custodian.DB.Close()
	s.Custodian.DB = journal(t, x.path)
	m.initializing = true
	if _, err := s.Observe(t.Context(), g); !errors.Is(err, domain.ErrUnknown) {
		t.Fatal("accepted in-progress deployment", err)
	}
	m.initializing = false
	m.monitorGap = true
	if _, err := s.Observe(t.Context(), g); !errors.Is(err, domain.ErrWait) {
		t.Fatal("accepted monitoring gap", err)
	}
	m.monitorGap = false
	r := observed(t, s, g, "staging_verified")
	if r.Digest != s.Service.Plan.Artifact.Digest {
		t.Fatal("wrong service")
	}
	if err := s.Begin(t.Context(), g); err == nil || m.updates != 1 {
		t.Fatal("duplicate update")
	}
	again := observed(t, s, g, "staging_verified")
	if again != r {
		t.Fatal("duplicated evidence")
	}
	recordSyntheticPath(t, s, g, r, m.updates)
	t.Log("synthetic provider: 2 independent approvals, 1 UpdateService despite lost response and DB restart, primary + task + ECR + probe + monitor agree")
}

func TestRestorationNeedsObservedFailure(t *testing.T) {
	_, m, s, g := sampleStaging(t)
	if e := s.Begin(t.Context(), g); e != nil {
		t.Fatal(e)
	}
	m.onCandidate = false
	if r, e := s.Observe(t.Context(), g); r.State != "reconcile" || !errors.Is(e, domain.ErrWait) {
		t.Fatal("unchanged previous is not rollback", r, e)
	}
	m.onCandidate = true
	m.degraded = true
	if r, e := s.Observe(t.Context(), g); r.State != "await_native_recovery" || !errors.Is(e, domain.ErrWait) {
		t.Fatal(r, e)
	}
	m.onCandidate = false
	m.degraded = false // synthetic ECS circuit breaker
	r := observed(t, s, g, "previous_service_restored")
	if r.Digest != s.Previous.Plan.Artifact.Digest || m.updates != 1 {
		t.Fatal("bad recovery")
	}
	recordSyntheticPath(t, s, g, r, m.updates)
	t.Log("synthetic predecessor confirmed only after failure and new independent smoke + monitor, no second UpdateService")
}

func TestNoImplicitStaging(t *testing.T) {
	for _, reason := range []string{"no-previous", "in-flight", "invalid-monitor", "stale-release", "unknown-cost", "no-guard", "different-publisher", "wrong-ticket", "different-controller", "different-target", "wrong-digest", "bad-previous", "incorrect-sts"} {
		t.Run(reason, func(t *testing.T) {
			x, m, s, g := sampleStaging(t)
			switch reason {
			case "no-previous":
				m.missing = true
			case "in-flight":
				m.initializing = true
			case "invalid-monitor":
				m.monitorGap = true
			case "stale-release":
				g.Review.Expires = time.Now().Unix()
			case "unknown-cost":
				s.Service.Plan.Profile.CostMicros = nil
			case "no-guard":
				g.Review.Watchdog = ""
			case "different-publisher":
				s.Published.Subject = domain.Key("another")
			case "wrong-ticket":
				g.Identity.Revision++
			case "different-controller":
				g.Identity.Controller = strings.Repeat("8", 40)
			case "different-target":
				s.Service.Destination.Account = "999999999999"
			case "wrong-digest":
				s.Registry.Expected.Digest = domain.Key("other")
			case "bad-previous":
				s.KnownGood.Healthy = false
			case "incorrect-sts":
				m.foreignCaller = true
			}
			x.w.sign(&g, rollForward)
			e := s.Begin(t.Context(), g)
			if e == nil || m.updates != 0 {
				t.Fatal("unsafe update", reason)
			}
			if reason == "no-previous" && !errors.Is(e, ErrNoPredecessor) {
				t.Fatal(e)
			}
		})
	}
}

func TestLostResponseLeavesPreviousUnconfirmed(t *testing.T) {
	_, m, s, g := sampleStaging(t)
	m.noTransition = true
	m.loseReply = true
	if e := s.Begin(t.Context(), g); !errors.Is(e, domain.ErrUnknown) {
		t.Fatal(e)
	}
	if e := s.Begin(t.Context(), g); !errors.Is(e, domain.ErrConflict) || m.updates != 1 {
		t.Fatal("duplicate submission", e)
	}
	if o, e := s.Observe(t.Context(), g); o.State != "reconcile" || !errors.Is(e, domain.ErrWait) {
		t.Fatal("false success", e)
	}
	m.missing = true
	if r, e := s.Observe(t.Context(), g); r.State != "stop_and_verify_cleanup" || !errors.Is(e, ErrNoPredecessor) {
		t.Fatal("false rollback", r, e)
	}
}

// A recorder exercises the HTTP contract in memory without starting a listener.
func testRoute(r *http.Request, defect string) (*http.Response, error) {
	return testRouteAt(r, defect, "/pulse")
}

func testRouteAt(r *http.Request, defect, path string) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.Host != "minka-test.invalid" || r.URL.RawQuery != "" ||
		r.Header.Get("Cache-Control") != "no-store" || len(r.Header) != 1 || r.Body != nil {
		return nil, domain.ErrDenied
	}
	if _, ok := r.Context().Deadline(); !ok {
		return nil, domain.ErrDenied
	}
	w := httptest.NewRecorder()
	switch r.Method + " " + r.URL.Path {
	case "GET " + path:
		h := w.Header()
		h.Set("Content-Type", "application/json")
		h.Set("Cache-Control", "no-store")
		body := "{\"status\":\"ready\"}\n"
		switch defect {
		case "follow":
			h.Set("Location", "https://else.invalid")
		case "redirect":
			w.WriteHeader(307)
		case "cookie":
			h.Set("Set-Cookie", "not-a-cookie")
		case "duplicate":
			h.Add("Content-Type", "text/html")
		case "cache":
			h.Del("Cache-Control")
		case "overlong":
			body = strings.Repeat("x", 1025)
		case "wrong-body":
			body = "{}"
		case "unavailable":
			return nil, domain.ErrUnknown
		}
		w.WriteString(body)
	case "POST " + path:
		if defect != "no-allow" {
			w.Header().Set("Allow", "GET")
		}
		if defect != "unsafe-write" {
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	case "GET " + path + "/missing":
		if defect != "nonexistent" {
			http.NotFound(w, r)
		}
	default:
		return nil, domain.ErrDenied
	}
	return w.Result(), nil
}

func TestIndependentSmoke(t *testing.T) {
	_, m, s, g := sampleStaging(t)
	probe := s.Independent
	for _, defect := range []string{"follow", "redirect", "cookie", "duplicate", "cache", "overlong", "wrong-body", "unavailable", "no-allow", "unsafe-write", "nonexistent"} {
		t.Run(defect, func(t *testing.T) {
			report, err := ObserveRoutes(t.Context(), m.old, s.PreviousSmoke, domain.Key("challenge"), syntheticProbe(func(r *http.Request) (*http.Response, error) { return testRoute(r, defect) }))
			if err == nil || report != (ProbeReport{}) {
				t.Fatal("accepted invalid HTTP response")
			}
		})
	}
	for _, defect := range []string{"reviewer-key", "missing", "wrong-service", "replay", "old", "future", "bad-check", "unsigned"} {
		t.Run(defect, func(t *testing.T) {
			c := s
			c.Independent.Read = func(ctx context.Context, key, nonce string) (ProbeReport, []byte, error) {
				if defect == "replay" {
					nonce = domain.Key("another attempt")
				}
				r, sig, e := probe.Read(ctx, key, nonce)
				switch defect {
				case "wrong-service":
					r.Manifest = m.next.Plan.Artifact.Digest
				case "old":
					r.ObservedAt -= 1200
				case "future":
					r.ObservedAt += 1200
				case "bad-check":
					r.Checks[0].Status = 204
				case "unsigned":
					sig = nil
				}
				return r, sig, e
			}
			if defect == "reviewer-key" {
				c.Independent.Key = c.Custodian.ReviewerKey
			}
			if defect == "missing" {
				c.Independent.Read = nil
			}
			if _, e := c.independent(t.Context(), m.old, s.PreviousSmoke, 0); e == nil {
				t.Fatal("inadequate observer proof accepted")
			}
			if e := c.Begin(t.Context(), g); e == nil || m.updates != 0 {
				t.Fatal("crossed write fence")
			}
		})
	}
	if err := s.Begin(t.Context(), g); err != nil {
		t.Fatal(err)
	}
	// Keep an exact valid response but replay an earlier challenge. A green
	// provider and a green monitor cannot replace the independent observation.
	s.Independent.Read = func(ctx context.Context, k, n string) (ProbeReport, []byte, error) {
		return probe.Read(ctx, k, domain.Key("previous probe"))
	}
	r, e := s.Observe(t.Context(), g)
	if errors.Is(e, domain.ErrWait) {
		time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second)) + 5*time.Millisecond)
		r, e = s.Observe(t.Context(), g)
	}
	if r.State != "reconcile" || !errors.Is(e, domain.ErrStale) {
		t.Fatal("replayed witness accepted", r, e)
	}
	s.Independent = probe
	if r := observed(t, s, g, "staging_verified"); r.Digest != m.next.Plan.Artifact.Digest || m.updates != 1 {
		t.Fatal("bad evidence")
	}
	t.Log("synthetic only: exact body, status, Allow and no-store, denied replay, refreshed signed challenge before reporting verified")
}

// Only test traces go to stdout. Keep independent API acknowledgement,
// registry verification and the observed serving revision distinct.
func recordSyntheticPath(t *testing.T, s StagingUpdate, g DeliveryConsent, result RolloutObservation, updates int) {
	t.Helper()
	if s.Custodian.Account != fakeAccount || s.Registry.FinalSHA != fakeSource || updates != 1 {
		t.Fatal("unexpected fixture")
	}
	grant := g.subject(rollForward)
	if s.Published.Subject == grant || s.Published.Operation == g.Review.Intent.Operation {
		t.Fatal("mixed scopes")
	}
	steps := map[string]map[string]string{}
	for _, a := range []struct{ kind, operation, subject string }{
		{"publication", s.Published.Operation, s.Published.Subject},
		{"service", g.Review.Intent.Operation, grant},
	} {
		rows, err := s.Custodian.DB.QueryContext(t.Context(), `SELECT step,proof FROM minka_delivery_v1 WHERE operation=? AND subject=? ORDER BY step`, a.operation, a.subject)
		if err != nil {
			t.Fatal(err)
		}
		entries := map[string]string{}
		for rows.Next() {
			var step, proof string
			if e := rows.Scan(&step, &proof); e != nil || entries[step] != "" || !domain.Digest(proof) {
				rows.Close()
				t.Fatal("corrupt journal")
			}
			entries[step] = proof
		}
		if rows.Err() != nil || rows.Close() != nil || entries["reserve"] == "" {
			t.Fatal("journal incomplete")
		}
		steps[a.kind] = entries
	}
	if steps["publication"]["registry-verified"] != s.Published.Readback || steps["publication"]["ecr:PutImage"] == "" ||
		steps["service"]["ecs:UpdateService"] == "" || steps["service"][result.State] != result.Proof ||
		(result.State == "previous_service_restored") != (steps["service"]["failure-proof"] != "") {
		t.Fatal("inconsistent journal")
	}
	trace := map[string]any{"scope": "test_only_synthetic_in_memory", "live": false, "human_decision": false,
		"provider_calls": 0, "ticket": g.Review.Ticket, "revision": g.Identity.Revision, "simulated_service_updates": updates,
		"synthetic_source": s.Registry.FinalSHA, "reviewed_manifest": s.Published.Manifest, "previous_manifest": s.Previous.Plan.Artifact.Digest,
		"serving_manifest": result.Digest, "observed_state": result.State, "synthetic_scopes": []string{s.Published.Subject, grant}, "records": steps}
	t.Logf("MINKA_TEST_ONLY %s", dataJSON(t, trace))
}
