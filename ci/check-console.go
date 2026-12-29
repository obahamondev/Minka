//go:build ignore

// Run with go run ci/check-console.go -operator ./bin/minka from the source
// tree. The tested program runs in a new empty directory with a minimal
// environment. A synthetic local ticket is the only work admitted.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type obj = map[string]any

func check(ok bool, msg string) {
	if !ok {
		panic(msg)
	}
}
func must(e error) {
	if e != nil {
		panic(e)
	}
}
func read(path string) []byte { data, e := os.ReadFile(path); must(e); return data }
func digest(b []byte) string  { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }
func data(v any) []byte       { d, e := json.Marshal(v); must(e); return d }
func jsonObject(b []byte) obj { var v obj; must(json.Unmarshal(b, &v)); return v }

func main() {
	bin := flag.String("operator", "./bin/minka", "trusted operator binary to verify")
	requireUI := flag.Bool("require-ui", false, "require and fetch the embedded same-origin UI and its notices")
	flag.Parse()
	exe, e := filepath.Abs(*bin)
	must(e)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dir, e := os.MkdirTemp("", "minka-check-")
	must(e)
	defer os.RemoveAll(dir)
	cmd := func(args ...string) *exec.Cmd {
		c := exec.CommandContext(ctx, exe, args...)
		c.Dir = dir
		c.Env = []string{"HOME=" + dir, "LANG=C"}
		return c
	}
	version, e := cmd("version").Output()
	must(e)
	v := jsonObject(version)
	check(v["modified"] == false && v["commit"] != "", "missing clean commit")
	password := rand.Text()
	bootstrap := cmd("user", "init", "-state", "control", "-name", "operator", "-password-stdin")
	bootstrap.Stdin = strings.NewReader(password + "\n")
	must(bootstrap.Run())
	srv := cmd("serve", "-listen", "127.0.0.1:0", "-state", "control", "-observe", "http.jsonl")
	out, e := srv.StdoutPipe()
	must(e)
	must(srv.Start())
	defer func() {
		if srv.ProcessState == nil {
			_ = srv.Process.Signal(os.Interrupt)
			_ = srv.Wait()
		}
	}()
	line, e := bufio.NewReader(out).ReadString('\n')
	must(e)
	fields := strings.Fields(line)
	check(len(fields) > 3 && strings.HasPrefix(fields[2], "https://127.0.0.1:"), "not a loopback endpoint")
	base := fields[2]
	pool := x509.NewCertPool()
	check(pool.AppendCertsFromPEM(read(filepath.Join(dir, "control", "loopback.crt"))), "missing loopback certificate")
	jar, e := cookiejar.New(nil)
	must(e)
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: pool}}
	defer transport.CloseIdleConnections()
	client := http.Client{Jar: jar, Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	csrf := ""
	request := func(path string, body any, key string, status int) []byte {
		method := "GET"
		var input io.Reader
		if body != nil {
			method = "POST"
			input = bytes.NewReader(data(body))
		}
		r, e := http.NewRequestWithContext(ctx, method, base+path, input)
		must(e)
		if method == "POST" {
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", base)
			r.Header.Set("X-CSRF-Token", csrf)
			r.Header.Set("Idempotency-Key", key)
		}
		resp, e := client.Do(r)
		must(e)
		defer resp.Body.Close()
		check(resp.TLS != nil && len(resp.TLS.VerifiedChains) > 0 && resp.StatusCode == status, fmt.Sprintf("%s HTTP %d, expected %d", path, resp.StatusCode, status))
		raw, e := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		must(e)
		return raw
	}
	post := func(path string, body any) obj { return jsonObject(request(path, body, rand.Text(), 200)) }
	get := func(path string) obj { return jsonObject(request(path, nil, "", 200)) }
	const api = "/api/v1"
	uiVerified := false
	var intake obj
	publicCheck := func() *exec.Cmd {
		return cmd("service-check", "-origin", base, "-commit", v["commit"].(string), "-loopback-cert", "control/loopback.crt")
	}
	if !*requireUI {
		ready := get("/readyz")
		check(get("/healthz")["status"] == "ok" && ready["control_plane"] == true && ready["worker"] == false, "readiness")
		caps := get(api + "/capabilities")
		check(caps["ui"] == ready["ui"] && caps["worker"] == false && caps["production"] == false, "capability mismatch")
	} else {
		raw, err := publicCheck().Output()
		must(err)
		intake = jsonObject(raw)
		check(intake["verifier_sha"] == v["commit"] && intake["ui_commit"] == v["commit"] && intake["execution"] == "intake_only" && intake["anonymous_session"] == float64(401) && intake["tls"] == "1.3" && intake["release_authorized"] == false && intake["remote_executable_verified"] == false, "unverified intake service")
		resp, e := client.Get(base + "/")
		must(e)
		defer resp.Body.Close()
		check(resp.StatusCode == http.StatusOK && resp.TLS != nil && len(resp.TLS.VerifiedChains) > 0 && strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html"), "index response")
		policy := resp.Header.Get("Content-Security-Policy")
		for _, rule := range []string{"frame-ancestors 'none'", "script-src 'self' 'sha256-", "connect-src 'self'", "default-src 'none'"} {
			check(strings.Contains(policy, rule), "missing CSP protection")
		}
		check(!strings.Contains(policy, "'unsafe-"), "unsafe CSP")
		index, e := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		must(e)
		script := regexp.MustCompile(`<script[^>]* src="(/_minka/[a-zA-Z0-9_.-]+\.js)"`).FindSubmatch(index)
		check(len(script) == 2 && len(request(string(script[1]), nil, "", 200)) > 0, "missing local module")
		var notices []struct{ Name, Version, Identifier, Text string }
		must(json.Unmarshal(request("/_minka/notices.json", nil, "", 200), &notices))
		seen := map[string]bool{}
		for _, n := range notices {
			check(n.Text != "" && n.Identifier != "" && n.Version != "", "incomplete license")
			seen[n.Name] = true
		}
		check(seen["nuxt"] && seen["three"] && seen["@fontsource-variable/manrope"] && seen["@fontsource-variable/jetbrains-mono"], "missing library notices")
		uiVerified = true
	}
	request(api+"/session", nil, "", 401)
	csrf = post(api+"/auth/login", obj{"name": "operator", "password": password})["csrf"].(string)
	check(get(api + "/onboarding")["next"] == "create_or_select_workspace", "first session")
	w := post(api+"/workspaces", obj{"name": "Study"})["workspace"].(string)
	scope := api + "/workspaces/" + w + "/projects"
	p := post(scope, obj{"name": "Catalog"})["project"].(string)
	scope += "/" + p
	d := jsonObject(read("testdata/catalog-design.json"))
	policy := jsonObject(read("testdata/catalog-policy.json"))
	budget := d["Budget"].(obj)
	cfg := obj{"tracker": "local", "repository": "example/catalog", "branch": "main", "base_sha": d["Base"], "target": d["Target"], "model": "operator-choice", "build": d["Build"], "approval": "manual", "max_turns": budget["Turns"], "max_tokens": budget["Tokens"], "max_seconds": budget["Seconds"], "max_cloud_usd": 0, "allowed_checks": policy["AllowedChecks"], "allowed_files": policy["AllowedFiles"]}
	plan := post(scope+"/configure", obj{"expected_version": 0, "config": cfg})["plan"].(obj)
	var criteria []any
	for _, c := range d["Criteria"].([]any) {
		criteria = append(criteria, c.(obj)["Expected"])
	}
	draft := obj{"title": "Catalog lookup", "context": "Synthetic design review", "requirements": []any{d["Requirement"]}, "criteria": criteria}
	preview := post(scope+"/tickets/preview", obj{"expected_version": 1, "draft": draft})
	confirm := obj{"digest": preview["digest"]}
	id := post(scope+"/tickets/confirm", confirm)["ticket"].(string)
	check(post(scope+"/tickets/confirm", confirm)["ticket"] == id, "duplicate admission")
	path := scope + "/tickets/" + id
	view := get(path)
	check(view["run_state"] == "queued" && view["worker_authorized"] == false && len(view["phases"].([]any)) == 7, "unexpected workflow progress")
	activity := get(view["activity"].(string))
	check(activity["run_id"] == view["ticket"].(obj)["run_id"] && len(activity["events"].([]any)) == 1 && len(activity["attempts"].([]any)) == 0 && activity["usage"].(obj)["tokens"] == nil && activity["usage"].(obj)["settled_usd"] == nil, "unexpected activity or inferred cost")
	snap := get(scope + "/snapshot")
	check(len(snap["tickets"].([]any)) == 1, "duplicate projection")
	cursor := snap["cursor"].(string)
	// Open the stream before the mutation. Replaying it later cannot prove
	// that a subscriber actually received the committed event.
	streamReq, e := http.NewRequestWithContext(ctx, "GET", base+scope+"/events?cursor="+cursor, nil)
	must(e)
	live, e := client.Do(streamReq)
	must(e)
	defer live.Body.Close()
	check(live.StatusCode == http.StatusOK && live.Header.Get("Content-Type") == "text/event-stream; charset=utf-8", "live stream unavailable")
	scan := bufio.NewScanner(io.LimitReader(live.Body, 1<<16))
	check(scan.Scan() && scan.Text() == ": keepalive", "unexpected live cursor")
	d["Project"] = p
	submitted := post(path+"/designs", obj{"origin": "manual", "revision": 1, "revision_digest": view["ticket"].(obj)["revision_digest"], "policy_digest": plan["digest"], "design": d})
	links := submitted["proposal"].(obj)["links"].(obj)
	received := false
	for scan.Scan() {
		line, ok := strings.CutPrefix(scan.Text(), "data: ")
		if !ok {
			continue
		}
		record := jsonObject([]byte(line))
		check(record["workspace"] == w && record["project"] == p && record["ticket"] == id, "foreign event on stream")
		if record["kind"] == "manual_design_imported" {
			check(record["subject"] == links["manifest"] && record["phase"] == "spec", "different design on stream")
			received = true
			break
		}
	}
	must(scan.Err())
	check(received, "missing live design event")
	must(live.Body.Close())
	reviewURL := links["manifest_url"].(string)
	raw := request(reviewURL, nil, "", 200)
	check(digest(raw) == links["manifest"], "manifest mismatch")
	files := jsonObject(raw)["artifacts"].(obj)
	check(len(files) == 10, "expected all ten files")
	for name, f := range files {
		b := request(strings.TrimSuffix(reviewURL, "review-manifest.json")+name, nil, "", 200)
		check(digest(b) == f.(obj)["sha256"], "file digest mismatch")
	}
	archiveURL := strings.TrimSuffix(reviewURL, "review-manifest.json") + "review.zip"
	zipData := request(archiveURL, nil, "", 200)
	verify := cmd("verify-design", "-manifest", links["manifest"].(string))
	verify.Stdin = bytes.NewReader(zipData)
	report, e := verify.Output()
	must(e)
	checked := jsonObject(report)
	check(checked["manifest"] == links["manifest"] && checked["verified_files"] == float64(len(files)) && checked["status"] == "planned" && checked["execution_authorized"] == false, "invalid design archive")
	replay := request(scope+"/events?once=1&cursor="+cursor, nil, "", 200)
	check(bytes.Contains(replay, []byte("manual_design_imported")) && !bytes.Contains(replay, []byte("revision_recorded")), "unexpected SSE replay")
	// Give two isolated test clients the same synthetic session. Only one
	// receives Set-Cookie. The other must lose server-side access even if
	// it never receives the rotation or deletion response.
	endpoint, e := url.Parse(base + api + "/session")
	must(e)
	forkSession := func() http.CookieJar {
		old := client.Jar
		peer, e := cookiejar.New(nil)
		must(e)
		cookies := old.Cookies(endpoint)
		for _, c := range cookies {
			c.Path = "/"
			c.Secure = true
		}
		peer.SetCookies(endpoint, cookies)
		client.Jar = peer
		request(api+"/session", nil, "", 200)
		client.Jar = old
		return peer
	}
	checkRevoked := func(peer http.CookieJar) {
		active := client.Jar
		client.Jar = peer
		request(archiveURL, nil, "", 401)
		request(api+"/session", nil, "", 401)
		client.Jar = active
	}
	retired := forkSession()
	csrf = post(api+"/auth/renew", obj{})["csrf"].(string)
	checkRevoked(retired)
	renewed := forkSession()
	check(bytes.Equal(zipData, request(archiveURL, nil, "", 200)), "archive changed on renewal")
	post(api+"/auth/logout", obj{})
	checkRevoked(renewed)
	request(reviewURL, nil, "", 401)
	request(archiveURL, nil, "", 401)
	// Keep a valid cookie across the stopped-state restore. A new local TLS
	// certificate and a fresh login must be necessary to see the same work.
	post(api+"/auth/login", obj{"name": "operator", "password": password})
	actor := jsonObject(request(api+"/session", nil, "", 200))["user"].(obj)["id"].(string)
	must(srv.Process.Signal(os.Interrupt))
	must(srv.Wait())
	// Exercise the sealed window through the packaged CLI. The existing test
	// client deadline bounds this sample only. It is not a production SLO.
	window := read(filepath.Join(dir, "http.jsonl"))
	measure := func(args ...string) []byte {
		report := cmd(append([]string{"service-report", "-commit", v["commit"].(string), "-digest", digest(window)}, args...)...)
		report.Stdin = bytes.NewReader(window)
		out, err := report.Output()
		must(err)
		return out
	}
	summary := jsonObject(measure("-min-success", "1", "-error-bps", "0", "-p95-ms", "10000"))
	check(summary["state"] == "within_sample_limits" && summary["streams"].(float64) >= 1 && summary["unauthorized_or_forbidden"].(float64) >= 6, "missing service observations")
	spans := measure("-otlp")
	check(bytes.Count(spans, []byte(`"resourceSpans"`)) == int(summary["responses"].(float64)), "lost spans")
	for _, s := range []string{password, csrf, scope, base, "__Host-minka", "/api/v1/"} {
		check(s != "" && !bytes.Contains(window, []byte(s)) && !bytes.Contains(spans, []byte(s)), "raw HTTP data in traces")
	}
	// A valid operator build and session must never produce an OAuth
	// receipt for a local-only workflow.
	negative := cmd("access-evidence", "-state", "control", "-workspace", w, "-project", p, "-actor", actor, "-login", "google", "-digest", digest(window))
	negative.Stdin = bytes.NewReader(window)
	badReceipt, err := negative.Output()
	refused, ok := err.(*exec.ExitError)
	check(ok && refused.ExitCode() == 1 && len(badReceipt) == 0 && bytes.Contains(refused.Stderr, []byte("ineligible or incomplete observation")), "local session misrepresented as provider sign-in")
	checkpoint := func(args ...string) obj {
		out, err := cmd(append([]string{"snapshot"}, args...)...).Output()
		must(err)
		return jsonObject(out)
	}
	copy := checkpoint("create", "-state", "control", "-out", "frozen")
	pin := copy["digest"].(string)
	check(copy["runs"] == float64(1) && copy["ledgers"] == float64(1), "checkpoint did not include the admitted run")
	check(checkpoint("verify", "-from", "frozen", "-digest", pin)["digest"] == pin, "invalid snapshot receipt")
	check(checkpoint("restore", "-from", "frozen", "-digest", pin, "-out", "recovered")["digest"] == pin, "restore drift")
	reader := cmd("serve", "-listen", "127.0.0.1:0", "-state", "recovered")
	stdout, e := reader.StdoutPipe()
	must(e)
	must(reader.Start())
	defer func() {
		if reader.ProcessState == nil {
			_ = reader.Process.Signal(os.Interrupt)
			_ = reader.Wait()
		}
	}()
	line, e = bufio.NewReader(stdout).ReadString('\n')
	must(e)
	fields = strings.Fields(line)
	check(len(fields) > 3 && strings.HasPrefix(fields[2], "https://127.0.0.1:"), "invalid recovery endpoint")
	base = fields[2]
	roots := x509.NewCertPool()
	leaf := read(filepath.Join(dir, "recovered", "loopback.crt"))
	check(!bytes.Equal(leaf, read(filepath.Join(dir, "control", "loopback.crt"))) && roots.AppendCertsFromPEM(leaf), "TLS key reused")
	if *requireUI {
		stale, err := publicCheck().Output()
		failed, ok := err.(*exec.ExitError)
		check(ok && failed.ExitCode() == 1 && len(stale) == 0 && bytes.Contains(failed.Stderr, []byte("TLS verification failed")), "old trust anchor accepted at restored origin")
	}
	nextTransport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots}}
	defer nextTransport.CloseIdleConnections()
	client.Transport = nextTransport
	check(len(client.Jar.Cookies(endpoint)) > 0, "no active cookie to test")
	request(api+"/session", nil, "", 401)
	csrf = post(api+"/auth/login", obj{"name": "operator", "password": password})["csrf"].(string)
	check(bytes.Equal(zipData, request(archiveURL, nil, "", 200)), "restored design changed")
	check(get(path)["ticket"].(obj)["run_id"] == view["ticket"].(obj)["run_id"] && len(get(scope + "/snapshot")["tickets"].([]any)) == 1, "restore created duplicate work")
	post(api+"/auth/logout", obj{})
	must(reader.Process.Signal(os.Interrupt))
	must(reader.Wait())
	fmt.Println(string(data(obj{"intake_smoke": intake, "old_tls_refused": *requireUI, "local_as_provider_refused": true, "http_sample": summary, "otlp_redaction_checked": true, "snapshot_digest": pin, "restored_session": 401, "restored_same_design_and_run": true, "operator_commit": v["commit"], "go": v["go"], "tls": "verified loopback", "ui_verified": uiVerified, "tracker": "local", "tickets": 1, "phases": 7, "engine": "queued", "design": "manual", "manifest": links["manifest"], "verified_files": len(files), "archive_digest": digest(zipData), "archive_verified": true, "sse": "resumed", "live_design_event": received, "logged_out_export": 401, "retired_session": 401, "revoked_session": 401, "worker_authorized": false, "provider_turns": 0, "ledger_events": len(activity["events"].([]any)), "attempts": len(activity["attempts"].([]any))})))
}
