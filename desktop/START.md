# Minka Local · Apple Silicon

**Open Start.command** in the extracted folder. From Terminal in that folder, run `bash Start.command`. Use `bash Start.command --fresh` for a clean temporary run. No login, account, tunnel or cloud spending. Keep Terminal open. Use only synthetic data.

Requires macOS 14+ and Git in /usr/bin. The official Go 1.26.12 compiler is bundled, verified and expanded in a private temporary directory for this session. It leaves the installed Go and shell profile untouched. This personal build has local code signatures and no Apple notarization. Verify the ZIP SHA-256 against the independent delivery record first. Keep Gatekeeper and certificate settings unchanged. If a download is blocked, open the verified local build on the original Mac.

## Three minutes

The numbered role switches are local to the Mac window. Only language and theme follow you across the two sessions. Choose a stage to jump to its evidence. The queue link names the ticket and revision explicitly if the reviewer is looking at a different request. Compare those identifiers before deciding.

1. **0:00 · Creator ⌘1.** “A client needs a reliable readiness signal. What exactly will a reviewer accept?” Open Sources → GitHub Issues → connect the synthetic reader → preview → confirm. For a direct local request, leave the defaults GET /pulse and healthy. Either path creates a private ticket. No GitHub login or external write.
2. **0:35 · Reviewer ⌘2.** Choose **SPEC** on the timeline. Inspect the proposed contract, architecture, data boundary and technical document. Use **Decision & status** to return. Show the three independently defined checks. Approve the displayed revision and digest. Only this synthetic principal can accept the request.
3. **1:15 · Inspect.** Show the small diff, the matching commit in Build and QA, and the independent tests locked before development. The bounded Go template uses zero model tokens. Dollar cost is unmeasured. In Delivery compare the ARM64 test image to archived CI. A different image gets no credit. Choose **Delivery → Review service image and AWS plan → Verify plans offline**. Compare the separate service digest with the candidate and open **Service identity and health**. Show the independent HTTP checks only when the archived service matches. No AWS cost quote or release is authorized.
4. **2:00 · Release.** Approve the separate local launch. The service binds a private loopback port for up to three minutes. Check HTTP 200, 405 and 404. Roll back and show the closed listener and audit events. “Moving fast only helps when a reviewer can see what changed, which checks ran and what we can undo.”
5. **2:40 · Verify.** Choose **Open receipt → Verify receipt**. The controller checks both decisions against the journal. The browser compares the receipt bytes and current ticket. Download Event log and compare the displayed digest with `shasum -a 256 Minka-evidence.json` in the download folder. This proves local consistency. It does not authenticate the operator or grant cloud access.

**Stop** with ⌘Q or Ctrl+C. Reopen the same command to resume the default SQLite workspace. A restart never republishes a service. After an interruption inspect the checkpoint before retrying. **Verify** with `bash Start.command --verify`. **Rehearse** with `bash Start.command --check` in a new temporary workspace. Both sessions are synthetic, with separate cookies within the same app. These roles exercise the policy and do not establish approval by two real people. No Codex request, external issue, AWS grant or production release can originate from this profile.

**Cleanup** after closing Minka. Archive the workspace if needed. Move only the dedicated `~/Library/Application Support/Minka Local` folder to Trash in Finder to remove the default journal and build cache. For --fresh or --check use only the specific temporary folder printed at startup. Preserve other Minka installations.

## Español

**Abre Start.command** en la carpeta descomprimida. También puedes ejecutar `bash Start.command`. Para una sesión temporal vacía usa `bash Start.command --fresh`. Deja Terminal abierta. Se necesitan macOS 14+ y Git. El paquete incluye el compilador oficial Go 1.26.12 y lo usa temporalmente sin cambiar el Go instalado. Comprueba primero el SHA-256 del ZIP. Si macOS bloquea una descarga, utiliza la copia local verificada. Conserva Gatekeeper y el llavero sin cambios.

- **⌘1 Creador.** Elige Español. En Fuentes abre GitHub Issues, conecta el lector sintético, previsualiza y confirma. Para un ticket directo usa GET /pulse y healthy. No hay acceso a una cuenta externa.
- **⌘2 Revisor.** El idioma y el tema se conservan entre roles. Si ves otro ticket, pulsa **Abrir** con el ID esperado. Elige **SPEC** en la línea de etapas y después **Decisión y estado**. Lee el contrato y sus tres pruebas. Comprueba revisión y huella antes de aprobar. Revisa el código, el SHA de compilación y el de QA.
- **Entrega.** Comprueba si la imagen ARM64 de QA coincide con la evidencia de CI archivada. Pulsa **Revisar imagen del servicio y plan AWS → Verificar planes sin red**. Coteja el digest propio del servicio y abre **Identidad y salud del servicio**. Muestra las pruebas HTTP de CI solo si coincide la imagen. AWS sigue bloqueado y sin cotizar. Autoriza el inicio local y verifica 200, 405 y 404. Revierte y muestra el cierre del puerto y la historia. Los roles son sintéticos. La compilación, las pruebas y el proceso local son reales. El costo en USD queda sin medir.
- **Comprobante.** En Entrega → Evidencia local pulsa Verificar recibo. Descarga Registro y compara el valor de pantalla con `shasum -a 256 Minka-evidence.json` en la carpeta de descarga. Esta verificación cubre los datos locales. La identidad del operador y los permisos de nube se acreditan por separado.
- **Salir y volver.** Usa ⌘Q o Ctrl+C. Vuelve a abrir el comando para recuperar los datos persistentes. Tras un corte, revisa el último paso confirmado antes de reintentar. `--verify` comprueba el paquete y `--check` ejecuta la autoprueba aislada.
- **Limpieza.** Con la app cerrada, archiva los datos si quieres conservarlos. Envía a la papelera solo `~/Library/Application Support/Minka Local` o, para pruebas temporales, la ruta específica que indicó Terminal. Mantén las otras instalaciones.

## AWS review · Revisión de AWS

**After rollback** choose Delivery → AWS plan → Verify plans offline → Save review. Save Event log without changing the ticket. Expand **Bound inputs and missing parameters** to compare both SHA-256 values in the same folder. The plan contains the verified CDK templates and unresolved parameters. Neither file permits a release. A local launch changes the ticket version. Recheck and export both files again if it changes.

**Tras revertir**, elige **Abrir recibo → Verificar recibo**. Para guardar el plan, elige Entrega → Plan AWS → Verificar planes sin red → Guardar revisión. Guarda también Registro en la misma carpeta. Abre **Entradas vinculadas y parámetros faltantes**. Compara ambos SHA-256. Si cambia la versión, comprueba y descarga de nuevo ambos archivos. Estas acciones no contactan a AWS.

```sh
shasum -a 256 Minka-aws-review.json Minka-evidence.json
```

## GitHub TEST · Optional private reader / Lector privado opcional

**Keep the two commands separate.** `Start.command` always uses a synthetic source. `GitHub.command` requires a separately prepared private TEST installation and the owner's new fine-grained grant. Run `bash GitHub.command --check` first. No provider calls occur during this check. Use `GitHub.command` only after approval. Use only the reader build pinned by the operator registration, which may be a separate package. The hidden Terminal field is for a new one-repository GitHub reader. The app window uses the existing **local Minka TEST** login. No OAuth callback. Verify issue → Sync → Import → Preview → Confirm. Inspect the repeat and conflict results. Return to the issue, sync, revoke the token in GitHub and verify a final sync is denied before expiry. Quit with ⌘Q. Closing the app never revokes a GitHub grant on your behalf. Keep receipts private.

**Para la presentación usa Start.command.** La lectura real se abre aparte con `GitHub.command` y requiere un espacio TEST ya preparado. Primero ejecuta `bash GitHub.command --check` sin introducir datos. Usa la versión del lector fijada por el registro privado, que puede ser un paquete aparte. En el comando normal, Terminal solo recibe el lector nuevo de GitHub de un único repositorio. En la ventana de Minka usa la cuenta local de Minka TEST. Verificar → Sincronizar → Importar → Previsualizar → Confirmar. Comprueba el mismo ticket y el duplicado bloqueado. Vuelve a la incidencia, sincroniza, revoca el permiso en GitHub e intenta una última sincronización antes del vencimiento. Sal con ⌘Q. El límite local es 30 minutos y la revocación en GitHub es independiente. No compartas claves ni capturas del acceso.
