# Minka para Linux AMD64 y macOS

Esta carpeta contiene el plano de control con la interfaz embebida. El ejecutable de la aplicación es `bin/minka`. El verificador `bin/check` utiliza la misma interfaz que un operador local. Linux admite el archivo privado para x86-64. En Mac, [compila la carpeta nativa](https://github.com/obahamondev/Minka/blob/codex/product-integration/docs/console-ui.md#private-native-install-on-macos) en el equipo de destino con el código revisado. Para ejecutar la aplicación empaquetada basta el sistema operativo compatible.

## Piloto portable de 90 segundos

Para ensayar en Mac basta el HTML descargado. En Finder elige **Abrir con** y selecciona el navegador. No necesitas instalar la aplicación ni ejecutar el binario para Linux. Si usas la carpeta del paquete, abre `evidence/PILOT-42.html` y elige **ES**. También puedes crear otro archivo con `./bin/minka evidence -out PILOT-42.html`. La vista abre sin conexión. Las cifras provienen del piloto portable y la última pantalla compara el informe original con una copia alterada. El recibo no permite ejecutar el worker ni desplegar. El archivo `evidence/pilot-42.json` contiene el informe público saneado.

Una vez verificada la entrega, comprueba una copia del visor antes de abrirla con `./bin/minka evidence -verify-viewer-stdin < evidence/PILOT-42.html`. El comando compara todos los bytes con los del visor incluido en este binario y devuelve la revisión y dos huellas. No abre el documento ni requiere conexión. Un HTML de otra compilación puede diferir aunque documente el mismo piloto.

## Prueba local independiente con cuentas sintéticas

Si recibiste el archivo Linux, compara primero su SHA-256 con el de la entrega y descomprímelo en una carpeta privada. En ambos sistemas abre la carpeta de la entrega y verifica los archivos antes de lanzar los binarios.

```sh
if [ "$(uname -s)" = Darwin ]; then
  shasum -a 256 -c SHA256SUMS
else
  sha256sum --check --quiet SHA256SUMS
fi
./bin/minka version
./bin/check -require-ui -operator ./bin/minka
```

El verificador inicia Minka en una dirección de loopback con HTTPS y valida su certificado. Crea una cuenta temporal con una contraseña aleatoria, inicia sesión, configura un workspace y un proyecto, confirma dos veces el mismo ticket y comprueba que solo haya uno. Lee el evento de admisión del motor, compara las huellas de los diez archivos de diseño, reanuda el flujo de eventos y verifica el ZIP descargado. Un segundo cliente conserva la sesión anterior durante la renovación y el cierre de sesión. En ambos casos la API rechaza el acceso anterior con HTTP 401, incluso a la descarga protegida. Apaga el servidor y elimina su propio directorio temporal al terminar.

El recibo del empaquetado se guarda en `evidence/console.json`. La salida esperada incluye `ui_verified=true`, `tickets=1`, `engine=queued`, `verified_files=10`, `ledger_events=1`, `attempts=0`, `retired_session=401`, `revoked_session=401` y `worker_authorized=false`. Los identificadores de la instalación de prueba cambian en cada ejecución. La evidencia del commit se encuentra en `evidence/version.json`. Los comprobantes opcionales de GitHub se guardan en `evidence/integration.json`, `evidence/browser.json` y `evidence/macos.json`. La rama anterior `codex/core-fixture` conserva `evidence/development.json`.

## Iniciar la consola con una cuenta persistente

En Bash, desde una carpeta privada y con una contraseña exclusiva de al menos 12 caracteres, crea el propietario de forma explícita. Para volver a entrar basta con volver a iniciar el servicio con el mismo directorio.

```sh
set +x
umask 077
read -rs -p 'Contraseña del propietario ' MINKA_INPUT
printf '\n'
printf '%s\n' "$MINKA_INPUT" | ./bin/minka user init -name owner -password-stdin
unset MINKA_INPUT
./bin/minka serve
```

La dirección inicial es `https://127.0.0.1:8443`. Verifica `curl --fail --cacert .minka/console/loopback.crt https://127.0.0.1:8443/readyz` en otra terminal. Para el navegador usa una cadena de confianza válida del operador y su clave con `-tls-cert` y `-tls-key`. Respeta las alertas de confianza. Nunca compartas el directorio `.minka`. La opción local `-open-browser` abre el origen de loopback mediante el lanzador del sistema. No cambia la confianza del equipo.

En la primera sesión crea un espacio y un proyecto, elige el tracker local, configura la política con un SHA conocido y revisa la vista previa de un ticket. Su confirmación persiste el ingreso en la cola. El mapa y el tablero muestran el mismo estado. Cambiar el alcance genera una solicitud de revisión. Hace falta otro usuario autorizado para aprobarla. La cuenta del verificador se destruye al terminar y no concede acceso a esta instalación.

## Abrir el diseño de CAT-17

```sh
./bin/minka plan -workspace example -ticket testdata/catalog-ticket.json \
  -design testdata/catalog-design.json -policy testdata/catalog-policy.json \
  -out CAT-17
```

Abre `CAT-17/review.es.html` o `CAT-17/review.html` en un navegador local. Conserva los archivos juntos. El lector incluye el resumen funcional, la arquitectura, el modelo de datos y el documento técnico. El contenido del ejemplo está en inglés y los controles del lector están disponibles en español e inglés. Vuelve a generar el diseño solo en una carpeta nueva. El comando protege el directorio anterior.

## Conservar una revisión privada

En **Conocimiento**, el inspector o una solicitud de diseño, selecciona **Descargar diseño ZIP**. Guarda la copia en una carpeta privada. Antes de extraerla, compara el manifiesto con el valor de la revisión que verificaste en la consola. Sustituye `MANIFEST` y `ARCHIVE` por el digest independiente con prefijo `sha256:` y la ruta al ZIP.

```sh
./bin/minka verify-design -manifest "$MANIFEST" < "$ARCHIVE"
```

El comando comprueba el manifiesto y sus diez archivos sin extraerlos ni conectarse a la red. Debe devolver `verified_files=10` y `execution_authorized=false`. Los cuatro documentos se abren desde `review.es.html` o `review.html` una vez extraído el ZIP verificado. Revocar el acceso al proyecto impide descargas futuras. Protege también las copias que ya descargaste.

## Importar un piloto completado

El paquete incluye `./bin/minka import-pilot -h`. Se puede usar desde una carpeta ajena al repositorio. El binario comprueba el hash del contrato integrado de PILOT-42 antes de leer la evidencia.

Solo el operador debe ejecutar la [importación local](https://github.com/obahamondev/Minka/blob/codex/product-integration/docs/specs/pilot-import.md). Se requieren una especificación aprobada, una segunda sesión de desarrollo completada, un proyecto configurado y los identificadores exactos de la política y del manifiesto. El traspaso entre equipos exige además el comprobante de GitHub Actions para ese mismo candidato. Conserva el diario, el perfil del agente y las credenciales en su equipo de origen. El comando nunca abre una sesión de modelo ni concede autorización al worker.

Si la CLI indica `-destination-stdin`, el propietario puede abrir **Configuración → Destino privado de evidencia** en el proyecto local de Minka. Compara el commit base y el modelo con los del diario. El [procedimiento de transferencia](https://github.com/obahamondev/Minka/blob/codex/product-integration/docs/specs/pilot-import.md#owner-destination-from-settings) permite pasar los identificadores por la entrada estándar. La consola solo muestra el destino. La importación se ejecuta en una terminal privada y exige los comprobantes originales. No compartas los identificadores ni el diario en capturas.

## Qué demuestra

La admisión persistente, TLS, la autorización de acceso, el compilador documental y los hashes se verifican con código real. El ticket y la respuesta de arquitectura son datos sintéticos. El caso utiliza una entrada manual y no necesita conexión a un modelo. El perfil `intake_only` impide ejecutar agentes. Un recibo verde de CI no certifica inferencia, acceso a un tracker, seguridad del worker ni despliegue en producción.

En un [checkout del proyecto](https://github.com/obahamondev/Minka/tree/codex/product-integration) se puede reconstruir el paquete desde el commit de `evidence/version.json` con Go 1.26.12, glibc, compilador C, jq, readelf y Node 24. Ejecuta `go mod download`, `go mod verify`, `(cd frontend && npm ci --ignore-scripts --no-audit --no-fund)` y `bash ci/package-operator.sh` en un checkout limpio de Linux AMD64 compatible con Debian. Solo se consulta GitHub cuando se solicitan comprobantes.

Consulta la [guía de instalación](https://github.com/obahamondev/Minka/blob/codex/product-integration/docs/console.md) para el uso persistente con tu propia cuenta. El [supervisor](https://github.com/obahamondev/Minka/blob/codex/product-integration/docs/specs/worker.md) se instala en un worker Linux aislado y requiere autorización independiente. Este paquete no contiene credenciales, perfiles de usuario, autoridad de firma ni un entorno de ejecución del modelo.

Los avisos en `notices` corresponden a las dependencias incluidas. Esta entrega privada no establece una licencia pública para Minka.

## Adjuntar comprobantes de GitHub

Usa la rama exacta del commit revisado, `codex/readiness-review` o `codex/product-integration`. Si solicitas comprobantes, pasa primero el identificador de integración y luego el del navegador para ese mismo SHA. Añade el de macOS solo cuando haya finalizado correctamente en el mismo SHA. Una tarea cancelada antes de arrancar deja la ejecución nativa sin verificar.

```sh
BRANCH=codex/readiness-review
bash ci/package-operator.sh "$RUN_INTEGRATION" "$BRANCH" "$RUN_BROWSER"
```

Si el paquete incluye el comprobante de integración, puedes consultar la ejecución sin recompilar. Abre una terminal en la carpeta del paquete. Lee el SHA del binario y la rama y el identificador del comprobante.

```sh
SHA="$(jq -er .commit evidence/version.json)"
BRANCH="$(jq -er .Branch evidence/integration.json)"
RUN_INTEGRATION="$(jq -er .Run evidence/integration.json)"
./bin/minka ci -suite integration -repo obahamondev/Minka -branch "$BRANCH" -sha "$SHA" -run "$RUN_INTEGRATION"
```

La CLI coteja el repositorio público, el SHA, la rama, el evento de publicación, el último intento, los trabajos y el orden de los pasos exigidos. Compara los archivos de entrada del flujo con los del binario. Un intento posterior durante la consulta invalida el resultado. Cada comprobante identifica las entradas revisadas y enlaza los trabajos. Los controles opcionales de la rama original se verifican por separado con `-protocol`.

Solo se hacen lecturas públicas sin credenciales. Si GitHub limita la consulta, respeta el plazo indicado y vuelve a ejecutar el comando. Sin argumentos, el empaquetador usa dependencias locales y omite los comprobantes en línea. Un fallo conserva la carpeta temporal privada bajo `bin/.operator-*` sin reservar el nombre final. No distribuyas un directorio temporal.
