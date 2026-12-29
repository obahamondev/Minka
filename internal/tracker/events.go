package tracker

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/obahamondev/Minka/internal/domain"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (c Client) authenticate(ctx context.Context, h http.Header, body []byte) error {
	if _, e := c.base(); e != nil {
		return e
	}
	if len(body) == 0 || len(body) > 1<<20 || c.Credentials == nil {
		return Denied
	}
	secret, e := c.Credentials.Resolve(ctx, c.Binding.ID, "webhook")
	if e != nil || len(secret) < 16 {
		return Denied
	}
	defer clear(secret)
	header, prefix := "X-Hub-Signature-256", "sha256="
	mac := hmac.New(sha256.New, secret)
	switch c.Binding.Provider {
	case "slack":
		header, prefix = "X-Slack-Signature", "v0="
		ts := h.Get("X-Slack-Request-Timestamp")
		stamp, e := strconv.ParseInt(ts, 10, 64)
		if e != nil || c.now().Sub(time.Unix(stamp, 0)).Abs() > 5*time.Minute {
			return Denied
		}
		mac.Write([]byte("v0:" + ts + ":"))
	case "linear":
		header, prefix = "Linear-Signature", ""
	case "notion":
		header = "X-Notion-Signature"
	case "jira":
		header = "X-Hub-Signature"
	}
	mac.Write(body)
	got := h.Get(header)
	if !strings.HasPrefix(got, prefix) {
		return Denied
	}
	sig, e := hex.DecodeString(strings.TrimPrefix(got, prefix))
	if e != nil || !hmac.Equal(sig, mac.Sum(nil)) {
		return Denied
	}
	return nil
}
func (c Client) ParseEvent(ctx context.Context, h http.Header, body []byte) (Event, error) {
	e := c.authenticate(ctx, h, body)
	if e != nil {
		return Event{}, e
	}
	var ev Event
	switch c.Binding.Provider {
	case "github":
		if h.Get("X-GitHub-Event") != "issues" {
			return ev, Unsupported
		}
		var v struct {
			Repository struct {
				Full string `json:"full_name"`
			}
			Issue githubIssue
		}
		if json.Unmarshal(body, &v) != nil || v.Repository.Full != c.Binding.Scope {
			return ev, Denied
		}
		ev.Delivery = h.Get("X-GitHub-Delivery")
		ev.Item, e = c.githubItem(ctx, v.Issue)
	case "slack":
		return c.slackEvent(body)
	case "linear":
		var v struct {
			Type             string
			WebhookTimestamp int64
			Data             struct{ ID string }
		}
		if json.Unmarshal(body, &v) != nil || v.Type != "Issue" || c.now().Sub(time.UnixMilli(v.WebhookTimestamp)).Abs() > time.Minute {
			return ev, Denied
		}
		ev.Delivery = h.Get("Linear-Delivery")
		ev.Item, e = c.byID(ctx, v.Data.ID)
	case "jira":
		var v struct{ Issue jiraIssue }
		if json.Unmarshal(body, &v) != nil || v.Issue.Fields.Project.Key != c.Binding.Scope {
			return ev, Denied
		}
		ev.Delivery = domain.Hash(body)
		ev.Item, e = c.byID(ctx, v.Issue.ID)
	case "notion":
		var v struct {
			ID     string
			Entity struct{ ID, Type string }
		}
		if json.Unmarshal(body, &v) != nil || v.Entity.Type != "page" {
			return ev, Denied
		}
		ev.Delivery = v.ID
		ev.Item, e = c.byID(ctx, v.Entity.ID)
	}
	if e != nil {
		return Event{}, e
	}
	if !domain.ID(ev.Delivery) {
		return Event{}, Malformed
	}
	return ev, nil
}
func (c Client) slackEvent(raw []byte) (Event, error) {
	var v struct {
		Team    string `json:"team_id"`
		EventID string `json:"event_id"`
		Event   struct {
			Type, Channel, User, Text, Ts, Subtype string
			Thread                                 string `json:"thread_ts"`
			Bot                                    string `json:"bot_id"`
		}
	}
	if json.Unmarshal(raw, &v) != nil {
		return Event{}, Malformed
	}
	x := v.Event
	if v.Team != c.Binding.Tenant || x.Channel != c.Binding.Scope || x.Type != "message" || x.Subtype != "" || x.Bot != "" || !slices.Contains(c.Binding.Actors, x.User) || !strings.HasPrefix(x.Text, c.Binding.Ready+" ") || !domain.ID(v.EventID) {
		return Event{}, Denied
	}
	sec, frac, ok := strings.Cut(x.Ts, ".")
	if !ok || len(frac) != 6 || !number.MatchString(sec) {
		return Event{}, Malformed
	}
	t, e := strconv.ParseInt(sec, 10, 64)
	if e != nil {
		return Event{}, Malformed
	}
	micro, e := strconv.ParseInt(frac, 10, 64)
	if e != nil || micro < 0 {
		return Event{}, Malformed
	}
	body := strings.TrimSpace(strings.TrimPrefix(x.Text, c.Binding.Ready))
	title, _, _ := strings.Cut(body, "\n")
	thread := x.Thread
	if thread == "" {
		thread = x.Ts
	}
	if !atom.MatchString(thread) {
		return Event{}, Malformed
	}
	i := domain.Item{Ref: domain.Ref{Binding: c.Binding.ID, Native: x.Ts}, External: thread, Project: c.Binding.Project, Title: title, Body: body, Updated: time.Unix(t, 1000*micro).UTC(), Revision: x.Ts, State: "ready", Dispatchable: true, DependenciesKnown: c.Binding.InternalDependencies}
	return Event{v.EventID, i}, i.Validate()
}
func (c Client) replySlack(ctx context.Context, i domain.Item, text string) (string, error) {
	if !atom.MatchString(i.External) {
		return "", Denied
	}
	var v struct {
		OK bool
		Ts string
	}
	e := c.call(ctx, "POST", "/chat.postMessage", object{"channel": c.Binding.Scope, "thread_ts": i.External, "text": text, "unfurl_links": false}, &v, true)
	if e != nil {
		return "", e
	}
	if !v.OK || v.Ts == "" {
		return "", domain.ErrUnknown
	}
	return v.Ts, nil
}
