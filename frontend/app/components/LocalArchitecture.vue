<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { ArrowRight, ArrowUp, ChevronRight, Expand, Laptop, LockKeyhole, Server, X } from 'lucide-vue-next'
import { short, type Entry } from '../local'
import { serviceBound } from '../localReceipt'
import registry from '../assets/architecture/ecr.png'
import scheduler from '../assets/architecture/ecs.png'
import runtime from '../assets/architecture/fargate.png'
import identity from '../assets/architecture/iam.png'
import logs from '../assets/architecture/logs.png'
import ingress from '../assets/architecture/target.png'

// The design is from the archived SPEC. AWS is a separate offline overlay.
// Pin the exact template pair whose resource semantics this drawing represents.
// A future template must be reviewed before it gets a new drawing.
const servicePlan = 'sha256:54c40f739ece9f71f81b3c2adac5fdbd72b5a3c56990f0bdcb46eb158694a355'
const checkPlan = 'sha256:e17022190e3e00c01bcca19fff274df175c9b00538f94c91bf7247de5a1514f4'
type Mode = 'local' | 'service' | 'check'
const props = defineProps<{ entry: Entry; lang: 'en' | 'es' }>()
const emit = defineEmits<{ decision: []; delivery: [service: boolean] }>()
const t = computed(() => props.entry.ticket)
const plan = computed(() => props.entry.delivery)
const tr = (en: string, es: string) => props.lang === 'es' ? es : en
const mode = ref<Mode>('local')
const target = ref('api')
const dialog = ref<HTMLDialogElement>()
const expand = ref<HTMLButtonElement>()
const full = ref(false)
const service = computed(() => mode.value === 'service')
const local = computed(() => mode.value === 'local')
const cloud = computed(() => {
  const p = plan.value
  return p?.mode === 'offline' && p.cloud_authorized === false && p.cloud_budget_usd === 0 &&
    p.controller === t.value.profile.operator && p.check_template === checkPlan && p.service_template === servicePlan
})
const graph = computed(() => {
  const a = props.entry.architecture
  const req = 'GET ' + t.value.design.draft.path
  if (!a || !a.stateless || !/^sha256:[a-f0-9]{64}$/.test(a.source)) return
  const { nodes, edges } = a.graph
  const edge = edges[0]
  const caller = nodes.find(n => n.id === edge?.from)
  const api = nodes.find(n => n.id === edge?.to)
  if (nodes.length !== 2 || edges.length !== 1 || !edge || edge.endpoint !== req ||
      edge.protocol !== 'HTTP' || caller?.id !== 'probe' || api?.id !== 'api' || api.interface !== req ||
      caller.kind !== 'client' || api.kind !== 'api' ||
      !nodes.every(n => n.status === 'planned' && n.technology === 'go')) return
  return { caller, api, edge }
})
const choices = computed(() => [
  { code: 'local' as const, title: tr('Local contract', 'Contrato local') },
  { code: 'service' as const, title: tr('AWS service', 'Servicio AWS') },
  { code: 'check' as const, title: 'AWS QA' },
])
const image = computed(() => {
  if (!cloud.value || !serviceBound(props.entry)) return
  return (service.value ? t.value.service_image : t.value.validation_image)?.manifest
})
const selected = computed(() => local.value ? props.entry.architecture?.source : service.value ? servicePlan : checkPlan)
const caption = computed(() => local.value ? tr('Sealed design', 'Diseño sellado') :
  tr('Proposal only · Not deployed', 'Solo propuesta · Sin desplegar'))
const nodes = computed(() => {
  const g = graph.value
  if (!g) return []
  if (local.value) return [
    { id: 'probe', label: tr(g.caller.label, 'Sonda local'), subtitle: tr('Controller · Go','Controlador · Go'), icon: '',
      note: tr('The controller checks the response and the two refusal cases over loopback.', 'El controlador comprueba la respuesta y los dos rechazos por loopback.') },
    { id: 'api', label: tr(g.api.label,'API de estado'), subtitle: 'Go · net/http', icon: '',
      note: tr('Stateless JSON. Only the socket supplied by the controller, for up to three minutes.', 'JSON sin estado. Solo usa el puerto del controlador durante un máximo de tres minutos.') },
  ]
  if (!cloud.value) return []
  return [
    { id: 'role', label: 'AWS IAM', subtitle: tr('Execution role', 'Rol de ejecución'), icon: identity,
      note: tr('Pull the pinned image and write task logs. The application receives no IAM role.', 'Permite descargar la imagen fijada y escribir logs. La aplicación no recibe un rol IAM.') },
    { id: 'repo', label: 'Amazon ECR', subtitle: service.value ? 'SERVICE' : 'CHECK', icon: registry,
      note: tr('An immutable private repository must return this same digest before any rollout.', 'Un repositorio privado inmutable debe devolver el mismo digest antes del despliegue.') },
    { id: 'task', label: 'Amazon ECS', subtitle: 'AWS Fargate', icon: scheduler,
      note: service.value ? tr('Linux ARM64 service on port 8080. Each replacement must pass health checks.', 'Servicio Linux ARM64 en el puerto 8080. Cada reemplazo requiere controles de salud.') :
        tr('One isolated ARM64 QA task runs three tests and exits. It never listens for requests.', 'Una tarea ARM64 aislada ejecuta tres pruebas y termina. No escucha peticiones.') },
    { id: 'logs', label: 'CloudWatch', subtitle: tr('Task logs', 'Logs de tarea'), icon: logs,
      note: tr('The awslogs driver writes to the required ticket stream. Retention and permissions need account review.', 'El controlador awslogs escribe en el flujo del ticket. Falta verificar retención y permisos en la cuenta.') },
    ...(service.value ? [{ id: 'ingress', label: tr('Target group', 'Grupo de destino'), subtitle: tr('Private · ELB','Privado · ELB'), icon: ingress,
      note: tr('An existing private target group is required. The plan assigns no public IP.', 'Se requiere un grupo privado existente. El plan no asigna IP pública.') }] : []),
  ]
})
const active = computed(() => nodes.value.find(n => n.id === target.value) || nodes.value[0])
function select(value: Mode) {
  if (value !== 'local' && !cloud.value) return
  mode.value = value
  target.value = value === 'local' ? 'api' : 'task'
}
async function large() {
  if (!dialog.value || dialog.value.open) return
  full.value = true
  await nextTick()
  dialog.value?.showModal()
}
function back() {
  full.value = false
  nextTick(() => expand.value?.focus({ preventScroll: true }))
}
function leave() {
  if (local.value) emit('decision')
  else emit('delivery', service.value)
}
watch(() => [t.value.id, t.value.revision, t.value.design.manifest, cloud.value].join('/'), () => {
  if (dialog.value?.open) dialog.value.close()
  select('local')
})
onBeforeUnmount(() => dialog.value?.close())
</script>

<template>
  <dialog ref="dialog" class="ma-dialog" :aria-label="tr('Architecture diagram', 'Diagrama de arquitectura')" @close="back" />
  <Teleport :to="dialog || 'body'" :disabled="!full">
    <section class="ma" :data-topology="mode" :aria-label="tr('Architecture', 'Arquitectura')">
      <div class="ma-toolbar">
        <div class="ma-modes" role="group" :aria-label="tr('Contract', 'Contrato')">
          <button v-for="item in choices" :key="item.code" type="button" :aria-pressed="item.code === mode"
            :data-map="item.code" :disabled="item.code !== 'local' && !cloud" @click="select(item.code)">
            {{ item.title }}
          </button>
        </div>
        <button v-if="full" class="ma-expand" type="button" data-ui="map-close"
          :aria-label="tr('Close diagram', 'Cerrar diagrama')" @click="dialog?.close()"><X :size="18" /></button>
        <button v-else ref="expand" type="button" class="ma-expand" data-ui="map-open"
          :aria-label="tr('Expand diagram','Ampliar diagrama')" @click="large"><Expand :size="17" /></button>
      </div>
      <p v-if="!graph || !active" role="alert">{{ tr('No matching diagram for this revision.', 'Esta revisión no tiene un diagrama compatible.') }}</p>
      <template v-else>
        <div class="ma-canvas" :class="{ 'ma-cloud': !local }">
          <div class="ma-meta">
            <span class="mono">{{ t.id }} · r{{ t.revision }} · {{ local ? '127.0.0.1' : plan?.estimate.region }}</span>
            <strong data-ui="map-status"><LockKeyhole v-if="!local" :size="13" />{{ caption }}</strong>
          </div>
          <div class="ma-flow" role="group" :aria-label="tr('Choose a component to inspect it','Elige un componente para inspeccionarlo')">
            <button type="button" v-for="node in nodes" :key="node.id" :data-node="node.id"
              :aria-pressed="active.id === node.id" class="ma-node" @click="target = node.id">
              <span class="ma-symbol">
                <img v-if="node.icon" alt="" :src="node.icon" width="36" height="36" />
                <template v-else><Laptop v-if="node.id === 'probe'" :size="25" /><Server v-else :size="25" /></template>
                <img v-if="node.id === 'task'" alt="" :src="runtime" width="36" height="36" />
              </span>
              <span><b>{{ node.label }}</b><small>{{ node.subtitle }}</small></span>
            </button>
            <div v-if="local" class="ma-edge ma-api">
              <span class="mono">{{ graph.edge.endpoint }}</span>
              <span class="ma-stroke"><ArrowRight :size="17" /></span>
              <span>200 · JSON</span>
            </div>
            <template v-else>
              <span class="ma-vertical ma-assume"><ArrowRight :size="16" />{{ tr('Role','Rol') }}</span>
              <div class="ma-edge ma-pull">OCI<span class="ma-stroke"><ArrowRight :size="17" /></span></div>
              <div class="ma-edge ma-logs">Logs<span class="ma-stroke"><ArrowRight :size="17" /></span></div>
              <span v-if="service" class="ma-vertical ma-ingress"><ArrowUp :size="16" />8080</span>
            </template>
          </div>
          <div class="ma-legend">
            <span><ArrowRight :size="15" />{{ local ? tr('Request', 'Petición') : tr('Dependency or flow', 'Dependencia o flujo') }}</span>
            <span>{{ local ? graph.edge.requirements.join(' · ') : tr('Dashed · proposed', 'Línea discontinua · propuesta') }}</span>
          </div>
        </div>
        <div class="ma-inspect" aria-live="polite" aria-atomic="true">
          <div class="ma-heading"><b>{{ active.label }}</b><span class="mono" v-if="local || service">{{ graph.edge.endpoint }}</span>
            <span v-else>{{ tr('No listener','Sin puerto') }}</span></div>
          <p>{{ active.note }}</p>
        </div>
        <div v-if="local" class="ma-tests" data-ui="map-checks">
          <div v-for="c in t.design.checks" :key="c.id">
            <span>{{ c.id }}</span><code>{{ c.request }}</code>
            <b class="mono">{{ c.status }}{{ c.json_status ? ' · ' + c.json_status : '' }}</b>
          </div>
        </div>
        <div v-else class="ma-brief" data-ui="map-plan">
          <p>{{ tr('Separate delivery plan. A SPEC approval grants no cloud access.', 'Plan de entrega independiente. Aprobar la SPEC no concede acceso a AWS.') }}</p>
          <b>{{ service ? 'SERVICE' : 'CHECK' }}</b> ·
          <span class="mono">{{ image ? short(image) : tr('Image pending', 'Imagen pendiente') }}</span>
          <span v-if="!service"> · {{ tr('No traffic', 'Sin tráfico') }}</span>
        </div>
        <div class="ma-footer">
          <span class="mono" :title="selected">{{ local ? 'architecture.json' : 'CDK' }} · {{ short(selected || '') }}</span>
          <button v-if="!full && entry.current && (!local || t.stage === 'awaiting_review')" class="lr-link" type="button" data-ui="map-action" @click="leave">
            {{ local ? tr('Review decision','Revisar decisión') : tr('Inspect plan','Examinar plan') }}<ChevronRight :size="15" />
          </button>
        </div>
        <small v-if="!cloud">{{ tr('AWS diagrams require matching template hashes.', 'Los diagramas AWS requieren las huellas de plantilla correspondientes.') }}</small>
        <small v-else-if="!local" class="ma-attribution">AWS Architecture Icons · Amazon Web Services</small>
      </template>
    </section>
  </Teleport>
</template>

<style scoped>
.ma {
  container: map / inline-size;
  min-width: 0;
  display: grid;
  gap: 12px;
  margin: 0;
}
.ma-dialog {
  width: min(94vw, 970px);
  max-width: 96vw;
  max-height: 92dvh;
  overflow-y: auto;
  overscroll-behavior: contain;
  border: 1px solid var(--lr-line);
  background: var(--surface);
  color: var(--text);
  border-radius: 20px;
  box-shadow: var(--shadow);
  padding: clamp(12px, 2vw, 24px);
}
.ma-dialog::backdrop {
  background: #020810c9;
  backdrop-filter: blur(5px);
}
.ma-toolbar, .ma-modes, .ma-meta, .ma-legend, .ma-heading, .ma-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 5px 10px;
  flex-wrap: wrap;
}
.ma-toolbar {
  gap: 6px;
  flex-wrap: nowrap;
}
.ma-modes {
  flex: 1;
  background: var(--input);
  border-radius: 11px;
  padding: 4px;
  border: 1px solid var(--border);
  display: grid;
  grid-template-columns: 1.2fr 1.05fr 0.8fr;
  gap: 4px;
}
.ma button {
  font-weight: 700;
  font-size: 12px;
  color: var(--muted);
  cursor: pointer;
  background: none;
  border: none;
  line-height: 1.35;
}
.ma .ma-modes button {
  padding: 7px 5px;
  border-radius: 8px;
  min-height: 34px;
  height: 100%;
}
.ma .ma-modes [aria-pressed='true'] {
  background: var(--active);
  color: var(--brand);
  box-shadow: 0 0 0 1px color-mix(in srgb,var(--brand),transparent 65%);
}
.ma button:not(:disabled):hover { color: var(--brand); background-color: var(--lr-tint) }
.ma button:disabled { cursor: not-allowed; opacity: 0.6 }
.ma button:focus-visible { outline: 2px solid var(--brand); outline-offset: 2px}
.ma .ma-expand {
  flex: none;
  display: grid;
  place-items: center;
  color: var(--text);
  border: 1px solid var(--lr-line);
  border-radius: 11px;
  height: 44px;
  width: 44px;
}
.ma-canvas {
  border: 1px solid var(--lr-line);
  background-color: var(--input);
  background-image: radial-gradient(var(--lr-line) 0.85px, transparent 0.85px);
  background-size: 16px 16px;
  padding: clamp(10px, 2.25cqw, 21px);
  border-radius: 14px;
}
.ma-meta, .ma-legend, .ma-footer, .ma-attribution {
  font-size: 11px;
  color: var(--muted);
}
.ma-meta > strong, .ma-legend > span, .ma-symbol, .ma-vertical {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
}
.ma-meta > strong { color: var(--brand) }
.ma-cloud .ma-meta > strong { color: var(--warn) }
.ma-flow {
  display: grid;
  justify-content: center;
  grid-template-columns: minmax(100px, 200px) minmax(90px, 1fr) minmax(100px, 200px);
  align-items: center;
  margin: 28px 0;
}
.ma-cloud .ma-flow {
  grid-template-columns: 1fr minmax(40px,0.45fr) minmax(126px,1.12fr) minmax(40px,0.45fr) 1fr;
  grid-template-rows: auto auto auto auto auto;
  margin: 16px 0;
}
.ma .ma-node {
  display: grid;
  gap: 7px;
  justify-items: center;
  background: var(--surface);
  border: 1px solid var(--field);
  border-radius: 12px;
  color: var(--text);
  padding: 12px 6px;
  min-width: 0;
  box-shadow: 0 4px 10px #0001;
}
.ma .ma-node b, .ma .ma-node small { display: block }
.ma .ma-node small { color: var(--muted); margin-top: 2px; font-size: 11px; font-weight: 600 }
.ma .ma-node[aria-pressed='true'] {
  background: var(--lr-tint);
  border-color: var(--brand);
  box-shadow: 0 0 0 2px color-mix(in srgb,var(--brand),transparent 80%);
}
.ma .ma-node .ma-symbol {
  color: var(--brand);
  min-height: 36px;
}
.ma .ma-node img { display: block; border-radius: 5px; width: 36px; height: 36px }
.ma .ma-node[data-node='probe'] .ma-symbol { color: var(--brand2) }
.ma [data-node='probe'] { grid-area: 1/1 }
.ma [data-node='api'] { grid-area: 1/3 }
.ma [data-node='repo'] { grid-area: 3/1 }
.ma [data-node='task'] { grid-area: 3/3 }
.ma [data-node='logs'] { grid-area: 3/5 }
.ma [data-node='role'], .ma [data-node='ingress'] {
  grid-area: 1/2/2/5;
  justify-self: center;
  display: flex;
  padding: 9px 14px;
  text-align: left;
  gap: 12px;
}
.ma [data-node='ingress'] {grid-area: 5/2/6/5}
.ma-edge, .ma-vertical { color: var(--brand); font-size: 11px; font-weight: 700 }
.ma-edge { display: grid; text-align: center; gap: 6px }
.ma-stroke {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  margin-inline: 4px;
}
.ma-stroke::before { content: ''; flex:1; border-top: 1.5px solid currentColor; margin-right: -11px }
.ma-cloud .ma-stroke::before { border-top-style: dashed }
.ma-api { grid-area: 1/2 }
.ma-assume { grid-area: 2/3; padding-block: 6px }
.ma-assume svg { transform: rotate(90deg) }
.ma-ingress { grid-area: 4/3; padding-block: 6px }
.ma-pull { grid-area: 3/2 }
.ma-logs { grid-area: 3/4 }
.ma-legend span:first-child svg { color: var(--brand) }
.ma .ma-inspect, .ma-brief { line-height: 1.55; font-size: 13px }
.ma-inspect p, .ma-brief p { color: var(--muted); margin: 3px 0 }
.ma-heading .mono { color: var(--brand); font-size: 12px }
.ma-tests {
  border: 1px solid var(--lr-line);
  border-radius: 10px;
  padding: 2px 12px;
}
.ma-tests > div {
  display: grid;
  grid-template-columns: auto minmax(60px,1fr) auto;
  gap: 10px;
  padding: 8px 0;
  font-size: 12px;
  align-items: center;
}
.ma-tests > div + div {border-top: 1px solid var(--border)}
.ma-tests span { color: var(--muted) }
.ma-tests b {color: var(--lr-violet)}
.ma-footer .lr-link { min-height: 36px; color: var(--brand) }
.ma-attribution {text-align: right}
@container map (min-width: 680px) {
  .ma-flow { padding: 14px 32px }
  .ma .ma-node { font-size: 14px; padding: 17px 8px }
  .ma .ma-node[data-node=role], .ma .ma-node[data-node=ingress] { padding: 9px 14px }
  .ma .ma-node img { width: 44px; height: 44px }
  .ma-legend, .ma-meta, .ma-edge, .ma-vertical, .ma .ma-node small { font-size: 13px }
  .ma-tests { display: grid; grid-template-columns: repeat(3,1fr); padding: 0 }
  .ma-tests > div { grid-template-columns: 1fr; padding: 10px; gap: 2px }
  .ma-tests > div + div { border: none; border-left: 1px solid var(--border) }
}
@container map (max-width: 449px) {
  .ma .ma-modes button { min-height: 44px; padding: 4px 2px; font-size: 11px }
  .ma-flow { grid-template-columns: 1fr; margin: 16px 0; justify-items: stretch }
  .ma .ma-node {display: flex; gap: 10px; padding: 8px 12px; text-align: left }
  .ma [data-node='api'] {grid-area: 3/1}
  .ma-api { grid-area: 2/1; display: flex; justify-content: center; align-items:center; min-height: 38px; flex-wrap:wrap }
  .ma-api svg {transform: rotate(90deg)}
  .ma-stroke::before {display:none}
  .ma-cloud .ma-flow {grid-template-columns:1fr 1fr; gap: 0 6px}
  .ma-cloud .ma-node { flex-direction:column; text-align:center; justify-self:stretch; align-content:center; gap:5px; padding:8px 2px; font-size:11px; height:100% }
  .ma [data-node='role'] {grid-area:1/1}
  .ma-assume {grid-area:2/1}
  .ma [data-node='repo'] {grid-area:1/2}
  .ma-pull {grid-area:2/2}
  .ma [data-node='task'] {grid-area:3/1/4/3; flex-direction:row; justify-content:center; gap:12px}
  .ma-ingress {grid-area:4/1}
  .ma-logs {grid-area:4/2}
  .ma [data-node='logs'] {grid-area:5/2}
  .ma [data-node='ingress'] {grid-area:5/1}
  .ma-cloud .ma-edge {display:flex; align-items:center; justify-content:center; min-height:32px}
  .ma-cloud .ma-edge svg {transform:rotate(90deg)}
  .ma-tests > div {grid-template-columns: auto 1fr; gap: 3px 8px; font-size:11px}
  .ma-tests b {grid-column:2}
  .ma-meta, .ma-legend {font-size:11px}
  .ma .ma-footer button { min-height: 44px }
}
</style>
