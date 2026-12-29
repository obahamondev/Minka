# Ejercicio histórico de plantilla en Linux

**Alcance revisado el 29 de diciembre de 2026.** Esta guía conserva el recorrido sintético de cuatro pasos. Para la entrevista abre [el recorrido de 90 segundos](start.md#recorrido-en-español) y el [recibo de PILOT-42](pilot-evidence.md). La plantilla no intervino en los dos turnos reales del piloto portable.

[Presentación en inglés](Minka-case-study.pdf) · [Caso técnico](case-study.md) · [Recibo de CI](sample/ci.json) · [Restauración de LOCAL-41](sample/recovery.json)

## Un ticket, cuatro pasos

En la rama `codex/core-fixture`, desde la raíz del repositorio, usa Go 1.26, Git en `/usr/bin/git` y un compilador de C para el controlador SQLite. La descarga inicial de módulos necesita acceso al origen configurado de Go.

```sh
go mod download
go mod verify
go build -o minka ./cmd/minka
./minka validate
./minka demo -ticket testdata/health.json -out demo-output
```

Elige un directorio de salida nuevo. Minka rechaza uno existente para preservar el resultado anterior. El ejemplo genera una especificación y código Go mediante una plantilla local. Git, el compilador y el proceso de pruebas se ejecutan de verdad. No requiere credenciales, Docker ni servicios externos después de descargar las dependencias del controlador.

| Paso | Qué inspeccionar | Cómo comprobarlo |
| --- | --- | --- |
| Especificación | [Objetivo y tres criterios](sample/spec.md), arquitectura y plan | `cat demo-output/spec.md` |
| Desarrollo | [Código](sample/main.go.txt) y parche | `git -C demo-output log -2 --oneline` y `cat demo-output/candidate.patch` |
| Compilación | Binario local y resultado del proceso | `sha256sum demo-output/service` debe coincidir con `Binary` en el recibo de la misma ejecución, sin el prefijo `sha256:` |
| Pruebas | Tres casos con resultado satisfactorio y paquete aprobado | `cat demo-output/test.log` y `cat demo-output/receipt.json` |

El [recibo de SAMPLE-17](sample/receipt.json) muestra el modo `local-template`, el mismo SHA de candidato en compilación y QA, ambos códigos de salida en cero y tres pruebas aprobadas. El digest del binario puede variar con la versión de Go y la plataforma. El resultado `fixture_verified` corresponde al ejemplo local. Ninguna fase de este comando invoca Codex o publica una versión.

Para comprobar el servicio generado por la plantilla, inicia `./demo-output/service` en una terminal y ejecuta lo siguiente en otra. Detén el servicio con Ctrl+C. Usa este procedimiento exclusivamente con la salida de la plantilla incluida en el ejemplo.

```sh
curl -i http://127.0.0.1:8080/healthz
curl -i -X POST http://127.0.0.1:8080/healthz
curl -i http://127.0.0.1:8080/healthz/missing
```

Los resultados esperados son HTTP 200 con `{"status":"ok"}`, HTTP 405 y HTTP 404, en ese orden. Para probar otro ticket, usa una copia de `testdata/health.json` con una descripción como `GET /ready returns 200 with a JSON status of healthy`. Avanza `revision` y `updated_at` si reutilizas el estado de un ticket existente. Esta gramática acotada impide que el texto del ticket se ejecute como un comando.

## Aprobación y recuperación

El recorrido persistente guarda SQLite, eventos y artefactos verificados en un directorio privado. Usa un directorio independiente para cada escenario. Los comandos siguientes requieren `jq` para leer los dos identificadores de la salida JSON. También puedes copiarlos de los campos `run_id` y `wait.Subject`.

```sh
STATE=.minka/manual
RESULT=$(./minka run -state "$STATE")
RUN=$(printf '%s' "$RESULT" | jq -er '.run_id')
SUBJECT=$(printf '%s' "$RESULT" | jq -er '.wait.Subject')
./minka show -state "$STATE" -id "$RUN" -node spec -file spec.md
```

Si apruebas la especificación del ejemplo, usa el identificador exacto y detén el recorrido al registrar el candidato.

```sh
./minka approve -state "$STATE" -id "$RUN" -subject "$SUBJECT"
./minka resume -state "$STATE" -id "$RUN" -until implement
./minka show -state "$STATE" -id "$RUN" -node implement -file candidate.json
./minka events -state "$STATE" -id "$RUN"
./minka trace -state "$STATE" -id "$RUN"
./minka report -state "$STATE" -id "$RUN"
RECEIPT=$(./minka backup -state "$STATE" -out .minka/backup-01)
PROOF=$(printf '%s' "$RECEIPT" | jq -er .ID)
./minka verify-backup -from .minka/backup-01 -digest "$PROOF"
./minka restore -from .minka/backup-01 -digest "$PROOF" -out .minka/restored-01
./minka audit -state .minka/restored-01 -id "$RUN"
```

`resume` sin `-until` continúa hasta la siguiente espera. La aprobación de integración usa otro identificador. `-auto` está reservado al ejemplo simulado. En el flujo de siete fases, CI, integración y staging se representan mediante datos de prueba. Los resultados de esos pasos no acreditan un despliegue.

## Ruta de dos sesiones Codex

```sh
./minka validate -workflow workflows/codex-pilot.yaml
./minka doctor
```

La validación comprueba el grafo. El diagnóstico prueba si Linux permite crear los espacios de nombres necesarios. Si falla, el proceso termina con código distinto de cero. No se debe desactivar el aislamiento ni compartir el directorio personal de credenciales.

La [guía de operación](operations.es.md) cubre la instalación, la revisión de arquitectura, el historial por intento y la copia portátil de PostgreSQL. Guarda el recibo del respaldo fuera del archivo. Reanuda únicamente una copia.

La CLI ofrece `minka codex run` con un [supervisor de Linux](specs/worker.md) autorizado. El comando `minka doctor -worker "$PROFILE" -app -json` comprueba el transporte, la cuenta, el modelo y la disponibilidad de uso incluido antes de enviar un ticket. El éxito de la sonda de contenedor en Actions solo acredita ese entorno de prueba.

La integración programática en [internal/codexpilot](../internal/codexpilot) requiere un entorno de ejecución aprobado, acceso autorizado a un modelo, aprobación humana de la especificación y un verificador separado. El comando `demo` sigue usando una plantilla. Puedes inspeccionar el intercambio entre roles con `go test -v ./internal/codexpilot -run TestTwoRoleProtocol`. Ese test usa un servidor en memoria e impide que se ejecute el código del candidato sin un verificador autorizado.

Consulta la [matriz de los 17 documentos](acceptance.md) y los [límites del entorno de ejecución](specs/runtime.md) para distinguir las pruebas locales de lo pendiente.
