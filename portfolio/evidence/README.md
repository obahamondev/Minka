# Minka · evidence explorer

[Open the static portfolio](https://minka-evidence-07dee29.vercel.app/) · [Inspect the baseline](https://github.com/obahamondev/Minka/commit/07dee294fedbe1abface93ee3295040b29800134) · [View the hosted checks](https://github.com/obahamondev/Minka/actions/runs/52452866552/attempts/1)

The explorer is an independent presentation of existing evidence. It runs in the browser without dependencies, a backend, authentication, tracking, service credentials or inference. The integrated console and the separate model pilot remain outside this build. A public visitor can browse and download only the synthetic records already inside the HTML.

## Present in about a minute

1. Select **Intake** in the seven-stage loop or the keyboard-friendly list. Choose **Inspect ticket** for the result of confirming a request twice. The local HTTPS check admitted one ticket, recorded one ledger event and observed zero attempts and zero provider turns.
2. Open **Knowledge** for CAT-17 revision r1. Switch between functional overview, architecture, ER model and technical specification. The two records have related inputs and different identifiers. The CAT-17 manual proposal has its own manifest and carries no deployment or execution authority.
3. Open **Activity** to distinguish the local control check, the eight hosted checks for Minka and unmeasured usage. The 202 seconds belong to the GitHub Actions job. Costs, token counts and queue times are unknown.
4. Choose **Evidence files → Verify hashes**. Ten original review artifacts, the manifest and two check records are bound to SHA-256 values. Download the originals with their original line endings and attribution. Hashes establish byte identity against these pins. The underlying run remains independently inspectable at the links above.

The EN/ES controls localize the interface. Original evidence text stays in its source language. Language and theme are browser preferences only. Sidebar links, stage links and knowledge tabs preserve hash routes. The desktop picture button exports the current overview as a PNG locally.

## Reproduce offline

From the repository root, run

```sh
python3 portfolio/evidence/build.py
```

Open `demo-output/index.html` in a browser with JavaScript enabled. No server or package installation is required. The Python 3.11+ builder validates the pinned ticket, CAT-17 manifest, every recorded artifact, original control check and hosted CI receipt. It rejects any disagreement before writing the output. Browser-side verification requires Web Crypto. Where unavailable, compare the downloaded files with the displayed SHA-256 values.

The only public web payload is `index.html`. Do not deploy the repository, a worker profile, an operator kit or local state. Inline script execution is pinned to the build hash with a Content Security Policy. External navigation occurs only when a visitor chooses a source link.

## Evidence boundaries

- `control-smoke.json` contains the original synthetic HTTPS result. [The independent checker](../../ci/check-console.go) also verifies retry idempotency, cursor-based SSE replay and an HTTP 401 after logout. These are assertions from the check. Only one event was observed in the engine ledger at the time it was read.
- `development.json` contains the public CI summary for run 52452866552 attempt 1. Its proof field covers the recorded CI evidence, separate from the file checksum.
- [CAT-17](../../docs/sample/catalog/) is the proposed design bundled at the pinned baseline. Its permitted HTML5 mark and attribution are preserved. The explorer's interface uses Minka's own brand assets and original line icons.
- The overview ring is a deterministic two-dimensional projection. There is no synthetic progress, live agent, polling loop, production workload, push hook, or external execution endpoint.
