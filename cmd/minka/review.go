package main

import (
	"context"
	"flag"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/tracker"
)

// review reads facts only. No write token, merge, decision or dispatch.
func review(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("review", flag.ContinueOnError)
	source := f.String("binding", "", "trusted GitHub binding")
	rules := f.String("policy", "", "required reviewers, base branch and GitHub App check IDs")
	head := f.String("sha", "", "expected head commit")
	base := f.String("base", "", "expected base commit")
	spec := f.String("spec", "", "approved specification digest")
	number := f.Int("pr", 0, "pull request number")
	public := f.Bool("public-read", false, "anonymous read-only GitHub request")
	if e := f.Parse(args); e != nil {
		return e
	}
	if f.NArg() != 0 || !domain.SHA(*head) || !domain.SHA(*base) || *head == *base || !domain.Digest(*spec) || *number < 1 {
		return domain.ErrInvalid
	}
	raw, e := inputFile(*source, nil)
	var b tracker.Binding
	if e != nil || domain.Strict(raw, &b) != nil || b.Provider != "github" || b.AllowComments {
		return domain.ErrDenied
	}
	raw, e = inputFile(*rules, nil)
	var policy tracker.ReviewPolicy
	if e != nil || domain.Strict(raw, &policy) != nil {
		return domain.ErrInvalid
	}
	client := tracker.Client{Binding: b, PublicRead: *public}
	if !*public {
		client.Credentials = envCredentials{b.ID}
	}
	proof, e := client.Pull(ctx, *number, *head, *spec, policy)
	if e != nil {
		return e
	}
	if proof.Base != *base {
		return domain.ErrStale
	}
	return printJSON(proof)
}
