# PILOT-42 · recorded execution

[Candidate 719783c](https://github.com/obahamondev/Minka/commit/719783c0b4fab3e9a6ee652e5aeddeba8118e1f4) · [Build](https://github.com/obahamondev/Minka/actions/runs/52530045557/job/162520854107) · [QA](https://github.com/obahamondev/Minka/actions/runs/52530045557/job/162520854673) · [Public projection](../internal/portable/history/pilot-42.json)

A synthetic ticket asked for a loopback Go readiness endpoint. Two real, separately identified turns produced the design and implementation on the portable macOS path. The operator identified the model as Astra. The receipt omits the model name. Its counts are local observations, with no provider signature or USD amount. A subsequent independent GitHub Actions run built and tested the same candidate. Neither a deployment nor a Linux worker is evidenced.

| Recorded fact | Evidence boundary |
| --- | --- |
| SPEC · 612 tokens | 13:22:26–13:22:36 UTC on 2026-12-29. The canonical answer digest, Spanish reader, ten artifacts and manifest reproduce from the reviewed fields. |
| Decision · v1 | A decision digest exists. The review subject binds the request, SPEC turn and manifest. Identity and decision time are absent. A fresh approval cannot be issued from the report. |
| Development · 761 tokens | 13:23:25–13:23:34 UTC. The threads and turns are distinct. The gap between turns includes unclassified time. |
| Independent checks | Attempt 1 finished at 13:25:01 UTC. The build and QA jobs ran on commit `719783c`. The contract exercises `GET /ready` (200 and JSON), `POST /ready` (405) and `GET /ready/missing` (404). |

## Read offline

```sh
go run ./cmd/minka evidence
```

This reads a pinned public report without network, accounts, a ticket database or a model. The report excludes the request, thread, turn, server and decision identifiers. A report cannot act as a receipt, transfer packet, CI authorization or new ticket. For a full, tenant-bound import see [console operations](console.md).

## Verify an offline handoff

Check the package SHA-256 against the separately supplied digest first. The packaged command `./bin/minka evidence -verify-viewer-stdin < evidence/PILOT-42.html` compares an untrusted HTML stream with the embedded file. It reads at most one byte past the expected length, never parses the supplied HTML and prints no input. A clean binary with Git metadata rejects a stale viewer commit, projection or file digest. The CLI reports an empty viewer commit for an unversioned source preview. The index and binary share a trust boundary. This check cannot authenticate the publisher of a modified binary.

## Reproduce with the original receipt in operator custody

Use a private directory and a new output name. Files containing operator observations stay outside version control. Supply the original bytes, including the final newline. Only the dedicated audit option reads public GitHub data. It checks the exact run, attempt, parent, candidate file, test contract, module and three trusted build inputs over HTTPS. A failed network check fails the command. It cannot silently downgrade to an offline success.

```sh
minka evidence -receipt-stdin -check-actions -review-out review.zip < portable-52530045557-1.json > report.json
minka verify-design -manifest sha256:41c3364fabc1043586419a2e9d9394fb950698fcf6f8e95fa576179030c2a101 < review.zip
```

The ZIP is a deterministic reproduction of the planned design. Its manifest and Spanish document match their independent pins. The portable proof hashes the typed receipt with its proof field cleared and the trusted inputs. The file digest covers the original JSON bytes. The archive digest covers the reproduced ZIP.

| SHA-256 subject | Digest |
| --- | --- |
| Operator receipt file | `6ccddef381b35663251ee78b807b91a28c47173f5930b63738c148a00cf771ad` |
| Portable proof | `6ff20b50387f22471efb8181c5962c39dd7f475842873c0ac2ea209bb557f068` |
| Design manifest | `41c3364fabc1043586419a2e9d9394fb950698fcf6f8e95fa576179030c2a101` |
| Reproduced archive | `4ceee2bf61a09f46c8b533a4b0e2588a4d243afd97c34e0771fbdc0f6aa87298` |
| Original Spanish reader | `b2a9f779b8c5ee82c0bbcb00b75c41846afbde55ffb890f6b997021a285c3005` |
| Public report | `7bf33eee97e427a926eaa7fa6d8df06821be72d337d04a8866724337d04b8a49` |

## Lectura en español

`minka evidence` muestra una ejecución anterior sin iniciar sesión, gastar tokens ni ejecutar código del candidato. El ticket es sintético y los dos turnos son reales. Hubo 1.373 tokens medidos. El precio queda sin medir. La aprobación corresponde al manifiesto de la revisión v1. El recibo carece de la identidad del revisor y de la hora de aprobación. El diario completo sigue siendo obligatorio para importar un ticket. Abre `review.es.html` dentro de la carpeta extraída para leer el diseño. La ejecución de CI y sus enlaces permiten auditar el resultado de build y QA. La etapa de despliegue quedó fuera del piloto.
