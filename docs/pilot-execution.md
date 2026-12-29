# PILOT-42 operator handoff

The isolated macOS checkout is [c4dd92c7](https://github.com/obahamondev/Minka/commit/c4dd92c7bfdd31abec0a7471870e3b9051c2dd8a), branch `experimental/macos-pilot`. It is independent of the integration and catalog branches. Use only the approved signed CLI and its existing official login on the authorized Mac. The hash below pins the reviewed version. A changed signature, executable, account or quota needs a new review. The control plane, browser acceptance and CI cannot grant model access.

## 1. Prepare without inference

Run in a clean checkout of the exact pilot commit. Do not repeat an existing prepared request. Keep the terminal open and protect the state directory. Nothing here reads an account file.

```sh
set -eu
umask 077
BASE=c4dd92c7bfdd31abec0a7471870e3b9051c2dd8a
PIN=sha256:f1216cc853fff4bb8a82febef6aa2b6f5569741df1d35fd69c778127b9e1e268
MODEL=gpt-6.3-astra
test "$(git rev-parse HEAD)" = "$BASE"
test -z "$(git status --porcelain)"
test "$(uname -s)" = Darwin
P=./bin/minka-portable
go build -mod=readonly -trimpath -buildvcs=false -o "$P" ./cmd/minka-portable
STATE="$(mktemp -d)/pilot"
"$P" prepare -model "$MODEL" -base "$BASE" -state "$STATE" -codex-sha256 "$PIN"
```

Proceed only on exit 0, nonempty `Request`, stage `checked-without-turn` and all mandatory checks. A restricted, ephemeral thread with no execution environment must explicitly return an empty runtime-root list. Both current directories must still refer to the pinned directory. The effective permissions, disabled dynamic tools, MCP inventory, model, provider account and ordinary included usage must all pass independently. If blocked report only stage, reason and redacted diagnostics. Do not retry with an alternate profile or weaker sandbox.

## 2. One SPEC turn and human review

Assign `REQUEST` to the exact printed request digest. The first command below consumes the authorized turn. The second is local and read-only.

```sh
"$P" spec -state "$STATE" -request "$REQUEST" -codex-sha256 "$PIN"
"$P" status -state "$STATE" -request "$REQUEST" -summary es
```

Review `review/review.html` or `review/review.es.html` in the private state directory. Check the technical text, functional view, architecture, stateless rationale and three acceptance checks against the manifest. The human must explicitly approve the exact `Subject` and `Manifest`. Keep the real decision ID. An indeterminate claim is a stop condition. Inspection must precede any retry. An expired review does not authorize another turn.

## 3. Development after that decision

```sh
"$P" approve -state "$STATE" -request "$REQUEST" -accept "$SUBJECT" -manifest "$MANIFEST" -decision "$DECISION"
"$P" implement -state "$STATE" -request "$REQUEST" -codex-sha256 "$PIN"
"$P" inspect -state "$STATE" -request "$REQUEST"
```

The shorter of 15 minutes after approval and 30 minutes from SPEC start limits completion. Keep one state for both turns. A new thread, distinct turn, verified output shape and measured usage are required. Review the generated `main.go` without running it on the operator host. Only after source review may a new branch `experimental/pilot-42-<unique-id>` add that one regular file as `pilots/PILOT-42/main.go` to the exact parent above. Leave CI scripts and test inputs unchanged.

## 4. Independent receipt

After both jobs have passed on that commit, use the actual SHA, run ID and attempt. This command rechecks public GitHub evidence.

```sh
"$P" receipt -state "$STATE" -request "$REQUEST" -sha "$SHA" -run "$RUN" -attempt "$ATTEMPT"
```

Verify the returned candidate, two jobs and proof. Use the [console import procedure](specs/pilot-import.md) for the authorized project. Do not send the journal, login state, secrets or private prompts. This receipt covers the macOS pilot and its independent checks only. CAT-18 requires its own ticket, authorization and review.
