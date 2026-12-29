//go:build linux

// Package codexpilot composes two scoped App Server sessions with the
// durable controller. It has no default credential or host-code path.
package codexpilot

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/engine"
	"github.com/obahamondev/Minka/internal/phase"
	"github.com/obahamondev/Minka/internal/pilot"
)

type object = map[string]any

// Closed schemas for the two controller-owned result structs. Keep
// required keys in declaration order and represent nil numbers explicitly.
func schema(t reflect.Type) (object, error) {
	switch t.Kind() {
	case reflect.Struct:
		props := object{}
		keys := make([]string, 0, t.NumField())
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() || f.Anonymous || f.Tag.Get("json") != "" {
				return nil, domain.ErrInvalid
			}
			sub, e := schema(f.Type)
			if e != nil {
				return nil, e
			}
			keys = append(keys, f.Name)
			props[f.Name] = sub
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
func role(instruction string, result any) (engine.Role, error) {
	shape, e := schema(reflect.TypeOf(result))
	if e != nil {
		return engine.Role{}, e
	}
	data, e := json.Marshal(shape)
	return engine.Role{Instruction: instruction, Schema: data}, e
}

func criteria(checks []pilot.Criterion) []phase.Criterion {
	var result []phase.Criterion
	for _, check := range checks {
		expected := fmt.Sprintf("HTTP %d", check.Code)
		if check.Status != "" {
			expected += " application/json status=" + check.Status
		}
		result = append(result, phase.Criterion{ID: check.ID, Input: check.Request, Expected: expected, Environment: "local", Check: check.Check})
	}
	return result
}

func policy(item domain.Item, b domain.Budget, cfg Config) (engine.AgentPolicy, error) {
	checks, e := pilot.Contract(item)
	if e != nil {
		return engine.AgentPolicy{}, e
	}
	project := phase.Policy{Project: item.Project, Base: engine.Base, Target: "local", AllowedFiles: []string{"main.go"}, Budget: b}
	for _, c := range checks {
		project.AllowedChecks = append(project.AllowedChecks, c.Check)
	}
	fixed, e := json.Marshal(object{"Project": item.Project, "Base": engine.Base, "Revision": item.Revision, "Budget": b, "Criteria": criteria(checks), "Data": "none", "Migration": "none", "MigrationCheck": "", "ForwardFix": "", "Build": "go-binary", "Artifact": "binary", "Target": "local", "Runtime": "go", "Staging": "local", "Production": "", "CostMicros": 0, "Risk": "low", "NewScope": false, "NewRegion": false, "ProductionChange": false, "Destructive": false})
	if e != nil {
		return engine.AgentPolicy{}, e
	}
	spec, e := role("Design a small Go HTTP service for this ticket. Read only. Do not invoke tools or change files. Explain the outcome, non-goals, alternatives, security and rollback. Use one implementation task with ID implement, no dependencies, Files [\"main.go\"] and all three criterion IDs. Require routes() http.Handler and a loopback-only server at 127.0.0.1:8080. No database, deployment or third-party modules. Keep these exact policy fields: "+string(fixed), phase.Design{})
	if e != nil {
		return engine.AgentPolicy{}, e
	}
	dev, e := role("Implement the approved design in /work/main.go only. Use package main, routes() http.Handler, a loopback listener at 127.0.0.1:8080 and Go standard library. Do not run commands, alter go.mod, write tests, commit, access secrets, use the network or deploy. Return a factual summary and file references in Evidence. A separate worker owns build and test.", engine.Fact{})
	if e != nil {
		return engine.AgentPolicy{}, e
	}
	return engine.AgentPolicy{Model: cfg.Model, Effort: cfg.Effort, Account: cfg.Account, Worker: domain.Key(cfg.WorkerDigest, cfg.Checker.ImageDigest, cfg.Checker.Toolchain), Roles: map[string]engine.Role{"spec": spec, "implement": dev}, Project: project}, nil
}

// Validate the decoded shape as well as the provider schema. Missing flags
// or null arrays must not become silently accepted zero values.
func exact(raw []byte, v any) bool {
	if domain.Strict(raw, v) != nil {
		return false
	}
	encoded, e := json.Marshal(v)
	if e != nil {
		return false
	}
	var got, want any
	return json.Unmarshal(raw, &got) == nil && json.Unmarshal(encoded, &want) == nil && reflect.DeepEqual(got, want)
}
func validateSpec(item domain.Item, b domain.Budget, raw []byte) error {
	var d phase.Design
	checks, e := pilot.Contract(item)
	if e != nil {
		return e
	}
	if !exact(raw, &d) || d.Project != item.Project || d.Revision != item.Revision || d.Base != engine.Base || d.Target != "local" || d.Artifact != "binary" || d.Build != "go-binary" || d.Runtime != "go" || d.Data != "none" || d.Migration != "none" || d.Staging != "local" || d.Production != "" || d.NewScope || d.NewRegion || d.ProductionChange || d.Destructive || d.Risk != "low" || d.CostMicros == nil || *d.CostMicros != 0 || !reflect.DeepEqual(d.Budget, b) || !slices.Equal(d.Criteria, criteria(checks)) || len(d.Tasks) != 1 {
		return domain.ErrDenied
	}
	task := d.Tasks[0]
	if task.ID != "implement" || task.Needs == nil || len(task.Needs) != 0 || !slices.Equal(task.Files, []string{"main.go"}) || !slices.Equal(task.Criteria, []string{"AC-01", "AC-02", "AC-03"}) {
		return domain.ErrDenied
	}
	for _, values := range [][]string{d.Alternatives, d.NonGoals, d.Interfaces} {
		if len(values) == 0 {
			return domain.ErrInvalid
		}
		for _, v := range values {
			if strings.TrimSpace(v) == "" {
				return domain.ErrInvalid
			}
		}
	}
	return nil
}
