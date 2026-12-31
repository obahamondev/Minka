package portable

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

// Observation is a read-only projection for the inspector. Never accept one
// as a request, receipt, approval or authorization to execute a worker.
type Observation struct {
	Schema       string     `json:"schema"`
	Source       string     `json:"source"`
	Locale       string     `json:"locale"`
	Ticket       string     `json:"ticket,omitempty"`
	Revision     string     `json:"revision,omitempty"`
	Status       string     `json:"status"`
	Next         string     `json:"next"`
	Checks       []Check    `json:"checks"`
	Manifest     string     `json:"manifest_digest,omitempty"`
	Candidate    string     `json:"candidate_digest,omitempty"`
	Deadline     *time.Time `json:"decision_deadline,omitempty"`
	Tokens       *int64     `json:"observed_tokens"`
	SettledUSD   *float64   `json:"settled_usd"`
	EstimatedUSD *float64   `json:"estimated_usd"`
	Commit       string     `json:"candidate_sha,omitempty"`
	Actions      string     `json:"actions_url,omitempty"`
	Proof        string     `json:"receipt_digest,omitempty"`
}

type Check struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	State  string `json:"state"`
	Tokens *int64 `json:"observed_tokens,omitempty"`
}

func (v Observation) text(en, es string) string {
	if v.Locale == "es" {
		return es
	}
	return en
}
func (v *Observation) check(id, en, es, state string, tokens *int64) {
	v.Checks = append(v.Checks, Check{id, v.text(en, es), state, tokens})
}

func observation(source, locale string) Observation {
	return Observation{Schema: "minka.portable.observation.v1", Source: source, Locale: locale}
}

// DiagnosticView consumes the result of this invocation only. Project
// positive capabilities individually, never infer allowance from login or
// report a skipped downstream check as an explicit provider denial.
func (r Report) DiagnosticView(locale string) Observation {
	v := observation("macos_preflight", locale)
	v.Status = "blocked"
	v.Next = v.text("Review the blocked check before proceeding.", "Revisa la comprobación bloqueada antes de continuar.")
	check := func(id, en, es string, ok, failed bool) {
		state := "not_checked"
		if ok {
			state = "verified"
		} else if failed {
			state = "blocked"
		}
		v.check(id, en, es, state, nil)
	}
	a := r.App
	check("platform", "macOS worker", "Worker de macOS", r.Signed || r.Stage == "official-cli" || r.Stage == "code-signature", r.Stage == "macos-required")
	check("executable", "Signed OpenAI executable", "Ejecutable firmado de OpenAI", r.Signed, r.Stage == "official-cli" || r.Stage == "code-signature")
	check("sandbox", "Sandbox canaries", "Pruebas de aislamiento", r.Canaries, r.Stage == "seatbelt-canaries")
	check("protocol", "App Server connection", "Conexión a App Server", a.Initialized, r.Stage == "initialize" || r.Stage == "app-server")
	changed := a.Blocked == "identity_changed" || a.Blocked == "account_changed" || a.Blocked == "usage_owner_mismatch" || a.Blocked == "unexpected_routing_update" || a.Blocked == "missing_routing_owner"
	current := a.ChatGPT && !changed && (!a.RoutingReady || a.RoutingRechecked)
	check("identity", "ChatGPT account", "Cuenta de ChatGPT", current, changed || r.Stage == "account/read" || r.Stage == "configRequirements/read")
	check("model", "Selected model and effort", "Modelo y esfuerzo seleccionados", a.ModelAndEffort, r.Stage == "model/list")
	usage := "not_checked"
	if changed {
		usage = "unknown"
	} else if a.IncludedUsage && current {
		usage = "verified"
	} else if a.Blocked == "allowance_denied" || a.Blocked == "quota" {
		usage = "blocked"
	} else if r.Stage == "account/rateLimits/read" {
		usage = "unknown"
	}
	v.check("allowance", "Included usage", "Uso incluido", usage, nil)
	check("profile", "Read-only profile", "Perfil de solo lectura", a.ProfileAllowed, r.Stage == "permissionProfile/list")
	check("isolation", "Isolated tool catalog", "Catálogo de herramientas aislado", a.IsolatedTools, r.Stage == "thread/start" || r.Stage == "effective-profile")
	check("tools", "No MCP registrations in this thread", "Sin registros MCP en este hilo", a.NoMCP, r.Stage == "mcpServerStatus/list")
	check("thread", "Restricted empty thread", "Hilo vacío restringido", a.RestrictedThread, r.Stage == "thread/start" || r.Stage == "effective-profile")
	// Only constant labels and guidance are exported. Never publish paths,
	// private IDs, a profile, account hashes or the provider's catalog.
	switch {
	case r.Stage == "macos-required":
		v.Next = v.text("Use the approved Mac for this pilot.", "Usa el Mac autorizado para este piloto.")
	case a.Blocked == "signed_out" || a.Blocked == "not_chatgpt":
		v.Next = v.text("Check ChatGPT sign-in in the approved CLI profile.", "Comprueba el inicio de sesión de ChatGPT en el perfil autorizado de la CLI.")
	case a.Blocked == "account_routing_error":
		v.Next = v.text("Check workspace routing and service availability.", "Comprueba la ruta del espacio de trabajo y la disponibilidad del servicio.")
	case a.Blocked == "account_request_rejected" || a.Blocked == "account_rpc_incompatible":
		v.Next = v.text("Verify the selected account and App Server protocol.", "Verifica la cuenta seleccionada y el protocolo de App Server.")
	case a.Blocked == "isolation_unconfirmed":
		v.Next = v.text("Use an approved App Server that confirms isolated dynamic tools.", "Usa un App Server autorizado que confirme las herramientas dinámicas aisladas.")
	case a.MCPInventory == "registered":
		v.Next = v.text("Stop. The isolated thread still has MCP registrations.", "Detente. El hilo aislado conserva registros MCP.")
	case r.Stage == "mcpServerStatus/list":
		v.Next = v.text("Stop. An empty MCP inventory could not be verified.", "Detente. No se pudo verificar un inventario MCP vacío.")
	case a.Blocked == "managed_policy":
		v.Next = v.text("Ask the administrator to review the local policy.", "Solicita la revisión de la política local al administrador.")
	case changed:
		v.Next = v.text("Stop and verify the selected account and workspace.", "Detente y verifica la cuenta y el espacio de trabajo seleccionados.")
	case usage == "unknown" || usage == "blocked":
		v.Next = v.text("Wait for explicit confirmation of included usage.", "Espera la confirmación explícita de uso incluido.")
	case r.Stage == "catalog-only" && r.Signed && r.Canaries && a.Initialized && current && a.IncludedUsage:
		v.Status = "catalog_only"
		v.Next = v.text("Select an approved model for a separate preflight.", "Elige un modelo aprobado para la comprobación previa.")
	case r.Stage == "checked-without-turn" && r.Signed && r.Canaries && a.Initialized && current && a.RequirementsChecked && a.IsolatedTools && a.NoMCP && a.RestrictedThread && a.IncludedUsage && a.ModelAndEffort:
		v.Status = "checked_without_turn"
		v.Next = v.text("Review the ticket and budget before any model turn.", "Revisa el ticket y el presupuesto antes de iniciar un turno.")
	}
	return v
}

// Status reads only the pinned operator journal. It opens no model connection,
// creates no claim, repairs no missing file and never polls GitHub.
func (x Run) Status(pin, locale string) (Observation, error) {
	if locale != "en" && locale != "es" {
		return Observation{}, domain.ErrInvalid
	}
	s, err := x.open(pin)
	if err != nil {
		return Observation{}, err
	}
	defer s.Close()
	return journalView{state: s, ticket: s.item.External, revision: s.item.Revision,
		inspect: s.inspect, review: s.review, approval: s.approval}.read(locale)
}

// Status verifies both local bindings before reading a catalog ticket. The
// earlier pilot receipt cannot mark a catalog build or deployment successful.
func (x CatalogRun) Status(pin, locale string) (Observation, error) {
	if locale != "en" && locale != "es" {
		return Observation{}, domain.ErrInvalid
	}
	s, err := x.open(pin)
	if err != nil {
		return Observation{}, err
	}
	defer s.Close()
	return s.catalogView().read(locale)
}

type journalView struct {
	state
	ticket, revision string
	inspect          func() (Checkpoint, error)
	review           func() (record, string, error)
	approval         func(record, string) (decision, error)
}

func (s catalogState) catalogView() journalView {
	return journalView{state: s.state, ticket: "CAT-18", revision: "v1",
		inspect: func() (Checkpoint, error) {
			cp, e := s.inspectCatalog()
			return cp.Checkpoint, e
		}, review: s.reviewCatalog, approval: s.approved}
}

func (s journalView) read(locale string) (Observation, error) {
	cp := Checkpoint{Ticket: s.ticket, Revision: s.revision, Status: "prepared"}
	if _, err := s.Lstat("spec.started"); errors.Is(err, os.ErrNotExist) {
		if err = s.journalOrder(); err != nil {
			return Observation{}, err
		}
		return ticketView(cp, locale), nil
	} else if err != nil {
		return Observation{}, domain.ErrCorrupt
	}
	snapshot, err := s.inspect()
	if errors.Is(err, domain.ErrUnknown) {
		cp.Status = "reconcile"
		// A pending second turn does not erase the first measured turn.
		if spec, m, e := s.review(); e == nil {
			d, e := s.approval(spec, m)
			if e != nil {
				return Observation{}, e
			}
			cp.Spec, cp.Tokens, cp.Manifest, cp.Decision = spec.Proof, spec.Proof.Tokens, m, d.ID
		}
		return ticketView(cp, locale), nil
	}
	if err != nil {
		return Observation{}, err
	}
	var deadline *time.Time
	if snapshot.Development == nil {
		end := snapshot.Spec.Started.Add(30 * time.Minute)
		if snapshot.Decision != "" {
			d, e := s.approval(record{Proof: snapshot.Spec}, snapshot.Manifest)
			if e != nil || d.ID != snapshot.Decision || d.Subject != snapshot.Subject {
				return Observation{}, domain.ErrStale
			}
			end = d.Expires
		}
		deadline = &end
		if !time.Now().Before(end) {
			snapshot.Status = "window_expired"
		} else if snapshot.Tokens >= MaxTokens {
			snapshot.Status = "budget_exhausted"
		}
	}
	v := ticketView(snapshot, locale)
	v.Deadline = deadline
	return v, nil
}

func ticketView(cp Checkpoint, locale string) Observation {
	v := observation("local_journal", locale)
	v.Ticket, v.Revision, v.Status = cp.Ticket, cp.Revision, cp.Status
	v.Manifest, v.Candidate = cp.Manifest, cp.Candidate
	var spec, development *int64
	specState, reviewState, devState, ci := "not_observed", "not_observed", "not_observed", "not_checked"
	if cp.Spec.Tokens > 0 {
		spec = &cp.Spec.Tokens
		specState = "recorded"
		v.Tokens = &cp.Tokens
	}
	if cp.Decision != "" {
		reviewState = "recorded"
	}
	if cp.Development != nil {
		development = &cp.Development.Tokens
		devState = "recorded"
	}
	switch cp.Status {
	case "prepared":
		v.Next = v.text("Review the pinned ticket before SPEC.", "Revisa el ticket fijado antes de SPEC.")
	case "reconcile":
		if spec == nil {
			specState = "unknown"
		} else {
			devState = "unknown"
		}
		v.Next = v.text("Reconcile the outstanding claim and usage. Do not retry.", "Reconcilia el intento pendiente y su consumo. No lo repitas.")
	case "window_expired":
		if cp.Decision == "" {
			reviewState = "expired"
		}
		v.Next = v.text("Stop. The decision window has expired.", "Detente. Venció el plazo para la decisión.")
	case "budget_exhausted":
		v.Next = v.text("Stop. The ticket has reached its token limit.", "Detente. El ticket alcanzó el límite de tokens.")
	case "waiting_for_review":
		reviewState = "waiting"
		v.Next = v.text("Review all four views and the exact manifest.", "Revisa las cuatro vistas y el manifiesto exacto.")
	case "approved":
		v.Next = v.text("Check the approval window before Development.", "Comprueba la vigencia de la aprobación antes del desarrollo.")
	case "approval_expired":
		v.Next = v.text("Stop. Approval expired.", "Detente. La aprobación venció.")
	case "waiting_for_independent_ci":
		v.Next = v.text("Review the candidate and verify both Actions jobs on its exact SHA.", "Revisa el candidato y verifica ambos trabajos de Actions sobre su SHA exacto.")
	case "portable_checks_passed":
		v.Source = "github_receipt"
		ci = "verified"
		v.Next = v.text("Archive the receipt. This pilot grants no deployment authority.", "Archiva el recibo. Este piloto no autoriza despliegues.")
	}
	v.check("spec", "SPEC turn", "Turno de SPEC", specState, spec)
	v.check("review", "Human review", "Revisión humana", reviewState, nil)
	v.check("implement", "Development turn", "Turno de desarrollo", devState, development)
	v.check("build", "Independent build", "Compilación independiente", ci, nil)
	v.check("qa_review", "Independent QA", "QA independiente", ci, nil)
	deployment := "out_of_scope"
	if cp.Ticket == "CAT-18" {
		deployment = "not_checked"
	}
	v.check("deploy", "Deployment", "Despliegue", deployment, nil)
	return v
}

// ReceiptView never consumes a local or client-supplied receipt. Only a
// successful independent GitHub verification may mark the CI checks verified.
func (x Run) ReceiptView(ctx context.Context, pin, sha string, id int64, attempt int, locale string) (Observation, error) {
	if locale != "en" && locale != "es" {
		return Observation{}, domain.ErrInvalid
	}
	proof, e := x.Receipt(ctx, pin, sha, id, attempt)
	if e != nil {
		return Observation{}, e
	}
	v := ticketView(proof.Checkpoint, locale)
	v.Commit, v.Actions, v.Proof = proof.SHA, proof.URL, proof.Proof
	return v, nil
}
