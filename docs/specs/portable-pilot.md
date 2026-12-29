# PILOT-42 on macOS · experimental contract

This path is an explicit choice. The Linux supervisor, its readiness checks and its `supervisor-and-controller.v1` receipts remain mandatory for the strict worker. A `minka.macos-structured-actions.v1` result is a local observation under the operator's control. It grants no Linux readiness, deployment, spend or production authority.

## Check the installation without sending a ticket

Use the official Codex CLI installed with ChatGPT and an operator-approved ChatGPT login. The CLI owns sign-in. This command never initiates login and never needs provider keys. Keep the official profile private. Do not copy any credential or session file. The default executable is `/Applications/ChatGPT.app/Contents/Resources/codex-cli/bin/codex`. Nothing is installed, replaced or taken from a shell alias. An alternative verified CLI requires both `-codex` and a separately reviewed `-codex-sha256 sha256:…`. An optional `-profile` selects the canonical directory of an already approved CLI profile.

From the experimental branch on macOS with Go 1.26 or newer, set `MODEL` to the exact approved model identifier. Then run

```sh
go build -mod=readonly -trimpath -buildvcs=false -o ./bin/minka-portable ./cmd/minka-portable
./bin/minka-portable preflight -model "$MODEL"
```

The preflight uses a temporary, synthetic checkout with a readable scope marker. The official sandbox must deny reading a synthetic sibling and writing inside the checkout. Neither canary contains a secret. A managed requirement, failed signature check, unsupported protocol field or missing profile blocks progress. No command disables an OS protection.

The client requests a restricted, named read-only permission profile, with network disabled for tools. It opts into the official beta protocol for named profiles and empty environment lists. It checks ChatGPT account type, stable identity binding, model and low effort, explicit `ordinaryUsageAllowed=true`, usage windows, profile availability, absent MCP registrations and effective restrictions in a new ephemeral thread. A model mismatch can return allowed catalog IDs for local selection. A missing allowance blocks admission even with unused quota. No turn starts on preflight. No token, prompt, raw server message, personal path or account identifier is included in the report.

Success is `checked-without-turn`. This verifies the channel for a subsequent decision. Inference still requires its own approval and a fresh check. Report the failing `stage` and redacted flags only. Avoid sending CLI logs, full configuration or private identifiers.

## Pilot boundaries

- One synthetic `PILOT-42` revision, two independent ephemeral App Server sessions, one turn each. The trusted CLI transports model requests. The checkout contains no repository, login, controller, host tools or test source. Both model responses are structured data with no attached execution environment. There is no terminal access for the model.
- SPEC returns the functional and technical content for one stateless Go service. The controller binds the existing HTTP contract, generates the four-view review package and requires an explicit, expiring review of its manifest before Development.
- Development returns Go source as JSON. The controller admits only `main.go` after syntax and policy checks. A human reviews it before publication. The Mac never compiles or runs generated code.
- Independent GitHub Actions build and QA jobs must check the same candidate commit against the pinned parent and original contract tests. Keep generated code inside a networkless, read-only sandbox. No registry, deployment or paid runner.
- A successful portable receipt requires both measured turns, distinct thread and turn IDs, the approved manifest, the exact source hash and independent CI evidence. A handshake, a test peer, a fixture or an ordinary development workflow never completes this pilot.

## Protocol references

[OpenAI agent harness](https://developers.openai.com/blog/codex-as-a-platform) · [App Server](https://learn.chatgpt.com/docs/app-server) · [macOS Seatbelt](https://learn.chatgpt.com/pt-BR/docs/sandboxing) · [beta permission profiles](https://learn.chatgpt.com/docs/permissions) · [Linux worker](worker.md)

The permission profile governs local commands. The application also disables tool environments and checks approval requests, MCP inventory and unexpected action events separately. This is a deliberately smaller assurance boundary than the independent Linux supervisor.
