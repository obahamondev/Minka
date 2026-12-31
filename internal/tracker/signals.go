package tracker

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
)

// ParseSignal authenticates the original bytes first. Ignore claimed
// conclusions, reviews and URLs. Only the controller's read API supplies evidence.
func (c Client) ParseSignal(ctx context.Context, h http.Header, body []byte) (store.Signal, error) {
	var s store.Signal
	if c.Binding.Provider != "github" {
		return s, Unsupported
	}
	if e := c.authenticate(ctx, h, body); e != nil {
		return s, e
	}
	var payload struct {
		Repository struct {
			Full string `json:"full_name"`
		}
		SHA   string
		Check struct {
			Head string `json:"head_sha"`
		} `json:"check_run"`
		Pull struct {
			Number int
			Head   struct {
				SHA  string
				Repo struct {
					Full string `json:"full_name"`
				}
			}
		} `json:"pull_request"`
		Review struct {
			Commit string `json:"commit_id"`
		}
		Deployment struct{ SHA, Environment string }
	}
	if json.Unmarshal(body, &payload) != nil || payload.Repository.Full != c.Binding.Scope {
		return s, Denied
	}
	s.Delivery = h.Get("X-GitHub-Delivery")
	s.Binding = c.Binding.ID
	s.Scope = domain.Key(c.Binding)
	s.Digest = domain.Hash(body)
	event := h.Get("X-GitHub-Event")
	switch event {
	case "pull_request", "pull_request_review":
		if payload.Pull.Head.Repo.Full != c.Binding.Scope || payload.Pull.Number <= 0 {
			return s, Denied
		}
		if event == "pull_request_review" && payload.Review.Commit != payload.Pull.Head.SHA {
			return s, Unsupported
		}
		s.Kind, s.Head, s.Pull = "review", payload.Pull.Head.SHA, payload.Pull.Number
	case "status":
		s.Kind, s.Head = "checks", payload.SHA
	case "check_run":
		s.Kind, s.Head = "checks", payload.Check.Head
	case "deployment_status":
		s.Kind, s.Head, s.Environment = "deployment", payload.Deployment.SHA, payload.Deployment.Environment
		if s.Environment != "production" && s.Environment != "staging" {
			return s, Unsupported
		}
	default:
		return s, Unsupported
	}
	if !domain.SHA(s.Head) || !domain.ID(s.Delivery) {
		return s, Malformed
	}
	return s, nil
}
