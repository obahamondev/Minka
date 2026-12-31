# Six minutes to review one change

Open **Minka-review.html** directly in Chrome. Use a single window at normal zoom. Keep this guide on another screen or on paper. All six pilot steps and the console captures work offline. GitHub links are optional. A ninety-second version is in [Start](start.md).

## 0:00–0:40 · Ticket

> When code gets cheaper to write, review can become the bottleneck. I built Minka around three questions. What changed? Who was allowed to decide? Which evidence would change my mind?
>
> This is a deliberately small request. A local service needs a readiness endpoint. Two real model turns handled a synthetic ticket on macOS. A person reviewed the design between them. We got a candidate and three passing checks on a specific commit. I'll show you exactly where that confidence ends.

## 0:40–1:35 · Design → Architecture → Data model

> The request is a GET on `/ready`. It should return a 200 response and a JSON status of ready. The scope is local. The service binds to loopback. There's no persistent business data, so the data view says stateless.
>
> I want a product owner and an engineer to review the same decision. The first turn produced one structured answer. Code renders its functional overview, architecture, data view and technical spec. Those views share one revision. They don't need four separate model calls that could disagree.

## 1:35–2:20 · Human approval → Development

> Here's the manifest for version one. The approval binds the request, that SPEC turn and the exact reviewed files. A material change needs a fresh decision. This public copy leaves the reviewer's identity and decision timestamp private. It can't authorize another execution.
>
> A separate turn produced one Go source file. On macOS the official Codex App Server restricted tool access and denied tool networking. The model returned structured output. We review the code here as text. The candidate didn't get to rewrite the acceptance tests.

## 2:20–3:30 · Build & QA → POST /ready

> Both GitHub Actions jobs checked commit `719783c`. One built it. The other ran pre-existing Go tests with networking disabled and resource limits. The test runner expected exactly three named passes.
>
> Here's the failure path I care about. The handler rejects a POST with 405. You can see the implementation and the independent assertion next to each other. What would you still ask in review?
>
> I see two gaps. The handler sets an Allow header, but this check only asserts the status. And the tests invoke the handler in memory. They wouldn't catch a listener failing to bind. Before operating this as a service I'd check startup errors and run a process-level probe.

## 3:30–4:30 · Evidence → Recorded times → Test integrity

Open the times panel, then close it before pressing **Test integrity**.

> The two turns measured 612 and 761 tokens, or 1,373 total. They took about 19 seconds together. The elapsed time through verification was about 155 seconds. I can't attribute the gap to the human reviewer. There's no verified dollar price.
>
> Watch what happens when I add a single token to a copy of the report. The original, the code and the tests match their expected hashes. The altered copy fails. That detects a mismatch against known bytes. The file alone can't authenticate its publisher. For provenance I'd also verify the artifact against the independent CI record.

## 4:30–5:40 · Recorded console → Creator → Inbox → Decision

> Now I'm switching to a separate browser test. These are captures of the actual Go console with synthetic accounts. No model ran in this test. The Go process serves the UI, authenticated API and event stream on one origin. It persists the decision before responding.
>
> Here the author requests a change. The server rejects self-approval with HTTP 403, even when the test submits the request directly. A second account can review it. We deliberately discarded the reply after the server accepted the decision.
>
> The console recovered the exact decision from the server record. There was one POST from the reviewer. The request and decision match the thread, even after revision two. That distinction matters. A missed reply leaves the outcome uncertain until we read it back.

## 5:40–6:00 · Escape → Evidence

> I'd accept this candidate for the three reviewed behaviors. I'd keep release closed. A deployment needs its own target, authorization, smoke test and recovery evidence. For a team adopting this, which handoff creates the most review work today?

### If time runs short

Select **Build & QA → POST /ready**. Show the untested header. Choose **Evidence → Test integrity**, then **Recorded console → Decision**. End with the release boundary.

### Engineering references

- [Recorded pilot and job IDs](pilot-evidence.md) · [Portable execution boundary](specs/portable-pilot.md) · [CI check script at the candidate](https://github.com/obahamondev/Minka/blob/719783c0b4fab3e9a6ee652e5aeddeba8118e1f4/ci/portable-check.sh)
- [Go review test](../internal/console/governance_test.go) · [Two-actor browser test](../frontend/scripts/smoke.mjs) · [Recovery and access gates](specs/production-closure.md)
- A restored local state is tested separately by [the packaged operator check](../ci/check-console.go). It compares the run and design, rejects the old session and verifies ten files. This is a distinct synthetic exercise.
- External sign-in, tracker access, the strict Linux worker and a production release each require [independent proof](production-handoff.md). The browser review neither requests credentials nor starts those workflows.

## Rebuild the reading copy

Use the **minka-ui-smoke** artifact from the successful **Minka console browser checks** run for your exact review commit. Verify the repository, commit and attempt against GitHub and compare the downloaded ZIP with its independently reported SHA-256 *before* extracting. A hash stored inside an untrusted ZIP cannot establish the source.

From the same clean checkout with Node 24, set `CAPTURE` to the extracted directory. Confirm the recorded revision and Actions URL against the intended run. No package installation, credentials, login or provider access is needed for the following local steps.

```sh
set -eu
(cd "$CAPTURE" && shasum -a 256 -c SHA256SUMS)
node frontend/scripts/guide/review.mjs "$CAPTURE" Minka-review.html
shasum -a 256 Minka-review.html
```

The packager reads the original Go export, a pinned public history digest, the pilot browser result, seven PNGs and the allowlisted fields of the browser receipt. It checks the revision, run and attempt, PNG hashes, creator denial, event order, reviewer submission count and access checks. The new file must match `review.sha256` in `evidence.json` byte for byte. It refuses an existing destination. `PILOT-42.html` stays unchanged and is the only one of these files accepted by the corresponding Go viewer verifier. `Minka.html` retains the full synthetic gallery.

**In the reader** use the six pilot steps or the **Console** button. In the console, ← and → move between frames, **Enlarge** opens the original screenshot and Escape returns to the prior view. ES switches the surrounding copy. Screenshots keep their original language. A direct link ending in `#qa/AC-02` opens the method check. A link ending in `#console/recorded` opens the recovered decision. No video, WebGL, agent, tunnel or external account is required.

**En Mac.** Descarga el archivo, extrae el ZIP si corresponde y abre **Minka-review.html** con Chrome desde Finder. Comparte solo esa ventana. **Build y QA → POST /ready** muestra el código y la prueba. **Evidencia → Probar integridad** altera una copia. **Consola grabada → Solicitante → Bandeja → Decisión** muestra la denegación del creador y la recuperación del envío del revisor. Pulsa Escape para volver al piloto. Si tienes poco tiempo, utiliza el [guion breve en español](start.md#recorrido-en-español).
