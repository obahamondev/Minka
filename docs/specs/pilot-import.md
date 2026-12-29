# Import the portable PILOT-42 observation

The [macOS pilot](portable-pilot.md) measures two distinct Codex turns. This operator command archives one reviewed observation in an existing project. It can verify the exact candidate commit against independent GitHub Actions. No model calls, tracker writes, new approvals, deployments or Linux worker grants are available through this path.

## Trust and prerequisites

- The built-in [ticket](../../testdata/model-pilot.json) is checked against the pinned PILOT-42 digest, independently of the working directory. The importer rejects every other ticket and revision. Finish SPEC, approve its reviewed manifest, and finish Development before exporting.
- Use the existing private console owner account and a configured project with the local tracker, repository `obahamondev/Minka`, the exact approved parent commit and the original model ID. A project created after the pilot is valid. The project policy identifies the destination. Its current limits do not retroactively authorize the observed work.
- The local OS operator must control the private console directory and SQLite file. The operator supplies the existing workspace owner ID for attribution. The importer checks that ID against the workspace and project before public reads and again at commit. This command assumes a trusted database operator. It has no browser login or HTTP import endpoint.
- Obtain `OWNER` from the owner's authenticated session, `W` and `P` from the destination workspace and project, and `POLICY` from the current `plan.digest`. Keep the approved `REQUEST` and `MANIFEST` pins from the source review. Use canonical absolute paths, directories of mode 0700 and files of mode 0600. Keep these files outside the repository.
- Use the packaged control binary on each host or build from a reviewed clean checkout with a C compiler for SQLite. The standalone `cmd/minka-import-pilot` command retains the same flags and validates the same evidence. For that binary omit the `import-pilot` subcommand. An export-only build can use `CGO_ENABLED=0`.

```sh
umask 077
# Skip this build when using the operator kit.
go build -mod=readonly -buildvcs=true -trimpath -o ./bin/minka ./cmd/minka
I=./bin/minka
"$I" import-pilot -h
set -- -workspace "$W" -project "$P" -owner "$OWNER" -policy "$POLICY" \
       -request "$REQUEST" -manifest "$MANIFEST"
```

## Owner destination from Settings

The workspace owner can open **Settings → Private evidence destination** on a configured local project for `obahamondev/Minka`. Confirm the project, policy version, base commit and model. Select the six-field JSON and keep it inside the trusted operator boundary. Use a new selection whenever the policy changes. The field is hidden during a policy edit or while the console is reconciling.

This optional input replaces the four flags `-owner`, `-workspace`, `-project` and `-policy`. Keep all review, evidence and independent CI inputs separate. In Bash, for an already completed pilot on the original host, with the variables set from the existing reviewed evidence, run the following in a private shell.

```bash
(
  set +x
  unset DEST
  IFS= read -rs -p 'Paste the single-line destination, then press Enter ' DEST || exit 1
  printf '\n'
  printf '%s\n' "$DEST" | "$I" import-pilot -destination-stdin \
    -console "$CONSOLE" -state "$STATE" -request "$REQUEST" -manifest "$MANIFEST" \
    -sha "$SHA" -run "$RUN" -attempt "$ATTEMPT"
)
```

`GET /api/v1/onboarding` supplies `evidence_target` to the current owner only. The digest catches mismatched fields during transfer. It confers no access. The receiving operator checks local ownership and the pinned project plan again before accepting any evidence. There is no upload API. This selection contains private routing identifiers. Keep it out of logs, screenshots, public issues and source control.

## Import on the journal host

Use this path only when the console and the trusted original journal already share a host. Set `CONSOLE` to the control-plane state directory and `STATE` to the private pilot journal. The first command is offline. It rechecks claims, time bounds, typed answers, reviewed bytes, the exact decision, candidate source and measured usage.

```sh
"$I" import-pilot "$@" -console "$CONSOLE" -state "$STATE"
```

The status remains `waiting_for_independent_ci` until verification. With the actual candidate SHA, Actions run ID and attempt number, import or advance the same observation in one command.

```sh
"$I" import-pilot "$@" -console "$CONSOLE" -state "$STATE" \
  -sha "$SHA" -run "$RUN" -attempt "$ATTEMPT"
```

## Transfer between trusted operators

On the source host choose a new output file in its own private directory. The command refuses to overwrite an existing file. The destination pins must be those of the receiving console.

```sh
"$I" import-pilot "$@" -state "$STATE" -export "$FILE"
```

Review the packet before transfer. It contains the approved synthetic narrative, model, timing, usage, base commit and scoped digests. It excludes the private journal, CLI profile, account binding, salt, raw decision ID, source code, raw thread and turn IDs, prompts, HTML and CI results. Keep it private. Supply the printed `packet_sha256` separately over an authenticated channel alongside the trusted request and manifest pins. A digest calculated from an untrusted download cannot authenticate the exporter.

On the destination host build the same importer and set the same six destination and review parameters. Set `FILE` to the private transferred file and `PACKET_SHA256` to the independently received digest. The receiving command requires all three CI coordinates.

```sh
"$I" import-pilot "$@" -console "$CONSOLE" -packet "$FILE" -packet-sha256 "$PACKET_SHA256" \
  -sha "$SHA" -run "$RUN" -attempt "$ATTEMPT"
```

The importer checks the canonical transfer and destination binding, validates the two distinct observations and approval chronology, then regenerates the design and checks its original manifest digest. The original journal host remains the trust source for the model observations and source review. Neither a transfer digest nor a GitHub check attests a provider session.

Only the shared [receipt verifier](../../internal/portable/receipt.go) can mark CI verified. It reads fixed public GitHub HTTPS endpoints without a token, checks the exact workflow, parent, candidate, original tests and isolated jobs on the same SHA and attempt, and rechecks every pinned input. A rate limit, stale policy, missing job or failed check prevents the write. No result JSON, saved receipt or caller URL is accepted. History can advance from the same approved journal to the first verified pair. Replays preserve the project sequence. A different request, review, target, candidate or later replacement of the verified pair is rejected.

## Read the evidence

Open the returned `inspector` URL with an authorized console session. The snapshot lists `PILOT-42`. The inspector provides `review.reader`, `review.reader_es`, `review.manifest_url`, `activity` and evidence links. Each read checks tenant membership. Only a verified pair adds commit and job links, `receipt_digest` and the three passing assertions.

The timeline records import events. Activity records observed source times in Unix seconds, with turn duration in milliseconds. The elapsed review interval measures time between SPEC completion and recorded approval. It supplies no estimate of human effort. The two independent turns contribute their measured token totals once. Cost and missing token categories stay null. Intake is pinned, triage is unobserved and deployment is outside this pilot. The record remains read-only and `worker_authorized` stays false.
