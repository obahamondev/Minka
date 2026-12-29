# Minka para Linux AMD64 y macOS

Esta carpeta contiene el plano de control con la interfaz embebida. El ejecutable de la aplicación es `bin/minka`. El verificador `bin/check` utiliza la misma interfaz que un operador local. Linux admite el archivo privado para x86-64. En Mac, [compila la carpeta nativa](https://github.com/obahamondev/Minka/blob/codex/product-integration/docs/console-ui.md#private-native-install-on-macos) en el equipo de destino con el código revisado. Para ejecutar la aplicación empaquetada basta el sistema operativo compatible.

## Demostración de un minuto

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

El verificador inicia Minka en una dirección de loopback con HTTPS y valida su certificado. Crea una cuenta temporal con una contraseña aleatoria, inicia sesión, configura un workspace y un proyecto, confirma dos veces el mismo ticket y comprueba que solo haya uno. Lee el evento de admisión del motor, compara las huellas de los diez archivos de diseño, reanuda el flujo de eventos y verifica que la descarga protegida devuelva HTTP 401 después de cerrar sesión. Apaga el servidor y elimina su propio directorio temporal al terminar.

El recibo del empaquetado se guarda en `evidence/console.json`. La salida esperada incluye `ui_verified=true`, `tickets=1`, `engine=queued`, `verified_files=10`, `ledger_events=1`, `attempts=0` y `worker_authorized=false`. Los identificadores de la instalación de prueba cambian en cada ejecución. La evidencia del commit se encuentra en `evidence/version.json`. Si se incluyó una ejecución de GitHub Actions, `evidence/development.json` contiene el SHA que se verificó, el enlace, el intento y los pasos completados.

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

## Qué demuestra

La admisión persistente, TLS, la autorización de acceso, el compilador documental y los hashes se verifican con código real. El ticket y la respuesta de arquitectura son datos sintéticos. El caso utiliza una entrada manual y no necesita conexión a un modelo. El perfil `intake_only` impide ejecutar agentes. Un recibo verde de CI no certifica inferencia, acceso a un tracker, seguridad del worker ni despliegue en producción.

En un [checkout del proyecto](https://github.com/obahamondev/Minka/tree/codex/product-integration) se puede reconstruir el paquete desde el commit de `evidence/version.json` con Go 1.26.12, glibc, compilador C, jq, readelf y Node 24. Ejecuta `go mod download`, `go mod verify`, `(cd frontend && npm ci --ignore-scripts --no-audit --no-fund)` y `bash ci/package-operator.sh` en un checkout limpio de Linux AMD64 compatible con Debian. Para incluir el recibo público añade el número de ejecución de desarrollo y el nombre de la rama como argumentos al último comando. Solo entonces el empaquetador consulta GitHub.

Consulta la [guía de instalación](https://github.com/obahamondev/Minka/blob/codex/product-integration/docs/console.md) para el uso persistente con tu propia cuenta. El [supervisor](https://github.com/obahamondev/Minka/blob/codex/product-integration/docs/specs/worker.md) se instala en un worker Linux aislado y requiere autorización independiente. Este paquete no contiene credenciales, perfiles de usuario, autoridad de firma ni un entorno de ejecución del modelo.

Los avisos en `notices` corresponden a las dependencias incluidas. Esta entrega privada no establece una licencia pública para Minka.
