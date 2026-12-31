<script setup lang="ts">
import { computed, nextTick, ref, watch, watchEffect } from 'vue'
import {
  Activity,
  ArrowRight,
  BadgeCheck,
  Box,
  Braces,
  Check,
  ChevronRight,
  CircleAlert,
  CircleCheck,
  Clock3,
  Cloud,
  Columns3,
  FileCheck2,
  FileText,
  FlaskConical,
  Gauge,
  GitBranch,
  GitCommitHorizontal,
  Inbox,
  KeyRound,
  Laptop,
  Link2,
  ListChecks,
  LoaderCircle,
  LockKeyhole,
  LogOut,
  Moon,
  PackageCheck,
  PencilLine,
  Plus,
  RefreshCw,
  RotateCcw,
  ShieldCheck,
  Sun,
  TestTubeDiagonal,
  Undo2,
  X,
} from 'lucide-vue-next'
import {
  labels,
  pinCurrent,
  providerName,
  short,
  stamp,
  useLocal,
  type Action,
  type Entry,
  type Provider,
  type Source,
  type Origin,
} from '../local'
import LocalEvidence from './LocalEvidence.vue'
import LocalSources from './LocalSources.vue'
import LocalBoard from './LocalBoard.vue'
import Button from './ui/button/Button.vue'
import '../assets/local.css'
import '../assets/local-sources.css'

const {
  auth,
  snap,
  entry,
  selected,
  error,
  connected,
  pending,
  loaded,
  form,
  preview,
  now,
  unsure,
  replayed,
  sourceNotice,
  unresolved,
  findSourceDelivery,
  syncSource,
  author,
  ticket,
  draft,
  refresh,
  load,
  choose,
  previewDraft,
  prepare,
  submit,
  reconcile,
  logout,
  download,
} = useLocal()
const lang = ref<'en' | 'es'>('en')
const dark = ref(true)
// This hint only controls shortcut labels. Authority always comes from the session.
const desktop = import.meta.client && navigator.userAgent.includes('MinkaLocalDesk/1')
const panel = ref<'ticket' | 'board' | 'sources'>('ticket')
const provider = ref<Provider>('github')
const boundSource = (origin: Origin) => snap.value?.sources.find((s) => s.target.provider === origin.provider)
const staleOrigin = (origin?: Origin) => !!origin && !pinCurrent(boundSource(origin), origin, now.value)
const blockedSource = computed(() => staleOrigin(ticket.value?.design.origin))
const tr = (en: string, es: string) => (lang.value === 'en' ? en : es)
const label = (id: string) => labels[id]?.[lang.value === 'es' ? 1 : 0] || id.replaceAll('_', ' ')
const role = computed(() => auth.value?.session.role || '')
const state = computed(() => ticket.value?.stage || '')
const deadline = computed(() => (state.value === 'live' ? ticket.value?.launch.deadline : ticket.value?.expires))
const seconds = computed(() => Math.max(0, Math.ceil(((deadline.value || 0) - now.value) / 1000)))
const countdown = computed(() => Math.floor(seconds.value / 60) + ':' + String(seconds.value % 60).padStart(2, '0'))
const expired = computed(() => seconds.value === 0 && ['queued', 'awaiting_review', 'awaiting_release'].includes(state.value))
const position = computed(() => (snap.value?.queue.indexOf(selected.value) ?? -1) + 1)
const queueWarning = computed(() => {
  if (snap.value?.queue_blocked) return 'queue_blocked'
  if (snap.value && snap.value.queue.length >= snap.value.queue_limit) return 'queue_full'
  if ((ticket.value?.expires ?? 0) > (auth.value?.session.expires ?? 0)) return 'queue_short'
  return ''
})
const reviewable = computed(
  () => !author.value && !expired.value && ['awaiting_review', 'awaiting_release'].includes(state.value),
)
const work = computed(() =>
  ['developing', 'building', 'testing', 'packaging', 'starting', 'stopping', 'probing'].includes(state.value),
)
const alertState = (stage: string) =>
  ['failed', 'rejected', 'interrupted', 'canceled', 'closure_unconfirmed'].includes(stage)
const disabled = computed(() => pending.value || !!unsure.value || !!unresolved.value)
const navigation = computed(() => !!snap.value?.tickets.length)
// Never switch a reviewer away from an open ticket or select a decision from SSE.
const inbox = computed(() => {
  if (role.value !== 'reviewer' || !snap.value) return
  const eligible = snap.value.tickets.filter((row) =>
    (row.stage === 'awaiting_review' || row.stage === 'awaiting_release') &&
    (row.expires || 0) > now.value && !staleOrigin(row.origin) &&
    (panel.value !== 'ticket' || row.id !== selected.value || !entry.value?.current),
  )
  return snap.value.active ? eligible.find((row) => row.stage === 'awaiting_review') ?? eligible[0] : eligible[0]
})
const canRevise = computed(
  () =>
    author.value &&
    [
      'awaiting_review',
      'queued',
      'rejected',
      'interrupted',
      'failed',
      'canceled',
      'rolled_back',
      'awaiting_release',
    ].includes(state.value),
)
const stages = computed(() => [
  { name: tr('Triage', 'Clasificación'), view: 'requirements', icon: ListChecks, done: 'routed', active: ['intake', 'triage'] },
  { name: 'SPEC', view: 'technical', icon: FileText, done: 'manifest_sealed', active: [] },
  { name: tr('Review', 'Revisión'), view: 'review', icon: FileCheck2, done: 'spec_approved', active: ['awaiting_review'] },
  { name: tr('Develop', 'Desarrollo'), view: 'code', icon: Braces, done: 'candidate_recorded', active: ['queued', 'developing'] },
  { name: tr('Build', 'Compilar'), view: 'build', icon: Box, done: 'build_passed', active: ['building'] },
  { name: 'QA', view: 'qa', icon: TestTubeDiagonal, done: 'acceptance_passed', active: ['testing'] },
  {
    name: tr('Local release', 'Entrega local'),
    view: 'delivery',
    icon: PackageCheck,
    done: 'health_passed',
    active: ['packaging', 'awaiting_release', 'starting', 'probing', 'live', 'stopping'],
  },
])
const progress = computed(
  () =>
    new Set(
      entry.value?.events
        .filter((i) => i.revision === ticket.value?.revision && i.version <= (ticket.value?.version || 0))
        .filter((i) => i.action !== 'spec_approved' || !!ticket.value?.approval)
        .map((i) => i.action),
    ),
)
// Historical selections are pinned to their own event and revision. Later SSE
// records can be present in entry.events without belonging to this view.
const lastStep = computed(() => {
  const ticket = entry.value?.ticket
  return entry.value?.events.find(
    (e) => e.version === ticket?.version && e.revision === ticket.revision && e.subject === entry.value?.subject,
  )
})
const completed = computed(() => stages.value.filter((s) => progress.value.has(s.done)).length)
const reverted = computed(() => state.value === 'rolled_back' && ticket.value?.launch.closed)
const current = computed(
  () => entry.value?.current && ticket.value?.profile.operator === auth.value?.profile.operator,
)
const duration = (ms: number) => (ms < 1000 ? Math.max(0, ms) + ' ms' : (ms / 1000).toFixed(1) + ' s')
const measured = computed(() =>
  ticket.value?.build && ticket.value?.qa
    ? duration(ticket.value.build.DurationMS + ticket.value.qa.DurationMS)
    : '—',
)
const waiting = computed(() =>
  ticket.value?.approval ? duration(ticket.value.approval.at - ticket.value.created) : '—',
)
const modal = ref<HTMLDialogElement>()
const runtime = ref<HTMLDialogElement>()
const pendingDecision = ref<{ item: Entry; action: Action }>()
const decisionBlocked = computed(() => {
  const decision = pendingDecision.value
  if (!decision || !current.value || disabled.value || decision.item.subject !== entry.value?.subject) return true
  if (decision.action === 'cancel' || decision.action === 'withdraw') return false
  if (decision.action === 'reject') return expired.value
  if (expired.value || blockedSource.value || snap.value?.queue_blocked) return true
  if (decision.action === 'enqueue') return !snap.value?.active || !!queueWarning.value
  return !!snap.value?.active
})
const reason = ref('scope')
const inspector = ref<InstanceType<typeof LocalEvidence>>()
const formSubject = ref('')
const revisionChanged = computed(
  () =>
    (form.value === 'revise' && entry.value?.subject !== formSubject.value) || staleOrigin(preview.value?.origin),
)
const actionText = computed(() => ({
  approve: tr('Approve design', 'Aprobar diseño'),
  enqueue: tr('Approve and queue', 'Aprobar y encolar'),
  withdraw: tr('Withdraw approval', 'Retirar aprobación'),
  release: tr('Launch locally', 'Iniciar en local'),
  reject: tr('Request changes', 'Solicitar cambios'),
  cancel: tr('Cancel run', 'Cancelar ejecución'),
  retry: tr('Resume checkpoint', 'Reanudar desde el último paso'),
  rollback: tr('Roll back', 'Revertir'),
  create: tr('Create ticket', 'Crear ticket'),
  revise: tr('Create revision', 'Crear revisión'),
  renew_release: tr('Renew review', 'Renovar revisión'),
}))
const nextStep = computed(() => {
  switch (state.value) {
    case 'queued':
      if (expired.value) return tr('Expired. It cannot start. Request a new revision.', 'Venció. No podrá empezar. Solicita otra revisión.')
      if (blockedSource.value) return label('source_blocked')
      return tr(
        'Minka will recheck this approval before generating code. You can cancel while it waits.',
        'Minka revalidará la aprobación antes de generar código. Puedes cancelar durante la espera.',
      )
    case 'awaiting_review':
      return expired.value
        ? tr(
            'Design review expired. A new revision needs a fresh decision.',
            'Revisión vencida. La nueva versión requiere otra decisión.',
          )
        : author.value
          ? tr(
              'Open this ticket as Reviewer. Compare the SPEC with the three tests, then approve or request changes.',
              'Abre el ticket como Revisor. Compara la SPEC con las tres pruebas y aprueba o pide cambios.',
            )
          : tr(
              'Check the scope and locked tests before generating one Go file.',
              'Comprueba el alcance y las pruebas antes de generar un archivo Go.',
            )
    case 'awaiting_release':
      return expired.value
        ? tr('Request a new review of the existing package.', 'Solicita otra revisión del mismo paquete.')
        : author.value
          ? tr(
              'Switch to Reviewer to check the commit and decide whether to start the local service.',
              'Pasa a Revisor para comprobar el commit y decidir si inicias el servicio local.',
            )
          : tr(
              'Review the diff and independent checks. A launch will rebuild and compare the binary.',
              'Revisa el diff y las pruebas independientes. Se recompilará y comparará el binario.',
            )
    case 'developing':
      return tr(
        'Generating trusted Go source and recording the Git change.',
        'Generando Go con la plantilla controlada y registrando el cambio en Git.',
      )
    case 'building':
      return tr(
        'Compiling offline in a clean repository. A first build may take a minute.',
        'Compilando sin red en un repositorio limpio. La primera vez puede tardar un minuto.',
      )
    case 'testing':
      return tr(
        'Running the original checks in a second clean repository.',
        'Ejecutando las pruebas originales en otro repositorio limpio.',
      )
    case 'packaging':
      return tr(
        'Building separate QA and service images offline and sealing the local package.',
        'Preparando por separado las imágenes de QA y servicio sin red y sellando el paquete local.',
      )
    case 'starting':
      return tr(
        'Rebuilding from the approved source to compare exact bytes.',
        'Recompilando el código aprobado para comparar los bytes exactos.',
      )
    case 'probing':
      return tr('Checking GET, POST and an unknown route.', 'Verificando GET, POST y una ruta desconocida.')
    case 'live':
      return tr(
        'The local binary passed three HTTP checks. Roll back now or wait for automatic closure.',
        'El binario local pasó tres pruebas HTTP. Revierte ahora o espera al cierre automático.',
      )
    case 'stopping':
      return tr('Stopping the process and checking its port.', 'Deteniendo el proceso y verificando el puerto.')
    case 'rolled_back':
      return tr(
        'The process ended and the port is closed. The evidence remains available.',
        'El proceso terminó y el puerto está cerrado. La evidencia sigue disponible.',
      )
    case 'interrupted':
      return tr(
        'A checkpoint was recovered. Only the creator can resume a valid approval.',
        'Se recuperó un punto de control. Solo el creador puede reanudar una aprobación vigente.',
      )
    case 'rejected':
      return tr(
        'The reviewer requested changes. Edit the request to create another revision.',
        'El revisor pidió cambios. Edita la solicitud para crear otra revisión.',
      )
    case 'closure_unconfirmed':
      return tr(
        'The port is still occupied. No other process will be stopped.',
        'El puerto sigue ocupado. No se detendrá ningún otro proceso.',
      )
    default:
      return tr(
        'Review the last recorded step. No further action is scheduled.',
        'Revisa el último paso registrado. No se programaron más acciones.',
      )
  }
})
function openForm(kind: 'create' | 'revise') {
  if (disabled.value) return
  if (kind === 'revise' && ticket.value?.design.origin) {
    openSources(ticket.value.design.origin.provider)
    return
  }
  panel.value = 'ticket'
  formSubject.value = entry.value?.subject || ''
  draft.value =
    kind === 'revise' && ticket.value
      ? { ...ticket.value.design.draft }
      : {
          title: tr('Readiness signal for a local service', 'Señal de estado para un servicio local'),
          path: '/pulse',
          status: 'healthy',
        }
  form.value = kind
  preview.value = undefined
  error.value = ''
  replayed.value = false
  focusScreen()
}
function focusScreen() {
  void nextTick(() => focusTarget('.lr-content h1'))
}
function focusTarget(selector: string) {
  const target = document.querySelector<HTMLElement>(selector)
  if (!target) return
  target.focus({ preventScroll: true })
  target.scrollIntoView({ block: 'start', inline: 'nearest' })
}
function openSources(which: Provider = provider.value) {
  provider.value = which
  panel.value = 'sources'
  focusScreen()
}
function openBoard() {
  panel.value = 'board'
  focusScreen()
}
async function intake(s: Source) {
  if (!s.draft || !s.origin || disabled.value || !author.value) return
  if (s.ticket) {
    await choose(s.ticket)
    if (!entry.value?.current || entry.value.ticket.id !== s.ticket) return
  }
  formSubject.value = entry.value?.subject || ''
  draft.value = { ...s.draft }
  preview.value = undefined
  replayed.value = false
  await previewDraft(s)
  if (preview.value) {
    form.value = s.ticket ? 'revise' : 'create'
    panel.value = 'ticket'
    focusScreen()
  }
}
function editDraft() {
  if (preview.value?.origin) openSources(preview.value.origin.provider)
  else preview.value = undefined
}
function ask(action: Action) {
  const dialog = modal.value
  if (!dialog || dialog.open || !entry.value || disabled.value || !current.value) return
  pendingDecision.value = { action, item: entry.value }
  reason.value = 'scope'
  dialog.showModal()
  void nextTick(() => {
    if (dialog.open) dialog.querySelector<HTMLElement>('#lr-decision-title')?.focus()
  })
}
function decisionClosed() {
  // A close event can arrive after the operator has opened a different decision.
  if (!modal.value?.open) pendingDecision.value = undefined
}
function decide() {
  const d = pendingDecision.value
  if (!modal.value?.open || !d || decisionBlocked.value) return
  modal.value.close()
  void submit(prepare(d.action, reason.value))
}
async function view(id: string, version = 0) {
  panel.value = 'ticket'
  await choose(id, version)
  await nextTick()
  focusTarget('#local-ticket')
}
async function openQueued(id: string) {
  if (disabled.value || inbox.value?.id !== id) return
  await view(id)
  // Read the server's current version again before navigating to its evidence.
  if (current.value && ticket.value?.id === id && !expired.value && !blockedSource.value) {
    if (state.value === 'awaiting_review') show('technical')
    else if (state.value === 'awaiting_release') show('checks')
  }
}
function confirmTicket() {
  if (form.value && preview.value && !revisionChanged.value) void submit(prepare(form.value))
}
function show(kind: string) {
  if (kind === 'decision' || (kind === 'review' && !progress.value.has('spec_approved'))) {
    focusTarget('.lr-gate')
    return
  }
  void inspector.value?.navigate(kind === 'review' ? 'history' : kind)
}
watchEffect(() => {
  if (import.meta.client) {
    document.documentElement.lang = lang.value
    document.documentElement.dataset.theme = dark.value ? 'dark' : 'light'
    document.title = 'Minka · ' + tr('Local workspace', 'Espacio local')
  }
})
watch(
  () => ticket.value?.stage,
  (s, old) => {
    if (s === 'awaiting_release' && old === 'packaging') inspector.value?.open('checks')
    if (s === 'live' && old) inspector.value?.open('checks')
  },
)
function reconnect() {
  error.value = ''
  load()
}
function refreshStatus() {
  runtime.value?.close()
  refresh(true)
}
function leave() {
  runtime.value?.close()
  logout()
}
</script>

<template>
  <div class="lr" :data-actor="role" :data-stage="state" :data-connected="connected">
    <header class="lr-top">
      <div class="lr-group lr-logo">
        <img :src="'/favicon.svg'" alt="" /><strong>Minka</strong><i>/</i
        ><span>{{ tr('Local workspace', 'Espacio local') }}</span>
      </div>
      <div class="lr-group lr-tools">
        <span v-if="auth" class="lr-status" :class="{ offline: !connected }"
          ><i />{{ connected ? tr('Connected', 'Conectado') : tr('Reconnecting', 'Reconectando') }}
          <small>{{ tr('Local SSE', 'SSE local') }}</small></span
        >
        <Button v-if="auth" variant="ghost" size="sm" data-ui="runtime" @click="runtime?.showModal()"
          ><Gauge :size="15" />{{ tr('Runtime', 'Entorno') }}</Button
        >
        <Button
          size="sm"
          data-ui="lang"
          :aria-label="lang === 'en' ? 'Español' : 'English'"
          @click="lang = lang === 'en' ? 'es' : 'en'"
          >{{ lang === 'en' ? 'Español' : 'English' }}</Button
        >
        <Button size="sm" :aria-label="tr('Switch theme', 'Cambiar tema')" data-ui="theme" @click="dark = !dark"
          ><Sun v-if="dark" :size="16" /><Moon v-else :size="16"
        /></Button>
        <div v-if="auth" class="lr-identity">
          <span>{{ author ? 'C' : 'R' }}</span
          ><b>{{ label(role) }}</b>
        </div>
      </div>
    </header>
    <div v-if="!loaded && !error" role="status" class="lr-wait">
      <LoaderCircle class="lr-spin" />{{ tr('Opening the private workspace…', 'Abriendo el espacio privado…') }}
    </div>
    <div v-if="error" role="alert" class="lr-notice">
      <CircleAlert :size="18" /><span>{{ label(error) }}</span>
      <Button
        v-if="unresolved"
        data-ui="source-reconcile"
        size="sm"
        :disabled="pending"
        @click="findSourceDelivery"
      >
        {{ tr('Check saved sync and retry if missing', 'Verificar y reintentar si falta la lectura') }}
      </Button>
      <template v-else-if="unsure">
        <Button size="sm" :disabled="pending" @click="reconcile(false)">{{
          tr('Check saved result', 'Verificar resultado')
        }}</Button>
        <Button size="sm" :disabled="pending" @click="reconcile(true)">{{
          tr('Recheck and retry same key', 'Verificar y reintentar con la misma clave')
        }}</Button>
      </template>
      <Button v-else-if="error !== 'session'" size="sm" :disabled="pending" @click="reconnect">{{
        tr('Reconnect', 'Reconectar')
      }}</Button>
    </div>
    <div v-if="auth && snap" class="lr-shell">
      <aside class="lr-side" :aria-label="tr('Local tickets', 'Tickets locales')">
        <div class="lr-project">
          <div class="lr-square"><GitBranch :size="18" /></div>
          <div>
            <b>Readiness API</b><small>SQLite · {{ tr('Private', 'Privado') }}</small>
          </div>
        </div>
        <Button
          v-if="author"
          variant="primary"
          data-ui="new"
          :disabled="disabled || (panel === 'ticket' && form === 'create' && !preview?.origin)"
          @click="openForm('create')"
          ><Plus :size="17" />{{ tr('New ticket', 'Nuevo ticket') }}</Button
        >
        <nav class="lr-areas" :aria-label="tr('Workspace views', 'Vistas del espacio')">
          <button
            data-ui="board"
            :aria-current="panel === 'board' ? 'page' : undefined"
            :disabled="disabled"
            @click="openBoard"
          >
            <Columns3 :size="16" />{{ tr('Board', 'Tablero') }}
          </button>
          <button
            data-ui="sources"
            :aria-current="panel === 'sources' ? 'page' : undefined"
            :disabled="disabled"
            @click="openSources()"
          >
            <Link2 :size="16" />{{ tr('Sources', 'Fuentes') }}
          </button>
        </nav>
        <div class="lr-between">
          <span class="lr-kicker">{{ tr('Tickets', 'Tickets') }}</span
          ><small>{{ snap.tickets.length }}</small>
        </div>
        <nav class="lr-list" :aria-label="tr('Select ticket', 'Seleccionar ticket')">
          <button
            v-for="row in snap.tickets"
            :key="row.id"
            :aria-current="panel === 'ticket' && selected === row.id && !form ? 'page' : undefined"
            :disabled="disabled"
            :data-ticket="row.id"
            @click="view(row.id)"
          >
            <span class="lr-between"
              ><span class="mono">{{ row.id }}</span
              ><i
                :class="{
                  amber: alertState(row.stage) || row.stage.startsWith('awaiting'),
                  done: row.stage === 'rolled_back',
                }"
            /></span>
            <b>{{ row.title }}</b
            ><small>{{ row.origin ? providerName[row.origin.provider] + ' · ' : '' }}{{ label(row.stage) }}</small>
          </button>
          <p v-if="!navigation" class="lr-dim">{{ tr('No tickets yet', 'Aún no hay tickets') }}</p>
        </nav>
        <div class="lr-caps">
          <div class="lr-group">
            <FlaskConical :size="16" /><b>{{ tr('Local template', 'Plantilla local') }}</b>
          </div>
          <p>{{ tr('Synthetic roles · No model calls', 'Roles sintéticos · Sin llamadas a modelos') }}</p>
          <button class="lr-link" @click="runtime?.showModal()">
            {{ tr('View constraints', 'Ver límites') }} <ChevronRight :size="14" />
          </button>
        </div>
      </aside>
      <main class="lr-content">
        <p v-if="snap.queue_blocked" role="alert" class="lr-warning" data-ui="queue-blocked">{{ label('queue_blocked') }}</p>
        <div v-if="inbox" class="lr-next" data-ui="queued">
          <span class="lr-group" role="status">
            <Inbox :size="17" />{{ label(inbox.stage) }} · {{ inbox.id }} · r{{ inbox.revision }}
            <b class="mono">{{ inbox.path }}</b>
          </span>
          <Button size="sm" :disabled="disabled" data-ui="queued-open" @click="openQueued(inbox.id)">
            {{ tr('Open', 'Abrir') }} {{ inbox.id }} <ArrowRight :size="15" />
          </Button>
        </div>
        <div v-if="replayed && panel === 'ticket'" class="lr-group lr-good" role="status" data-ui="reconciled">
          <CircleCheck :size="16" />{{
            tr(
              'Recovered the saved result. No duplicate work.',
              'Se recuperó el resultado guardado sin duplicar el trabajo.',
            )
          }}
        </div>
        <LocalSources
          v-if="panel === 'sources'"
          :snapshot="snap"
          :lang="lang"
          :provider="provider"
          :author="author"
          :now="now"
          :notice="sourceNotice"
          :disabled="disabled"
          @select="provider = $event"
          @sync="syncSource"
          @preview="intake"
          @visit="view"
        />
        <LocalBoard
          v-else-if="panel === 'board'"
          :lang="lang"
          :snapshot="snap"
          :disabled="disabled"
          :author="author"
          @visit="view"
          @create="openForm('create')"
          @sources="openSources()"
        />
        <section v-else-if="form && author" class="lr-compose">
          <div class="lr-kicker lr-group">
            <PencilLine :size="15" />{{
              form === 'create'
                ? tr('New ticket', 'Nuevo ticket')
                : ticket?.id + ' · ' + tr('New revision', 'Nueva revisión')
            }}
          </div>
          <h1 tabindex="-1">
            {{
              preview
                ? tr('Review the request', 'Revisa la solicitud')
                : tr('Define a readiness check', 'Define una prueba de estado')
            }}
          </h1>
          <p class="lr-dim">
            {{
              tr(
                'Use synthetic data. Review the SPEC, build a Go service and try it on this computer for up to three minutes.',
                'Usa datos sintéticos. Revisa la SPEC, compila un servicio Go y pruébalo en este equipo hasta tres minutos.',
              )
            }}
          </p>
          <div v-if="!preview" class="lr-entry-choices">
            <span class="lr-group"><Laptop :size="15" />{{ tr('Create locally', 'Crear en local') }}</span>
            <button class="lr-link" data-ui="import-from" @click="openSources()">
              <Link2 :size="15" />{{ tr('Import a test issue', 'Importar un ticket de prueba') }}
              <ChevronRight :size="14" />
            </button>
          </div>
          <div class="lr-composer">
            <form v-if="!preview" class="lr-card lr-inset lr-form" @submit.prevent="previewDraft()">
              <label
                >{{ tr('Ticket title', 'Título del ticket')
                }}<input
                  v-model.trim="draft.title"
                  data-ui="title"
                  required
                  minlength="3"
                  maxlength="80"
                  autocomplete="off"
              /></label>
              <label
                >{{ tr('GET path', 'Ruta GET')
                }}<input
                  v-model="draft.path"
                  class="mono"
                  data-ui="path"
                  required
                  maxlength="42"
                  pattern="/[a-z][a-z0-9_\-]{0,40}"
                  aria-describedby="path-help"
                  spellcheck="false"
                  autocomplete="off"
                /><small id="path-help">{{
                  tr('One segment starting with a lowercase letter.', 'Un segmento que empiece con minúscula.')
                }}</small></label
              >
              <label
                >{{ tr('JSON status', 'Estado en JSON')
                }}<input
                  v-model="draft.status"
                  class="mono"
                  data-ui="value"
                  required
                  maxlength="24"
                  pattern="[a-z][a-z0-9_\-]{0,23}"
                  spellcheck="false"
                  autocomplete="off"
              /></label>
              <div class="lr-group">
                <Button type="submit" variant="primary" data-ui="preview" :disabled="disabled"
                  >{{ tr('Preview scope', 'Revisar alcance') }}<ArrowRight :size="16"
                /></Button>
                <Button v-if="navigation" :disabled="disabled" @click="view(selected || snap.tickets[0]!.id)">{{
                  tr('Back', 'Volver')
                }}</Button>
              </div>
            </form>
            <section v-else class="lr-card lr-inset">
              <p class="lr-kicker">{{ tr('Planned checks', 'Pruebas previstas') }}</p>
              <h2>{{ preview.draft.title }}</h2>
              <div v-if="preview.origin" class="lr-source-pin" data-ui="preview-source">
                <FlaskConical :size="14" />{{ providerName[preview.origin.provider] }} ·
                {{ preview.origin.external }} · {{ tr('Synthetic', 'Sintético') }} · r{{ preview.origin.serial }} ·
                <code>{{ short(preview.origin.content) }}</code>
              </div>
              <div class="lr-checks">
                <div v-for="c in preview.checks" :key="c.id" class="lr-between mono">
                  <span>{{ c.request }}</span
                  ><b>{{ c.status }} {{ c.json_status }}</b>
                </div>
              </div>
              <p class="lr-dim">
                {{
                  tr(
                    'Creating the ticket seals the SPEC and these tests. The separate Reviewer session decides whether to generate code.',
                    'Crear el ticket fija la SPEC y las pruebas. La sesión de Revisor decide si se genera el código.',
                  )
                }}
              </p>
              <div v-if="form === 'revise'" class="lr-revision">
                <p class="mono">
                  {{ ticket?.design.draft.path }} → {{ preview.draft.path }} · {{ ticket?.design.draft.status }} →
                  {{ preview.draft.status }}
                </p>
                <p>
                  {{
                    tr(
                      'Previous evidence stays in history. Earlier approvals cannot carry over.',
                      'Se conserva la evidencia anterior. Las aprobaciones previas quedan sin efecto.',
                    )
                  }}
                </p>
              </div>
              <p v-if="revisionChanged" role="alert">{{ label('stale') }}</p>
              <div class="lr-group">
                <Button
                  variant="primary"
                  data-ui="confirm"
                  :disabled="disabled || revisionChanged"
                  @click="confirmTicket"
                  >{{ actionText[form] }} <ArrowRight :size="16"
                /></Button>
                <Button :disabled="disabled" @click="editDraft">{{
                  preview.origin ? tr('Back to source', 'Volver a la fuente') : tr('Edit', 'Editar')
                }}</Button>
              </div>
            </section>
            <aside class="lr-terminal">
              <div class="lr-between">
                <b>{{ tr('Expected response', 'Respuesta esperada') }}</b
                ><Braces :size="20" />
              </div>
              <p class="mono"><span>GET</span> {{ draft.path }}</p>
              <pre>
HTTP 200
Content-Type: application/json
Cache-Control: no-store

{{ JSON.stringify({ status: draft.status }, null, 2) }}</pre
              >
              <div class="lr-group">
                <LockKeyhole :size="15" />127.0.0.1 · {{ tr('No public port', 'Sin puerto público') }}
              </div>
            </aside>
          </div>
          <ol class="lr-path">
            <li><FileText :size="19" />{{ tr('Review the design', 'Revisar diseño') }}</li>
            <li><GitCommitHorizontal :size="19" />{{ tr('Inspect one commit', 'Inspeccionar un commit') }}</li>
            <li><ShieldCheck :size="19" />{{ tr('Check and roll back', 'Verificar y revertir') }}</li>
          </ol>
        </section>
        <section v-else-if="entry && ticket" class="lr-ticket">
          <div class="lr-between lr-ticket-head">
            <div>
              <div class="lr-group lr-kicker">
                <span class="mono">{{ ticket.id }}</span
                ><span>·</span>{{ tr('Revision', 'Revisión') }} {{ ticket.revision }}<span>·</span>v{{
                  ticket.version
                }}
              </div>
              <h1 id="local-ticket" tabindex="-1">{{ ticket.design.draft.title }}</h1>
              <button
                v-if="ticket.design.origin"
                data-ui="ticket-source"
                class="lr-link lr-source-pin"
                @click="openSources(ticket.design.origin.provider)"
              >
                <FlaskConical :size="14" />{{ providerName[ticket.design.origin.provider] }} ·
                {{ ticket.design.origin.external }} · {{ tr('Synthetic', 'Sintético') }} · r{{
                  ticket.design.origin.serial
                }}
                · {{ short(ticket.design.origin.content) }} <ChevronRight :size="15" />
              </button>
              <div class="lr-group lr-route">
                <b class="mono">GET {{ ticket.design.draft.path }}</b
                ><ArrowRight :size="14" /><code>200 · {{ ticket.design.draft.status }}</code>
              </div>
            </div>
            <Button
              v-if="canRevise && current"
              size="sm"
              data-ui="revise"
              :disabled="disabled"
              @click="openForm('revise')"
              ><PencilLine :size="14" />{{ tr('Revise', 'Revisar solicitud') }}</Button
            >
          </div>
          <ol class="lr-stages" :aria-label="tr('Delivery stages', 'Etapas de entrega')">
            <li
              v-for="step in stages"
              :key="step.done"
              :class="{
                past: progress.has(step.done),
                current: step.active.includes(state),
                reverted: reverted && step.view === 'delivery',
              }"
              :aria-current="step.active.includes(state) ? 'step' : undefined"
            >
              <button type="button" :data-stage-link="step.view" @click="show(step.view)">
                <span>
                  <Undo2 v-if="reverted && step.view === 'delivery'" :size="16" />
                  <Check v-else-if="progress.has(step.done)" :size="16" />
                  <component :is="step.icon" v-else :size="16" />
                </span>
                <b>{{ reverted && step.view === 'delivery' ? label('rolled_back') : step.name }}</b>
                <i class="sr-only">{{
                  progress.has(step.done)
                    ? tr('Completed', 'Completada')
                    : step.active.includes(state)
                      ? tr('Current', 'Actual')
                      : tr('Pending', 'Pendiente')
                }}</i>
              </button>
            </li>
          </ol>
          <div v-if="lastStep" class="lr-activity-strip">
            <button type="button" data-ui="last-event" @click="show('history')">
              <span class="sr-only">{{ tr('Open activity', 'Abrir actividad') }}</span>
              <Activity :size="16" aria-hidden="true" />
              <span>
                <b>{{ completed }}/7 {{ tr('local stages', 'etapas locales') }}</b>
                <span aria-live="polite" aria-atomic="true">
                  <span class="sr-only">{{ tr('Last event', 'Último evento') }}</span>
                  {{ label(lastStep.action) }} · {{ stamp(lastStep.at) }}
                </span>
              </span>
              <ChevronRight :size="15" aria-hidden="true" />
            </button>
            <button v-if="entry.delivery" type="button" data-ui="jump-cloud" @click="show('aws')">
              <span class="sr-only">{{ tr('Open offline', 'Abrir sin conexión') }}</span>
              <Cloud :size="16" aria-hidden="true" />{{ tr('AWS plan', 'Plan AWS') }}
              <LockKeyhole :size="13" aria-hidden="true" />
            </button>
          </div>
          <div class="lr-board">
            <LocalEvidence
              :key="ticket.id + '-' + ticket.revision"
              ref="inspector"
              :entry="entry"
              :lang="lang"
              :download="download"
              :locked="disabled"
              @visit="view(ticket.id, $event)"
              @decision="show('decision')"
            />
            <aside class="lr-right">
              <section v-if="!current" class="lr-card lr-gate" tabindex="-1" :aria-label="label(state)">
                <p class="lr-kicker">{{ tr('Historical snapshot', 'Versión anterior') }}</p>
                <h2>{{ label(state) }}</h2>
                <p>
                  {{ tr('Read-only evidence from this version.', 'Evidencia de esta versión en modo lectura.') }}
                </p>
                <Button v-if="!entry.current" data-ui="latest" @click="view(ticket.id)">{{
                  tr('Return to latest', 'Volver a la actual')
                }}</Button>
              </section>
              <section
                v-else
                class="lr-card lr-gate"
                tabindex="-1"
                :aria-label="label(state)"
                :class="{
                  attention: alertState(state) || expired,
                  success: state === 'live' || state === 'rolled_back',
                }"
              >
                <div class="lr-between">
                  <span class="lr-kicker mono" data-ui="decision-identity">
                    <span class="sr-only">{{ tr('Decision for', 'Decisión de') }}</span>
                    {{ ticket.id }} · r{{ ticket.revision }} · v{{ ticket.version }}
                  </span>
                  <time v-if="deadline && (state === 'live' || state === 'queued' || state.startsWith('awaiting'))" class="lr-group mono"
                    ><Clock3 :size="14" />{{ countdown }}</time
                  >
                </div>
                <h2 class="lr-group" role="status">
                  <LoaderCircle v-if="work" class="lr-spin" :size="20" /><CircleAlert
                    v-else-if="alertState(state) || expired"
                    :size="19"
                  /><CircleCheck v-else-if="state === 'live' || state === 'rolled_back'" :size="19" /><KeyRound
                    v-else
                    :size="19"
                  />{{ label(state) }}
                </h2>
                <p v-if="state === 'queued' && position" data-ui="position" role="status" class="lr-group">
                  <span class="lr-chip">{{ tr('Position', 'Posición') }} {{ position }} / {{ snap.queue.length }}</span>
                  <span v-if="snap.active">{{ tr('Running', 'En curso') }} · {{ snap.active }}</span>
                </p>
                <p>{{ blockedSource && state.startsWith('awaiting') ? label('source_blocked') : nextStep }}</p>
                <div v-if="author && !expired && !blockedSource && state.startsWith('awaiting')" class="lr-handoff" data-ui="handoff">
                  <kbd v-if="desktop" aria-label="Command 2">⌘2</kbd>
                  {{ label('reviewer') }} · {{ ticket.id }} · r{{ ticket.revision }}
                </div>
                <button v-if="blockedSource && ticket.design.origin && state !== 'rolled_back'" class="lr-link"
                  type="button" data-ui="inspect-source" @click="openSources(ticket.design.origin.provider)">
                  <Link2 :size="15" />{{ tr('Check source access', 'Ver acceso de origen') }} <ArrowRight :size="14" />
                </button>
                <button v-else-if="state === 'awaiting_review'" class="lr-link" type="button"
                  data-ui="open-spec" @click="show('technical')">
                  <FileText :size="15" />{{ tr('Read SPEC', 'Leer SPEC') }} <ArrowRight :size="14" />
                </button>
                <p v-if="ticket.problem" class="lr-warning">{{ label(ticket.problem) }}</p>
                <code v-if="state === 'live'" class="lr-live-address" data-ui="address"
                  >http://{{ ticket.launch.address }}{{ ticket.design.draft.path }}</code
                >
                <div v-if="ticket.candidate" class="lr-between">
                  <button class="lr-link mono" @click="show('code')">
                    <GitCommitHorizontal :size="16" /> {{ short(ticket.candidate.Head) }}
                  </button>
                  <button v-if="ticket.qa" class="lr-link" @click="show('checks')">
                    {{ ticket.qa.Passed }} / 3 QA <ChevronRight :size="13" />
                  </button>
                </div>
                <details class="lr-proof">
                  <summary>{{ tr('Manifest', 'Manifiesto') }} · {{ short(ticket.design.manifest) }}</summary>
                  <code>{{ ticket.design.manifest }}</code>
                </details>
                <div class="lr-actions">
                  <template v-if="reviewable">
                    <Button v-if="state === 'awaiting_review' && snap.active"
                      variant="primary" data-ui="enqueue" :disabled="disabled || blockedSource || !!queueWarning"
                      @click="ask('enqueue')"><Inbox :size="17" />{{ actionText.enqueue }}</Button>
                    <Button
                      v-else-if="state === 'awaiting_review'"
                      variant="primary"
                      data-ui="approve"
                      :disabled="disabled || !!snap.active || blockedSource || snap.queue_blocked"
                      @click="ask('approve')"
                      ><BadgeCheck :size="17" />{{ actionText.approve }}</Button
                    >
                    <Button
                      v-else
                      variant="primary"
                      data-ui="release"
                      :disabled="disabled || !!snap.active || blockedSource || snap.queue_blocked"
                      @click="ask('release')"
                      ><Laptop :size="17" />{{ actionText.release }}</Button
                    >
                    <Button data-ui="reject" :disabled="disabled" @click="ask('reject')">{{
                      actionText.reject
                    }}</Button>
                    <small v-if="snap.active && state === 'awaiting_review' && !snap.queue_blocked" data-ui="queue-offer">
                      {{ snap.active }} · {{ queueWarning ? label(queueWarning) : tr('Running now', 'En curso') }}
                      · {{ label('queued') }} {{ snap.queue.length }} / {{ snap.queue_limit }}
                    </small>
                    <small v-else-if="snap.active && !snap.queue_blocked">{{ label('busy') }}</small>
                  </template>
                  <template v-if="state === 'queued' && !author">
                    <Button data-ui="withdraw" :disabled="disabled" @click="ask('withdraw')">
                      <Undo2 :size="15" />{{ actionText.withdraw }}
                    </Button>
                    <Button v-if="!expired" data-ui="reject" :disabled="disabled" @click="ask('reject')">
                      {{ actionText.reject }}
                    </Button>
                  </template>
                  <Button
                    v-if="
                      state === 'interrupted' &&
                      author &&
                      (ticket.approval?.expires || 0) > now &&
                      ticket.attempt < 3
                    "
                    variant="primary"
                    :disabled="disabled || !!snap.active || blockedSource || snap.queue_blocked"
                    data-ui="retry"
                    @click="submit(prepare('retry'))"
                    ><RefreshCw :size="15" />{{ actionText.retry }}</Button
                  >
                  <Button
                    v-if="expired && author && state.startsWith('awaiting')"
                    variant="primary"
                    :disabled="disabled || (state === 'awaiting_release' && blockedSource)"
                    data-ui="renew"
                    @click="state === 'awaiting_review' ? openForm('revise') : submit(prepare('renew_release'))"
                    >{{ actionText.renew_release }}</Button
                  >
                  <Button
                    v-if="['starting', 'probing', 'live', 'closure_unconfirmed'].includes(state)"
                    variant="primary"
                    :disabled="disabled"
                    data-ui="rollback"
                    @click="submit(prepare('rollback'))"
                    ><RotateCcw :size="16" />{{
                      state === 'closure_unconfirmed' ? tr('Recheck port', 'Verificar puerto') : actionText.rollback
                    }}</Button
                  >
                  <Button
                    v-else-if="
                      ['queued', 'developing', 'building', 'testing', 'packaging'].includes(state) ||
                      (author && state.startsWith('awaiting'))
                    "
                    size="sm"
                    variant="ghost"
                    data-ui="cancel"
                    :disabled="disabled"
                    @click="ask('cancel')"
                    ><X :size="14" />{{ actionText.cancel }}</Button
                  >
                  <Button v-if="state === 'rolled_back' && entry.delivery && ticket.launch.closed && !ticket.problem && ticket.launch.checks?.length === 3 && ticket.validation_image"
                    data-ui="receipt-link" variant="primary" @click="show('receipt')">
                    <ShieldCheck :size="16" />{{ tr('Open receipt', 'Abrir recibo') }}
                  </Button>
                  <Button v-if="state === 'rolled_back'" data-ui="open-history" @click="show('history')"
                    >{{ tr('Inspect history', 'Ver historial') }}<ChevronRight :size="15"
                  /></Button>
                </div>
              </section>
              <section class="lr-card lr-metrics">
                <h2 class="lr-group"><Activity :size="16" />{{ tr('Observed', 'Mediciones') }}</h2>
                <dl>
                  <div>
                    <dt>{{ tr('Review wait', 'Espera de revisión') }}</dt>
                    <dd>{{ waiting }}</dd>
                  </div>
                  <div>
                    <dt>Build + QA</dt>
                    <dd>{{ measured }}</dd>
                  </div>
                  <div>
                    <dt>{{ tr('Tokens', 'Tokens') }}</dt>
                    <dd>{{ auth.usage.tokens }} · {{ tr('template', 'plantilla') }}</dd>
                  </div>
                  <div>
                    <dt>{{ tr('Cost (USD)', 'Costo (USD)') }}</dt>
                    <dd>{{ auth.usage.usd ?? tr('Unmeasured', 'Sin medir') }}</dd>
                  </div>
                </dl>
                <small
                  >{{ tr('Updated', 'Actualizado') }} {{ stamp(ticket.updated) }} · {{ tr('Attempt', 'Intento') }}
                  {{ ticket.attempt }}</small
                >
              </section>
            </aside>
          </div>
        </section>
        <div v-else-if="!navigation" class="lr-wait">
          <Inbox :size="32" />
          <h1>{{ tr('Review queue is clear', 'Sin revisiones pendientes') }}</h1>
          <div v-if="desktop" class="lr-handoff" data-ui="start-owner">
            <kbd aria-label="Command 1">⌘1</kbd>{{ label('creator') }}
          </div>
          <p>
            {{
              tr(
                'Create a ticket in the Creator window. The sealed design will appear here.',
                'Crea un ticket en la ventana Creador. El diseño aparecerá aquí.',
              )
            }}
          </p>
        </div>
        <div v-else class="lr-wait" role="status">
          <LoaderCircle class="lr-spin" />{{ tr('Loading evidence…', 'Cargando evidencia…') }}
        </div>
      </main>
    </div>
    <dialog ref="modal" class="lr-dialog" aria-labelledby="lr-decision-title" @close="decisionClosed">
      <section v-if="pendingDecision">
        <div class="lr-between">
          <span class="lr-kicker"
            >{{ pendingDecision.item.ticket.id }} · r{{ pendingDecision.item.ticket.revision }} ·
            {{ label(role) }}</span
          ><Button size="sm" :aria-label="tr('Close', 'Cerrar')" @click="modal?.close()"><X :size="16" /></Button>
        </div>
        <h2 id="lr-decision-title" tabindex="-1">{{ actionText[pendingDecision.action] }}</h2>
        <p v-if="pendingDecision.action === 'approve'">
          {{
            tr(
              'Generate one Go file and check the same commit independently. Package QA and the service as separate ARM64 images. Starting the local binary requires another decision.',
              'Genera un archivo Go y verifica el mismo commit por separado. Empaqueta QA y el servicio en imágenes ARM64 distintas. El binario local requiere otra decisión para iniciarse.',
            )
          }}
        </p>
        <template v-else-if="pendingDecision.action === 'enqueue'">
          <p>{{ tr(
            'Approve this version for one local template build, independent QA and packaging. Jobs start in approval order, including after restart. Launch requires separate review.',
            'Autoriza esta versión para generar la plantilla local, compilar, verificar y empaquetar. Se respeta el orden de aprobación incluso al reiniciar. El inicio del servicio requiere otra decisión.',
          ) }}</p>
          <p data-ui="queue-deadline">{{ tr('Valid until', 'Válida hasta') }}
            <b class="mono">{{ stamp(pendingDecision.item.ticket.expires!) }}</b> ·
            {{ tr('Signing out as reviewer withdraws pending approvals.', 'Cerrar la sesión de revisor retira las aprobaciones en espera.') }}
          </p>
        </template>
        <p v-else-if="pendingDecision.action === 'withdraw'">{{ tr(
          'Return to review without extending the deadline. The ticket and its history stay available.',
          'Volver a revisión sin ampliar el plazo. Se conservan el ticket y su historial.',
        ) }}</p>
        <p v-else-if="pendingDecision.action === 'release'">
          {{
            tr(
              'Run this package’s native binary on 127.0.0.1 for up to three minutes. Neither container runs. AWS stays blocked.',
              'Ejecuta el binario nativo de este paquete en 127.0.0.1 hasta tres minutos. Los contenedores no se inician. AWS sigue bloqueado.',
            )
          }}
        </p>
        <p v-else-if="pendingDecision.action === 'cancel'">
          {{
            tr(
              'Stop this run. Its history remains available.',
              'Detén la ejecución. Su historial seguirá disponible.',
            )
          }}
        </p>
        <label v-else
          >{{ tr('Reason', 'Motivo')
          }}<select v-model="reason" data-ui="reason">
            <option v-for="r in ['scope', 'tests', 'risk']" :key="r" :value="r">{{ label(r) }}</option>
          </select></label
        >
        <div class="lr-decision-data">
          <b class="mono"
            >GET {{ pendingDecision.item.ticket.design.draft.path }} → 200 ·
            {{ pendingDecision.item.ticket.design.draft.status }}</b
          >
          <small>{{ tr('Design manifest', 'Manifiesto de diseño') }}</small
          ><code>{{ pendingDecision.item.ticket.design.manifest }}</code>
          <template v-if="pendingDecision.item.ticket.package"
            ><small>Commit · package.zip</small><code>{{ pendingDecision.item.ticket.candidate?.Head }}</code
            ><code>{{ pendingDecision.item.ticket.package }}</code></template
          >
          <template v-else
            ><small>{{ tr('Test digest', 'Hash de las pruebas') }}</small
            ><code>{{ pendingDecision.item.ticket.design.test_hash }}</code></template
          >
          <small>{{ tr('Decision digest', 'Hash de la decisión') }}</small
          ><code>{{ pendingDecision.item.subject }}</code>
        </div>
        <p v-if="pendingDecision.item.subject !== entry?.subject || (decisionBlocked && expired)" role="alert">{{ label('stale') }}</p>
        <p v-else-if="decisionBlocked && blockedSource" role="alert">{{ label('source_blocked') }}</p>
        <p v-else-if="decisionBlocked && snap?.queue_blocked" role="alert">{{ label('queue_blocked') }}</p>
        <p v-else-if="decisionBlocked && pendingDecision.action === 'enqueue'" role="alert">
          {{ queueWarning ? label(queueWarning) : tr('Slot available. Close and review an immediate start.', 'Hay sitio. Cierra y revisa el inicio inmediato.') }}
        </p>
        <p v-else-if="decisionBlocked && snap?.active" role="alert">{{ label('busy') }}</p>
        <div class="lr-group">
          <Button
            :variant="pendingDecision.action === 'cancel' ? 'danger' : 'primary'"
            data-ui="decide"
            :disabled="decisionBlocked"
            @click="decide"
            ><Check :size="15" />{{ tr('Confirm', 'Confirmar') }} · {{ label(role) }}</Button
          >
          <Button @click="modal?.close()"><Undo2 :size="15" />{{ tr('Back', 'Volver') }}</Button>
        </div>
      </section>
    </dialog>
    <dialog ref="runtime" class="lr-dialog" aria-labelledby="lr-runtime-title">
      <section v-if="auth">
        <div class="lr-between">
          <span class="lr-kicker">Minka · {{ auth.profile.contract }}</span
          ><Button :aria-label="tr('Close', 'Cerrar')" size="sm" @click="runtime?.close()"><X :size="16" /></Button>
        </div>
        <h2 id="lr-runtime-title">{{ tr('Execution boundaries', 'Límites de ejecución') }}</h2>
        <p>
          {{
            tr(
              'Two synthetic roles in separate private sessions demonstrate the approval rules. They cannot authorize a model, a provider, or a production change.',
              'Dos roles sintéticos en sesiones privadas separadas demuestran las reglas de aprobación. No pueden autorizar modelos, proveedores ni cambios de producción.',
            )
          }}
        </p>
        <dl>
          <div>
            <dt>{{ tr('Generator', 'Generador') }}</dt>
            <dd>{{ tr('Controlled Go template', 'Plantilla Go controlada') }}</dd>
          </div>
          <div>
            <dt>{{ tr('Platform', 'Plataforma') }}</dt>
            <dd>{{ auth.profile.platform }} · {{ auth.profile.toolchain }}</dd>
          </div>
          <div>
            <dt>Git + SQLite</dt>
            <dd>{{ tr('Local only', 'Solo local') }}</dd>
          </div>
          <div>
            <dt>Codex · {{ auth.usage.model_calls }} {{ tr('calls', 'llamadas') }}</dt>
            <dd>{{ tr('Not authorized', 'Sin autorización') }}</dd>
          </div>
          <div>
            <dt>{{ tr('External connectors', 'Conectores externos') }}</dt>
            <dd>{{ tr('Disconnected', 'Desconectados') }}</dd>
          </div>
          <div>
            <dt>{{ tr('Local Docker and Linux worker', 'Docker local y worker Linux') }}</dt>
            <dd>{{ tr('Disabled', 'Desactivados') }}</dd>
          </div>
          <div>
            <dt>{{ tr('External release', 'Despliegue externo') }}</dt>
            <dd>{{ tr('Blocked', 'Bloqueado') }}</dd>
          </div>
        </dl>
        <p v-if="role === 'reviewer' && snap?.queue.length" class="lr-warning">
          {{ tr('Signing out withdraws all approvals still in the queue.', 'Al salir se retiran todas las aprobaciones en cola.') }}
        </p>
        <small>{{ tr('Controller revision', 'Revisión del controlador') }}</small
        ><code>{{ auth.profile.operator }}</code>
        <div class="lr-group">
          <Button data-ui="refresh" @click="refreshStatus"
            ><RefreshCw :size="14" />{{ tr('Refresh', 'Actualizar') }}</Button
          >
          <Button :disabled="disabled" data-ui="logout" @click="leave"
            ><LogOut :size="14" />{{ tr('End this session', 'Cerrar esta sesión') }}</Button
          >
        </div>
      </section>
    </dialog>
  </div>
</template>
