# Operar Minka en Linux

## Instalar la CLI

Usa Linux con Go 1.26.12, un compilador de C para SQLite y Git en `/usr/bin/git`. Para los ejemplos de lectura de JSON instala `jq`. Fija en `MINKA_SHA` el SHA completo de la revisión de `codex/readiness-review` que vas a comprobar. Verifica los [cuatro resultados de Actions](../README.md#verify-an-integration-run) antes de instalar. Para incluir la interfaz también se requiere Node 24.

```sh
test -n "$MINKA_SHA" || exit 1
git clone --branch codex/readiness-review --single-branch https://github.com/obahamondev/Minka.git
cd Minka
git merge-base --is-ancestor "$MINKA_SHA" HEAD || exit 1
git switch --detach "$MINKA_SHA"
test "$(git rev-parse HEAD)" = "$MINKA_SHA" || exit 1
export GOTOOLCHAIN=local
go mod download
go mod verify
(cd frontend && npm ci --ignore-scripts --no-audit --no-fund && npm run build) || exit 1
mkdir -p "$HOME/.local/bin"
go build -mod=readonly -buildvcs=true -trimpath -o "$HOME/.local/bin/minka" ./cmd/minka || exit 1
export PATH="$HOME/.local/bin:$PATH"
minka version
minka validate
minka validate -workflow workflows/codex-pilot.yaml
```

El binario incluye las definiciones de flujo, un ticket de ejemplo y la API de control. La [guía de acceso](console.md) explica el arranque HTTPS, los permisos, la comprobación del binario empaquetado y la separación del supervisor. Sin argumentos de archivo puede usarse desde otro directorio. Los ejemplos con `testdata/` o `workflows/` parten de la raíz del repositorio. El comando `version` permite contrastar el commit compilado y el indicador `modified` con el árbol de trabajo.

## Revisar una arquitectura

```sh
umask 077
ROOT=$(mktemp -d)
minka plan -workspace example -ticket testdata/catalog-ticket.json \
  -design testdata/catalog-design.json -policy testdata/catalog-policy.json \
  -out "$ROOT/plan" > "$ROOT/plan.json"
jq '{authorized, bundle, assessment: .plan.Assessment, order: [.plan.OrderedTasks[].ID]}' "$ROOT/plan.json"
cat "$ROOT/plan/spec.md"
jq '.Checks' "$ROOT/plan/delivery-plan.json"
```

El ejemplo sintético propone un servicio Go en ECS con datos en Supabase. El contrato del catálogo obliga a revisar la migración y el costo desconocido. La tarea `expand` precede a `route`. La validación produce cuatro archivos, sus hashes y una matriz de criterios. No crea servicios ni concede permisos. El identificador de aprobación de una ejecución aparece únicamente en `wait.Subject`.

## Inspeccionar un ticket

Sustituye `STATE` por el directorio privado de la ejecución. Copia el identificador completo de `minka list`. Para crear el primer estado sigue la [guía del ejemplo local](demo.es.md).

```sh
minka list -state "$STATE"
minka status -state "$STATE" -id "$RUN" | jq '{state, next_action, reason, wait, policy_digest}'
minka audit -state "$STATE" -id "$RUN"
minka report -state "$STATE" -id "$RUN" | jq '{LeadSeconds, QueueSeconds, ProcessingSeconds, WaitingSeconds, PausedSeconds, SettledCostMicros, TicketBudget, History}'
minka events -state "$STATE" -id "$RUN"
minka trace -state "$STATE" -id "$RUN" > "$ROOT/trace.json"
```

`audit` lee el historial, los mensajes pendientes, las reservas de gasto y los manifiestos. Recalcula los hashes de sus archivos. Si la versión cambia mientras se lee, vuelve a consultar al terminar la transición. `report` muestra cada intento con su `Epoch`. Un costo o total de tokens desconocido queda en `null`. Los turnos reservados incluyen intentos que no alcanzaron el modelo. `TicketBudget` acumula los turnos reservados, tokens observados, reintentos de desarrollo, costos confirmados y reservas pendientes de todas las revisiones del mismo ticket. Cambiar de revisión no repone el presupuesto. La duración del trabajo de Actions se mide por separado. El JSON de OpenTelemetry no se envía por la red.

Para investigar un fallo con evidencia conservada, usa el nodo, el nombre del archivo y la época que correspondan al intento.

```sh
minka show -state "$STATE" -id "$RUN" -node qa_execute -epoch "$EPOCH" -file test.log
```

Los resultados históricos se pueden leer aunque exista un candidato posterior. Nunca se reutilizan como entrada correcta. El comando rechaza binarios, caracteres de control y patrones de secretos. Los filtros reducen el riesgo de filtración, pero requieren revisión antes de publicar cualquier archivo.

## Resolver una espera

| Indicador | Acción |
| --- | --- |
| `review_approval` | Revisa el artefacto y el asunto exacto. En el ejemplo usa `approve`, `reject` o `request-changes`. Para una sesión real utiliza los [comandos del supervisor](specs/worker.md). |
| `submit_new_revision` | Actualiza el ticket y aumenta la revisión y la fecha. Una nueva propuesta debe recibir su propia aprobación. |
| `await_event` | Espera la notificación firmada o una nueva inspección. El evento despierta el control sin aprobar nada. |
| `await_dependencies` o `await_children` | Comprueba las dependencias de la revisión actual. Los hijos deben tener evidencia verificada antes de reanudar al padre. |
| `inspect_effect` | Obtén el recibo por su identidad exacta antes de decidir. El comando `inspect` únicamente reconoce efectos del ejemplo local. |
| `inspect_worker_session` | Revisa el estado con el operador del worker. Un turno incierto queda retenido sin reenvío automático. |
| `intake_only` | La admisión desde un tracker queda aislada. `tick` y `resume` no convierten un ticket externo en trabajo local. |

Para pedir cambios en un ejemplo local, registra el hash de la revisión externa. Conserva el texto privado fuera del registro público.

```sh
FEEDBACK="sha256:$(sha256sum "$FEEDBACK_FILE" | cut -d' ' -f1)"
minka request-changes -state "$STATE" -id "$RUN" -subject "$SUBJECT" -feedback "$FEEDBACK"
```

`minka recover -state "$STATE"` ejecuta una sola pasada de hasta 100 vencimientos. Libera intentos abandonados, retiene efectos inciertos, vuelve a poner en cola las inspecciones pendientes y bloquea esperas caducadas. No inicia modelos ni aprueba tareas. `tick` procesa como máximo un nodo elegible del ejemplo. `cancel -id "$RUN"` detiene un ticket. La operación administrativa `revoke -policy-digest "$POLICY"` revoca esa política para todas las ejecuciones del directorio. Requiere decidir explícitamente el alcance porque también impide futuras asignaciones bajo ese hash.

## Smoke de la consola de admisión

La revisión se toma de un binario limpio con la UI compilada en el mismo commit. Este comando hace seis GET sin sesión, cookies ni credenciales. Úsalo solo contra una instalación autorizada. No sigue redirecciones. Para una prueba local usa el certificado público creado por esa instalación.

```sh
SHA="$(minka version | jq -er 'select(.modified == false) | .commit')"
minka service-check -origin https://127.0.0.1:8443 -commit "$SHA" \
  -loopback-cert "$CONTROL/loopback.crt"
```

Para staging aprobado usa `minka service-check -origin "$ORIGIN" -commit "$SHA"` con un certificado de servidor de confianza. El archivo de loopback se rechaza fuera de 127.0.0.1. Se validan TLS 1.3, nombre, cadena, vigencia, continuidad del certificado, salud, readiness de admisión, capacidades, workflow, 401 anónimo, política CSP, índice y puntero de build. Se rechazan el caché del puntero, una versión de UI distinta y una restauración con la confianza local anterior.

El resultado prueba la superficie HTTP observada. Para acreditar el ejecutable remoto falta conciliar la imagen instalada con la evidencia de release independiente. El indicador de escrituras solo describe la configuración del servidor. El comando no autoriza tráfico, agentes, publicaciones, migraciones ni despliegues.

## Ventana de servicio y trazas locales

El operador puede tomar una muestra acotada con un binario de revisión limpia. Reserva un directorio de observación local 0700 separado de las copias, el estado y las credenciales. `-observe` crea un archivo nuevo 0600. La consola funciona con la opción desactivada por defecto. No se añade un endpoint de métricas.

```sh
umask 077
SHA="$(minka version | jq -er 'select(.modified == false) | .commit')"
minka serve -state "$CONTROL" -listen 127.0.0.1:8443 -observe "$PRIVATE/window-01.jsonl"
# Tras las sondas, el tráfico permitido y el cierre ordenado con SIGTERM o Ctrl+C
minka service-report -commit "$SHA" < "$PRIVATE/window-01.jsonl" > "$TRUSTED/window-01.json"
PIN="$(jq -er '.digest' "$TRUSTED/window-01.json")"
minka service-report -commit "$SHA" -digest "$PIN" -otlp < "$PRIVATE/window-01.jsonl" > "$PRIVATE/spans-01.jsonl"
```

Se registran hasta 100 000 respuestas con fecha, duración, método normalizado, categoría fija, código, interrupción e identificador aleatorio en `X-Minka-Trace`. Para ciertos resultados de identidad y tracker se guarda una referencia opaca distinta por respuesta que permite [cotejar el registro local](provider-setup.md#collect-a-private-access-observation). Se excluye del OTLP. No se guardan IP, ruta, parámetros, cookies, contenido ni identidad. La cola de 256 muestras evita frenar el servidor. Truncación, desborde, caída o escritura fallida invalidan la muestra. Si sucede, investiga el estado del volumen y la capacidad antes de tomar una ventana nueva. El digest externo detecta cambios respecto del registro conservado. No certifica por sí solo la identidad del operador. Aplica la retención privada aprobada y conserva solo la agregación necesaria.

El resumen sin umbrales informa observaciones. Para evaluar límites suministrados por el operador añade conjuntamente `-min-success N -p95-ms MS -error-bps BPS`. Requiere solicitudes válidas a `/healthz` y `/readyz`, y suficientes respuestas API 2xx o 3xx. El p95 usa rango más próximo sobre esas respuestas, excluye recursos, sondas y conexiones SSE. La tasa conservadora cuenta 5xx e interrupciones ajenas a sondas sobre esos fallos más los éxitos API. Redondea hacia arriba en puntos básicos. Los 401, 403 y 429 tienen contadores separados. Una sonda fallida, una infracción o una muestra insuficiente produce salida no exitosa al evaluar límites. Una alerta de throttling exige respetar la pausa del proveedor.

`-otlp` genera una solicitud OTLP/HTTP JSON por línea para un colector autorizado. No configura una red, una alarma externa ni una entrega continua. Para uso y costes por ticket consulta el ledger con `minka report -state "$STATE" -id "$RUN"` y `minka trace -state "$STATE" -id "$RUN"`. No conviertas una reserva en gasto ni deduzcas coste de las duraciones HTTP. Se requiere un entorno de staging con ventana, destinatario y presupuesto aprobados para demostrar la entrega de alertas y el SLO operativo.

## Copia privada de la consola y los proyectos

El comando `snapshot` cubre la consola SQLite v7 y sus ledgers locales v5. Detén la consola y cualquier proceso que use esos ledgers. Si queda un journal o una escritura pendiente, recupera primero el estado con la versión que lo creó. No borres archivos de recuperación. Usa un volumen privado cifrado, con propietario de servicio y directorio padre 0700. Conserva la huella en un registro de confianza separado del archivo.

```sh
umask 077
minka snapshot create -state "$CONTROL" -out "$PRIVATE/backup-01" > "$TRUSTED/backup-01.json"
DIGEST="$(jq -er '.digest' "$TRUSTED/backup-01.json")"
minka snapshot verify -from "$PRIVATE/backup-01" -digest "$DIGEST"
minka snapshot restore -from "$PRIVATE/backup-01" -digest "$DIGEST" -out "$PRIVATE/recovered-01"
minka serve -state "$PRIVATE/recovered-01" -listen 127.0.0.1:0
```

Comprueba que la sesión anterior devuelve 401. Inicia una nueva sesión local. Contrasta el ID del run, el manifiesto, las revisiones, los eventos y los permisos con el registro de corte. El destino debe ser nuevo. La copia contiene identidades ya vinculadas, verificadores de contraseña, contenido de tickets y decisiones. Mantén la copia y la restauración fuera del repo, los workspaces de agentes y los adjuntos. Nunca las publiques. No se copian sesiones, enlaces pendientes, desafíos PKCE, claves TLS, ficheros de proveedores, credenciales del worker ni recibos positivos de conexión. Se mantienen las pausas de proveedor y las reservas inciertas.

La restauración es puntual. Antes de dar acceso a terceros, concilia las bajas, roles, revisiones, vigencias, presupuestos, efectos del proveedor y revocaciones posteriores al corte. Mantén desconectados trackers y workers hasta completar esa conciliación. No reenvíes una creación cuya respuesta se perdió. Para revertir una actualización conserva el binario y estado previos, detén el nuevo proceso y valida la copia previa en un directorio aislado con el binario compatible. Un cambio de tráfico requiere aprobación de release. No uses una versión antigua sobre una base ya migrada.

## Copiar y restaurar un ledger independiente

Detén las admisiones y confirma que no haya trabajadores activos antes de una migración. Guarda el recibo fuera de la copia en un sitio privado y de confianza. Elige destinos nuevos, fuera del origen. No operes en paralelo sobre el original y una restauración de los mismos tickets.

```sh
minka backup -state "$STATE" -out "$ROOT/archive" > "$ROOT/receipt.json"
ID=$(jq -er .ID "$ROOT/receipt.json")
minka verify-backup -from "$ROOT/archive" -digest "$ID"
minka restore -from "$ROOT/archive" -digest "$ID" -out "$ROOT/restored"
minka audit -state "$ROOT/restored" -id "$RUN"
```

La copia incluye SQLite, objetos inmutables y recibos de efectos locales. No incluye espacios de trabajo, archivos de credenciales ni sesiones del proveedor. El marcador `COMPLETE` identifica un archivo sellado. `status` solo acepta directorios operativos. Si se interrumpe una escritura conserva el origen y verifica el destino antes de repetir la operación.

## Cambiar a PostgreSQL

Usa una base vacía exclusiva y una identidad de cliente autorizada. El archivo de conexión debe ser privado, de modo 0600 y ajeno al repositorio. Contiene una sola URL `postgresql://` con usuario, host, puerto y base, sin contraseña. Requiere `sslmode=verify-full` y las rutas absolutas `sslrootcert`, `sslcert` y `sslkey`. Guarda la clave privada con modo 0600. Añade un límite de conexión, por ejemplo `connect_timeout=5`. No uses variables de autenticación heredadas ni instancias de producción para pruebas.

```sh
minka migrate-postgres -from "$ROOT/archive" -digest "$ID" -out "$ROOT/pg" -postgres "$PROFILE"
minka audit -state "$ROOT/pg" -postgres "$PROFILE" -id "$RUN"
minka report -state "$ROOT/pg" -postgres "$PROFILE" -id "$RUN"
minka backup -state "$ROOT/pg" -postgres "$PROFILE" -out "$ROOT/portable" > "$ROOT/portable.json"
```

El marcador `POSTGRES` vincula la base y el directorio. Aporta `-postgres` en cada operación sobre ese estado. Si se pierde la confirmación de la migración, consulta el destino con el mismo perfil antes de actuar. La ausencia de correspondencia bloquea el acceso. La exportación desde PostgreSQL usa una instantánea consistente y se restaura como SQLite con el recibo nuevo. Los objetos siguen en el sistema de archivos del controlador. Este perfil continúa limitado a una plaza de ejecución.
