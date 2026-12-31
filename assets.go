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

//go:embed assets/brand/favicon.svg
var favicon string

// Favicon returns the original compact mark bundled with the operator binary.
func Favicon() string { return favicon }

//go:embed workflows/project-preview.yaml
var preview string

func PreviewWorkflow() []byte { return []byte(preview) }

//go:embed testdata/model-pilot.json
var portableTicket string

// PortableTicket returns a copy of the fixed public PILOT-42 contract.
func PortableTicket() []byte { return []byte(portableTicket) }
