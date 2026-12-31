package awstarget

import (
	"encoding/json"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/obahamondev/Minka/internal/domain"
	"net/http"
	"strings"
	"testing"
)

func (a *rehearsal) timer() initialEvent {
	p := a.j.p
	return a.sign(initialRequest{Plan: p.subject(), Previous: a.s.Tip, Action: a.s.Next, Verb: "deadline-stop", At: a.now, Claim: p.timerClaim(), Role: firstTimerRole})
}
func TestFirstUseIndependentTimer(t *testing.T) {
	a := setupFirst(t, firstECS)
	a.until("start")
	if _, err := a.j.recordDeadline(t.Context(), a.s.Tip, a.timer()); err == nil {
		t.Fatal("early timer")
	}
	a.reserve() // response lost, no assertion that a task was ever healthy
	a.resume()
	a.now = a.j.p.From + 600
	a.revoked = true
	e := a.timer()
	if _, err := a.j.commit(t.Context(), a.s.Tip, nil, e); err == nil {
		t.Fatal("controller attempted safety role")
	}
	for _, defect := range []string{"target", "head", "issuer", "purpose", "expiry", "signature"} {
		r := e.Request
		switch defect {
		case "target":
			r.Plan = domain.Key("other")
		case "head":
			r.Previous = domain.Key("other")
		case "issuer":
			r.Role = "arn:aws:iam::000000000000:role/AccountFullAccessRole"
		case "purpose":
			r.Verb = "reserve"
		case "expiry":
			r.At = a.j.p.StopBy
		}
		changed := a.sign(r)
		if defect == "signature" {
			changed.Actor = e.Witness
		}
		if _, err := a.j.recordDeadline(t.Context(), a.s.Tip, changed); err == nil {
			t.Fatal("accepted", defect)
		}
	}
	cmd, err := a.j.recordDeadline(t.Context(), a.s.Tip, e)
	if err != nil || cmd.Desired != 0 || cmd.Service != a.b.Destination.Resource || cmd.Receipt != e.digest() {
		t.Fatal(err)
	}
	if _, err := a.j.recordDeadline(t.Context(), a.s.Tip, e); err == nil {
		t.Fatal("second signal")
	}
	a.s, err = a.j.replay(t.Context(), a.j.db, cmd.Receipt)
	if err != nil || a.s.Next != "stop" || a.s.Stopped || !a.s.Failed {
		t.Fatal("no pending stop", err)
	}
	a.resume()
	calls := 0
	// This test-only SDK transport has anonymous credentials and never opens
	// a socket. Wire payload must contain ONLY the three approved fields.
	client := ecs.NewFromConfig(config(func(r *http.Request) (*http.Response, error) {
		calls++
		var payload map[string]any
		if r.URL.Host != "ecs.us-east-1.amazonaws.com" || !strings.HasSuffix(r.Header.Get("X-Amz-Target"), ".UpdateService") ||
			json.NewDecoder(r.Body).Decode(&payload) != nil || len(payload) != 3 || payload["cluster"] != "minka-test" || payload["service"] != a.b.Destination.Resource || payload["desiredCount"] != float64(0) {
			t.Fatal("invalid stop command")
		}
		return nil, domain.ErrUnknown
	}))
	_, err = client.UpdateService(t.Context(), &ecs.UpdateServiceInput{Service: aws.String(cmd.Service), Cluster: aws.String(cmd.Cluster), DesiredCount: aws.Int32(cmd.Desired)})
	if err == nil || calls != 1 {
		t.Fatal("retry after ambiguous response")
	}
	a.now = a.j.p.From + 720
	if _, err := a.j.recordDeadline(t.Context(), a.s.Tip, a.timer()); err == nil {
		t.Fatal("duplicated pending stop")
	}
	a.reject("reserve", firstEvidence{})
	// Independent task inventory established after a lost start acknowledgement.
	x := a.readForLateStop([]string{a.taskID()})
	a.step("observe", x)
	a.until("")
	if a.s.Result != "compensated" || !a.s.Stopped || a.s.Verified || calls != 1 {
		t.Fatal("unconfirmed stop")
	}
	a.emit("deadline-lost-acknowledgement")
	t.Log("timer at T+600 with no controller grant, lost stop response, independent read at T+720, 1 SDK wire request in memory, no duplicate, no rollback")
}
func TestFirstUseRegistryNeverStartsCompute(t *testing.T) {
	a := setupFirst(t, firstECR)
	a.until("publish")
	a.now = a.j.p.From + 600
	if _, e := a.j.recordDeadline(t.Context(), a.s.Tip, a.timer()); e == nil {
		t.Fatal("ECR_ONLY received compute")
	}
}
