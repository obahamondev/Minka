// Package minka supplies versioned, built-in definitions for the CLI.
// Files in the caller's current directory are never implicitly trusted.
package minka

import _ "embed"

//go:embed workflows/mvp.yaml
var delivery string

//go:embed workflows/codex-pilot.yaml
var pilot string

//go:embed testdata/health.json
var sample string

func DeliveryWorkflow() []byte { return []byte(delivery) }
func PilotWorkflow() []byte    { return []byte(pilot) }
func SampleTicket() []byte     { return []byte(sample) }
