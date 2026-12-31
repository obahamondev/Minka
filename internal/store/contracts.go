package store

import (
	"context"
	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/workflow"
	"time"
)

// State is the controller contract shared by SQLite and PostgreSQL. No SQL
// connection or transaction is exposed to an executor or tracker adapter.
type State interface {
	Admit(context.Context, domain.Item, string, workflow.Workflow, Profile) (Admission, error)
	Load(context.Context, string) (*Run, error)
	Events(context.Context, string) ([]Event, error)
	Queue(context.Context, int64, int) ([]string, error)
	DispatchQueue(context.Context, int64, int, bool) ([]string, error)
	Claim(context.Context, string, time.Duration) (*Lease, error)
	ValidateLease(context.Context, Lease) error
	Renew(context.Context, Lease, time.Duration) error
	Complete(context.Context, Lease, Outcome) error
	Cancel(context.Context, string) error
	Revoke(context.Context, string) error
	Decide(context.Context, Decision) error
	Wake(context.Context, string, string, string, string) error
	Aggregate(context.Context, string, string, map[string]string) error
	Sessions
	Operations
}
type Sessions interface {
	Session(context.Context, Lease) (*agent.Session, error)
	SaveSession(context.Context, Lease, agent.Session) error
}
type Operations interface {
	BeginOperation(context.Context, Lease, string) (string, error)
	CheckOperation(context.Context, Lease, string) error
	Confirm(context.Context, Lease, string) error
	Pending(context.Context, string) (Pending, error)
	Resolve(context.Context, Pending, string) error
	ReserveCost(context.Context, Lease, *int64) error
	SettleCost(context.Context, string, int64, string) error
}

var _ State = (*DB)(nil)
