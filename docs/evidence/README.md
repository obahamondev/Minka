# Synthetic console archive · 29 December 2026

[Start with the recorded PILOT-42 walkthrough](../start.md) · [Read the real pilot receipt index](../pilot-evidence.md)

The 25-check gallery below preserves revision `35fc140`. The later [34-check run for 129ffa1](https://github.com/obahamondev/Minka/actions/runs/52516460840) has its own evidence. Both browser sessions use synthetic tickets. The portable model pilot has a different source commit, receipt and verification path.

[Chrome run](https://github.com/obahamondev/Minka/actions/runs/52489732543/job/162384571982) · [Go and PostgreSQL](https://github.com/obahamondev/Minka/actions/runs/52489732609) · [Sanitized results](console.json) · [Start the console](../console-ui.md)

These screens come from the embedded console at [`35fc140`](https://github.com/obahamondev/Minka/commit/35fc14012611b3e70b21f7111eadf1333cc8cf8c). The test used a temporary HTTPS server, local SQLite, two temporary accounts and two synthetic projects. All 25 browser checks passed. The run made zero model calls and zero deployments.

## 1. Follow one request

A local owner submitted a health-check ticket. The test deliberately lost the acknowledgement of an earlier workspace creation, reloaded, and retried with the original command key. The server returned the existing workspace. The ticket preview also survived a reload.

![Minka's seven-stage map with the health check at intake](minka-overview.png)

## 2. Inspect the blocker

The same ticket appears on the board. The operator can navigate to every stage by keyboard or choose the stage list. The inspector explains why execution is blocked. The creator can ask for review but cannot waive a dependency or approve their own request.

![Seven columns with one persisted ticket awaiting authorization](minka-board.png)

<details>
<summary>Spanish mobile inspector and keyboard behavior</summary>

At 390 pixels, the inspector kept focus inside the dialog. Attempts to move focus to the background failed. Escape returned focus to the button that opened it.

<img src="minka-mobile-es.png" width="320" alt="El inspector muestra el criterio de aceptación y los dos bloqueos reales de la prueba local">

</details>

## 3. Review a change

In the catalog project, the creator submitted a manual design. A different account checked the protected reader and the manifest before approving. The creator then proposed a change to the missing-item response. The reviewer compared the user journey, component, connection, data constraint and technical sections.

![The review shows the previous and proposed field constraints](minka-diff.png)

The original reader remained available after approval of revision two. The API returned HTTP 404 when the second account lacked project access. Revoking membership also ended the event stream and blocked further reads.

| Design revision | SHA-256 of the review manifest |
| --- | --- |
| Initial | `09d68eb5c7f1fc7369555bce0cf4b3a6b9a34c432bd99be419bdd604748fa77b` |
| Replacement | `3c3eb55431d3a83f71f4cdc06017ce875fbe3ed8996a800365c9ff0c49ff5dfd` |

## Take the browser evidence offline

New [console workflow runs](../../.github/workflows/minka-ui-check.yml) produce a seven-day `minka-ui-smoke` artifact when the browser checks and the offline viewer both pass. Download it from a successful run and extract it. In the extracted directory, run `shasum -a 256 -c SHA256SUMS` and open `Minka.html`. No installation or login is required to view the downloaded file. Use the language switch and arrow keys. The original screenshots keep their language.

The [generator](../../frontend/scripts/guide/export.mjs) embeds the actual images, hashes, revision and link to the precise workflow attempt. A separate, signed-out Chrome context checks all fourteen images, keyboard navigation, zoom, languages and mobile width with networking disabled. The sidecar `evidence.json` omits account IDs, session material and event cursors. This guide is a record of a synthetic browser test. It cannot connect to a running service or dispatch a ticket.

## Reproduce and verify

From this directory, use `jq` and a SHA-256 utility to verify the saved PNG files against the [evidence register](console.json).

```sh
jq -r '.screens[] | "\(.sha256)  \(.file)"' console.json | shasum -a 256 -c -
```

The [browser test](../../frontend/scripts/smoke.mjs) runs against the [packaged Go service](../../.github/workflows/minka-ui-check.yml). A separate [macOS ARM64 job](https://github.com/obahamondev/Minka/actions/runs/52488453304/job/162380276853) on `6f82c93` verified ten design files, event resumption and HTTP 401 after logout.

Use the [operator access check](../provider-setup.md) before connecting a login app or tracker. Live provider consent, a completed two-turn [model pilot](../pilot-execution.md) and the [catalog deployment](../catalog-execution.md) each require their own evidence.
