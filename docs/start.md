# From a ticket to independent evidence in 90 seconds

For a **new executable ticket**, open the [three-minute local run](../desktop/START.md). The steps below review the separate historical pilot. They issue no new model request or launch.

For a longer review use **Minka-review.html** and the [six-minute walkthrough](review-walkthrough.md). It adds a separate console recording to the same pilot. Choose **Build & QA → POST /ready** to compare the implementation and its independent test. After **Test integrity**, choose **Recorded console → Creator → Inbox → Decision**. The creator receives HTTP 403. One submission by the eligible reviewer survives a lost reply.

Open **PILOT-42.html** from the verified handoff. Start in English. Switch to Spanish or change the theme at any point. The viewer runs offline. Its footer links to the exact source commit when built from a clean Git checkout. GitHub links are optional and need a connection.

**On a Mac, rehearse without installing anything.** Save the HTML locally, then use Finder → Open With → your browser. If the file opens as a document preview, open the downloaded file directly in a browser instead. Turn off the network for rehearsal. Select **Evidence → Test integrity** and confirm the original matches and the changed copy is rejected. Use the six steps in order when presenting. A browser that cannot run the integrity check can still display the recorded result. Do not describe the fallback as a fresh check. Share just that browser window during the call.

With the packaged binary, one command creates the same standalone file. Use a new filename each time.

```sh
./bin/minka evidence -out PILOT-42.html
```

To check an HTML copy against a trusted binary from the same build, run `./bin/minka evidence -verify-viewer-stdin < PILOT-42.html`. It checks the complete file offline before a browser opens it. A mismatch exits with an error. The separately supplied archive hash anchors the handoff.

For a source build, prepare Go 1.26.12, the local C toolchain, Node 24 and the locked modules first. The source archive can be reviewed without running the candidate. From a clean checkout run the following command.

```sh
(cd frontend && npm ci --ignore-scripts --no-audit --no-fund && npm run build:pilot) && go run ./cmd/minka evidence -out PILOT-42.html
```

| Time | Select | What to show |
| --- | --- | --- |
| 0–10 s | Ticket | A readiness probe needs a local JSON answer. The ticket is synthetic. Two real model turns fulfilled it. |
| 10–25 s | Design → Architecture → Data model | The plan specifies one Go component on loopback. A stateless API needs no database. The functional and technical views share the same review digest. |
| 25–40 s | Human approval | Manifest `41c3364f…a101` belongs to v1. The recorded decision covered the design. Private reviewer and expiry details stay outside this report. |
| 40–55 s | Development | The second turn consumed 761 tokens after 612 for SPEC. Inspect the exact [Go candidate](https://github.com/obahamondev/Minka/commit/719783c0b4fab3e9a6ee652e5aeddeba8118e1f4). The viewer displays it as text. |
| 55–70 s | Build & QA | [Two independent jobs](https://github.com/obahamondev/Minka/actions/runs/52530045557/attempts/1) used the same SHA. The approved path, wrong method and unknown route passed. |
| 70–90 s | Evidence → Test integrity | Locally change one token in a copy. The original must match and the altered copy must fail. Build and QA provide no release grant. A reviewed target and a separate decision are required. |

**Offline controls.** Use the arrow keys or Home and End within the step list, then Enter to open a step. In Design, the arrows select a view. In Build & QA, **Inspect the original tests offline** shows the exact Go checks as text. Under Evidence, **Recorded times** separates each turn from the period with no attributable actor. GitHub links are optional and require a connection. With JavaScript disabled the same file displays the requirement, manifest, commit, job IDs, three cases, proof and closed release gate.

**Fallback without a browser.** Run `./bin/minka evidence` for the pinned public projection. [Review the receipt index and raw-file verification procedure](pilot-evidence.md). The marker `JournalVerified=false` means that the private decision journal is outside this report. The monetary price is unknown. Only the strict operator transfer can populate a tenant's execution archive.

## Two-minute console extension

The [embedded console](console-ui.md) is a separate system demonstration. Open **Minka.html** in the Chrome evidence package to inspect synthetic data offline. In the installed application, **Explore PILOT-42** opens the same recorded walkthrough. Escape returns focus. The preview never creates a project or grants access.

1. Follow the synthetic request from the seven-stage map to the keyboard-accessible board.
2. Open the inspector, inspect dependencies and switch between revision-specific documents.
3. Open **Creator** to see why the author needs an independent reviewer. In **Inbox** a second person decides. **Decision** shows how the console retrieved the saved reason when Chrome lost the acknowledgment. A single approval reached the server.
4. Show the monitoring view. Missing costs stay unknown. An event updates state without asking a model for a new status.

For the historical integration reference, revision [129ffa1](https://github.com/obahamondev/Minka/commit/129ffa13dc6d2d6b92c60a63afeadb198b599894) passed [34 Chrome checks](https://github.com/obahamondev/Minka/actions/runs/52516460840), [Go and database checks](https://github.com/obahamondev/Minka/actions/runs/52516460906) and [native ARM64](https://github.com/obahamondev/Minka/actions/runs/52516460885) on 29 December 2026. Each later review build identifies its own commit and runs.

## Recorrido en español

El [recorrido de seis minutos](review-walkthrough.md) reúne en **Minka-review.html** el piloto real y una prueba aparte de la consola con cuentas sintéticas. En **Build y QA** selecciona **POST /ready** para comparar las líneas exactas del código y de la prueba. Pasa a **Evidencia → Consola grabada → Decisión** para ver cómo se recuperó una respuesta perdida.

En Mac, descarga el HTML y usa Finder → Abrir con → tu navegador. Puedes ensayar sin red y compartir solo esa ventana en la llamada. Abre **PILOT-42.html** y elige **ES**. En 90 segundos presenta la necesidad, el diseño, la aprobación exacta, el código de la segunda sesión, los dos trabajos de GitHub y la barrera de entrega. En **Evidencia** pulsa **Probar integridad**. La interfaz altera una copia local y demuestra el rechazo sin cambiar el original.

En **Build y QA** puedes consultar el código original de las pruebas sin conexión. En **Evidencia**, abre **Horarios registrados**. Los dos intervalos medidos excluyen la pausa. Si el navegador bloquea JavaScript, el archivo conserva una lectura estática con las huellas y el resultado.

Con un minuto adicional, abre el recorrido independiente **Minka.html**. Los tickets de la consola son sintéticos. Muestra el tablero, revisa el impacto de una solicitud y explica por qué la persona que la propone necesita otro revisor. El piloto real no concede acceso al worker Linux ni autoriza un despliegue. El costo monetario sigue sin medirse.
