package console

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/obahamondev/Minka/internal/domain"
)

func (c *Server) routes() {
	c.route("GET "+api+"/onboarding", "", onboarding)
	c.route("GET "+api+"/workspaces", "", workspaces)
	c.route("POST "+api+"/workspaces", "", createWorkspace)
	c.route("POST "+ws+"/select", "viewer", selectWorkspace)
	c.route("GET "+ws+"/projects", "viewer", projects)
	c.route("POST "+ws+"/projects", "admin", createProject)
	c.route("GET "+ws+"/members", "owner", members)
	c.route("POST "+ws+"/members", "owner", grant)
	c.route("POST "+project+"/select", "viewer", selectProject)
	c.route("POST "+project+"/configure", "admin", configure)
	c.route("POST "+project+"/configure/preview", "admin", previewPolicy)
	c.route("GET "+project+"/guardrails", "admin", guardrails)
	c.route("POST "+project+"/guardrails/{id}/decision", "admin", decidePolicy)
	c.route("GET "+project+"/connection", "editor", connection)
	c.route("POST "+project+"/connection", "editor", probe)
	c.route("POST "+project+"/tracker/sync", "editor", startTrackerSync)
	c.route("GET "+project+"/tracker/sync", "editor", trackerSync)
	c.route("GET "+project+"/tracker/bindings", "editor", trackerOptions)
	c.route("POST "+project+"/tracker/imports/preview", "editor", importObservation(true))
	c.route("POST "+project+"/tracker/imports", "editor", importObservation(false))
	c.route("GET "+project+"/tickets/preview", "editor", savedIssuePreview)
	c.route("POST "+project+"/tickets/preview", "editor", preview)
	c.route("POST "+project+"/tickets/confirm", "editor", confirm)
	c.route("GET "+project+"/timeline", "viewer", timeline)
	c.route("POST "+project+"/timeline/export", "admin", exportTimeline)
	c.route("GET "+project+"/snapshot", "viewer", snapshot)
	c.route("GET "+project+"/metrics", "viewer", measurements)
	c.mux.HandleFunc("GET "+project+"/events", c.events)
	c.route("GET "+ticket, "viewer", inspect)
	c.route("GET "+ticket+"/activity", "viewer", activity)
	c.route("GET "+ticket+"/thread", "viewer", thread)
	c.route("POST "+ticket+"/sync", "editor", issueAction(false))
	c.route("POST "+ticket+"/publish", "editor", issueAction(true))
	c.route("GET "+ticket+"/revisions", "viewer", revisions)
	c.route("POST "+ticket+"/transitions/preview", "editor", previewGuidance)
	c.route("POST "+ticket+"/transitions", "editor", guide)
	c.route("POST "+ticket+"/guidance/preview", "editor", previewGuidance)
	c.route("GET "+ticket+"/governance", "viewer", governance)
	c.route("POST "+ticket+"/guidance", "editor", guide)
	c.route("POST "+ticket+"/designs/preview", "editor", importDesign)
	c.route("POST "+ticket+"/designs", "editor", importDesign)
	c.mux.HandleFunc("GET "+ticket+"/proposals/{request}/{revision}/{digest}/{file}", c.exportDesign)
	c.mux.HandleFunc("GET "+ticket+"/designs/{revision}/{digest}/{file}", c.exportDesign)
	c.route("GET "+project+"/inbox", "viewer", inbox)
	c.route("GET "+project+"/inbox/index", "viewer", reviewIndex)
	c.route("GET "+project+"/inbox/{id}", "viewer", reviewDetail)
	c.route("POST "+project+"/inbox/{id}/decision", "editor", decide)
}

func clean(s string, max int, multiline bool) bool {
	if s == "" || strings.TrimSpace(s) != s || !utf8.ValidString(s) || len(s) > max || domain.Sensitive([]byte(s)) {
		return false
	}
	return strings.IndexFunc(s, func(r rune) bool {
		if multiline && (r == '\n' || r == '\t') {
			return false
		}
		return unicode.IsControl(r) || unicode.In(r, unicode.Cf)
	}) < 0
}

var ranks = map[string]int{"viewer": 1, "editor": 2, "admin": 3, "owner": 4}

// Editor and viewer membership alone never opens every project. A separate
// project grant is required. Workspace owners and admins inherit all projects.
const projectRole = `CASE WHEN m.role IN ('owner','admin') THEN m.role ELSE x.role END`
const projectJoins = ` FROM projects p JOIN members m ON m.workspace=p.workspace
 LEFT JOIN project_members x ON x.workspace=p.workspace AND x.project=p.id AND x.user_id=m.user_id `

func (q *request) authorize(required string) error {
	if required == "" && q.w == "" && q.p == "" && q.t == "" {
		return nil
	}
	if ranks[required] == 0 || q.w == "" {
		return domain.ErrDenied
	}
	var err error
	if q.p == "" {
		err = q.tx.QueryRow("SELECT role FROM members WHERE workspace=? AND user_id=?", q.w, q.who.User.ID).Scan(&q.role)
	} else {
		err = q.tx.QueryRow("SELECT COALESCE("+projectRole+",'')"+projectJoins+"WHERE p.workspace=? AND p.id=? AND m.user_id=?", q.w, q.p, q.who.User.ID).Scan(&q.role)
	}
	if err != nil {
		return err
	}
	if ranks[q.role] == 0 {
		return errScope
	}
	if ranks[q.role] < ranks[required] {
		return domain.ErrDenied
	}
	return nil
}

func workspaces(q *request) (any, error) {
	rows, err := q.tx.Query(`SELECT w.id,w.name,m.role,w.version FROM workspaces w JOIN members m ON w.id=m.workspace WHERE user_id=? ORDER BY w.name,w.id`, q.who.User.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []object{}
	for rows.Next() {
		var id, name, role string
		var version int64
		if err = rows.Scan(&id, &name, &role, &version); err != nil {
			return nil, err
		}
		out = append(out, object{"id": id, "name": name, "role": role, "membership_version": version})
	}
	return object{"workspaces": out}, rows.Err()
}
func projects(q *request) (any, error) {
	rows, err := q.tx.Query("SELECT p.id,p.name,p.version,"+projectRole+projectJoins+"WHERE p.workspace=? AND m.user_id=? AND "+projectRole+" IS NOT NULL ORDER BY p.name,p.id", q.w, q.who.User.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []object{}
	for rows.Next() {
		var id, name, role string
		var v int64
		if err = rows.Scan(&id, &name, &v, &role); err != nil {
			return nil, err
		}
		out = append(out, object{"id": id, "name": name, "role": role, "version": v})
	}
	return object{"projects": out}, rows.Err()
}

func (q *request) choose() error {
	_, e := q.tx.Exec(`INSERT INTO choices VALUES(?,?,NULLIF(?,''))
 ON CONFLICT(user_id) DO UPDATE SET workspace=excluded.workspace,project=excluded.project`, q.who.User.ID, q.w, q.p)
	return e
}
func createWorkspace(q *request) (any, error) {
	var v struct {
		Name string `json:"name"`
	}
	if q.decode(&v) != nil || !clean(v.Name, 100, false) {
		return nil, domain.ErrInvalid
	}
	q.w = rand.Text()
	if _, err := q.tx.Exec("INSERT INTO workspaces(id,name,owner_id) VALUES(?,?,?)", q.w, v.Name, q.who.User.ID); err != nil {
		return nil, domain.ErrConflict
	}
	if _, err := q.tx.Exec("INSERT INTO members VALUES(?,?,'owner')", q.w, q.who.User.ID); err != nil {
		return nil, err
	}
	return object{"workspace": q.w, "role": "owner", "next": "create_project"}, q.choose()
}
func createProject(q *request) (any, error) {
	var v struct {
		Name string `json:"name"`
	}
	if q.decode(&v) != nil || !clean(v.Name, 100, false) {
		return nil, domain.ErrInvalid
	}
	q.p = rand.Text()
	if _, err := q.tx.Exec("INSERT INTO projects(workspace,id,name) VALUES(?,?,?)", q.w, q.p, v.Name); err != nil {
		return nil, domain.ErrConflict
	}
	if err := q.choose(); err != nil {
		return nil, err
	}
	return object{"workspace": q.w, "project": q.p, "version": 0, "next": "configure_project"}, q.emit(0, "project_created", "intake", "unconfigured", domain.Key(q.w, q.p))
}
func selectWorkspace(q *request) (any, error) {
	if q.p != "" || q.decode(&struct{}{}) != nil {
		return nil, domain.ErrInvalid
	}
	return object{"workspace": q.w, "role": q.role, "next": "create_or_select_project"}, q.choose()
}
func selectProject(q *request) (any, error) {
	if q.decode(&struct{}{}) != nil {
		return nil, domain.ErrInvalid
	}
	return object{"workspace": q.w, "project": q.p, "role": q.role}, q.choose()
}

// A grant is a full replacement for one member. Removing or downgrading a
// grant also clears previous project selections and all old project rights.
func grant(q *request) (any, error) {
	var v struct {
		Name     string   `json:"name"`
		Role     string   `json:"role"`
		Projects []string `json:"projects"`
		Expected *int64   `json:"expected_version"`
	}
	if q.decode(&v) != nil || v.Expected == nil || *v.Expected < 0 || !userName.MatchString(v.Name) || v.Role == "owner" || (ranks[v.Role] == 0 && v.Role != "remove") || len(v.Projects) > 128 ||
		(v.Role == "viewer" || v.Role == "editor") != (len(v.Projects) > 0) {
		return nil, domain.ErrInvalid
	}
	var uid string
	if err := q.tx.QueryRow("SELECT id FROM users WHERE name=?", v.Name).Scan(&uid); err != nil {
		return nil, err
	}
	if uid == q.who.User.ID {
		return nil, domain.ErrDenied
	}
	var version int64
	if e := q.tx.QueryRow("UPDATE workspaces SET version=version+1 WHERE id=? AND version=? RETURNING version", q.w, *v.Expected).Scan(&version); errors.Is(e, sql.ErrNoRows) {
		return nil, domain.ErrStale
	} else if e != nil {
		return nil, e
	}
	if _, err := q.tx.Exec("DELETE FROM connections WHERE workspace=? AND actor=?", q.w, uid); err != nil {
		return nil, err
	}
	if _, err := q.tx.Exec("DELETE FROM choices WHERE workspace=? AND user_id=?", q.w, uid); err != nil {
		return nil, err
	}
	if _, err := q.tx.Exec("DELETE FROM members WHERE workspace=? AND user_id=? AND role!='owner'", q.w, uid); err != nil {
		return nil, err
	}
	if v.Role != "remove" {
		if _, err := q.tx.Exec("INSERT INTO members VALUES(?,?,?)", q.w, uid, v.Role); err != nil {
			return nil, err
		}
		for _, p := range v.Projects {
			if _, err := q.tx.Exec("INSERT INTO project_members VALUES(?,?,?,?)", q.w, p, uid, v.Role); err != nil {
				return nil, domain.ErrInvalid
			}
		}
	}
	if e := q.expireRequests(uid); e != nil {
		return nil, e
	}
	return object{"workspace": q.w, "version": version, "user_id": uid, "role": v.Role, "projects": v.Projects}, nil
}

func onboarding(q *request) (any, error) {
	var p sql.NullString
	e := q.tx.QueryRow("SELECT workspace,project FROM choices WHERE user_id=?", q.who.User.ID).Scan(&q.w, &p)
	if errors.Is(e, sql.ErrNoRows) {
		return object{"next": "create_or_select_workspace"}, nil
	}
	if e != nil {
		return nil, e
	}
	q.p = p.String
	if e = q.authorize("viewer"); errors.Is(e, sql.ErrNoRows) || errors.Is(e, errScope) {
		return object{"next": "create_or_select_workspace"}, nil
	} else if e != nil {
		return nil, e
	}
	out := object{"workspace": q.w, "role": q.role, "next": "create_or_select_project"}
	if q.p == "" {
		return out, nil
	}
	out["project"] = q.p
	plan, err := q.plan(0)
	if errors.Is(err, sql.ErrNoRows) {
		out["next"] = "configure_project"
		out["version"] = 0
		if ranks[q.role] < ranks["admin"] {
			out["next"] = "ask_administrator"
		}
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	out["version"], out["plan"] = plan.Version, plan
	if dst, e := q.evidenceTarget(plan); e != nil {
		return nil, e
	} else if dst != nil {
		out["evidence_target"] = dst
	}
	if ranks[q.role] < ranks["editor"] {
		out["next"] = "view_project"
		return out, nil
	}
	link, e := q.connection(plan)
	if e != nil {
		return nil, e
	}
	out["connection"], out["next"] = link, link.Next
	var t string
	e = q.tx.QueryRow("SELECT id FROM tickets WHERE workspace=? AND project=? AND creator=? AND version=? ORDER BY created DESC,rowid DESC LIMIT 1", q.w, q.p, q.who.User.ID, plan.Version).Scan(&t)
	if e == nil {
		out["last_ticket"] = t
		out["next"] = "inspect_ticket"
	} else if !errors.Is(e, sql.ErrNoRows) {
		return nil, e
	}
	var digest string
	var draft []byte
	var expires int64
	e = q.tx.QueryRow("SELECT digest,draft,expires FROM previews WHERE workspace=? AND project=? AND author=? AND version=?", q.w, q.p, q.who.User.ID, plan.Version).Scan(&digest, &draft, &expires)
	if e == nil {
		var d Draft
		if domain.Strict(draft, &d) != nil {
			return nil, domain.ErrCorrupt
		}
		out["draft"] = d
		out["next"] = "refresh_preview"
		if plan.Config.Tracker != "local" && !link.MayRequest {
			out["next"] = link.Next
		} else if expires > q.now && digest == q.previewID(plan, d) {
			out["preview"] = digest
			out["expires"] = expires
			out["next"] = "confirm_ticket"
		}
	} else if !errors.Is(e, sql.ErrNoRows) {
		return nil, e
	}
	return out, nil
}
