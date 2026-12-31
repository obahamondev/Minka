package awstarget

import "github.com/obahamondev/Minka/internal/domain"

// Facts are signed by the independent observer. Reads is the hash of the
// enumerated resource IDs, tags and provider responses in its custody. It
// cannot substitute for a required typed observation or a release grant.
type firstEvidence struct {
	RepositoryID                                  string `json:",omitempty"` // creation identity, stable across all registry observations
	Settlement                                    string
	Reads, Resource, Prior, Observation, Topology string
	ReadCount, Foreign, Remaining                 int
	NotCreated                                    bool
	Manifest                                      string
	Image                                         PublicationReceipt
	Targets, Desired, Running, Pending, Starts    int
	TaskSet                                       string
	Health                                        ProbeReport
	Stop                                          ServiceStop
	MeasuredMicros                                int64
}

func (p initialPlan) resource(step string) string {
	switch step {
	case "arm", "retire":
		return "MinkaTestGuard"
	case "registry", "drop-registry":
		return "MinkaTestRegistry"
	case "network", "drop-network":
		return "MinkaTestNetwork"
	case "zero", "drop-service":
		return "MinkaTestService"
	case "publish", "drop-digest":
		return p.Publication.Registry + "@" + p.Service.Manifest
	case "start", "health", "stop":
		return p.Workload
	case "cost":
		return p.Hold
	default:
		return ""
	}
}

// Removal follows the actual ownership stack in reverse order. A missing
// acknowledgement is not a failure receipt. It leaves the attempt pending.
// An observer may attest no creation only after a terminal provider outcome,
// two complete inventories and confirmation that no operation is in flight.
func (p initialPlan) observe(s *initialState, r initialRequest) error {
	x := r.Evidence
	want := firstEvidence{Reads: x.Reads, Resource: p.resource(r.Action), Prior: r.Previous, ReadCount: 2}
	if !domain.Digest(x.Reads) || x.Resource == "" || x.Foreign != 0 || x.Remaining != 0 || x.Pending != 0 {
		return domain.ErrUnknown
	}
	if x.NotCreated {
		switch r.Action {
		case "arm", "registry", "network", "zero", "publish":
		default:
			return domain.ErrDenied
		}
		want.NotCreated = true
		want.Observation = "terminal-absent"
		if x != want {
			return domain.ErrDenied
		}
		s.Failed = true
		s.Next = s.compensating()
		return nil
	}
	if p.Mode == firstECR {
		switch r.Action {
		case "registry", "publish", "drop-digest":
			if !domain.Digest(x.RepositoryID) || (r.Action != "registry" && x.RepositoryID != s.RegistryID) {
				return domain.ErrDenied
			}
			want.RepositoryID = x.RepositoryID
			if r.Action == "registry" {
				s.RegistryID = x.RepositoryID
			}
			if r.Action == "publish" {
				s.PublishReads = x.Reads
			}
		}
	}
	switch r.Action {
	case "arm":
		want.Observation = "armed-independent"
		s.Guard = true
		s.Next = "registry"
	case "registry":
		want.Observation = "empty-private-immutable"
		s.Registry = true
		s.Next = "publish"
	case "publish":
		want.Manifest = p.Service.Manifest
		want.Observation = "sole-verified-digest"
		want.Image = p.Publication
		s.Image = true
		s.Next = "network"
		if p.Mode == firstECR {
			s.Verified = true
			s.Next = "drop-digest"
		}
	case "network":
		want.Observation = "private-no-public-route"
		s.Network = true
		s.Next = "zero"
	case "zero":
		want.Observation = "cold-no-predecessor"
		want.Manifest = p.Service.Manifest
		if !domain.Digest(x.Topology) {
			return domain.ErrDenied
		}
		want.Topology = x.Topology
		s.Topology = x.Topology
		s.Service = true
		s.Next = "start"
	case "start":
		want.Topology = s.Topology
		want.Manifest = p.Service.Manifest
		s.Started = true
		if x.Observation == "no-start" {
			want.Observation = "no-start"
			s.Failed = true
			s.Next = "stop"
		} else {
			want.Starts = x.Starts
			want.TaskSet = x.TaskSet
			if x.Starts < 1 || x.Starts > 2 || !domain.Digest(x.TaskSet) {
				return domain.ErrDenied
			}
			want.Desired = 1
			want.Running = 1
			want.Targets = 1
			want.Observation = "running"
			s.Tasks = x.TaskSet
			s.Count = x.Starts
			s.Next = "health"
		}
	case "health":
		want.Topology = s.Topology
		want.Manifest = p.Service.Manifest
		want.Starts = s.Count
		want.TaskSet = s.Tasks
		if x.Observation == "unhealthy" {
			want.Observation = "unhealthy"
			s.Failed = true
		} else {
			want.Desired = 1
			want.Running = 1
			want.Targets = 1
			want.Observation = "independent-healthy"
			b := x.Health
			if b.ObservedAt < s.At || b.ObservedAt > r.At || b.ObservedAt+15 < r.At {
				return domain.ErrStale
			}
			want.Health = ProbeReport{Binding: p.Workload, Manifest: p.Service.Manifest,
				Revision: "arn:aws:ecs:us-east-1:" + trialAccount + ":task-definition/minka-review-service:1",
				Source:   p.Service.Candidate, Contract: domain.Key(p.Publication.Smoke), Challenge: r.Previous,
				ObservedAt: b.ObservedAt, Checks: p.Publication.Smoke.expected()}
			s.Verified = true
		}
		s.Next = "stop"
	case "stop":
		want.Manifest = p.Service.Manifest
		if s.Count == 0 && x.Starts == 0 {
			// No tasks were ever recorded. Never synthesize a STOPPED task.
			want.Observation = "drained-no-starts"
			s.Failed = true
		} else {
			a := x.Stop
			if x.Starts < 1 || x.Starts > 2 || !domain.Digest(x.TaskSet) || (s.Tasks != "" && (s.Tasks != x.TaskSet || s.Count != x.Starts)) ||
				a.Observed < s.At || a.Observed > r.At || a.Observed+15 < r.At {
				return domain.ErrDenied
			}
			want.Starts = x.Starts
			want.TaskSet = x.TaskSet
			// VerifyServiceStop hashes {ARN:stoppedAt}. The pre-launch identity
			// commitment hashes sorted ARNs only. Never guess a future stoppedAt.
			if !domain.Digest(a.TaskSet) || a.TaskSet == x.TaskSet {
				return domain.ErrDenied
			}
			want.Stop = ServiceStop{Binding: p.Workload, Digest: p.Service.Manifest, TaskSet: a.TaskSet, State: "service_stopped", Tasks: x.Starts, Observed: a.Observed}
			want.Stop.Proof = domain.Key("minka.aws.test-stop.v1", want.Stop)
			want.Observation = "drained"
		}
		s.Stopped = true
		s.Next = "drop-service"
	case "drop-service":
		if s.Started && !s.Stopped {
			return domain.ErrDenied
		}
		want.Observation = "service-absent"
		s.Service = false
		s.Next = s.compensating()
	case "drop-network":
		want.Observation = "network-absent"
		s.Network = false
		s.Next = s.compensating()
	case "drop-digest":
		want.Observation = "exact-digest-absent"
		want.Manifest = p.Service.Manifest
		s.Image = false
		s.Next = s.compensating()
	case "drop-registry":
		want.Observation = "empty-registry-absent"
		s.Registry = false
		s.Next = s.compensating()
	case "retire":
		if s.Registry || s.Image || s.Network || s.Service || !s.Guard {
			return domain.ErrDenied
		}
		want.Observation = "guard-absent"
		s.Guard = false
		s.Next = "cost"
	case "cost":
		if s.Guard || s.Service || s.Registry || s.Network || s.Image || x.MeasuredMicros < 0 || !domain.Digest(x.Settlement) || x.Settlement == p.Quote || x.Settlement == p.Hold {
			return domain.ErrDenied
		}
		want.Observation = "reconciled"
		want.MeasuredMicros = x.MeasuredMicros
		want.Settlement = x.Settlement
		s.Settlement = x.Settlement
		s.ChargedMicros = x.MeasuredMicros
		s.Result = "rehearsal-clean"
		if s.Failed || !s.Verified {
			s.Result = "compensated"
		}
		if s.Incident || x.MeasuredMicros > p.Cap {
			s.Result = "incident"
			s.Incident = true
		}
		s.Next = ""
	default:
		return domain.ErrDenied
	}
	if x != want {
		return domain.ErrStale
	}
	if forwardStep(r.Action) && r.At >= p.Until {
		s.Verified = false
		s.Failed = true
		s.Next = s.compensating()
	}
	return nil
}
