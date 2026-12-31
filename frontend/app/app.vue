<script setup lang="ts">
import { labelFor } from './labels'
import { defineAsyncComponent } from 'vue'
const localDesk = import.meta.client && location.pathname === '/local'
const LocalDesk = defineAsyncComponent(() => import('./components/LocalDesk.vue'))
import { sequenceChange, needsRead } from './eventCursor'
import { useInspector } from './inspector'
import { viewHint } from './viewHints'
import { ref, computed, onMounted, onBeforeUnmount, watch, reactive, nextTick } from 'vue'
import {
  LayoutDashboard,
  Link2,
  Kanban,
  Workflow,
  ChartNoAxesCombined,
  BookOpen,
  ShieldCheck,
  Settings,
  Inbox as InboxIcon,
  RefreshCw,
  LogOut,
  Moon,
  Sun,
  Plus,
  ArrowRight,
  LockKeyhole,
  GitBranch,
  Activity,
  ChevronRight,
  Check,
  CircleAlert,
  Search,
  X,
  ExternalLink,
  Layers3,
} from 'lucide-vue-next'
import { linkInProject, matchesRevision, readRevision, revisionHref, type RevisionPin } from './revision'
import { usePolicyEditor } from './policyEditor'
import PolicyCenter from './components/PolicyCenter.vue'
import PolicyConfirmation from './components/PolicyConfirmation.vue'
import DownloadDesign from './components/DownloadDesign.vue'
import DesignSubmission from './components/DesignSubmission.vue'
import ExecutionEvidence from './components/ExecutionEvidence.vue'
import DecisionList from './components/DecisionList.vue'
import DecisionBrief from './components/DecisionBrief.vue'
import { readIndex, readReview, recordedDecision, reviewTitle } from './reviewQueue'
import TicketThread from './components/TicketThread.vue'
import ProjectMetrics from './components/ProjectMetrics.vue'
import ProjectTimeline from './components/ProjectTimeline.vue'
import BindingSelect from './components/BindingSelect.vue'
import EvidenceTarget from './components/EvidenceTarget.vue'
import SetupJourney from './components/SetupJourney.vue'
import TrackerSync from './components/TrackerSync.vue'
import IssueDelivery from './components/IssueDelivery.vue'
import WorkspaceMembers from './components/WorkspaceMembers.vue'
import IdentityLinks from './components/IdentityLinks.vue'
import ChangeReview from './components/ChangeReview.vue'
import ImpactDetails from './components/ImpactDetails.vue'
import PackageCheck from './components/PackageCheck.vue'
import DesignDelta from './components/DesignDelta.vue'
import { designTarget, hasPackage, reviewTarget } from './artifact'
import TicketPages from './components/TicketPages.vue'
import StageBoard from './components/StageBoard.vue'
import InfinityGraph from './components/InfinityGraph.vue'
import PilotLink from './components/PilotLink.vue'
import EntryPilot from './components/EntryPilot.vue'
import Button from './components/ui/button/Button.vue'
import Card from './components/ui/card/Card.vue'
import Badge from './components/ui/badge/Badge.vue'
import { Client, ApiError, api, enc, scoped, safeReview, authorizationTarget, type Provider, type ImportCheck } from './api'
import type {
  Obj,
  Project,
  Workspace,
  Snapshot,
  Session,
  TicketRow,
  Draft,
  Inbox,
  ReviewRef,
  ReviewIndex,
  Config,
  PolicyHistory,
} from './types'
const lang = ref<'en' | 'es'>('en'),
  theme = ref<'light' | 'dark'>('dark')
const wording = (value: unknown) => labelFor(value, lang.value)
const tr = (en: string, es: string) => (lang.value === 'en' ? en : es)
const caps = ref<Obj>({}),
  privateReader = computed(() => caps.value.private_reader === true),
  client = new Client(() => privateReader.value),
  session = ref<Session | null>(null),
  initialized = ref(false)
const entryIssue = ref<'credentials' | 'limit' | 'connection' | ''>('')
const issueText = computed(() => {
  switch (entryIssue.value) {
    case 'credentials':
      return tr(
        'Minka couldn’t start a session. Check your local sign-in details. If they’re correct, ask the operator to check the sign-in report.',
        'Minka no pudo iniciar la sesión. Revisa tus datos locales. Si son correctos, pide al operador que consulte el informe de acceso.',
      )
    case 'limit':
      return tr(
        'Sign-in is temporarily limited. Wait before trying again.',
        'El acceso está limitado temporalmente. Espera antes de volver a intentarlo.',
      )
    case 'connection':
      return tr(
        'The private console is unavailable. You can still review the recorded pilot.',
        'La consola privada no está disponible. Aún puedes consultar el piloto registrado.',
      )
    default:
      return ''
  }
})
const signInMethods = ref<Provider[]>([])
const workspaceList = ref<Workspace[]>([]),
  projectList = ref<Project[]>([]),
  workspace = ref(''),
  project = ref(''),
  onboarding = ref<Obj>({}),
  snapshot = ref<Snapshot | null>(null),
  inbox = ref<ReviewIndex | null>(null)
const active = ref('overview'),
  detail = ref<Obj | null>(null),
  activity = ref<Obj | null>(null),
  revisions = ref<Obj[]>([]),
  selection = ref(''),
  selectedRevision = ref<number | undefined>(undefined)
const stage = ref(''),
  query = ref(''),
  streamState = ref('offline'),
  lastSync = ref<number | null>(null),
  pending = ref(false),
  error = ref(''),
  notice = ref(''),
  busyRead = ref(false),
  use3d = ref(true),
  allLogs = ref(false),
  detailTab = ref('summary')
const newWorkspace = ref(''),
  newProject = ref('')
const ticketModal = ref<HTMLDialogElement | null>(null),
  reviewModal = ref<HTMLDialogElement | null>(null)
const showTicket = ref(false),
  draft = reactive({ title: '', context: '', requirements: '', criteria: '' }),
  preview = ref<Obj | null>(null),
  publishIssue = ref(false),
  confirmPublication = ref(false)
const reviewTitles = computed(() => new Map((snapshot.value?.tickets || []).map((t) => [t.ticket, t])))
const reviewedManifest = ref('')
const decisionOptions = ref<string[]>([])
const reviewSelected = ref<Inbox | null>(null),
  reviewReason = ref(''),
  reviewAnswer = ref('')
const base = computed(() => (workspace.value && project.value ? scoped(workspace.value, project.value) : ''))
const reconcileID = ref<string | null>(null)
client.onReconcile = (path, id) => {
  if (base.value && path.startsWith(base.value + '/')) reconcileID.value = id
}
const stages = computed(
  () => snapshot.value?.phases || ['intake', 'triage', 'spec', 'implement', 'qa_review', 'build', 'deploy'],
)
const stageLabel = (name: string) =>
  (
    ({
      intake: tr('Intake', 'Entrada'),
      triage: tr('Triage', 'Clasificación'),
      spec: tr('Specification', 'Especificación'),
      implement: tr('Development', 'Desarrollo'),
      qa_review: tr('QA & review', 'QA y revisión'),
      build: tr('Build', 'Compilación'),
      deploy: tr('Deploy', 'Despliegue'),
    }) as Obj
  )[name] || name
const stageLabels = computed(() => stages.value.map(stageLabel))
const nav = computed(() => [
  { id: 'overview', label: tr('Overview', 'Resumen'), icon: LayoutDashboard },
  { id: 'board', label: tr('Board', 'Tablero'), icon: Kanban },
  { id: 'threads', label: tr('Threads', 'Hilos'), icon: Workflow },
  { id: 'monitoring', label: tr('Monitoring', 'Monitoreo'), icon: ChartNoAxesCombined },
  { id: 'knowledge', label: tr('Knowledge', 'Conocimiento'), icon: BookOpen },
  { id: 'guardrails', label: tr('Guardrails', 'Políticas'), icon: ShieldCheck },
  { id: 'settings', label: tr('Settings', 'Configuración'), icon: Settings },
  { id: 'approvals', label: tr('Approvals', 'Aprobaciones'), icon: InboxIcon },
])
const importCheck = ref<ImportCheck | null>(null)
const canSync = computed(() =>
  ['owner', 'admin', 'editor'].includes(snapshot.value?.role || onboarding.value.role || ''),
)
const canEdit = computed(() => canSync.value && !privateReader.value)
const canAdmin = computed(() =>
  (!privateReader.value || !onboarding.value.plan) &&
  ['owner', 'admin'].includes(snapshot.value?.role || onboarding.value.role || ''),
)
const chosenWorkspace = computed(() => workspaceList.value.find((w) => w.id === workspace.value))
const chosenProject = computed(() => projectList.value.find((p) => p.id === project.value))
const tickets = computed(() => snapshot.value?.tickets || [])
const searched = computed(() =>
  tickets.value.filter(
    (t) => !query.value || `${t.title} ${t.ticket}`.toLowerCase().includes(query.value.toLowerCase()),
  ),
)
const filtered = computed(() => searched.value.filter((t) => !stage.value || t.phase === stage.value))
const currentTicket = computed(() => detail.value?.ticket || null)
const downloadTarget = computed(() => {
  const scope = currentTicket.value?.scope
  return scope && detail.value?.review
    ? designTarget(base.value, scope.ticket, scope.revision, detail.value.review)
    : null
})
const inspectorLink = computed(() => revisionHref(currentTicket.value, 'board'))
const knowledgeLink = computed(() => revisionHref(currentTicket.value, 'knowledge'))
let pinned: RevisionPin | null = null
function clearPin() {
  pinned = null
  if (location.hash.startsWith('#/workspaces/'))
    history.replaceState(history.state, '', location.pathname + location.search)
}
function openRevision() {
  if (!session.value || showTicket.value || reviewSelected.value) return
  const pin = readRevision(location.hash)
  if (!pin) {
    if (pinned) closeDetail()
    if (location.hash.startsWith('#/workspaces/'))
      error.value = tr('Invalid revision link.', 'Enlace de revisión no válido.')
    return
  }
  if (!linkInProject(pin, snapshot.value)) {
    if (pinned) {
      pinned = null
      closeDetail(false)
    }
    error.value = tr(
      'Select the authorized project for this revision.',
      'Elige el proyecto autorizado para esta revisión.',
    )
    return
  }
  clearError()
  active.value = pin.view
  void loadDetail(pin.ticket, pin.revision, true, pin)
}
const usage = computed(() => activity.value?.usage || detail.value?.usage || {})
const allEvents = computed(() => activity.value?.events || [])
const shownEvents = computed(() =>
  allLogs.value
    ? allEvents.value
    : allEvents.value.filter((e: Obj) =>
        /fail|error|block|reject|denied|cancel/i.test(`${e.action} ${e.state}`),
      ),
)
const requestedSequence = ref(0)
const snapshotFresh = computed(
  () =>
    !!snapshot.value &&
    snapshot.value.sequence >= requestedSequence.value &&
    streamState.value === 'live' &&
    !busyRead.value,
)
const reviewThread = computed(() => {
  const s = snapshot.value,
    r = reviewSelected.value
  if (!s || !r?.history || !snapshotFresh.value) return ''
  const url = revisionHref(
    {
      scope: { workspace: s.workspace, project: s.project, ticket: r.ticket, revision: r.revision },
      revision_digest: r.history.revision_digest,
    },
    'threads',
  )
  const pin = readRevision(url)
  return pin && linkInProject(pin, s) ? url : ''
})
const hasPlan = computed(() => !!onboarding.value.plan && onboarding.value.project === project.value)
const publication = computed(() => onboarding.value.plan?.config?.tracker !== 'local')
const canPreview = computed(
  () =>
    canEdit.value &&
    hasPlan.value &&
    snapshotFresh.value &&
    snapshot.value?.version === onboarding.value.version &&
    (!publication.value ||
      (onboarding.value.connection?.create_configured && onboarding.value.connection?.status === 'verified')),
)
const val = (v: any) => (v === null || v === undefined || v === '' ? tr('N/A', 'N/D') : String(v))
const usd = (v: any) =>
  v === null || v === undefined ? tr('Not measured', 'Sin medir') : `${Number(v).toFixed(6)}`
const date = (v: any) =>
  v ? new Date(Number(v) * 1000).toLocaleString(lang.value === 'en' ? 'en-US' : 'es-PE') : tr('N/A', 'N/D')
const tone = (v: any) =>
  /^(?:verified|passed|approved|ready|complete|completed|live|local_only|succeeded)$/i.test(String(v))
    ? 'success'
    : /fail|block|reject|denied|expired|unavailable/i.test(String(v))
      ? 'danger'
      : /pending|queued|waiting|reconcile/i.test(String(v))
        ? 'warning'
        : 'neutral'
const split = (v: string) =>
  v
    .split('\n')
    .map((x) => x.trim())
    .filter(Boolean)
const {
  config,
  editPolicy,
  editVersion,
  configureFiles,
  configureChecks,
  bindingReady,
  policyData,
  policyPreview,
  readyToEdit,
  editConfig,
  copyPolicy,
  resetPolicy,
  saveConfig,
  confirmPolicy,
  policyChanged,
} = usePolicyEditor(client, base, onboarding, snapshot, snapshotFresh, canAdmin, split, act, refreshPolicy)
const pendingCount = computed(
  () =>
    (inbox.value?.pending || 0) +
    (canAdmin.value ? policyData.value?.reviews.filter((r) => r.status === 'pending').length || 0 : 0),
)
const badgeCount = computed(() => (pendingCount.value > 99 ? '99+' : String(pendingCount.value)))
const clearError = () => {
  error.value = ''
  notice.value = ''
}
let stream: EventSource | null = null,
  gen = 0,
  readsInFlight = 0,
  detailGen = 0,
  sessionTimer: ReturnType<typeof setInterval> | undefined,
  refreshTimer: ReturnType<typeof setTimeout> | undefined,
  reconnectTimer: ReturnType<typeof setTimeout> | undefined,
  backoff = 1000
function resetScope() {
  importCheck.value = null
  pinned = null
  gen++
  onboarding.value = {}
  resetPolicy()
  confirmPublication.value = false
  publishIssue.value = false
  newProject.value = ''
  reviewReason.value = ''
  reviewAnswer.value = ''
  allLogs.value = false
  stage.value = ''
  query.value = ''
  requestedSequence.value = 0
  readsInFlight = 0
  busyRead.value = false
  detailGen++
  stream?.close()
  stream = null
  clearTimeout(refreshTimer)
  refreshTimer = undefined
  clearTimeout(reconnectTimer)
  snapshot.value = null
  inboxRead++
  reconcileID.value = null
  readingReview.value = false
  expiresAt = 0
  inbox.value = null
  decisionOptions.value = []
  reviewedManifest.value = ''
  detail.value = null
  activity.value = null
  revisions.value = []
  selection.value = ''
  selectedRevision.value = undefined
  showTicket.value = false
  preview.value = null
  reviewSelected.value = null
  draft.title = ''
  draft.context = ''
  draft.requirements = ''
  draft.criteria = ''
  streamState.value = 'offline'
  lastSync.value = null
}
function expired() {
  if (session.value) clearPin()
  client.clear()
  signInMethods.value = []
  newWorkspace.value = ''
  session.value = null
  workspace.value = ''
  project.value = ''
  workspaceList.value = []
  projectList.value = []
  onboarding.value = {}
  resetScope()
}
function fail(e: any) {
  if (e instanceof ApiError && ['command_unconfirmed', 'command_unconfirmed_in_memory'].includes(e.code)) {
    error.value =
      e.code === 'command_unconfirmed'
        ? tr(
            'Result unconfirmed. Check the project before retrying with the same inputs in this tab.',
            'Resultado sin confirmar. Revisa el proyecto antes de reintentar con los mismos datos en esta pestaña.',
          )
        : tr(
            'Result unconfirmed. Keep this tab open, check the project and retry here without reloading.',
            'Resultado sin confirmar. Mantén esta pestaña abierta, revisa el proyecto y reintenta aquí sin recargar.',
          )
    return
  }
  if (e instanceof ApiError && e.status === 401) {
    expired()
    error.value = tr('Session expired. Sign in again.', 'La sesión caducó. Inicia sesión nuevamente.')
    return
  }
  error.value =
    e instanceof ApiError
      ? `${e.code} (${e.status})${e.requestId ? ' · ' + e.requestId : ''}`
      : tr(
          'Connection failed. Check the service and retry.',
          'Falló la conexión. Comprueba el servicio y reintenta.',
        )
}
async function act(fn: () => Promise<void>) {
  if (pending.value) return
  clearError()
  pending.value = true
  try {
    await fn()
  } catch (e) {
    fail(e)
  } finally {
    pending.value = false
  }
}
async function getWorkspaces() {
  workspaceList.value = (await client.get<{ workspaces: Workspace[] }>(api + '/workspaces')).workspaces
}
async function getProjects() {
  projectList.value = workspace.value
    ? (await client.get<{ projects: Project[] }>(`${api}/workspaces/${enc(workspace.value)}/projects`))
        .projects
    : []
}
async function getOnboarding() {
  const token = gen
  const o = await client.get<Obj>(api + '/onboarding')
  if (token !== gen) throw new ApiError(409, 'scope_changed')
  if ((workspace.value && workspace.value !== o.workspace) || (project.value && project.value !== o.project))
    throw new ApiError(409, 'select_project_again')
  onboarding.value = o
  return o
}
async function restoreDraft(o: Obj) {
  if (!o.draft || o.project !== project.value || o.workspace !== workspace.value) return
  draft.title = o.draft.title
  draft.context = o.draft.context
  draft.requirements = o.draft.requirements.join('\n')
  draft.criteria = o.draft.criteria.join('\n')
  publishIssue.value = false
  confirmPublication.value = false
  if (o.preview && o.next === 'confirm_ticket') {
    const scope = base.value
    const saved = await client.get<Obj>(scope + '/tickets/preview')
    if (
      scope !== base.value ||
      saved.digest !== o.preview ||
      saved.version !== o.version ||
      saved.policy_digest !== o.plan.digest
    )
      throw new ApiError(409, 'refresh_preview')
    preview.value = saved
  }
  if (o.next === 'confirm_ticket' || o.next === 'refresh_preview') showTicket.value = true
  else active.value = 'settings'
}
async function bootstrap() {
  initialized.value = false
  entryIssue.value = ''
  clearError()
  try {
    caps.value = await client.get<Obj>(api + '/capabilities')
    session.value = await client.get<Session>(api + '/session')
    client.session = session.value
    await bootMember()
  } catch (e) {
    if (e instanceof ApiError && e.status === 401 && caps.value.authentication?.includes('password'))
      expired()
    else if (!session.value) entryIssue.value = 'connection'
    else fail(e)
  } finally {
    initialized.value = true
  }
}
async function loadMethods() {
  const account = client.session
  if (!account || !caps.value.authentication?.some((method: string) => method !== 'password')) {
    signInMethods.value = []
    return
  }
  const links = await client.get<{ providers: Provider[] }>(api + '/auth/links')
  if (client.session !== account) return
  signInMethods.value = links.providers
}
function enterProject(o: Obj) {
  if (privateReader.value) {
    active.value = 'settings'
    return
  }
  // A revision deep link, when valid, takes precedence in openRevision.
  const needsSetup = [
    'configure_project',
    'ask_administrator',
    'connect_tracker',
    'check_connection',
  ].includes(o.next)
  active.value =
    needsSetup || (o.next === 'preview_ticket' && !snapshot.value?.tickets.length) ? 'settings' : 'overview'
}
async function focusSetup(action: string) {
  await nextTick()
  const target =
    action === 'workspace'
      ? workspaceList.value.length
        ? '#workspace'
        : '#new-workspace'
      : action === 'project'
        ? projectList.value.length
          ? '#project'
          : '#new-project'
        : action === 'configure'
          ? '.binding select'
          : '#setup-tracker'
  const el = document.querySelector<HTMLElement>(target)
  el?.focus({ preventScroll: true })
  el?.scrollIntoView({ block: 'center' })
}
async function followSetup(action: string) {
  if (pending.value || (project.value && !snapshotFresh.value)) return
  if (action === 'inspect' && onboarding.value.last_ticket) return inspectTicket(onboarding.value.last_ticket)
  if (action === 'ticket' && canPreview.value) return ticketDialog()
  if (action === 'resume' && canPreview.value) return act(async () => restoreDraft(await getOnboarding()))
  if (action === 'configure' && canAdmin.value && !editPolicy.value) editConfig()
  if (['workspace', 'project', 'configure', 'tracker'].includes(action)) await focusSetup(action)
}
async function bootMember() {
  resetScope()
  active.value = 'overview'
  await getWorkspaces()
  const o = await getOnboarding()
  workspace.value = o.workspace || ''
  project.value = o.project || ''
  await getProjects()
  if (project.value) {
    await refreshSnapshot(true)
    enterProject(o)
    await restoreDraft(o)
  } else active.value = 'settings'
  await loadMethods()
  if (signInMethods.value.some((p) => p.pending)) {
    closeTicketDialog()
    active.value = 'settings'
  } else openRevision()
}
async function login(event: SubmitEvent) {
  const form = event.currentTarget
  if (!(form instanceof HTMLFormElement) || pending.value) return
  const user = form.elements.namedItem('username')
  const field = form.elements.namedItem('password')
  if (!(user instanceof HTMLInputElement) || !(field instanceof HTMLInputElement)) return
  entryIssue.value = ''
  await act(async () => {
    // Submit the values actually filled by the user or password manager.
    // Keep passwords out of Vue state and clear the field before waiting.
    const sent = client.post<Session>(
      api + '/auth/login',
      { name: user.value.trim().toLowerCase(), password: field.value },
      false,
    )
    field.value = ''
    try {
      session.value = await sent
    } catch (e) {
      // Keep the message identical for an unknown name and a bad password.
      if (e instanceof ApiError && [401, 429].includes(e.status)) {
        entryIssue.value = e.status === 401 ? 'credentials' : 'limit'
        field.focus()
        return
      }
      throw e
    }
    client.session = session.value
    await bootMember()
  })
}
async function oauth(provider: string) {
  await act(async () => {
    const r = await client.post<Obj>(`${api}/auth/${enc(provider)}/start`, {}, false)
    location.assign(authorizationTarget(provider, r.authorization_url, location.origin))
  })
}
async function logout() {
  await act(async () => {
    await client.post(api + '/auth/logout', {})
    expired()
  })
}
async function renew() {
  await act(async () => {
    session.value = await client.post<Session>(api + '/auth/renew', {})
    client.session = session.value
    signInMethods.value = []
    await loadMethods()
    notice.value = tr('Session renewed.', 'Sesión renovada.')
  })
}
async function selectWorkspace(id: string) {
  if (!id || workspace.value === id) return
  await act(async () => {
    await client.post(`${api}/workspaces/${enc(id)}/select`, {})
    resetScope()
    workspace.value = id
    project.value = ''
    projectList.value = []
    active.value = 'settings'
    await getProjects()
    await getOnboarding()
  })
}
async function selectProject(id: string) {
  if (!workspace.value || !id) return
  await act(async () => {
    resetScope()
    project.value = id
    await client.post(base.value + '/select', {})
    const o = await getOnboarding()
    await refreshSnapshot(true)
    enterProject(o)
    await restoreDraft(o)
    openRevision()
  })
}
async function createWorkspace() {
  await act(async () => {
    const r = await client.post<Obj>(api + '/workspaces', { name: newWorkspace.value.trim() })
    resetScope()
    workspace.value = r.workspace
    project.value = ''
    newWorkspace.value = ''
    onboarding.value = {}
    await getWorkspaces()
    await getProjects()
    await getOnboarding()
    active.value = 'settings'
  })
}
async function createProject() {
  let created = ''
  await act(async () => {
    const r = await client.post<Obj>(`${api}/workspaces/${enc(workspace.value)}/projects`, {
      name: newProject.value.trim(),
    })
    resetScope()
    project.value = r.project
    newProject.value = ''
    await getProjects()
    await getOnboarding()
    await refreshSnapshot(true)
    active.value = 'settings'
    editPolicy.value = true
    created = project.value
  })
  if (created && project.value === created) await focusSetup('configure')
}
function changeBinding(option: Obj | null) {
  config.tracker = option?.provider || 'local'
  config.binding = option?.alias || ''
  config.scope = option?.scope || ''
  if (option?.repository) config.repository = option.repository
  if (option?.branch) config.branch = option.branch
  if (option?.base_sha) config.base_sha = option.base_sha
}
async function refreshPolicy(result: 'initial' | 'proposal' | 'tightened' | 'decision') {
  const current = gen
  await getOnboarding()
  await getProjects()
  if (current !== gen) return
  await refreshSnapshot(false)
  if (current !== gen) return
  if (result === 'proposal') active.value = 'approvals'
  notice.value =
    result === 'proposal'
      ? tr(
          'Policy change sent for independent review.',
          'Cambio de política enviado a revisión independiente.',
        )
      : result === 'decision'
        ? tr('Policy decision recorded.', 'Decisión de política registrada.')
        : tr(
            'Policy pinned; this does not authorize a worker.',
            'Política fijada; esto no autoriza un worker.',
          )
}
function usePolicy(previous: Config) {
  active.value = 'settings'
  copyPolicy(previous)
}
async function refreshConnection() {
  await act(async () => {
    await getOnboarding()
  })
}
async function refreshSnapshot(reconnect = false) {
  if (!base.value) return
  const token = gen,
    scope = base.value
  readsInFlight++
  busyRead.value = true
  try {
    let first = await client.get<Snapshot>(scope + '/snapshot')
    if (token !== gen) return
    if (first.workspace !== workspace.value || first.project !== project.value)
      throw new ApiError(403, 'scope_changed')
    if (snapshot.value && first.sequence < snapshot.value.sequence) return
    if (onboarding.value.project === project.value && onboarding.value.version !== first.version) {
      await getOnboarding()
      if (token !== gen) return
    }
    const list = [...first.tickets]
    let next = first.next_after
    while (next && list.length < 10000) {
      const page = await client.get<Snapshot>(`${scope}/snapshot?after=${enc(next)}&at=${enc(first.cursor)}`)
      if (token !== gen) return
      if (page.cursor !== first.cursor) throw new ApiError(410, 'reload_snapshot')
      list.push(...page.tickets)
      next = page.next_after
    }
    const box = await readIndex(client, scope, first.cursor)
    if (token !== gen) return
    const rules = ['owner', 'admin'].includes(first.role)
      ? await client.get<PolicyHistory>(scope + '/guardrails')
      : null
    if (token !== gen || (snapshot.value && first.sequence < snapshot.value.sequence)) return
    const selected = reviewSelected.value
    const current = selected ? await readReview(client, scope, first.cursor, selected) : null
    if (token !== gen || (snapshot.value && first.sequence < snapshot.value.sequence)) return
    first = { ...first, tickets: list, next_after: next }
    snapshot.value = first
    showPage(box)
    policyData.value = rules
    if (selected && current && selected === reviewSelected.value) {
      if (current.status !== selected.status) {
        reviewedManifest.value = ''
        reviewAnswer.value = ''
        reviewReason.value = ''
      }
      decisionOptions.value = current.allowed_decisions
      reviewSelected.value = current
    }
    lastSync.value = Date.now()
    if (selection.value) {
      if (list.some((t) => t.ticket === selection.value))
        await loadDetail(selection.value, selectedRevision.value, false)
      else {
        detail.value = null
        selection.value = ''
      }
    }
    if (token !== gen) return
    if (reconnect || !stream) {
      openStream(first.cursor)
    } else streamState.value = 'live'
  } catch (e) {
    if (token !== gen) return
    if (e instanceof ApiError && [403, 404].includes(e.status)) {
      clearPin()
      resetScope()
      workspace.value = ''
      project.value = ''
      workspaceList.value = []
      projectList.value = []
      active.value = 'settings'
      error.value = tr(
        'Project access changed. Select an authorized workspace.',
        'Cambió el acceso al proyecto. Elige un espacio autorizado.',
      )
      try {
        await getWorkspaces()
      } catch (err) {
        fail(err)
      }
      return
    }
    if (e instanceof ApiError && e.status === 410) {
      streamState.value = 'stale'
      scheduleReconnect(200)
      return
    }
    streamState.value = 'stale'
    fail(e)
    scheduleReconnect()
  } finally {
    if (token === gen) {
      busyRead.value = --readsInFlight > 0
      queueRefresh()
    }
  }
}

function queueRefresh() {
  if (
    !needsRead(
      snapshot.value?.sequence ?? 0,
      requestedSequence.value,
      !!stream && streamState.value === 'live',
      busyRead.value,
      refreshTimer !== undefined,
    )
  )
    return
  const scope = gen,
    live = stream
  refreshTimer = setTimeout(() => {
    refreshTimer = undefined
    if (
      scope === gen &&
      live === stream &&
      !busyRead.value &&
      streamState.value === 'live' &&
      requestedSequence.value > (snapshot.value?.sequence ?? 0)
    )
      void refreshSnapshot(false)
  }, 40)
}

function scheduleReconnect(delay?: number) {
  if (!base.value || !session.value) return
  clearTimeout(refreshTimer)
  refreshTimer = undefined
  stream?.close()
  stream = null
  clearTimeout(reconnectTimer)
  const scope = gen
  reconnectTimer = setTimeout(() => {
    if (scope === gen) void refreshSnapshot(true)
  }, delay ?? backoff)
  backoff = Math.min(15000, backoff * 2)
}
function openStream(cursor: string) {
  clearTimeout(refreshTimer)
  refreshTimer = undefined
  stream?.close()
  streamState.value = 'connecting'
  const scope = gen
  let seq = snapshot.value?.sequence || 0
  const current = new EventSource(`${base.value}/events?cursor=${enc(cursor)}`)
  stream = current
  current.onopen = () => {
    if (scope !== gen || current !== stream) return
    streamState.value = 'live'
    backoff = 1000
    queueRefresh()
  }
  current.addEventListener('minka.v1', (ev) => {
    if (scope !== gen || current !== stream) return
    try {
      const e = JSON.parse((ev as MessageEvent).data)
      const change = sequenceChange(seq, snapshot.value?.sequence ?? 0, e, workspace.value, project.value)
      if (change === 'ignore') return
      if (change === 'reconcile') {
        streamState.value = 'stale'
        scheduleReconnect(0)
        return
      }
      seq = e.sequence
      // A mutation may already have read this event. Never interrupt a
      // review for an echo of the currently visible snapshot.
      if (change === 'advance') return
      requestedSequence.value = seq
      queueRefresh()
    } catch {
      streamState.value = 'stale'
      scheduleReconnect(0)
    }
  })
  current.addEventListener('reset', () => {
    if (scope === gen && current === stream) {
      streamState.value = 'stale'
      scheduleReconnect(0)
    }
  })
  current.onerror = () => {
    if (scope === gen && current === stream) {
      streamState.value = 'stale'
      scheduleReconnect()
    }
  }
}
function inspectTicket(id: string, revision?: number) {
  if (!['board', 'overview'].includes(active.value)) active.value = 'board'
  void loadDetail(id, revision)
}
async function loadDetail(id: string, revision?: number, open = true, pin?: RevisionPin) {
  if (!id) {
    closeDetail()
    return
  }
  const token = ++detailGen,
    scope = base.value
  if (open) {
    if (pin) pinned = pin
    else clearPin()
    selection.value = id
    selectedRevision.value = revision
    detailTab.value = 'summary'
    detail.value = null
    activity.value = null
    revisions.value = []
  }
  try {
    const suffix = revision ? '?revision=' + revision : ''
    const [d, h] = await Promise.all([
      client.get<Obj>(`${scope}/tickets/${enc(id)}${suffix}`),
      client.get<{ revisions: Obj[] }>(`${scope}/tickets/${enc(id)}/revisions`),
    ])
    if (token !== detailGen || scope !== base.value || id !== selection.value) return
    const actual = d.ticket?.scope
    if (
      actual?.workspace !== workspace.value ||
      actual?.project !== project.value ||
      actual?.ticket !== id ||
      (revision !== undefined && actual.revision !== revision) ||
      (pinned && !matchesRevision(pinned, d.ticket))
    ) {
      closeDetail()
      error.value = tr(
        'Revision identity changed. Open a verified revision.',
        'La revisión cambió. Abre una revisión verificada.',
      )
      return
    }
    detail.value = d
    revisions.value = h.revisions
    selectedRevision.value = revision
    activity.value = null
    if (
      d.activity &&
      [
        scope + '/tickets/' + enc(id) + '/activity',
        scope + '/tickets/' + enc(id) + '/activity?revision=' + d.ticket.scope.revision,
      ].includes(d.activity)
    ) {
      try {
        const a = await client.get<Obj>(d.activity)
        if (token === detailGen && scope === base.value) activity.value = a
      } catch (e) {
        if (token === detailGen && !(e instanceof ApiError && e.status === 422)) fail(e)
      }
    }
  } catch (e) {
    if (token === detailGen) fail(e)
  }
}
function selectStage(s: string) {
  stage.value = stage.value === s ? '' : s
}
function selectTicket(t: TicketRow) {
  void loadDetail(t.ticket)
}
const showInspector = computed(() => !!detail.value && ['overview', 'board'].includes(active.value))
const { inspector, heading, overlay, inspectorKeys, showHeading } = useInspector(showInspector, () =>
  closeDetail(),
)
function go(id: string) {
  if (id !== active.value) notice.value = ''
  if (pinned && id !== pinned.view) clearPin()
  active.value = id
  stage.value = ''
  showHeading()
}
function closeDetail(forget = true) {
  if (forget) clearPin()
  detailGen++
  selection.value = ''
  detail.value = null
  activity.value = null
  revisions.value = []
  selectedRevision.value = undefined
}
function returnToReader() {
  closeDetail()
  go('settings')
  void focusSetup('tracker')
}
function closeTicketDialog() {
  confirmPublication.value = false
  publishIssue.value = false
  showTicket.value = false
  preview.value = null
}
function configurePolicy() {
  active.value = 'settings'
  editConfig()
}
function ticketDialog() {
  showTicket.value = true
  preview.value = null
  publishIssue.value = false
}
async function prepareTicket() {
  if (!canPreview.value || publication.value !== publishIssue.value) return
  confirmPublication.value = false
  await act(async () => {
    const d: Draft = {
      title: draft.title.trim(),
      context: draft.context.trim(),
      requirements: split(draft.requirements),
      criteria: split(draft.criteria),
    }
    preview.value = await client.post<Obj>(base.value + '/tickets/preview', {
      expected_version: snapshot.value!.version,
      draft: d,
      publish_issue: publishIssue.value,
    })
    const saved = preview.value
    if (saved && saved.policy_digest === onboarding.value.plan?.digest) {
      onboarding.value = {
        ...onboarding.value,
        draft: saved.draft,
        preview: saved.digest,
        expires: saved.expires,
        next: saved.next,
      }
    }
  })
}
async function confirmTicket() {
  if (
    !preview.value ||
    !canPreview.value ||
    preview.value.policy_digest !== onboarding.value.plan.digest ||
    preview.value.expires * 1000 <= Date.now() ||
    publication.value !== preview.value.publish_issue ||
    (preview.value.publish_issue && !confirmPublication.value)
  )
    return
  await act(async () => {
    const r = await client.post<Obj>(base.value + '/tickets/confirm', {
      digest: preview.value!.digest,
      publish_issue: !!preview.value!.publish_issue,
    })
    showTicket.value = false
    preview.value = null
    draft.title = ''
    draft.context = ''
    draft.requirements = ''
    draft.criteria = ''
    await getOnboarding()
    await refreshSnapshot(false)
    await loadDetail(r.ticket)
    active.value = 'board'
    notice.value = tr(
      'Ticket confirmed. Execution remains subject to operator authorization.',
      'Ticket confirmado. La ejecución requiere autorización del operador.',
    )
  })
}
async function recordReview() {
  const scope = base.value
  closeDetail()
  await refreshSnapshot(false)
  if (scope !== base.value) return
  active.value = 'approvals'
  notice.value = tr(
    'Request recorded. The workflow is unchanged until review.',
    'Solicitud registrada. El flujo se mantiene hasta la revisión.',
  )
}
function allowedDecision(r: Inbox, decision: string) {
  return (
    r.status === 'pending' &&
    (decision !== 'approve' ||
      !hasPackage(r) ||
      (reviewedManifest.value !== '' &&
        reviewedManifest.value === reviewTarget(r, base.value, lang.value)?.digest)) &&
    decisionOptions.value.includes(decision) &&
    snapshotFresh.value &&
    r.expires * 1000 > Date.now()
  )
}
let inboxRead = 0
const readingReview = ref(false)
let expiresAt = 0
function showPage(page: ReviewIndex) {
  inbox.value = page
  expiresAt = page.next_expiry ? performance.now() + Math.max(1, page.next_expiry - page.as_of) * 1000 : 0
}
async function reviewRead(fn: (scope: string, page: ReviewIndex, live: () => boolean) => Promise<void>) {
  if (!snapshotFresh.value || !inbox.value || readingReview.value) return
  const token = ++inboxRead,
    scope = base.value,
    page = inbox.value
  const live = () => token === inboxRead && scope === base.value && page === inbox.value
  readingReview.value = true
  try {
    await fn(scope, page, live)
  } catch (e) {
    if (!live()) return
    if (e instanceof ApiError && [403, 404, 409, 410, 412].includes(e.status)) {
      streamState.value = 'stale'
      await refreshSnapshot(true)
    }
    if (token === inboxRead) fail(e)
  } finally {
    if (token === inboxRead) readingReview.value = false
  }
}
async function changePage(offset: number) {
  await reviewRead(async (scope, page, live) => {
    const next = await readIndex(client, scope, page.cursor, offset, page)
    if (live()) showPage(next)
  })
}
let reviewOpener: HTMLElement | null = null
async function chooseReview(r: ReviewRef) {
  if (reviewSelected.value) return
  const opener = document.activeElement
  await reviewRead(async (scope, page, live) => {
    const item = await readReview(client, scope, page.cursor, r)
    if (!live() || !snapshotFresh.value) return
    reviewedManifest.value = ''
    reviewReason.value = ''
    reviewAnswer.value = ''
    reviewOpener = opener instanceof HTMLElement ? opener : null
    decisionOptions.value = item.allowed_decisions
    reviewSelected.value = item
  })
}
async function decide(decision: string) {
  const r = reviewSelected.value
  if (!r || !allowedDecision(r, decision)) return
  await act(async () => {
    const body: Obj = {
      revision: r.revision,
      subject: r.subject,
      decision,
      reason: reviewReason.value.trim(),
      answer: decision === 'answer' ? reviewAnswer.value.trim() : '',
    }
    if (decision === 'approve' && hasPackage(r)) body.manifest_digest = reviewedManifest.value
    const scope = base.value,
      actor = session.value?.user.id,
      operation = gen
    try {
      await client.post(`${scope}/inbox/${enc(r.id)}/decision`, body)
    } catch (e) {
      if (
        scope === base.value &&
        e instanceof ApiError &&
        (e.status === 0 || [403, 404, 408, 409, 410, 412, 425, 429].includes(e.status) || e.status >= 500)
      ) {
        decisionOptions.value = []
        reviewSelected.value = null
        reviewedManifest.value = ''
        streamState.value = 'stale'
        await refreshSnapshot(true)
        if (
          e.status === 0 &&
          gen === operation &&
          actor &&
          actor === session.value?.user.id &&
          scope === base.value &&
          snapshot.value
        ) {
          const cursor = snapshot.value.cursor
          try {
            const record = await readReview(client, scope, cursor, r)
            if (
              gen === operation &&
              actor === session.value?.user.id &&
              scope === base.value &&
              cursor === snapshot.value?.cursor &&
              recordedDecision(r, actor, body, record)
            ) {
              client.acknowledgeObservation(e)
              notice.value = tr(
                'Decision confirmed from the server record. No retry was sent.',
                'Decisión confirmada con el registro del servidor. No se reenvió la solicitud.',
              )
              return
            }
          } catch (checkError) {
            if (checkError instanceof ApiError && checkError.status === 401) throw checkError
          }
        }
      }
      throw e
    }
    if (scope !== base.value || gen !== operation) return
    reviewSelected.value = null
    await refreshSnapshot(false)
    notice.value = tr(
      'Decision recorded. It does not authorize execution by itself.',
      'Decisión registrada. No autoriza la ejecución por sí sola.',
    )
  })
}
function openReview(url: any) {
  if (safeReview(url, base.value)) window.open(url, '_blank', 'noopener,noreferrer')
}
function reviewLink(part: string) {
  const r = detail.value?.review
  if (!r) return ''
  const url = lang.value === 'es' ? r.reader_es : r.reader
  return safeReview(url, base.value) ? url + '#' + part : ''
}
function changeTheme() {
  theme.value = theme.value === 'dark' ? 'light' : 'dark'
}
watch(showTicket, async (open) => {
  if (open) {
    await nextTick()
    ticketModal.value?.showModal()
  }
})
watch(reviewSelected, async (open) => {
  if (open) {
    await nextTick()
    if (reviewModal.value && !reviewModal.value.open) reviewModal.value.showModal()
  } else {
    reviewModal.value?.close()
    const opener = reviewOpener
    reviewOpener = null
    await nextTick()
    if (opener?.isConnected && !reviewSelected.value) opener.focus()
  }
})
watch([theme, lang], () => {
  if (import.meta.client) {
    document.documentElement.dataset.theme = theme.value
    document.documentElement.lang = lang.value
    try {
      localStorage.setItem('minka.preferences', JSON.stringify({ theme: theme.value, lang: lang.value }))
    } catch {
      // The current language and contrast must work with storage disabled.
    }
  }
})
onMounted(() => {
  if (localDesk) return
  try {
    const p = JSON.parse(localStorage.getItem('minka.preferences') || '{}')
    if (['light', 'dark'].includes(p.theme)) theme.value = p.theme
    if (['en', 'es'].includes(p.lang)) lang.value = p.lang
  } catch {}
  document.documentElement.dataset.theme = theme.value
  document.documentElement.lang = lang.value
  window.addEventListener('hashchange', openRevision)
  const retryIdentity = location.hash === '#identity-retry'
  if (retryIdentity) history.replaceState(history.state, '', location.pathname)
  void bootstrap().then(() => {
    if (retryIdentity && !entryIssue.value && !error.value) {
      error.value = tr(
        'Identity was not confirmed. Start again with your linked account or contact the operator.',
        'No se confirmó la identidad. Vuelve a intentarlo con una cuenta vinculada o contacta al operador.',
      )
    }
  })
  sessionTimer = setInterval(() => {
    if (
      expiresAt &&
      performance.now() >= expiresAt &&
      snapshotFresh.value &&
      !pending.value &&
      session.value &&
      Date.now() / 1000 < session.value.expires
    ) {
      expiresAt = 0
      void refreshSnapshot(false)
    }
    if (reviewSelected.value?.status === 'pending' && reviewSelected.value.expires * 1000 <= Date.now()) {
      decisionOptions.value = []
      reviewSelected.value.status = 'expired'
    }
    if (session.value && Date.now() / 1000 >= session.value.expires) {
      expired()
      error.value = tr('Session expired.', 'Sesión caducada.')
    }
  }, 10000)
})
onBeforeUnmount(() => {
  if (localDesk) return
  window.removeEventListener('hashchange', openRevision)
  resetScope()
  clearInterval(sessionTimer)
})
</script>

<template>
  <LocalDesk v-if="localDesk" />
  <div v-else class="app-shell">
    <div v-if="!initialized" class="login-shell">
      <div class="login-panel" role="status" aria-busy="true">
        <img class="brand-large" :src="'/favicon.svg'" alt="" />
        <h1>Minka</h1>
        <p>{{ tr('Connecting to the control plane…', 'Conectando con el plano de control…') }}</p>
      </div>
    </div>
    <div v-else-if="!session" class="login-shell entry-shell">
      <header class="entry-bar">
        <div class="login-brand">
          <img class="brand-large" :src="'/favicon.svg'" alt="" />
          <div>
            <strong>Minka</strong><small>{{ tr('AI software factory', 'Fábrica de software con IA') }}</small>
          </div>
        </div>
        <div class="session-tools">
          <Button
            size="sm"
            :aria-label="tr('ES · Switch to Spanish', 'EN · Cambiar a inglés')"
            @click="lang = lang === 'en' ? 'es' : 'en'"
            >{{ lang === 'en' ? 'ES' : 'EN' }}</Button
          >
          <Button size="sm" :aria-label="tr('Change theme', 'Cambiar tema')" @click="changeTheme"
            ><Sun v-if="theme === 'dark'" :size="16" /><Moon v-else :size="16"
          /></Button>
        </div>
      </header>
      <main class="entry-body" :class="{ 'reader-entry': privateReader }">
        <EntryPilot v-if="!privateReader" :lang="lang" :theme="theme" />
        <section class="login-panel" aria-labelledby="login-title">
          <div class="entry-console-label">
            <LockKeyhole :size="15" aria-hidden="true" />{{ tr('Private console', 'Consola privada') }}
          </div>
          <h2 id="login-title">{{ privateReader ? tr('GitHub issue reader', 'Lector de incidencias de GitHub') : tr('Welcome back', 'Bienvenido') }}</h2>
          <p v-if="privateReader" class="login-note" data-testid="reader-entry">
            {{ tr('Sign in with the local Minka TEST account. This window can import one issue. GitHub sign-in and publishing are off.',
               'Entra con la cuenta local de Minka TEST. Esta ventana permite importar una incidencia. El acceso con GitHub y la publicación están desactivados.') }}
          </p>
          <div v-if="entryIssue === 'connection'" class="entry-issue">
            <p role="alert">{{ issueText }}</p>
            <Button @click="bootstrap">{{ tr('Retry connection', 'Reintentar conexión') }}</Button>
          </div>
          <template v-else>
            <p class="muted">
              {{
                tr(
                  'Use the account created for this Minka installation. Keep provider passwords and tokens out of this form.',
                  'Usa la cuenta creada para esta instalación de Minka. Evita introducir claves de otros servicios o tokens.',
                )
              }}
            </p>
            <form
              class="stack"
              method="post"
              :aria-busy="pending"
              @submit.prevent="login"
              @input="entryIssue = ''"
            >
              <label
                >{{ tr('Username', 'Usuario')
                }}<input
                  name="username"
                  autocapitalize="none"
                  spellcheck="false"
                  required
                  autocomplete="username" /></label
              ><label
                >{{ tr('Local Minka password', 'Contraseña local de Minka')
                }}<input
                  name="password"
                  required
                  type="password"
                  autocomplete="current-password"
                  :aria-describedby="issueText ? 'entry-message' : undefined" /></label
              ><Button variant="primary" type="submit" :disabled="pending">
                {{ pending ? tr('Signing in…', 'Accediendo…') : tr('Sign in', 'Iniciar sesión')
                }}<ArrowRight :size="16" />
              </Button>
              <div v-if="issueText" id="entry-message" class="alert danger" role="alert">{{ issueText }}</div>
            </form>
            <div
              v-if="(caps.authentication || []).filter((p: string) => p !== 'password').length"
              class="oauth"
            >
              <span class="muted">{{
                tr('Or use an approved identity', 'O usa una identidad aprobada')
              }}</span
              ><Button
                v-for="p in caps.authentication.filter((p: string) => p !== 'password')"
                :key="p"
                :disabled="pending"
                @click="oauth(p)"
                >{{ p }}</Button
              >
            </div>
            <div v-if="error" class="alert danger" role="alert">{{ error }}</div>
            <p class="login-note">
              {{
                tr(
                  'Ask the operator for an account. Connecting a tracker requires separate permission.',
                  'Solicita una cuenta al operador. Conectar un gestor de tickets requiere un permiso adicional.',
                )
              }}
            </p>
          </template>
        </section>
      </main>
    </div>
    <template v-else>
      <aside class="sidebar" :inert="overlay">
        <button type="button" class="skip-nav" @click="showHeading">
          {{ tr('Skip to content', 'Saltar al contenido') }}
        </button>
        <div class="brand">
          <img :src="'/favicon.svg'" alt="" />
          <div>
            <strong>Minka</strong><small>{{ tr('Software Factory', 'Fábrica de software') }}</small>
          </div>
        </div>
        <div class="nav-label">{{ tr('CONTROL PLANE', 'PLANO DE CONTROL') }}</div>
        <nav :aria-label="tr('Main navigation', 'Navegación principal')">
          <button
            v-for="n in nav"
            :key="n.id"
            :class="{ active: active === n.id }"
            :title="n.label"
            :aria-label="n.id === 'approvals' && pendingCount ? n.label + ' · ' + badgeCount : n.label"
            :aria-current="active === n.id ? 'page' : undefined"
            @click="go(n.id)"
          >
            <component :is="n.icon" :size="18" /><span>{{ n.label }}</span
            ><span v-if="n.id === 'approvals' && pendingCount" class="nav-count" aria-hidden="true">{{
              ' ' + badgeCount
            }}</span>
          </button>
        </nav>
        <div class="sidebar-footer">
          <div class="identity">
            <div class="avatar">{{ session.user.name.slice(0, 2).toUpperCase() }}</div>
            <div>
              <strong>{{ session.user.name }}</strong
              ><small>{{ snapshot?.role ? wording(snapshot.role) : tr('Member', 'Miembro') }}</small>
            </div>
          </div>
          <Button
            variant="ghost"
            size="sm"
            :title="tr('Sign out', 'Salir')"
            :aria-label="tr('Sign out', 'Salir')"
            :disabled="pending"
            @click="logout"
            ><LogOut :size="17" /><span>{{ tr('Sign out', 'Salir') }}</span></Button
          >
        </div>
      </aside>
      <div class="workspace-shell" :inert="overlay">
        <header class="topbar">
          <div class="selectors">
            <label class="sr-only" for="workspace">{{ tr('Workspace', 'Espacio') }}</label
            ><select
              id="workspace"
              :value="workspace"
              :disabled="pending"
              @change="selectWorkspace(($event.target as HTMLSelectElement).value)"
            >
              <option value="" disabled>{{ tr('Choose workspace', 'Elegir espacio') }}</option>
              <option v-for="w in workspaceList" :key="w.id" :value="w.id">{{ w.name }}</option></select
            ><ChevronRight :size="16" /><label class="sr-only" for="project">{{
              tr('Project', 'Proyecto')
            }}</label
            ><select
              id="project"
              :value="project"
              :disabled="!workspace || pending"
              @change="selectProject(($event.target as HTMLSelectElement).value)"
            >
              <option value="" disabled>{{ tr('Choose project', 'Elegir proyecto') }}</option>
              <option v-for="p in projectList" :key="p.id" :value="p.id">{{ p.name }}</option>
            </select>
          </div>
          <div
            class="top-controls"
            :aria-busy="busyRead"
            :data-sequence="snapshotFresh ? snapshot?.sequence : undefined"
          >
            <span class="stream-indicator"
              ><span>{{ tr('Updates', 'Eventos') }}</span>
              <Badge
                :tone="tone(streamState)"
                :data-connection="streamState"
                role="status"
                :aria-label="tr('Project updates', 'Actualizaciones del proyecto')"
                ><span class="status-dot" />{{ wording(streamState) }}</Badge
              > </span
            ><Button
              variant="ghost"
              size="sm"
              :disabled="!project || busyRead"
              :aria-label="tr('Refresh', 'Actualizar')"
              @click="refreshSnapshot(true)"
              ><RefreshCw :size="17" /></Button
            ><Button variant="ghost" size="sm" @click="lang = lang === 'en' ? 'es' : 'en'">{{
              lang === 'en' ? 'ES' : 'EN'
            }}</Button
            ><Button
              variant="ghost"
              size="sm"
              :aria-label="tr('Change theme', 'Cambiar tema')"
              @click="changeTheme"
              ><Sun v-if="theme === 'dark'" :size="17" /><Moon v-else :size="17"
            /></Button>
          </div>
        </header>
        <main class="main">
          <div v-if="reconcileID !== null" class="alert warning" role="alert">
            <span
              >{{
                tr(
                  'The command was recorded. Reconciliation is pending. Check the ticket or connection before retrying.',
                  'El comando quedó registrado. La conciliación está pendiente. Comprueba el ticket o la conexión antes de reintentar.',
                )
              }}
              <small v-if="reconcileID">{{ reconcileID }}</small></span
            >
            <Button
              size="sm"
              variant="ghost"
              @click="reconcileID = null"
              :aria-label="tr('Dismiss notice', 'Cerrar aviso')"
              ><X :size="16"
            /></Button>
          </div>
          <div v-if="error" class="alert danger" role="alert">
            <CircleAlert :size="18" /><span>{{ error }}</span
            ><Button size="sm" variant="ghost" @click="error = ''" :aria-label="tr('Dismiss', 'Descartar')"
              ><X :size="16"
            /></Button>
          </div>
          <div v-if="notice" class="alert success" role="status">
            <Check :size="18" /><span>{{ notice }}</span
            ><Button variant="ghost" size="sm" @click="notice = ''" :aria-label="tr('Dismiss', 'Descartar')"
              ><X :size="16"
            /></Button>
          </div>
          <div class="heading">
            <div>
              <div class="eyebrow">
                <span class="status-dot" />{{
                  chosenProject?.name || tr('Private workspace', 'Espacio privado')
                }}
              </div>
              <h1 ref="heading" tabindex="-1">{{ nav.find((n) => n.id === active)?.label }}</h1>
              <p>{{ viewHint(active, lang) }}</p>
            </div>
            <Button
              v-if="!privateReader && (active === 'overview' || active === 'board')"
              variant="primary"
              :disabled="!canPreview || pending"
              @click="ticketDialog"
              ><Plus :size="18" />{{ tr('New ticket', 'Nuevo ticket') }}</Button
            >
          </div>
          <div v-if="privateReader" class="alert reader-mode" data-testid="reader-bounds">
            <LockKeyhole :size="17" aria-hidden="true" />
            <span>{{ tr('GitHub TEST · One issue, read only. Import makes a local ticket. Workers and release are disabled.',
              'GitHub TEST · Una incidencia, solo lectura. La importación crea un ticket local. Ejecución y despliegue desactivados.') }}</span>
            <Button v-if="active !== 'settings'" size="sm" @click="active = 'settings'">{{ tr('Go to reader', 'Ir al lector') }}</Button>
          </div>
          <div v-if="project && (!snapshot || streamState !== 'live')" class="alert warning">
            <Activity :size="17" /><span
              >{{
                tr(
                  'Waiting for a reconciled server snapshot. Changes are disabled until the connection is current.',
                  'Esperando una instantánea reconciliada. Los cambios están deshabilitados hasta actualizar la conexión.',
                )
              }}
              <small>{{ lastSync ? new Date(lastSync).toLocaleTimeString() : '' }}</small></span
            >
          </div>
          <div v-if="project && snapshot?.next_after" class="alert warning" role="status">
            {{
              tr(
                'Partial view. Counts, filters and stages include only the first 10,000 loaded tickets.',
                'Vista parcial. Los recuentos, filtros y etapas incluyen solo los primeros 10.000 tickets cargados.',
              )
            }}
          </div>
          <div v-if="!project && active !== 'settings'" class="card empty">
            <Layers3 :size="28" />
            <h2>{{ tr('Select or create a project', 'Selecciona o crea un proyecto') }}</h2>
            <p>
              {{
                tr(
                  'Projects isolate tickets, scopes, workflow policy and evidence.',
                  'Los proyectos aíslan tickets, ámbitos, políticas y evidencia.',
                )
              }}
            </p>
            <Button variant="primary" @click="go('settings')">{{
              tr('Open settings', 'Abrir configuración')
            }}</Button>
          </div>
          <template v-if="active === 'settings'">
            <SetupJourney
              v-if="!privateReader || !hasPlan"
              :state="onboarding"
              :lang="lang"
              :busy="pending"
              :fresh="snapshotFresh"
              :can-create="['owner', 'admin'].includes(chosenWorkspace?.role || '')"
              :has-projects="!!projectList.length"
              :can-preview="!!canPreview"
              @follow="followSetup"
            />
            <div v-if="!privateReader || !workspace || !project" class="settings-grid">
              <Card
                ><div class="section-title">
                  <h2>{{ tr('Workspace', 'Espacio de trabajo') }}</h2>
                  <Badge>{{
                    chosenWorkspace?.role
                      ? wording(chosenWorkspace.role)
                      : tr('Not selected', 'No seleccionado')
                  }}</Badge>
                </div>
                <p class="muted">
                  {{
                    tr(
                      'Choose an existing workspace or create a private workspace.',
                      'Elige o crea un espacio privado.',
                    )
                  }}
                </p>
                <form v-if="!privateReader" class="inline-form" @submit.prevent="createWorkspace">
                  <label class="sr-only" for="new-workspace">{{
                    tr('Workspace name', 'Nombre del espacio')
                  }}</label
                  ><input
                    id="new-workspace"
                    v-model="newWorkspace"
                    required
                    :placeholder="tr('Workspace name', 'Nombre del espacio')"
                  /><Button type="submit" variant="primary" :disabled="pending"
                    ><Plus :size="16" />{{ tr('Create', 'Crear') }}</Button
                  >
                </form>
                <ul class="flat-list">
                  <li v-for="w in workspaceList" :key="w.id">
                    <button class="list-button" @click="selectWorkspace(w.id)">
                      {{ w.name }} <Badge>{{ wording(w.role) }}</Badge>
                    </button>
                  </li>
                </ul></Card
              ><Card
                ><div class="section-title">
                  <h2>{{ tr('Project', 'Proyecto') }}</h2>
                  <Badge>{{
                    chosenProject?.role ? wording(chosenProject.role) : tr('Not selected', 'No seleccionado')
                  }}</Badge>
                </div>
                <p class="muted">
                  {{
                    tr(
                      'Projects require an owner or admin to configure delivery policy.',
                      'Se requiere un propietario o administrador para configurar la política.',
                    )
                  }}
                </p>
                <form
                  v-if="!privateReader && workspace && ['owner', 'admin'].includes(chosenWorkspace?.role || '')"
                  class="inline-form"
                  @submit.prevent="createProject"
                >
                  <label class="sr-only" for="new-project">{{
                    tr('Project name', 'Nombre de proyecto')
                  }}</label
                  ><input
                    id="new-project"
                    v-model="newProject"
                    required
                    :placeholder="tr('Project name', 'Nombre de proyecto')"
                  /><Button type="submit" variant="primary" :disabled="pending"
                    ><Plus :size="16" />{{ tr('Create', 'Crear') }}</Button
                  >
                </form>
                <ul class="flat-list">
                  <li v-for="p in projectList" :key="p.id">
                    <button class="list-button" @click="selectProject(p.id)">
                      {{ p.name }} <Badge>{{ wording(p.role) }}</Badge>
                    </button>
                  </li>
                </ul></Card
              >
            </div>
            <WorkspaceMembers
              v-if="!privateReader && chosenWorkspace?.role === 'owner'"
              :key="workspace"
              :workspace="chosenWorkspace"
              :projects="projectList"
              :lang="lang"
              :busy="pending"
              :client="client"
              @fail="fail"
              @changed="act(getWorkspaces)"
            />
            <Card v-if="project"
              ><div class="section-title">
                <h2>{{ tr('Pinned project policy', 'Política del proyecto') }}</h2>
                <Button v-if="canAdmin && !editPolicy" :disabled="!snapshotFresh" @click="editConfig">{{
                  tr('Edit policy', 'Editar política')
                }}</Button>
              </div>
              <div v-if="!hasPlan && !editPolicy" class="empty">
                <p>
                  {{
                    tr(
                      'No policy pinned. Configure repository, budget and allowed checks first.',
                      'No hay política fijada. Configura repositorio, presupuesto y verificaciones.',
                    )
                  }}
                </p>
                <Button v-if="canAdmin" variant="primary" @click="editConfig">{{
                  tr('Configure project', 'Configurar proyecto')
                }}</Button>
              </div>
              <div v-else-if="!editPolicy && !privateReader" class="property-grid">
                <div v-for="(v, k) in onboarding.plan.config" :key="k">
                  <small>{{ k }}</small
                  ><strong>{{ Array.isArray(v) ? v.join(', ') : val(v) }}</strong>
                </div>
              </div>
              <p v-else-if="!editPolicy" class="muted break">{{ onboarding.plan.config.repository }} · {{ onboarding.plan.config.branch }} · <code>{{ onboarding.plan.config.base_sha }}</code></p>
              <form v-else class="stack" @submit.prevent="saveConfig">
                <BindingSelect
                  :key="base"
                  :current="config"
                  :private-reader="privateReader"
                  :base="base"
                  :client="client"
                  :lang="lang"
                  :busy="pending"
                  :workspace="workspace"
                  :project="project"
                  @availability="bindingReady = $event"
                  @select="changeBinding"
                  @fail="fail"
                />
                <div class="form-grid">
                  <label
                    >{{ tr('Repository owner/name', 'Repositorio owner/name')
                    }}<input v-model="config.repository" required placeholder="org/project" /></label
                  ><label>{{ tr('Branch', 'Rama') }}<input v-model="config.branch" required /></label
                  ><label
                    >{{ tr('Exact base SHA', 'SHA base exacto')
                    }}<input v-model="config.base_sha" required minlength="40" maxlength="40" /></label
                  >
                </div>
                <component :is="privateReader ? 'details' : 'div'" class="stack">
                  <summary v-if="privateReader">{{ tr('Inactive workflow limits · no worker access', 'Límites inactivos del flujo · sin acceso al worker') }}</summary>
                  <div class="form-grid">
                  <label
                    >{{ tr('Model alias', 'Alias del modelo')
                    }}<input v-model="config.model" :readonly="privateReader" required /></label
                  ><label
                    >{{ tr('Deployment target', 'Destino de despliegue')
                    }}<select v-model="config.target" :disabled="privateReader">
                      <option v-for="t in ['local', 'vercel', 'lambda', 'ecs-fargate']" :key="t">
                        {{ t }}
                      </option>
                    </select></label
                  ><label>{{ tr('Build', 'Compilación') }}<input v-model="config.build" :readonly="privateReader" required /></label
                  ><label
                    >{{ tr('Max turns', 'Turnos máximos')
                    }}<input
                      type="number"
                      v-model.number="config.max_turns" :readonly="privateReader"
                      min="1"
                      max="6"
                      required /></label
                  ><label
                    >{{ tr('Max tokens', 'Tokens máximos')
                    }}<input
                      type="number"
                      v-model.number="config.max_tokens" :readonly="privateReader"
                      min="1"
                      max="18000"
                      required /></label
                  ><label
                    >{{ tr('Max wall seconds', 'Segundos máximos')
                    }}<input type="number" v-model.number="config.max_seconds" :readonly="privateReader" min="1" max="1200" required
                  /></label>
                </div>
                <label
                  >{{ tr('Allowed checks (one per line)', 'Verificaciones permitidas (una por línea)')
                  }}<textarea v-model="configureChecks" :readonly="privateReader" required rows="3" /></label
                ><label
                  >{{ tr('Allowed files (one per line)', 'Archivos permitidos (uno por línea)')
                  }}<textarea v-model="configureFiles" :readonly="privateReader" required rows="3" />
                </label>
                </component>
                <div v-if="privateReader" class="alert">
                  {{ tr('Local records only. This policy locks the repository, branch and commit. No code runs and no cloud spend is allowed.',
                    'Solo registros locales. La política fija el repositorio, la rama y el commit. No habilita ejecución de código ni gasto en nube.') }}
                </div>
                <div v-else class="alert warning">
                  {{
                    tr(
                      'Manual approvals. Maximum cloud spend: $0. No automatic production execution.',
                      'Aprobaciones manuales. Gasto cloud máximo: $0. Sin ejecución automática en producción.',
                    )
                  }}
                </div>
                <div class="actions">
                  <p v-if="snapshot && snapshot.version !== editVersion" role="alert">
                    {{
                      tr(
                        'The policy changed. Reopen it before editing.',
                        'La política cambió. Vuelve a abrirla antes de editar.',
                      )
                    }}
                  </p>
                  <Button type="submit" variant="primary" :disabled="pending || !readyToEdit">{{
                    editVersion > 0
                      ? tr('Simulate policy', 'Simular política')
                      : tr('Pin policy', 'Fijar política')
                  }}</Button
                  ><Button @click="editPolicy = false">{{ tr('Cancel', 'Cancelar') }}</Button>
                </div>
              </form></Card
            >
            <PolicyConfirmation
              v-if="editPolicy && editVersion > 0 && policyPreview && canAdmin"
              :key="policyPreview.preview_digest"
              :preview="policyPreview"
              :lang="lang"
              :ready="readyToEdit"
              :busy="pending"
              @confirm="confirmPolicy"
            />
            <TrackerSync
              id="setup-tracker"
              tabindex="-1"
              v-if="project && hasPlan && onboarding.connection"
              :key="base"
              :base="base"
              :link="onboarding.connection"
              :version="onboarding.version"
              :lang="lang"
              :client="client"
              :busy="pending"
              :fresh="snapshotFresh && onboarding.version === snapshot?.version"
              :writable="canSync"
              :private-reader="privateReader"
              @checked="importCheck = $event"
              @fail="fail"
              @refresh="refreshConnection"
              @open="inspectTicket"
            />
            <EvidenceTarget
              v-if="!privateReader && hasPlan && !editPolicy && snapshot && onboarding.evidence_target"
              :key="onboarding.evidence_target.digest"
              :lang="lang"
              :state="onboarding"
              :actor="session.user.id"
              :snapshot="snapshot"
              :fresh="snapshotFresh"
            />
            <IdentityLinks v-if="!privateReader"
              :client="client"
              :lang="lang"
              :providers="signInMethods"
              :busy="pending"
              :session-version="session.expires"
              @fail="fail"
              @reload="act(loadMethods)"
            />
            <Card
              ><div class="section-title">
                <h2>{{ tr('Your session', 'Tu sesión') }}</h2>
                <Button :disabled="pending" @click="renew">{{
                  tr('Renew session', 'Renovar sesión')
                }}</Button>
              </div>
              <p>{{ tr('Expires', 'Caduca') }}: {{ date(session.expires) }}</p>
              <p class="muted">
                {{
                  tr(
                    'Renewing the session cancels pending identity links and keeps the original session deadline.',
                    'La renovación cancela las vinculaciones pendientes y conserva el plazo original de la sesión.',
                  )
                }}
              </p></Card
            >
          </template>
          <template v-if="project && snapshot">
            <template v-if="active === 'overview'"
              ><div class="metric-grid">
                <Card
                  ><div class="metric-label">{{ tr('Tickets', 'Tickets') }}</div>
                  <strong class="metric">{{ tickets.length }}</strong
                  ><small>{{ tr('Persisted project tickets', 'Tickets persistidos') }}</small></Card
                ><Card
                  ><div class="metric-label">{{ tr('Pending approvals', 'Aprobaciones pendientes') }}</div>
                  <strong class="metric">{{ pendingCount }}</strong
                  ><small>{{ tr('Awaiting a decision', 'Esperan una decisión') }}</small></Card
                ><Card
                  ><div class="metric-label">{{ tr('Worker', 'Worker') }}</div>
                  <strong
                    class="metric word"
                    :class="snapshot.worker_authorized ? 'text-success' : 'text-warning'"
                    >{{
                      snapshot.worker_authorized ? tr('Authorized', 'Autorizado') : tr('Blocked', 'Bloqueado')
                    }}</strong
                  ><small>{{ tr('Execution permission', 'Permiso de ejecución') }}</small></Card
                ><Card
                  ><div class="metric-label">{{ tr('Policy revision', 'Revisión de política') }}</div>
                  <strong class="metric">{{ snapshot.version }}</strong
                  ><small>{{ tr('Current project version', 'Versión actual del proyecto') }}</small></Card
                >
              </div>
              <Card class="hero-card"
                ><div class="section-title">
                  <div>
                    <div class="eyebrow">{{ tr('DELIVERY LIFECYCLE', 'CICLO DE ENTREGA') }}</div>
                    <h2>{{ tr('From intent to evidence', 'De la intención a la evidencia') }}</h2>
                  </div>
                  <Button size="sm" @click="use3d = !use3d">{{
                    use3d ? tr('2D view', 'Vista 2D') : tr('3D view', 'Vista 3D')
                  }}</Button>
                </div>
                <InfinityGraph
                  :key="String(use3d)"
                  :stages="stages"
                  :labels="stageLabels"
                  :tickets="searched"
                  :selected="stage"
                  :enabled="use3d"
                  :lang="lang"
                  @inspect="selectTicket"
                  @choose="selectStage"
                />
                <p class="muted graph-caption">
                  {{
                    tr(
                      'Select a stage to filter tickets. Open a ticket by its title.',
                      'Elige una etapa para filtrar los tickets. Abre un ticket con su título.',
                    )
                  }}
                </p></Card
              ><PilotLink :lang="lang" :theme="theme" /><ProjectMetrics
                :key="base + '/summary'"
                :base="base"
                :client="client"
                :fresh="snapshotFresh"
                :snapshot="snapshot"
                :lang="lang"
                @open="inspectTicket"
                @fail="fail" /><Card
                ><div class="section-title">
                  <h2>{{ stage ? stageLabel(stage) : tr('Project tickets', 'Tickets del proyecto') }}</h2>
                  <Button v-if="stage" size="sm" @click="stage = ''">{{
                    tr('Clear filter', 'Quitar filtro')
                  }}</Button>
                </div>
                <div class="search">
                  <Search :size="17" /><input
                    v-model="query"
                    :placeholder="tr('Search tickets', 'Buscar tickets')"
                    :aria-label="tr('Search tickets', 'Buscar tickets')"
                  />
                </div>
                <div v-if="!filtered.length" class="empty">
                  <p>
                    {{ tr('No matching persisted tickets.', 'No hay tickets persistidos que coincidan.') }}
                  </p>
                </div>
                <TicketPages
                  v-else
                  :rows="filtered"
                  :lang="lang"
                  :label="tr('Project tickets', 'Tickets del proyecto')"
                  :filter="[stage, query].join('/')"
                  v-slot="{ rows }"
                >
                  <ul class="flat-list">
                    <li v-for="t in rows" :key="t.ticket">
                      <button class="ticket-row" @click="selectTicket(t)">
                        <div>
                          <strong>{{ t.title }}</strong
                          ><small class="mono">{{ t.ticket.slice(0, 12) }} · r{{ t.revision }}</small>
                        </div>
                        <Badge>{{ stageLabel(t.phase) }}</Badge
                        ><Badge :tone="tone(t.admission)">{{ wording(t.admission) }}</Badge
                        ><ChevronRight :size="17" />
                      </button>
                    </li></ul></TicketPages></Card
            ></template>
            <template v-if="active === 'board'"
              ><Card
                ><div class="section-title">
                  <h2>{{ tr('Seven-stage board', 'Tablero de siete fases') }}</h2>
                  <span class="muted">{{
                    tr('Server-owned stage transitions', 'Transiciones del servidor')
                  }}</span>
                </div>
                <div class="search">
                  <Search :size="17" /><input
                    v-model="query"
                    :placeholder="tr('Search tickets', 'Buscar tickets')"
                    :aria-label="tr('Search tickets', 'Buscar tickets')"
                  />
                </div>
                <StageBoard
                  :key="base"
                  :client="client"
                  :base="base"
                  :actor="session.user.id"
                  :lang="lang"
                  :fresh="snapshotFresh"
                  :tickets="searched"
                  :filter="query"
                  :stages="stages"
                  :labels="stageLabels"
                  :tone="tone"
                  @inspect="selectTicket"
                  @fail="fail"
                  @recorded="recordReview"
                /> </Card
            ></template>
            <template v-if="active === 'threads' || active === 'monitoring' || active === 'knowledge'"
              ><Card
                ><div class="section-title">
                  <h2>
                    {{
                      active === 'threads'
                        ? tr('Run threads', 'Hilos del run')
                        : active === 'monitoring'
                          ? tr('Evidence & usage', 'Evidencia y consumo')
                          : tr('Versioned knowledge', 'Conocimiento versionado')
                    }}
                  </h2>
                </div>
                <label
                  >{{ tr('Choose a ticket', 'Elige un ticket')
                  }}<select
                    :value="selection"
                    @change="loadDetail(($event.target as HTMLSelectElement).value)"
                  >
                    <option value="">{{ tr('Select a ticket…', 'Seleccionar ticket…') }}</option>
                    <option v-for="t in tickets" :key="t.ticket" :value="t.ticket">
                      {{ t.title }} · r{{ t.revision }}
                    </option>
                  </select></label
                >
                <p v-if="!detail" class="muted">
                  {{
                    tr(
                      'Select a persisted ticket to inspect its real history.',
                      'Selecciona un ticket persistido para inspeccionar su historial real.',
                    )
                  }}
                </p></Card
              ></template
            >
            <ProjectMetrics
              v-if="active === 'monitoring'"
              expanded
              :key="base + '/report'"
              :base="base"
              :client="client"
              :fresh="snapshotFresh"
              :snapshot="snapshot"
              :lang="lang"
              @open="inspectTicket"
              @fail="fail"
            />
            <ProjectTimeline
              v-if="active === 'monitoring'"
              :key="base"
              :base="base"
              :client="client"
              :fresh="snapshotFresh"
              :snapshot="snapshot"
              :lang="lang"
              :labels="stageLabels"
              @open="inspectTicket"
              @fail="fail"
            />
            <template v-if="active === 'guardrails'"
              ><Card
                ><div class="section-title">
                  <h2>{{ tr('Effective guardrails', 'Políticas efectivas') }}</h2>
                  <Badge tone="warning">{{ tr('Manual gates', 'Controles manuales') }}</Badge>
                </div>
                <p>
                  {{
                    tr(
                      'The Go control plane applies the pinned policy. A UI interaction cannot waive mandatory checks, change provider permissions or promote a release.',
                      'El plano de control Go aplica la política fijada. La UI no puede omitir verificaciones obligatorias, cambiar permisos ni promover un release.',
                    )
                  }}
                </p>
                <div v-if="hasPlan" class="property-grid">
                  <div v-for="(v, k) in onboarding.plan.config" :key="k">
                    <small>{{ k }}</small
                    ><strong>{{ Array.isArray(v) ? v.join(', ') : val(v) }}</strong>
                  </div>
                  <div>
                    <small>{{ tr('Policy digest', 'Digest de política') }}</small
                    ><strong class="mono break">{{ onboarding.plan.digest }}</strong>
                  </div>
                </div>
                <Button v-if="canAdmin" @click="configurePolicy">{{
                  tr('Review policy in settings', 'Revisar política en configuración')
                }}</Button></Card
              ><PolicyCenter
                v-if="canAdmin && policyData && session"
                :key="base"
                :base="base"
                :actor="session.user.id"
                :data="policyData"
                :client="client"
                :lang="lang"
                :fresh="snapshotFresh && !pending"
                @use="usePolicy"
                @fail="fail"
                @changed="policyChanged"
                history
            /></template>
            <template v-if="active === 'approvals'"
              ><PolicyCenter
                v-if="canAdmin && policyData && session"
                :key="base"
                :base="base"
                :actor="session.user.id"
                :data="policyData"
                :client="client"
                :lang="lang"
                :fresh="snapshotFresh && !pending"
                @use="usePolicy"
                @fail="fail"
                @changed="policyChanged" /><Card
                ><div class="section-title">
                  <h2>{{ tr('Decision inbox', 'Bandeja de decisiones') }}</h2>
                  <Badge>{{ pendingCount }} {{ tr('pending', 'pendientes') }}</Badge>
                </div>
                <div v-if="!inbox?.total && !policyData?.reviews.length" class="empty">
                  {{ tr('No recorded requests.', 'No hay solicitudes registradas.') }}
                </div>
                <DecisionList
                  v-if="inbox"
                  :page="inbox"
                  :titles="reviewTitles"
                  :busy="readingReview"
                  :lang="lang"
                  :fresh="snapshotFresh"
                  @open="chooseReview"
                  @page="changePage"
                /> </Card
            ></template>
          </template>
          <template v-if="detail && ['threads', 'monitoring', 'knowledge'].includes(active)">
            <TicketThread
              v-if="active === 'threads' && snapshot && currentTicket"
              :key="base + currentTicket.revision_digest"
              :snapshot="snapshot"
              :base="base"
              :client="client"
              :lang="lang"
              :detail="detail"
              :revisions="revisions"
              :activity="activity"
              :actor="session.user.id"
              :fresh="snapshotFresh"
              :writable="canEdit && detail.plan.digest === onboarding.plan?.digest"
              @revision="loadDetail"
              @recorded="recordReview"
              @review="chooseReview"
              @fail="fail"
            />
            <Card v-if="active === 'monitoring'"
              ><div class="section-title">
                <h2>{{ tr('Ticket-wide measured usage', 'Consumo medido del ticket') }}</h2>
                <Badge>{{ wording(usage.scope || usage.source) }}</Badge>
              </div>
              <div class="metric-grid compact">
                <Card
                  ><small>{{ tr('Observed tokens', 'Tokens observados') }}</small
                  ><strong class="metric">{{ usage.tokens ?? tr('Not measured', 'Sin medir') }}</strong></Card
                ><Card
                  ><small>{{ tr('Settled USD', 'USD liquidados') }}</small
                  ><strong class="metric word">{{ usd(usage.settled_usd) }}</strong></Card
                ><Card
                  ><small>{{ tr('Reserved cost (micros)', 'Costo reservado (micros)') }}</small
                  ><strong class="metric word">{{ val(usage.reserved_usd_micros) }}</strong></Card
                ><Card
                  ><small>{{ tr('Attempts', 'Intentos') }}</small
                  ><strong class="metric">{{ val(usage.attempts) }}</strong></Card
                >
              </div>
              <p class="muted">
                {{ tr('Source', 'Fuente') }}: {{ val(usage.source) }}.
                {{
                  tr(
                    'Provider checkpoints may be cumulative; the UI never sums them.',
                    'Los checkpoints pueden ser acumulados; la UI nunca los suma.',
                  )
                }}
              </p>
              <div class="property-grid">
                <div v-for="(v, k) in activity?.state_seconds || detail?.state_seconds || {}" :key="k">
                  <small>{{ wording(k) }} (s)</small><strong>{{ val(v) }}</strong>
                </div>
              </div></Card
            >
            <Card v-if="active === 'monitoring' || active === 'threads'"
              ><div class="section-title">
                <h2>{{ tr('Run event ledger', 'Registro de eventos del run') }}</h2>
                <label class="checkbox"
                  ><input type="checkbox" v-model="allLogs" />{{
                    tr('All events', 'Todos los eventos')
                  }}</label
                >
              </div>
              <div v-if="!shownEvents.length" class="empty">
                {{
                  allLogs
                    ? tr('No events recorded.', 'Sin eventos registrados.')
                    : tr(
                        'No errors or blockers in the filtered ledger.',
                        'Sin errores ni bloqueos en el registro filtrado.',
                      )
                }}
              </div>
              <div v-else class="table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th>#</th>
                      <th>{{ tr('Action', 'Acción') }}</th>
                      <th>{{ tr('Phase', 'Fase') }}</th>
                      <th>{{ tr('State', 'Estado') }}</th>
                      <th>{{ tr('Occurred', 'Fecha') }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr v-for="e in shownEvents" :key="e.sequence">
                      <td>{{ e.sequence }}</td>
                      <td>{{ wording(e.action) }}</td>
                      <td>{{ val(e.phase) }}</td>
                      <td>
                        <Badge :tone="tone(e.state)">{{ wording(e.state) }}</Badge>
                      </td>
                      <td>{{ date(e.occurred) }}</td>
                    </tr>
                  </tbody>
                </table>
              </div></Card
            >
            <Card v-if="active === 'knowledge'"
              ><div class="section-title">
                <h2>{{ tr('Review package', 'Paquete de revisión') }}</h2>
                <Badge :tone="detail.review ? 'success' : 'neutral'">{{
                  detail.review ? tr('Recorded design', 'Diseño registrado') : tr('Pending', 'Pendiente')
                }}</Badge>
              </div>
              <div v-if="detail.review" class="knowledge-grid">
                <a
                  v-for="item in [
                    { p: 'functional', l: tr('Functional brief', 'Resumen funcional') },
                    { p: 'architecture', l: tr('Architecture', 'Arquitectura') },
                    { p: 'data-model', l: tr('Data model', 'Modelo de datos') },
                    { p: 'technical', l: tr('Technical specification', 'Spec técnico') },
                  ]"
                  :key="item.p"
                  :href="reviewLink(item.p)"
                  target="_blank"
                  rel="noopener noreferrer"
                  ><BookOpen :size="22" /><strong>{{ item.l }}</strong
                  ><ExternalLink :size="15"
                /></a>
                <p class="muted">
                  {{
                    detail.policy_superseded
                      ? tr(
                          'This ticket keeps an earlier policy and is read only.',
                          'Este ticket conserva una política anterior y está en modo de solo lectura.',
                        )
                      : detail.read_only
                        ? tr(
                            'Imported evidence. Check the recorded approvals.',
                            'Evidencia importada. Revisa las aprobaciones registradas.',
                          )
                        : tr(
                            'Proposed design. A saved package grants no execution permission.',
                            'Diseño propuesto. Guardar el paquete no concede permiso de ejecución.',
                          )
                  }}
                </p>
                <p class="mono break">{{ detail.review.manifest }}</p>
                <Button @click="openReview(detail.review.manifest_url)">{{
                  tr('Open manifest', 'Abrir manifiesto')
                }}</Button>
                <DownloadDesign :target="downloadTarget" :fresh="snapshotFresh" :lang="lang" />
              </div>
              <DesignSubmission
                v-else-if="
                  canEdit &&
                  !detail.read_only &&
                  !detail.tracker_change &&
                  !detail.blockers?.includes('tracker_refresh_required') &&
                  currentTicket.creator === session.user.id &&
                  currentTicket.scope.revision === revisions[0]?.revision &&
                  detail.plan?.digest === onboarding.plan?.digest &&
                  (detail.plan?.config?.tracker === 'local' || currentTicket.issue)
                "
                :key="base + currentTicket.revision_digest"
                :base="base"
                :client="client"
                :detail="detail"
                :lang="lang"
                :fresh="snapshotFresh"
                @fail="fail"
                @recorded="refreshSnapshot(false)"
              />
              <p v-else class="muted">
                {{
                  tr(
                    'No design package exists for this revision. Wait for the approved worker or operator review input.',
                    'No existe un paquete de diseño para esta revisión. Espera el worker aprobado o la entrada del operador.',
                  )
                }}
              </p>
              <details
                class="design-edit"
                v-if="
                  detail.review &&
                  canEdit &&
                  !detail.read_only &&
                  currentTicket.creator === session.user.id &&
                  currentTicket.scope.revision === revisions[0]?.revision &&
                  detail.plan?.digest === onboarding.plan?.digest
                "
                :key="base + currentTicket.revision_digest"
              >
                <summary>{{ tr('Draft a design change', 'Proponer un cambio al diseño') }}</summary>
                <p class="muted">
                  {{
                    tr(
                      'The current package stays in the history. A material change requires an impact preview, a revised design and a separate reviewer.',
                      'El paquete actual queda en el historial. Un cambio material requiere revisar el impacto, proponer un diseño y obtener la decisión de otra persona.',
                    )
                  }}
                </p>
                <ChangeReview
                  :client="client"
                  :base="base"
                  :lang="lang"
                  :detail="detail"
                  :actor="session.user.id"
                  :fresh="snapshotFresh"
                  :writable="canEdit"
                  @fail="fail"
                  @recorded="recordReview"
                />
              </details>
              <a
                v-if="knowledgeLink"
                class="button button-sm"
                :href="knowledgeLink"
                target="_blank"
                rel="noopener noreferrer"
                ><Link2 :size="16" />{{ tr('Open knowledge link', 'Abrir enlace de conocimiento') }} · r{{
                  currentTicket.scope.revision
                }}</a
              >
              <h3>{{ tr('Revision history', 'Historial de revisiones') }}</h3>
              <ul class="flat-list">
                <li v-for="r in revisions" :key="r.revision">
                  <button class="ticket-row" @click="loadDetail(selection, r.revision)">
                    <strong>r{{ r.revision }}</strong
                    ><span class="mono break">{{ r.digest }}</span
                    ><Badge>{{ wording(r.admission) }}</Badge>
                  </button>
                </li>
              </ul></Card
            >
          </template>
        </main>
      </div>
      <div v-if="overlay" class="inspector-shade" aria-hidden="true" @click="closeDetail()"></div>
      <aside
        v-if="detail && showInspector"
        ref="inspector"
        class="inspector"
        aria-labelledby="ticket-title"
        :role="overlay ? 'dialog' : 'complementary'"
        :aria-modal="overlay || undefined"
        @keydown="inspectorKeys"
      >
        <div class="inspector-top">
          <div>
            <div class="eyebrow">{{ tr('TICKET INSPECTOR', 'INSPECTOR DEL TICKET') }}</div>
            <h2 id="ticket-title">{{ currentTicket?.draft?.title }}</h2>
            <p class="mono muted break">{{ selection }}</p>
            <a
              v-if="inspectorLink"
              class="button button-sm"
              :href="inspectorLink"
              target="_blank"
              rel="noopener noreferrer"
              ><Link2 :size="15" />{{ tr('Revision link', 'Enlace de revisión') }} · r{{
                currentTicket.scope.revision
              }}</a
            >
          </div>
          <Button
            variant="ghost"
            size="sm"
            data-close-inspector
            :aria-label="tr('Close inspector', 'Cerrar inspector')"
            @click="closeDetail()"
            ><X :size="18"
          /></Button>
        </div>
        <div class="tabs">
          <button
            v-for="tab in [
              { id: 'summary', label: tr('Summary', 'Resumen') },
              { id: 'workflow', label: tr('Workflow', 'Flujo') },
              { id: 'guidance', label: tr('Guidance', 'Guía') },
              { id: 'history', label: tr('History', 'Historial') },
            ]"
            :key="tab.id"
            :class="{ active: detailTab === tab.id }"
            @click="detailTab = tab.id"
          >
            {{ tab.label }}
          </button>
        </div>
        <div class="inspector-body" v-if="detailTab === 'summary'">
          <div class="actions">
            <Badge>{{ stageLabel(detail.phase) }}</Badge
            ><Badge :tone="tone(detail.run_state || currentTicket.admission)">{{
              wording(detail.run_state || currentTicket.admission)
            }}</Badge
            ><Badge>r{{ currentTicket.scope.revision }}</Badge>
          </div>
          <section v-if="privateReader && importCheck && importCheck.ticket === selection"
            class="reader-result stack" data-testid="reader-result" aria-live="polite">
            <h3>{{ tr('Local intake checks', 'Controles de entrada local') }}</h3>
            <div class="actions">
              <Badge :tone="importCheck.replay ? 'success' : 'warning'">{{ importCheck.replay
                ? tr('200 · Same ticket', '200 · Mismo ticket') : tr('Replay unconfirmed', 'Reintento sin confirmar') }}</Badge>
              <Badge :tone="importCheck.conflict ? 'success' : 'warning'">{{ importCheck.conflict
                ? tr('409 · Duplicate blocked', '409 · Duplicado bloqueado') : tr('Conflict unconfirmed', 'Conflicto sin confirmar') }}</Badge>
            </div>
            <p class="muted">{{ tr('Sync again to compare the source. Revoke the reader in GitHub, then sync once more to check that access is denied.',
              'Sincroniza de nuevo para cotejar el origen. Revoca el lector en GitHub y vuelve a sincronizar una vez para comprobar la denegación.') }}</p>
            <div><Button size="sm" @click="returnToReader">{{ tr('Return to issue', 'Volver a la incidencia') }}</Button></div>
          </section>
          <p>{{ currentTicket.draft.context }}</p>
          <h3>{{ tr('Requirements', 'Requisitos') }}</h3>
          <ul class="bullets">
            <li v-for="(req, i) in currentTicket.draft.requirements" :key="i">{{ req }}</li>
          </ul>
          <h3>{{ currentTicket.import ? tr('Local acceptance criteria', 'Criterios de aceptación locales') : tr('Acceptance criteria', 'Criterios de aceptación') }}</h3>
          <ul class="bullets">
            <li v-for="(req, i) in currentTicket.draft.criteria" :key="i">{{ req }}</li>
          </ul>
          <h3>{{ tr('Blockers', 'Bloqueos') }}</h3>
          <div class="actions">
            <Badge v-for="b in detail.blockers || []" :key="b" :data-blocker="b" :title="b" tone="warning">{{
              wording(b)
            }}</Badge
            ><span v-if="!detail.blockers?.length" class="muted">{{
              tr('No reported blockers', 'Sin bloqueos reportados')
            }}</span>
          </div>
          <p v-if="currentTicket.admission === 'pending' && !currentTicket.run_id" class="alert warning">
            {{
              tr(
                'Ticket saved. A local queue receipt is pending. Refresh to check the run. Contact the operator if it stays pending.',
                'Ticket guardado. Falta el recibo de admisión a la cola local. Actualiza para comprobar la ejecución. Si sigue pendiente, avisa al operador.',
              )
            }}
          </p>
          <p v-if="detail.blockers?.includes('worker_not_authorized')" class="muted">
            {{
              tr(
                'This project can record tickets and reviews. An operator must authorize an isolated worker before code generation.',
                'Este proyecto admite tickets y revisiones. Para generar código, el operador debe autorizar un worker aislado.',
              )
            }}
          </p>
          <div class="property-grid">
            <div>
              <small>{{ tr('Creator', 'Creador') }}</small
              ><strong>{{
                currentTicket.creator === session.user.id ? session.user.name : currentTicket.creator
              }}</strong>
            </div>
            <div>
              <small>{{ tr('Run', 'Ejecución') }}</small
              ><strong class="mono break">{{ val(currentTicket.run_id) }}</strong>
            </div>
            <div>
              <small>{{ tr('Model tokens', 'Tokens del modelo') }}</small
              ><strong>{{ usage.tokens ?? tr('Not measured', 'Sin medir') }}</strong>
            </div>
            <div>
              <small>{{ tr('Settled cost', 'Costo liquidado') }}</small
              ><strong>{{ usd(usage.settled_usd) }}</strong>
            </div>
            <div>
              <small>ETA</small
              ><strong>{{ detail.eta ? JSON.stringify(detail.eta) : tr('Unknown', 'Desconocida') }}</strong>
            </div>
            <div>
              <small>{{ tr('Worker', 'Worker') }}</small
              ><strong>{{
                detail.worker_authorized
                  ? tr('Authorized', 'Autorizado')
                  : tr('Not authorized', 'No autorizado')
              }}</strong>
            </div>
          </div>
          <ExecutionEvidence :detail="detail" :activity="activity" :lang="lang" />
          <IssueDelivery
            v-if="detail.tracker_sync"
            :key="base + selection"
            :client="client"
            :base="base"
            :detail="detail"
            :actor="session.user.id"
            :lang="lang"
            :fresh="snapshotFresh"
            :writable="canEdit"
            :private-reader="privateReader"
            :connection="onboarding.connection"
            :current-version="snapshot?.version || 0"
            @refresh="refreshSnapshot()"
            @fail="fail"
          />
          <div v-if="detail.review">
            <h3>{{ tr('Review artifacts', 'Artefactos de revisión') }}</h3>
            <Button @click="openReview(lang === 'es' ? detail.review.reader_es : detail.review.reader)"
              >{{ tr('Open design reader', 'Abrir lector de diseño') }}<ExternalLink :size="15"
            /></Button>
            <DownloadDesign :target="downloadTarget" :fresh="snapshotFresh" :lang="lang" />
          </div>
          <p class="muted">
            {{
              tr(
                'Deployment is not evidenced by this ticket unless a verified receipt is returned.',
                'El ticket no acredita despliegue sin un recibo verificado.',
              )
            }}
          </p>
          <Button @click="active = 'threads'"
            >{{ tr('Open attempt history', 'Abrir historial de intentos') }}<ArrowRight :size="16"
          /></Button>
        </div>
        <div class="inspector-body" v-else-if="detailTab === 'workflow'">
          <div v-for="n in detail.dag || []" :key="n.id" class="node">
            <div class="section-title">
              <strong>{{ n.id }}</strong
              ><Badge :tone="tone(n.state)">{{ wording(n.state) }}</Badge>
            </div>
            <small
              >{{ stageLabel(n.phase) }} · {{ wording(n.kind) }} · {{ tr('Attempts', 'Intentos') }}
              {{ n.attempts }}</small
            ><small class="muted"
              >{{ tr('Dependencies', 'Dependencias') }}:
              {{ (n.needs || []).join(', ') || tr('None', 'Ninguna') }}</small
            >
            <div v-if="n.output_digest" class="mono break">{{ n.output_digest }}</div>
          </div>
        </div>
        <div class="inspector-body" v-else-if="detailTab === 'guidance'">
          <ChangeReview
            :key="base + currentTicket.revision_digest"
            :client="client"
            :base="base"
            :lang="lang"
            :detail="detail"
            :actor="session.user.id"
            :fresh="snapshotFresh"
            :writable="
              canEdit && !detail.read_only && currentTicket.scope.revision === revisions[0]?.revision
            "
            @recorded="recordReview"
            @fail="fail"
          />
        </div>
        <div class="inspector-body" v-else>
          <Button size="sm" @click="loadDetail(selection)">{{
            tr('Latest revision', 'Última revisión')
          }}</Button>
          <div v-for="r in revisions" :key="r.revision" class="node">
            <button class="list-button" @click="loadDetail(selection, r.revision)">
              <strong>r{{ r.revision }}</strong
              ><Badge>{{ wording(r.admission) }}</Badge></button
            ><small>{{ date(r.created) }}</small>
            <p class="mono break">{{ r.digest }}</p>
          </div>
        </div>
      </aside>
    </template>
    <dialog
      v-if="showTicket"
      ref="ticketModal"
      @cancel.prevent="closeTicketDialog"
      class="modal"
      aria-labelledby="ticket-dialog-title"
    >
      <div class="section-title">
        <h2 id="ticket-dialog-title">
          {{
            preview
              ? tr('Review ticket preview', 'Revisar vista previa')
              : tr('Create a ticket', 'Crear un ticket')
          }}
        </h2>
        <Button variant="ghost" size="sm" @click="closeTicketDialog" :aria-label="tr('Close', 'Cerrar')"
          ><X :size="18"
        /></Button>
      </div>
      <p v-if="error" role="alert" class="alert danger">{{ error }}</p>
      <form v-if="!preview" class="stack" @submit.prevent="prepareTicket">
        <label>{{ tr('Title', 'Título') }}<input v-model="draft.title" required maxlength="240" /></label
        ><label
          >{{ tr('Context', 'Contexto')
          }}<textarea v-model="draft.context" required maxlength="4096" rows="3" /></label
        ><label
          >{{ tr('Requirements (one per line)', 'Requisitos (uno por línea)')
          }}<textarea v-model="draft.requirements" required rows="3" /></label
        ><label
          >{{ tr('Acceptance criteria (one per line)', 'Criterios de aceptación (uno por línea)')
          }}<textarea v-model="draft.criteria" required rows="4" /></label
        ><label
          v-if="
            onboarding.plan?.config?.tracker !== 'local' &&
            caps.tracker_writes &&
            onboarding.connection?.create_configured
          "
          class="checkbox"
          ><input type="checkbox" v-model="publishIssue" required />{{
            tr(
              'Request an external issue (explicit preview required)',
              'Solicitar un issue externo (requiere vista previa explícita)',
            )
          }}</label
        ><Button
          type="submit"
          variant="primary"
          :disabled="pending || !canPreview || publication !== publishIssue"
          >{{ tr('Preview', 'Vista previa') }}<ArrowRight :size="16"
        /></Button>
      </form>
      <template v-else
        ><div class="alert warning">
          {{
            tr(
              'Review the exact persisted draft. Confirming admits a ticket; it does not start an agent or waive approvals.',
              'Revisa el borrador exacto. Confirmar admite un ticket; no inicia un agente ni omite aprobaciones.',
            )
          }}
        </div>
        <h3>{{ preview.draft.title }}</h3>
        <p>{{ preview.draft.context }}</p>
        <strong>{{ tr('Requirements', 'Requisitos') }}</strong>
        <ul class="bullets">
          <li v-for="r in preview.draft.requirements" :key="r">{{ r }}</li>
        </ul>
        <strong>{{ tr('Acceptance criteria', 'Criterios de aceptación') }}</strong>
        <ul class="bullets">
          <li v-for="r in preview.draft.criteria" :key="r">{{ r }}</li>
        </ul>
        <p class="mono break">{{ preview.digest }}</p>
        <div v-if="preview.issue" class="alert warning">
          <pre>{{ JSON.stringify(preview.issue, null, 2) }}</pre>
        </div>
        <label v-if="preview.publish_issue" class="checkbox"
          ><input type="checkbox" v-model="confirmPublication" required />
          {{
            tr(
              'I authorize publishing the exact issue above to this external tracker.',
              'Autorizo publicar la incidencia anterior con ese contenido exacto en el gestor externo.',
            )
          }}
        </label>
        <div class="actions">
          <Button
            variant="primary"
            :disabled="
              pending ||
              !canPreview ||
              preview.policy_digest !== onboarding.plan?.digest ||
              (preview.publish_issue && !confirmPublication) ||
              Date.now() / 1000 >= preview.expires
            "
            @click="confirmTicket"
            >{{
              preview.publish_issue
                ? tr('Publish issue', 'Publicar incidencia')
                : tr('Confirm ticket', 'Confirmar ticket')
            }}</Button
          ><Button @click="preview = null">{{ tr('Edit', 'Editar') }}</Button>
        </div></template
      >
    </dialog>
    <dialog
      v-if="reviewSelected"
      ref="reviewModal"
      @cancel.prevent="reviewSelected = null"
      class="modal review-dialog"
      aria-labelledby="review-title"
    >
      <header class="review-heading">
        <div>
          <div class="review-tag">
            <Badge :tone="tone(reviewSelected.status)">{{ wording(reviewSelected.status) }}</Badge>
            {{ wording(reviewSelected.kind) }} · r{{ reviewSelected.revision }}
          </div>
          <h2 id="review-title">
            {{
              reviewSelected.history?.title ||
              reviewTitle(reviewSelected, reviewTitles) ||
              reviewSelected.ticket
            }}
          </h2>
        </div>
        <Button variant="ghost" size="sm" @click="reviewSelected = null" :aria-label="tr('Close', 'Cerrar')"
          ><X :size="18" aria-hidden="true"
        /></Button>
      </header>
      <div
        class="review-content"
        tabindex="0"
        role="region"
        :aria-label="tr('Request details', 'Detalles de la solicitud')"
      >
        <DecisionBrief
          :request="reviewSelected"
          :actor="session?.user.id || ''"
          :options="decisionOptions"
          :thread="reviewThread"
          :fresh="snapshotFresh"
          :lang="lang"
        />
        <PackageCheck
          v-if="hasPackage(reviewSelected)"
          :key="reviewSelected.subject"
          :request="reviewSelected"
          :fresh="snapshotFresh"
          :base="base"
          :lang="lang"
          :can-approve="
            decisionOptions.includes('approve') && snapshotFresh && reviewSelected.status === 'pending'
          "
          @reviewed="reviewedManifest = $event"
        />
        <DesignDelta
          v-if="reviewSelected.kind === 'design' && reviewSelected.proposal.diff"
          :value="reviewSelected.proposal.diff"
          :lang="lang"
        />
        <ImpactDetails v-if="reviewSelected.proposal.impact" :value="reviewSelected.proposal" :lang="lang" />
        <details>
          <summary>{{ tr('Exact request', 'Solicitud exacta') }}</summary>
          <pre>{{ JSON.stringify(reviewSelected.proposal, null, 2) }}</pre>
        </details>
        <form class="stack" v-if="decisionOptions.length > 0" @submit.prevent>
          <p v-if="error" role="alert" class="alert danger">{{ error }}</p>
          <label
            >{{ tr('Decision reason', 'Motivo de decisión')
            }}<textarea v-model="reviewReason" required maxlength="1024" rows="3" /></label
          ><template v-if="reviewSelected.kind === 'needs_input'"
            ><label
              >{{ tr('Answer', 'Respuesta') }}
              <select
                v-if="reviewSelected.proposal.impact.questions?.[0]?.allow_text === false"
                v-model="reviewAnswer"
                required
              >
                <option value="" disabled>{{ tr('Choose an answer', 'Elige una respuesta') }}</option>
                <option v-for="choice in reviewSelected.proposal.impact.questions[0].options" :key="choice">
                  {{ choice }}
                </option>
              </select>
              <textarea v-else v-model="reviewAnswer" required maxlength="1024" rows="3" /></label
            ><Button
              variant="primary"
              :disabled="
                pending ||
                !allowedDecision(reviewSelected, 'answer') ||
                !reviewReason.trim() ||
                !reviewAnswer.trim()
              "
              @click="decide('answer')"
              >{{ tr('Submit answer', 'Enviar respuesta') }}</Button
            ></template
          >
          <div v-else class="actions">
            <Button
              v-if="decisionOptions.includes('approve')"
              variant="primary"
              :disabled="pending || !allowedDecision(reviewSelected, 'approve') || !reviewReason.trim()"
              @click="decide('approve')"
              >{{ tr('Approve reviewed request', 'Aprobar solicitud revisada') }}</Button
            ><Button
              v-if="decisionOptions.includes('reject')"
              variant="danger"
              :disabled="pending || !allowedDecision(reviewSelected, 'reject') || !reviewReason.trim()"
              @click="decide('reject')"
              >{{ tr('Reject', 'Rechazar') }}</Button
            >
          </div>
        </form>
      </div>
    </dialog>
  </div>
</template>
