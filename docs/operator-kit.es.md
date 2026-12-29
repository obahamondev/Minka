# Minka para Linux AMD64

Este paquete privado permite revisar el plano de control en Linux x86-64 sin instalar Go, Docker o Node. El ejecutable de la aplicación es `bin/minka`. El verificador opcional `bin/check` usa la misma interfaz que un operador local. Para comprobar el contenido utiliza `sha256sum` de GNU Coreutils. Descomprime el archivo en un directorio privado y ejecuta los comandos desde la carpeta de la entrega.

## Demostración de un minuto

Compara primero el SHA-256 del archivo comprimido con el de la entrega. Comprueba los archivos descomprimidos antes de lanzar los binarios.

```sh
sha256sum --check --quiet SHA256SUMS
./bin/minka version
./bin/check -operator ./bin/minka
```

El verificador inicia Minka en una dirección de loopback con HTTPS y valida su certificado. Crea una cuenta temporal con una contraseña aleatoria, inicia sesión, configura un workspace y un proyecto, confirma dos veces el mismo ticket y comprueba que solo haya uno. Lee el evento de admisión del motor, compara las huellas de los diez archivos de diseño, reanuda el flujo de eventos y verifica que la descarga protegida devuelva HTTP 401 después de cerrar sesión. Apaga el servidor y elimina su propio directorio temporal al terminar.

La salida esperada incluye `tickets=1`, `engine=queued`, `verified_files=10`, `ledger_events=1`, `attempts=0` y `worker_authorized=false`. Los identificadores de la instalación de prueba cambian en cada ejecución. La evidencia del commit se encuentra en `evidence/version.json`. Si se incluyó una ejecución de GitHub Actions, `evidence/development.json` contiene el SHA que se verificó, el enlace, el intento y los pasos completados.

## Abrir el diseño de CAT-17

```sh
./bin/minka plan -workspace example -ticket testdata/catalog-ticket.json \
  -design testdata/catalog-design.json -policy testdata/catalog-policy.json \
  -out CAT-17
```

Abre `CAT-17/review.es.html` o `CAT-17/review.html` en un navegador local. Conserva los archivos juntos. El lector incluye el resumen funcional, la arquitectura, el modelo de datos y el documento técnico. El contenido del ejemplo está en inglés y los controles del lector están disponibles en español e inglés. Vuelve a generar el diseño solo en una carpeta nueva. El comando protege el directorio anterior.

## Qué demuestra

La admisión persistente, TLS, la autorización de acceso, el compilador documental y los hashes se verifican con código real. El ticket y la respuesta de arquitectura son datos sintéticos. El caso utiliza una entrada manual y no necesita conexión a un modelo. El perfil `intake_only` impide ejecutar agentes. Un recibo verde de CI no certifica inferencia, acceso a un tracker, seguridad del worker ni despliegue en producción.

En un [checkout del proyecto](https://github.com/obahamondev/Minka/tree/codex/core-fixture) se puede reconstruir el paquete desde el commit de `evidence/version.json` con Go 1.26.12, glibc y las dependencias del proyecto preparadas. Ejecuta `go mod download`, `go mod verify` y `bash ci/package-operator.sh` en un checkout limpio de Linux AMD64 compatible con Debian. Para incluir el recibo público añade el número de ejecución de desarrollo y el nombre de la rama como argumentos al último comando. Solo entonces el empaquetador consulta GitHub.

Consulta la [guía de instalación](https://github.com/obahamondev/Minka/blob/codex/core-fixture/docs/console.md) para el uso persistente con tu propia cuenta. El [supervisor](https://github.com/obahamondev/Minka/blob/codex/core-fixture/docs/specs/worker.md) se instala en un worker Linux aislado y requiere autorización independiente. Este paquete no contiene credenciales, perfiles de usuario, autoridad de firma ni un entorno de ejecución del modelo.

Los avisos en `notices` corresponden a las dependencias incluidas. Esta entrega privada no establece una licencia pública para Minka.
