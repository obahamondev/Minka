//go:build linux

package codexpilot

import (
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/pilot"
)

// ReviewContract has no executable work item, authority or agent role.
// It describes only the bounded language shared with the strict pilot.
type ReviewContract struct {
	Policy, Tests         string
	Limits                phase.Policy
	Criteria              []phase.Criterion
	revision, requirement string
	checks                []pilot.Criterion
}

// DescribeReview uses the same compiler as policy(), without coercing a
// provider reference into a dispatchable local ticket. This is not Prepare.
func DescribeReview(project, revision, requirement string, b domain.Budget, c Config) (ReviewContract, error) {
	var none ReviewContract
	if !domain.ID(project) || !domain.ID(revision) || !b.Valid() || b.Turns != 2 || b.Attempts != 1 || b.Rework != 0 || b.Spend != 0 ||
		b.Seconds > 1800 || b.Tokens == nil || *b.Tokens > 30000 || !domain.ID(c.Account) || !domain.ID(c.Model) ||
		(c.Effort != "low" && c.Effort != "medium" && c.Effort != "high") || !domain.ID(c.Checker.Toolchain) ||
		!domain.Digest(c.WorkerDigest) || !domain.Digest(c.Checker.ImageDigest) || c.Checker.ImageDigest == c.WorkerDigest ||
		c.Authority != nil || c.Current != nil || c.Checker.Authorize != nil || c.WorkDir != "" || c.Checker.WorkDir != "" || c.Checker.RootFS != "" {
		return none, domain.ErrDenied
	}
	checks, tests, err := pilot.ReviewRequirement(requirement)
	if err != nil {
		return none, err
	}
	roles, err := rolePolicy(project, revision, checks, b, c)
	if err != nil {
		return none, err
	}
	return ReviewContract{Policy: domain.Key(roles), Tests: tests, Limits: roles.Project, Criteria: criteria(checks), revision: revision, requirement: requirement, checks: checks}, nil
}

// CheckPackage recompiles all four views and independently checks the
// precise requirement and permitted implementation. It cannot grant a turn.
func (c ReviewContract) CheckPackage(b artifacts.Bundle, s design.Scope, expected string) (design.Manifest, error) {
	var none design.Manifest
	var d phase.Design
	if !domain.Digest(expected) || !domain.Digest(c.Policy) || s.Policy != c.Policy || s.Revision != c.revision || s.Project != c.Limits.Project ||
		b.Decode("architecture.json", &d) != nil || d.Requirement != c.requirement || len(d.Review.Questions) != 0 ||
		validateAnswer(c.Limits.Project, c.revision, c.Limits.Budget, c.checks, b["architecture.json"]) != nil {
		return none, domain.ErrDenied
	}
	m, err := phase.VerifyReview(b, c.Limits, s)
	if err != nil || len(b) != len(m.Files)+1 || m.Digest() != expected {
		return none, domain.ErrCorrupt
	}
	return m, nil
}
