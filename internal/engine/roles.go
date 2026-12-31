package engine

import (
	"encoding/json"
	"reflect"
	"strings"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
)

type object = map[string]any
type QAPlan struct{ Criteria []phase.Criterion }

// Closed schemas for controller-owned role outputs. Keep
// required keys in declaration order and represent nil numbers explicitly.
func schema(t reflect.Type) (object, error) {
	switch t.Kind() {
	case reflect.Struct:
		props := object{}
		keys := make([]string, 0, t.NumField())
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "" {
				name = f.Name
			}
			if !f.IsExported() || f.Anonymous || name == "-" || props[name] != nil {
				return nil, domain.ErrInvalid
			}
			sub, e := schema(f.Type)
			if e != nil {
				return nil, e
			}
			keys = append(keys, name)
			props[name] = sub
		}
		return object{"type": "object", "required": keys, "properties": props, "additionalProperties": false}, nil
	case reflect.Slice:
		sub, e := schema(t.Elem())
		if e != nil {
			return nil, e
		}
		return object{"type": "array", "items": sub}, nil
	case reflect.String:
		return object{"type": "string"}, nil
	case reflect.Bool:
		return object{"type": "boolean"}, nil
	case reflect.Int, reflect.Int64:
		return object{"type": "integer"}, nil
	case reflect.Pointer:
		if t.Elem().Kind() == reflect.Int64 {
			return object{"type": []string{"integer", "null"}}, nil
		}
	}
	return nil, domain.ErrInvalid
}
func NewRole(instruction string, result any) (Role, error) {
	if result == nil || instruction == "" || domain.Sensitive([]byte(instruction)) {
		return Role{}, domain.ErrDenied
	}
	shape, e := schema(reflect.TypeOf(result))
	if e != nil {
		return Role{}, e
	}
	data, e := json.Marshal(shape)
	return Role{Instruction: instruction, Schema: data}, e
}

// Fixed role instructions are hashed with their output schemas. Project
// settings are data and must never expand tool permissions.
func projectRoles(p phase.Policy, build string) (map[string]Role, error) {
	raw, e := json.Marshal(struct {
		Policy phase.Policy
		Build  string
	}{p, build})
	if e != nil {
		return nil, e
	}
	roles := map[string]Role{}
	for id, def := range map[string]struct {
		instructions string
		out          any
	}{
		"triage":      {"Classify the work item. Preserve native priority. Cite input evidence and record exclusions, dependencies and unanswered questions. Choose implement, needs_input, investigate, split, duplicate or reject. Never change files or perform an external action.", phase.Triage{}},
		"investigate": {"Investigate read-only. Report the supported findings and references, unknowns and a narrow next action. Do not implement or publish changes.", Fact{}},
		"spec":        {"Design the requested behavior and explicit non-goals. Record alternatives, security, risks, migration safety and recovery. Map each observable criterion to an approved check and task. Preserve the exact ticket revision, constraints and budget. " + phase.DesignInstruction + "Use only this operator policy: " + string(raw), phase.Design{}},
		"implement":   {"Implement only the approved scope in /work. Address any prior findings. Do not modify protected files, commit, deploy, access secrets or invoke external services. Return a factual summary and file references. Independent workers inspect changes and own all checks.", Fact{}},
		"qa_plan":     {"Read independently. Return each original criterion unmodified and in order. The protected runner resolves Check against the approved test catalog. Do not copy developer claims or run shell commands.", QAPlan{}},
		"review":      {"Read independently. Review the candidate patch against each requirement. Check for security or scope regressions. Use the exact SHA and qa_evidence_digest. Use pass, changes_requested or blocked. Associate each finding with a changed path, line, severity and criterion. Never modify files or waive a check.", phase.Review{}},
	} {
		role, err := NewRole(def.instructions, def.out)
		if err != nil {
			return nil, err
		}
		roles[id] = role
	}
	return roles, nil
}
