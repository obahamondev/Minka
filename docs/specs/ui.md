# Minka · SPEC UI-01 · Adenda 01

**Consola de operación y decisiones** · 29 de diciembre de 2026 · Revisión documental

Complementa la edición del 28 de diciembre de 2026 de `SPEC-UI-01-Minka.md` (SHA-256 `2fdc23d627dba1fb47a5325a89b78ac537deac9a1619ed150df256e2c5566632`). Prevalece en navegación, diseño, intervención manual y orden de implementación. Siguen vigentes los 17 specs del núcleo, el contrato del §7 y los criterios UI-01 a UI-17 del §9. Los criterios A01–A10 de esta adenda son requisitos de aceptación pendientes.

**Condición de inicio.** Antes de implementar la consola se debe validar un ticket aislado de extremo a extremo con intake y triage, dos sesiones reales de Codex (spec y desarrollo), aprobación de la spec exacta, cambio identificable, build y QA independiente. Se requieren recibos de sesiones y turnos, revisión, artefactos y resultados. Un fixture, una conexión al proveedor o CI verde por separado no satisfacen esta condición. Esta revisión no autoriza inferencia, gastos, publicación de credenciales, merge ni despliegue.

## Experiencia y navegación

La consola permite pasar de un bloqueo de proyecto a su evidencia y a una decisión trazable sin perder el ticket seleccionado. Nuxt, Vue 3, TypeScript y shadcn-vue componen una SPA estática servida por Go en el mismo origen. La identidad visual combina superficies de grafito o marfil, acento turquesa, profundidad y brillo focalizado en la selección. Usar sans legible, monoespaciada para IDs y logs, cifras tabulares y colores semánticos acompañados de texto e iconos. Los colores de fase se distinguen de las señales de riesgo y salud.

La barra principal incluye selector de workspace y proyecto, búsqueda, modo, última sincronización y **Approvals / Inbox** siempre visible con pendientes autorizados. En móvil se llega a la bandeja en un toque. Mantener enlaces profundos y rutas de UI-01 al reorganizar las vistas.

| Navegación EN / ES | Acceso a vistas existentes |
|---|---|
| Overview / Resumen | Flujo, capacidad, resultados y decisiones próximas |
| Board / Tablero | Tickets, intake, lista, Kanban, dependencias e inspector |
| Threads / Hilos | Runs, sesiones, agentes y workers |
| Monitoring / Monitoreo | Insights, trazas, logs, releases y recuperación |
| Knowledge / Conocimiento | Specs, artefactos y catálogo de workflows |
| Guardrails / Políticas | Límites, reglas, simulación e historial de políticas |
| Settings / Configuración | Proyectos, integraciones, preferencias y auditoría |
| Approvals / Aprobaciones | Bandeja de atención y decisiones |

## Criterios por vista

### A01 · Overview

El símbolo de infinito DevOps usa siete segmentos de color diferenciado y agrupa **Intake, Triage, Spec, Desarrollo, QA y revisión, Build y Deploy**. El DAG fijado al run determina las dependencias, el orden efectivo y los nodos omitidos. Filtrar por proyecto, periodo, modo y estado recalcula conteos y lista con los mismos datos. Cada indicador enlaza a los tickets o recibos que lo sustentan.

- En 3D, al pasar el puntero sobre un segmento, enfocarlo o tocarlo, se ilumina su contorno y ascienden líneas hasta nodos con ID y título reales. Activar el nodo o título abre el inspector. Agrupar etiquetas densas con conteo y lista desplegable. Zoom, desplazamiento y restablecimiento admiten teclado, botones y tacto.
- Mostrar throughput de tickets únicos por resultado y periodo, lead time desde aceptación, cycle time desde inicio efectivo hasta el mismo terminal, WIP, bloqueos, presupuesto disponible y salud observada de releases. Indicar ventana, fuente, muestra, cobertura y antigüedad. Los tickets sin cierre permanecen fuera de las duraciones terminales.
- **Aceptación.** Con los mismos filtros, mapa 3D, alternativa 2D y lista llevan a los mismos IDs y totales, incluso al expandir grupos o recibir un evento. Sin evidencia de salud se ve N/D.

### A02 · Inspector del ticket

Enlace estable acotado a workspace, proyecto, ticket, revisión, run e intento. Mostrar creador, responsables humanos y agentes, fase, estado del motor y del tracker, próximo paso, DAG y dependencias. Vincular entradas, salidas y artefactos versionados con digest, historial de transiciones, bloqueos, criterios cumplidos y pendientes, tiempo activo y en espera, tokens, costo confirmado y estimado, PR, build, pruebas, despliegue, aprobaciones, deuda y riesgos.

**Aceptación.** Un criterio abre su evidencia del intento elegido. Tras un reintento se puede consultar el fallo anterior sin atribuirle el resultado nuevo. Un enlace de otro proyecto sin permiso no revela título, contenido ni adjuntos. Volver restaura filtros y foco.

### A03 · Board

Arrastrar o elegir «Solicitar cambio de etapa» con teclado abre una vista previa calculada por Go. La tarjeta conserva su posición. Solo el creador autenticado con permiso en ese ámbito puede solicitar la transición manual. Go verifica identidad, autoría, RBAC, política y versión también ante un POST directo. El motor conserva sus transiciones automáticas válidas.

| Dirección | Impacto que debe exponerse antes de confirmar |
|---|---|
| Retroceso | Salidas y artefactos invalidados, nodos que se repetirán, trabajo perdido, deuda añadida y opciones de recuperación |
| Avance | Checks y criterios pendientes, bloqueos, dependencias futuras, deuda técnica y consecuencias para QA y seguridad |

El modal exige motivo, justificación, alcance, riesgos y aceptación explícita. Separar gasto histórico de tokens y USD incrementales estimados con su fuente y supuestos. Si faltan datos, mostrar N/D. Mostrar aprobaciones necesarias y posibilidad de reversión. Una confirmación nunca anula un control obligatorio. Aplicar solo tras autorización y recibo del motor. Auditar solicitud, decisión, efecto y cualquier reversión como operación nueva.

**Aceptación.** Cancelar, carecer de autoría, encontrar un control obligatorio o recibir una versión obsoleta deja el ticket intacto. Un cambio automático mientras el modal está abierto invalida la vista previa. Repetir una solicitud idéntica no duplica la transición.

### A04 · Threads

Árbol lateral por proyecto, ticket, fase, hilo y run. Mostrar rol, proveedor, modelo efectivo, estado, consumo y sesiones anteriores. La vista tipo Codex transmite en vivo mensajes visibles, acciones y resultados permitidos. Excluir secretos, instrucciones internas y razonamiento privado antes de transmitirlos.

**Aceptación.** Una instrucción en línea se valida contra permisos, alcance y revisión de spec. Si cambia alcance, criterios, dependencias, seguridad o presupuesto, detener su ejecución y abrir una propuesta versionada con diff, advertencias, alternativas, aclaraciones, recomendación e impacto. Solo tras aprobación se crea una revisión nueva. Una instrucción ambigua pide aclaración. Auditar instrucciones y respuestas sanitizadas, manteniendo accesible la sesión anterior.

### A05 · Monitoring

Desglosar por periodo, proyecto, ticket, revisión, fase, agente, modelo, run e intento. Separar tokens de entrada, salida, caché y razonamiento cuando se reporten, herramientas, sesiones, tiempo de conversación, sincronización, cola, espera y mediciones de build, pruebas e infraestructura. Distinguir USD liquidados, reservas y estimaciones con fuente y versión de tarifa. Un dato ausente queda en N/D. Mantener el presupuesto acumulado entre revisiones.

Los logs abren en error y advertencia, con opción de ver todos, búsqueda por traza o ticket, línea temporal para analizar causas, exportación autorizada y alertas por presupuesto y fallos.

**Aceptación.** Repetir un evento o recibir contadores acumulados no infla los totales. Respetar subconjuntos de tokens y tiempos superpuestos. Sin tarifa o evidencia de consumo no atribuir gasto. Desde una alerta se llega al intento y a sus eventos correlacionados. Pantalla y exportación aplican la misma redacción de secretos.

### A06 · Knowledge

Agrupar specs y artefactos por ticket y etapa con autor, revisión inmutable, comparación, aprobación y commit. Editar genera un borrador. El modal recoge motivo y justificación, alternativas, alcance e impacto en dependencias, QA, seguridad y costo. Reutilizar este circuito para propuestas de Threads.

**Aceptación.** Rechazar un borrador conserva la versión vigente. Aceptarlo exige al aprobador correspondiente y la base exacta. La nueva revisión enlaza decisión, diff y commit. Solo se replanifican nodos afectados y sus dependientes invalidados. El historial y los artefactos de revisiones previas siguen consultables.

### A07 · Guardrails

Políticas manuales versionadas por workspace, proyecto y ticket. Mostrar reglas heredadas y efectivas de permisos, presupuestos, concurrencia, herramientas permitidas, seguridad, pruebas, promoción y rollback. Cada cambio sensible requiere revisión, aprobación y auditoría del antes y después.

**Aceptación.** Simular un borrador informa tickets afectados, reglas aplicadas y decisiones previstas sin modificar ejecuciones, invocar modelos ni consumir cuota. Go rechaza cualquier intento de relajar límites obligatorios de plataforma, incluso desde una regla más específica o una cuenta administradora.

### A08 · Settings

Gestionar miembros y roles, preferencias, idioma, tema, notificaciones, retención, entornos y destinos. Para GitHub, Jira, Linear, Notion, Slack y otros conectores mostrar alcance, capacidades, último éxito y errores. Las credenciales solo se vinculan mediante referencias privadas resueltas por el servidor.

**Aceptación.** Una conexión de lectura conserva ese límite. Sin autorización no se habilitan escrituras ni destinos experimentales. Cambiar de proyecto descarta selección, caché y suscripciones del ámbito anterior. Ningún secreto aparece en navegador, preferencias, logs o exportaciones.

### A09 · Approvals / Inbox

Centralizar transiciones, cambios de spec y política, desbloqueos y despliegues. Ordenar por riesgo y caducidad. Mostrar solicitante, aprobador permitido, evidencia, alcance, versión, destino, impacto y vencimiento. Permitir aprobar, rechazar o pedir cambios según política, con separación de funciones.

**Aceptación.** Si cambia el digest, head, evidencia, destino, política o plazo, la decisión queda invalidada y requiere revisión nueva. Un doble clic genera un único recibo. Ante respuesta perdida, consultar el resultado antes de cualquier reintento. Aprobar una solicitud no acredita por sí mismo la ejecución ni la salud de un despliegue.

## A10 · Contrato y aceptación transversal

- **Autoridad.** Mantener la API propuesta `/api/v1`, tipos derivados de Go, sesión local autenticada en loopback, CSRF, capacidades y autorización del servidor por ámbito. Usar comandos tipados, `Idempotency-Key`, `request_id`, `expected_revision`, `expected_policy_digest`, `subject_digest`, `expected_head` y `reason` según acción. Ante 409/412 refrescar y volver a revisar. Leer datos nunca activa agentes. El navegador no controla directamente DB, shell, proveedores ni scheduler.
- **Eventos.** Snapshot consistente con cursor y SSE filtrado por ámbito, reanudación con `Last-Event-ID`, deduplicación por ID y recarga ante hueco o 410. Si falla SSE, consultar con espera progresiva. Al reconectar, verificar que conteos, historial y decisiones coinciden con el snapshot sin duplicados ni efectos repetidos.
- **Estados en cada vista.** Durante carga indicar progreso. En vacío distinguir ausencia de registros de filtros sin coincidencias. Ante error ofrecer reintento de lectura e ID de solicitud. Al desconectar, marcar último dato y hora como desactualizados e impedir decisiones hasta reconciliar. Explicar capacidades no disponibles. Separar fixture, piloto, modelo real, QA independiente, CI y release por evidencia.
- **Accesibilidad.** Comprobar EN/ES completos y temas claro/oscuro a 390, 1024 y 1440 px, zoom al 200 %, WCAG 2.2 AA, contraste de texto normal ≥ 4,5:1, lector de pantalla, foco visible y retorno al cerrar modales. Todas las acciones funcionan sin ratón. Respetar movimiento reducido y ofrecer lista equivalente a cada grafo.
- **Rendimiento.** La vista 2D y la lista funcionan sin GPU. Cargar 3D bajo demanda tras la vista operable, suspenderlo fuera de pantalla y conservar selección si se pierde el contexto gráfico. Paginar y diferir logs y grafos. Con 1.000 tickets y 20.000 eventos, medir p95 local de Overview < 2 s, primer render de ticket < 1,5 s y evento a pantalla < 2 s. Registrar equipo, navegador, método y resultados.

## Entregas y exclusiones

| Etapa | Alcance verificable | Queda para después |
|---|---|---|
| P0 local | Tras la condición de inicio, consola bilingüe con ambos temas, Overview 2D, Board en lista y Kanban de consulta, inspector, DAG, hilos de lectura, uso básico, evidencia, Inbox con decisiones locales válidas, SSE y configuración de lectura. El operador puede seguir un fallo y su reintento sin nueva inferencia. | 3D, transiciones manuales, instrucciones en línea, edición de políticas y specs, conexiones nuevas, SSO y entrega real |
| P1 por proyecto | Infinito 3D progresivo, cambios de etapa gobernados, Threads interactivo, Knowledge con revisiones, simulación de políticas, Monitoring ampliado, proyectos, vistas guardadas, workflows validados, conectores autorizados y releases de lectura | Administración multiusuario alojada, políticas distribuidas, secretos gestionados y operaciones reales de producción |
| P2 alojado | OIDC/SSO, roles y aislamiento entre organizaciones, auditoría avanzada, políticas administradas, conexiones gestionadas, alertas externas, entrega y recuperación por destino aprobado, métricas DORA con evidencia real | Cada capacidad exige autorización y soporte efectivo del backend. Un destino experimental permanece deshabilitado. |

Estas etapas distribuyen el alcance final. Ninguna fase permite sustituir datos faltantes por actividad simulada ni omitir controles del núcleo.

## Recorrido de acceso y operación

Esta revisión de UI-01 amplía el contrato de [los 17 documentos](../acceptance.md#ux-and-control-plane-revision--29-december-2026). Autoriza la base de identidad, configuración y API antes del piloto. La condición de inicio sigue vigente para construir e integrar la interfaz.

1. **Entrar.** Ofrecer Google y Microsoft por OpenID Connect, GitHub por OAuth de usuario o una cuenta local con contraseña. El servidor valida la identidad y conserva un ID propio. La sesión de la aplicación no concede acceso al tracker, al proveedor de modelos ni a la nube. El primer propietario se crea explícitamente. No existen credenciales por defecto.
2. **Elegir el ámbito.** Reanudar el último paso autorizado o crear y seleccionar un workspace y un proyecto. Guardar el avance en el servidor. Mostrar el rol efectivo. Cada enlace, búsqueda, hilo, exportación y evento se vuelve a autorizar al cambiar de ámbito.
3. **Conectar.** Elegir ticket local, GitHub Issues, Jira, Linear u otro adaptador. Para un proveedor mostrar permisos solicitados y comprobados, organización y destino exactos, prueba de lectura, último evento verificado, sincronización, errores y reconexión. Pedir permiso de escritura por separado. Una referencia a credenciales nunca constituye prueba de acceso.
4. **Configurar.** Definir repositorio, rama, versión del workflow, política, presupuesto, modelo, destino y aprobaciones. Los límites por defecto bloquean llamadas al modelo, escrituras externas y promoción hasta la verificación correspondiente.
5. **Crear el primer ticket.** Recoger título, contexto, requisitos y criterios. Mostrar una vista previa ligada al proyecto, versión e identidad. Al confirmar, un reintento devuelve el mismo ticket. Si se pierde la respuesta del proveedor, inspeccionar antes de repetir. Mostrar el enlace externo solo con recibo. Local permanece explícitamente local.
6. **Seguir el trabajo.** Cuando coinciden proyecto, política, presupuesto y worker autorizado, encolar una vez para el DAG. Si falta una condición, mostrar motivo y siguiente paso. Una sesión web o el asistente nunca equivalen a una aprobación. Los estados de conexión, admisión, ejecución y entrega son independientes.

### Datos del inspector y de los asistentes

En cada etapa, distinguir creador, responsable, agente y rol, sesiones, intentos, mensajes públicos, arquitectura, entradas, salidas, hashes, criterios y riesgos. Mostrar tiempos activos, cola, espera, tokens, costo con fuente y ETA en intervalo con procedencia o N/D. Los enlaces a commits, PR, pruebas, Actions, Docker, digest de ECR, destino y comprobación HTTP requieren evidencia. El resumen enlaza a los eventos de origen. No mostrar razonamiento privado. El infinito 3D, Kanban y alternativa 2D consumen la misma proyección de Go.

Una duda se aclara sin cambiar el plan. Un cambio material genera una propuesta con alternativas, pregunta concreta, motivos, alcance, diff, criterios nuevos o modificados, tiempo perdido, deuda, riesgos, tokens y costo marginales, dependencias y primer nodo afectado. El motor exige versión vigente, presupuesto, controles obligatorios y aprobación antes de una revisión nueva. Conserva el historial y solo invalida el cierre de dependientes afectados. Una pregunta de entrada admite texto u opciones, muestra motivo y vencimiento, y se responde una vez en Inbox. Retomar exige el mismo contexto válido.

El guía de incorporación y alcance solo recomienda. El resumidor asíncrono de estado solo lee hechos públicos autorizados. Ambos se limitan por ámbito, tiempo y tokens. Una actualización de cantidades, una reconexión o una espera nunca necesitan inferencia. Desactivar el modelo conserva el resumen determinista.

### Aceptación adicional

| ID | Prueba requerida |
|---|---|
| A11 | Primera entrada, retorno con sesión válida, selección persistente y revocación. Sin permisos no se revela otro workspace por API ni eventos |
| A12 | Refrescar durante alta, vista previa y confirmación conserva un único proyecto y ticket. Una conexión denegada sigue bloqueada |
| A13 | Una respuesta tardía, otro creador o un cambio de política no mueve el ticket. Un cambio material conserva la revisión anterior |
| A14 | Reconectar SSE recupera el cursor correcto. Se mantienen los valores desconocidos y las referencias del resumen al cambiar de revisión |
| A15 | El binario arranca sin servidor Node. Los activos estáticos se prueban tras la integración autorizada. La ausencia de worker o proveedor es visible y no habilita acciones |

## Adenda 02 · Paquete de revisión de diseño

En la fase Spec, la vista del ticket y Knowledge muestran cuatro pestañas: **Resumen funcional / Arquitectura / Modelo de datos / Spec técnico**. El spec conserva su formato técnico y se presenta como documento profesional con tipografía y márgenes propios, código, tablas, descargas Markdown y PDF cuando sea posible. La arquitectura no es una caja de texto: diagrama vectorial interactivo con los iconos/logos oficiales permitidos de las tecnologías elegidas, relaciones dirigidas y etiquetas de propósito (APIs/endpoints, webhook, productor/consumidor, integración, bases, UI, workers y servicios). El modelo ER resume entidades, campos esenciales, PK/FK y cardinalidad, sin datos reales. Todos incluyen revisión y enlaces de requisitos. La [salida del paquete de diseño](design-artifacts.md) especifica el contrato, registro de iconos y criterios D01–D06.

El inspector y la bandeja de aprobación deben vincular el manifiesto exacto de las cuatro vistas. Mostrar estado **Diseñado/Propuesto** frente a evidencia **Verificada/Desplegada**, y comparación histórica. Un cambio material obliga a mostrar diffs de spec, arquitectura, modelo de datos y alcance funcional antes de aprobar y recalcular impactos. No realizar supuestas modificaciones del spec desde la presentación. Scope Guardian ofrece explicaciones y propuestas; Status Summarizer se basa en eventos y evidencias, nunca decide aprobaciones ni inventa costos, tiempos o estados.

## Adenda 03 · Consola operativa y aceptación de producto
[R2](production-readiness.md#r2--live-user-console) es requisito de aceptación: dashboard de infinito 3D y Kanban con tickets reales, inspector, threads y SSE auténticos, monitorización y Knowledge con artefactos por revisión, onboarding con los tres proveedores y trackers, guardrails/aprobaciones reales. No mantener datos estáticos de portfolio como backend ni habilitar acciones sin API/autorización real. Validar binario Go en una instalación limpia con un recorrido real y comprobar aislamiento, idiomas, temas y estados de error. [R4](production-readiness.md#r4--governance-and-recovery) gobierna el change management; [R5](production-readiness.md#r5--github-actions-and-one-continuous-deployment-demonstration) muestra CI y una entrega verificada, separados del estado de la consola.
