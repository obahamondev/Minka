// Package pilot implements one bounded, deterministic generator. It never
// evaluates ticket text as code or downloads a repository.
package pilot

import (
	"fmt"
	"github.com/obahamondev/Minka/internal/domain"
	"go/format"
	"regexp"
	"strings"
)

type Criterion struct {
	ID      string `json:"id"`
	Request string `json:"request"`
	Code    int    `json:"status"`
	Status  string `json:"json_status,omitempty"`
	Check   string `json:"check"`
}
type Architecture struct {
	Runtime, Artifact, Target, Data, Migration, Security, Risk, Rollback, Rationale string
	Alternatives                                                                    []string
}
type Plan struct {
	NoStore      bool `json:",omitempty"`
	Ticket       string
	Revision     string
	Markdown     string
	Architecture Architecture
	Acceptance   []Criterion
	Tasks        []string
	Budget       domain.Budget
}

var endpoint = regexp.MustCompile("^GET (/[a-z][a-z0-9_-]{0,40}) returns 200 with a JSON status of ([a-z][a-z0-9_-]{0,23})$")

// Contract derives independent assertions from the bounded input language.
// A model has no authority to remove or modify an expected response.
func Contract(i domain.Item) ([]Criterion, error) {
	if e := i.Validate(); e != nil {
		return nil, e
	}
	if i.Disposition() != "ready" || len(i.BlockedBy) > 0 {
		return nil, domain.ErrWait
	}
	return parseRequirement(i.Body)
}

// ReviewRequirement checks exact text and fingerprints the independent
// tests without constructing a ticket or authorizing any work.
func ReviewRequirement(text string) ([]Criterion, string, error) {
	checks, err := parseRequirement(text)
	if err != nil {
		return nil, "", err
	}
	source, err := testSource(checks)
	if err != nil {
		return nil, "", err
	}
	return checks, domain.Hash(source), nil
}

func parseRequirement(text string) ([]Criterion, error) {
	m := endpoint.FindStringSubmatch(text)
	if m == nil {
		return nil, fmt.Errorf("unsupported requirement, needs input: %w", domain.ErrWait)
	}
	path, value := m[1], m[2]
	return []Criterion{{"AC-01", "GET " + path, 200, value, "TestReadiness"}, {"AC-02", "POST " + path, 405, "", "TestMethod"}, {"AC-03", "GET " + path + "/missing", 404, "", "TestUnknown"}}, nil
}

func Specify(i domain.Item, b domain.Budget) (Plan, error) {
	checks, e := Contract(i)
	if e != nil {
		return Plan{}, e
	}
	if !b.Valid() {
		return Plan{}, domain.ErrWait
	}
	path, value := strings.TrimPrefix(checks[0].Request, "GET "), checks[0].Status
	return Plan{
		Ticket: i.Ref.Key(), Revision: i.Revision,
		Markdown:     fmt.Sprintf("# %s\n\n## Outcome\nExpose a readiness signal on the local HTTP service.\n\n## Requirements and acceptance\n- AC-01: GET %s returns 200, application/json and status %q.\n- AC-02: POST %s returns 405.\n- AC-03: GET %s/missing returns 404.\n\n## Boundaries\nNo database, remote checks, credentials or public listener. This does not certify downstream dependencies.\n\n## Risk and rollout\nLow risk. Build for local verification only. Discard the standalone binary to roll back.\n", i.External, path, value, path, path),
		Architecture: Architecture{"go", "binary", "local", "none", "none", "loopback only", "low", "discard local binary", "Standard library HTTP routing covers the three observable checks.", []string{"A separate proxy would require another process."}},
		Acceptance:   checks,
		Tasks:        []string{"generate-handler", "compile", "verify-http-contract"}, Budget: b}, nil
}
func (p Plan) Validate() error {
	a := p.Architecture
	if !domain.Digest(p.Ticket) || !domain.ID(p.Revision) || p.Markdown == "" || a.Risk == "" || a.Target != "local" || a.Rollback == "" || a.Rationale == "" || len(a.Alternatives) == 0 || a.Security == "" || a.Migration != "none" || !p.Budget.Valid() || len(p.Acceptance) != 3 {
		return domain.ErrInvalid
	}
	c := p.Acceptance[0]
	if !endpoint.MatchString(c.Request+" returns 200 with a JSON status of "+c.Status) || c.ID != "AC-01" || c.Code != 200 || c.Check != "TestReadiness" {
		return domain.ErrInvalid
	}
	path := strings.TrimPrefix(c.Request, "GET ")
	if p.Acceptance[1] != (Criterion{"AC-02", "POST " + path, 405, "", "TestMethod"}) || p.Acceptance[2] != (Criterion{"AC-03", "GET " + path + "/missing", 404, "", "TestUnknown"}) {
		return domain.ErrInvalid
	}
	return nil
}

const Module = "module example.invalid/readiness\n\ngo 1.26.0\n"

// Source and Tests are separate projections of the approved criteria.
// No model, free-form source, shell command or pre-existing file is accepted.
func Source(p Plan) ([]byte, error) {
	if e := p.Validate(); e != nil {
		return nil, e
	}
	c := p.Acceptance[0]
	extra := ""
	if p.NoStore {
		extra = "w.Header().Set(\"Cache-Control\",\"no-store\")\n"
	}
	return format.Source([]byte(fmt.Sprintf(`package main
import("encoding/json";"log";"net/http";"time")
func routes()http.Handler{
 mux:=http.NewServeMux()
 mux.HandleFunc(%q,func(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Content-Type","application/json")
 %sif err:=json.NewEncoder(w).Encode(map[string]string{"status":%q});err!=nil{log.Print("write failed")}
 })
 return mux
}
func main(){
 server:=&http.Server{Addr:"127.0.0.1:8080",Handler:routes(),ReadHeaderTimeout:5*time.Second}
 log.Fatal(server.ListenAndServe())
}
`, c.Request, extra, c.Status)))
}
func Tests(p Plan) ([]byte, error) {
	if e := p.Validate(); e != nil {
		return nil, e
	}
	return testSource(p.Acceptance)
}

func ContractTests(i domain.Item) ([]byte, error) {
	checks, e := Contract(i)
	if e != nil {
		return nil, e
	}
	return testSource(checks)
}
func testSource(checks []Criterion) ([]byte, error) {
	var s strings.Builder
	s.WriteString(`package main
import("testing";"net/http/httptest";"encoding/json")
`)
	for _, c := range checks {
		method, path, _ := strings.Cut(c.Request, " ")
		fmt.Fprintf(&s, `func %s(t *testing.T){
 w:=httptest.NewRecorder()
 routes().ServeHTTP(w,httptest.NewRequest(%q,%q,nil))
 if w.Code!=%d{t.Fatalf("%s: got HTTP %%d",w.Code)}
`, c.Check, method, path, c.Code, c.ID)
		if c.Status != "" {
			fmt.Fprintf(&s, `var got map[string]string
 if w.Header().Get("Content-Type")!="application/json"||json.Unmarshal(w.Body.Bytes(),&got)!=nil||got["status"]!=%q{t.Fatalf("AC-01: unexpected response %%s",w.Body)}
`, c.Status)
		}
		s.WriteString("}\n")
	}
	return format.Source([]byte(s.String()))
}
