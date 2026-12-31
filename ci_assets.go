package minka

import "embed"

// Integration evidence is compared with the reviewed entry points embedded in
// this executable. These bytes are never executed by the receipt verifier.
//
//go:embed .github/workflows/product-integration.yml .github/workflows/minka-ci.yml ci/check-catalog-policies.sh ci/check-postgres.sh
//go:embed .github/workflows/minka-ui-check.yml frontend/scripts/smoke.mjs frontend/scripts/local-live.mjs frontend/scripts/guide/export.mjs frontend/scripts/scale.mjs internal/console/scale_test.go
//go:embed frontend/scripts/tracker-browser.mjs internal/console/tracker_browser_test.go
//go:embed frontend/quality/package.json frontend/quality/package-lock.json frontend/scripts/verify-entry.mjs frontend/scripts/accessibility.mjs
//go:embed frontend/pilot/fallback.css
//go:embed frontend/scripts/pilot.mjs frontend/scripts/verify-pilot.mjs internal/portable/history/pilot-42.json
//go:embed .github/workflows/minka-native-check.yml ci/package-operator.sh ci/check-console.go
//go:embed desktop/MinkaDesk.swift desktop/Rehearsal.swift desktop/Start.command desktop/build.sh
//go:embed desktop/GitHub.command desktop/reader.py ci/check-reader.py
//go:embed .github/workflows/minka-vercel-catalog.yml ci/catalog-release.py cmd/minka-catalog/check_smoke.go
//go:embed .github/workflows/minka-qualification.yml ci/qualify-image.sh ci/qualify-cdk.sh ci/qualify-template.go.txt ci/qualify-scan.sh ci/qualify-arm.sh
//go:embed ci/qualify-service.sh ci/qualify-service-probe.go.txt
//go:embed Dockerfile .dockerignore ci/prepare-operator.sh frontend/scripts/bundle.mjs ci/qualify-cdk.sha256 ci/qualify-plans.sha256
//go:embed ci/plans/review-CHECK.template.json ci/plans/review-SERVICE.template.json
var integrationFiles embed.FS

func IntegrationInput(name string) ([]byte, error) { return integrationFiles.ReadFile(name) }
