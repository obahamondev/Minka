import { computed, onBeforeUnmount, onMounted, ref } from 'vue'

export type Draft = { title: string; path: string; status: string }
export type Provider = 'github' | 'jira' | 'linear'
export const providerName = { github: 'GitHub Issues', jira: 'Jira', linear: 'Linear' }
type Mapping = { provider: Provider; scope: string; native: string; external: string; resource: string }
export type Origin = Mapping & {
  mode: 'synthetic'
  raw_state: string
  state: string
  revision: string
  content: string
  grant: number
  serial: number
  updated: number
}
export type Source = {
  target: Mapping & { ready: string; path: string }
  version: number
  origin?: Origin
  draft?: Draft
  reads?: string[]
  access: 'disconnected' | 'revoked' | 'expired' | 'reading'
  expires?: number
  retry_at?: number
  observed?: number
  last?: string
  hooks: number
  ticket?: string
}
export type SourceAction =
  | 'connect'
  | 'revoke'
  | 'expire'
  | 'refresh'
  | 'deliver'
  | 'change'
  | 'close'
  | 'reopen'
  | 'throttle'
type SourceCommand = {
  key: string
  workspace: string
  mode: 'synthetic'
  provider: Provider
  version: number
  action: SourceAction
}
type SourceResult = { outcome: string; replay: boolean }
export const pinCurrent = (source: Source | undefined, origin: Origin, at: number) =>
  !!source &&
  source.access === 'reading' &&
  (source.expires || 0) > at &&
  !source.retry_at &&
  source.origin?.grant === origin.grant &&
  source.origin?.serial === origin.serial &&
  source.origin?.content === origin.content &&
  source.origin?.revision === origin.revision &&
  origin.state === 'ready'
export type Review = {
  draft: Draft
  origin?: Origin
  requirement: string
  checks: Array<{ id: string; request: string; status: number; json_status?: string; check: string }>
  pin: string
  test_hash: string
  triage: { priority: string; type: string; risk: string; estimated_work: string; scope: string[] }
}
type Profile = {
  contract: string
  project: string
  workspace: string
  base: string
  operator: string
  toolchain: string
  platform: string
}
type Session = {
  session: { role: 'creator' | 'reviewer'; csrf: string; expires: number }
  profile: Profile
  usage: { model_calls: number; tokens: number; usd: number | null; source: string }
  runtime: string
  gates: Record<string, string>
}
type Receipt = {
  SHA: string
  CommandHash: string
  LogDigest: string
  Toolchain: string
  Exit: number
  Passed: number
  DurationMS: number
}
type ImageState = 'pending' | 'unscanned' | 'archived_match' | 'different_artifact'
type Material = {
  candidate_source: string
  handler: string
  service_source: string
  health_path: string
}
type ImageBase = {
  compile: Receipt
  archive: string
  tests: string
  manifest: string
  layer: string
  config: string
  executable: string
  platform: 'linux/arm64'
  bytes: number
}
type ArchivedCheck = {
  checks: number
  rebuilds: number
  sbom_sha256: string
  scan: {
    trivy: string
    db_updated: string
    packages: number
    high_or_critical: number
    other_findings: number
    secrets: number
  }
}
type ArchivedService = ArchivedCheck & {
  executable: string
  material: Material
  candidate: string
  controller: string
  tests: string
  manifest: string
  archive: string
  config: string
  run: number
  attempt: number
  http: number[]
  self_check: boolean
  network: string
  stopped: boolean
  exit: number
  synthetic: boolean
  release_authorized: boolean
  results_sha256: string
  probe_sha256: string
}
type Decision = { actor: string; subject: string; version: number; at: number; expires: number }
type Row = {
  id: string
  expires?: number
  title: string
  stage: string
  path: string
  updated: number
  version: number
  revision: number
  origin?: Origin
}
export type Snapshot = {
  profile: Profile
  sequence: number
  tickets: Row[]
  sources: Source[]
  active?: string
  queue: string[]
  queue_limit: number
  queue_blocked: boolean
  at: number
}
export type Ticket = Omit<Row, 'title' | 'path'> & {
  created: number
  profile: Profile
  creator: string
  attempt: number
  expires: number
  problem?: string
  design: Review & { manifest: string; artifacts: number; archive: string }
  candidate?: { Head: string; Base: string; Diff: string; Files: Record<string, string> }
  approval?: Decision
  release?: Decision
  binary?: string
  build?: Receipt
  qa?: Receipt
  package?: string
  validation_image?: ImageBase & { purpose: 'acceptance-only' }
  service_image?: ImageBase & { purpose: 'http-service'; material: Material }
  launch: {
    address?: string
    deadline?: number
    closed: boolean
    checks?: Array<{ request: string; status: number; digest: string; elapsed_ms: number }>
  }
}
export type Architecture = {
  source: string
  stateless: boolean
  graph: {
    nodes: { id: string; kind: string; label: string; boundary: string; technology: string; status: string; interface: string }[]
    edges: { from: string; to: string; protocol: string; endpoint: string; requirements: string[] }[]
  }
}
export type Entry = {
  architecture: Architecture
  ticket: Ticket
  delivery?: DeliveryPlan
  subject: string
  events: Array<{
    sequence: number
    version: number
    revision: number
    actor: string
    at: number
    action: string
    stage: string
    hash: string
    previous?: string
    subject: string
  }>
  technical: string
  functional: string
  data_model: string
  patch?: string
  source?: string
  tests: string
  current: boolean
}
export type DeliveryPlan = {
  mode: 'offline'
  controller: string
  cdk_inputs: string
  check_template: string
  service_template: string
  estimate: { source: string; region: string; seconds: number; compute_usd: string }
  run?: number
  attempt?: number
  ci_proof?: string
  ci_source?: string
  template_job?: number
  image_job?: number
  matched_check?: ArchivedCheck
  matched_service?: ArchivedService
  image_state: ImageState
  service_image_state: ImageState
  cloud_budget_usd: number
  cloud_authorized: false
  blocks: string[]
}
export type Action =
  | 'create'
  | 'revise'
  | 'approve'
  | 'enqueue'
  | 'withdraw'
  | 'reject'
  | 'release'
  | 'rollback'
  | 'cancel'
  | 'retry'
  | 'renew_release'
type Command = {
  action: Action
  workspace: string
  key: string
  ticket?: string
  subject?: string
  manifest?: string
  revision?: number
  version?: number
  expires?: number
  reason?: string
  draft?: Draft
  origin?: Origin
  preview?: string
}
type Delivery = { id: string; replay: boolean }

const api = '/api/v1/local/'
export const short = (s?: string) => (s ? s.replace(/^sha256:/, '').slice(0, 10) : '—')
export const stamp = (n: number) => new Date(n).toLocaleTimeString('en-GB', { hour12: false })
export const labels: Record<string, [string, string]> = {
  source_revoked: [
    'Reader revoked. Reconnect and request a fresh revision.',
    'Lectura revocada. Reconecta y solicita una nueva revisión.',
  ],
  source_expired: [
    'Reader expired. Reconnect before importing a revision.',
    'Lectura vencida. Reconecta antes de importar una revisión.',
  ],
  source_changed: [
    'The issue changed. Inspect the incoming version before requesting a fresh review.',
    'El ticket de origen cambió. Examina la versión entrante antes de pedir otra revisión.',
  ],
  source_blocked: [
    'Review paused. Check the source version, access and retry time.',
    'Revisión en pausa. Comprueba la versión, el acceso y el tiempo de reintento.',
  ],
  observed: ['Read verified in the test adapter', 'Lectura verificada en el adaptador de prueba'],
  received: ['Signed event accepted', 'Evento firmado aceptado'],
  duplicate: [
    'Duplicate ignored. The event was already processed.',
    'Duplicado ignorado. El evento ya había sido procesado.',
  ],
  unchanged: ['Up to date. No change to the ticket.', 'Al día. El ticket sigue igual.'],
  rate_limited: [
    'Rate limit reached. Last observation retained.',
    'Límite de solicitudes alcanzado. Se conserva la última lectura.',
  ],
  reading: ['Read only', 'Solo lectura'],
  disconnected: ['Disconnected', 'Desconectado'],
  revoked: ['Reader revoked', 'Lectura revocada'],
  expired: ['Read expired', 'Lectura vencida'],
  ready: ['Ready', 'Listo'],
  closed: ['Closed', 'Cerrado'],
  intake: ['Ticket created', 'Ticket creado'],
  triage: ['Triage complete', 'Clasificación lista'],
  awaiting_review: ['Design review', 'Revisión de diseño'],
  queued: ['Queued', 'En cola'],
  queue_admitted: ['Approved and queued', 'Aprobó y puso en cola'],
  queue_started: ['Rechecked the approval and started work', 'Revalidó la aprobación e inició el trabajo'],
  queue_expired: ['Approval expired before work started.', 'La aprobación venció antes de iniciar.'],
  queue_changed: ['Controller changed. Review a new revision.', 'Cambió el controlador. Revisa una nueva versión.'],
  queue_source: ['Removed from queue. Check the source and review again.', 'Fuera de la cola. Verifica el origen y revisa de nuevo.'],
  queue_withdrawn: ['Approval withdrawn. The original deadline still applies.', 'Aprobación retirada. Se mantiene el plazo original.'],
  queue_full: ['Queue full. Review again when a slot opens.', 'Cola llena. Revisa de nuevo cuando haya espacio.'],
  queue_blocked: [
    'Starts paused. Minka could not verify the pending work. Check the history before reopening.',
    'Inicios en pausa. Minka no pudo verificar el trabajo pendiente. Comprueba el historial antes de volver a abrir.',
  ],
  queue_short: ['This review outlasts your session. Wait for a direct start.', 'La revisión dura más que tu sesión. Espera para iniciar directamente.'],
  developing: ['Developing', 'Desarrollo'],
  building: ['Building', 'Compilación'],
  testing: ['Testing', 'Pruebas'],
  packaging: ['Packaging', 'Empaquetado'],
  awaiting_release: ['Release review', 'Revisión de entrega'],
  starting: ['Rebuilding', 'Recompilación'],
  probing: ['Checking health', 'Verificando salud'],
  live: ['Serving locally', 'Servicio local activo'],
  stopping: ['Closing', 'Cerrando'],
  rolled_back: ['Rolled back', 'Revertido'],
  closure_unconfirmed: ['Check port', 'Verifica el puerto'],
  interrupted: ['Interrupted', 'Interrumpido'],
  rejected: ['Changes requested', 'Cambios solicitados'],
  failed: ['Stopped on error', 'Error de ejecución'],
  canceled: ['Canceled', 'Cancelado'],
  create: ['Submitted a request', 'Envió una solicitud'],
  revise: ['Submitted a revision', 'Envió una revisión'],
  routed: ['Routed to implementation', 'Clasificó para implementación'],
  manifest_sealed: ['Sealed the design', 'Selló el diseño'],
  spec_approved: ['Approved this design', 'Aprobó este diseño'],
  candidate_recorded: ['Recorded a commit', 'Registró el commit'],
  build_passed: ['Compiled the candidate', 'Compiló el candidato'],
  acceptance_passed: ['Passed all three tests', 'Superó las tres pruebas'],
  archive_sealed: ['Sealed the package', 'Selló el paquete'],
  local_release_approved: ['Approved one local launch', 'Aprobó un inicio local'],
  socket_bound: ['Reserved a private port', 'Reservó un puerto local'],
  health_passed: ['Verified HTTP responses', 'Verificó las respuestas HTTP'],
  stop_requested: ['Requested rollback', 'Solicitó reversión'],
  rollback_checked: ['Verified rollback', 'Verificó la reversión'],
  lease_ended: ['Time limit reached', 'Se alcanzó el límite'],
  service_stopped: ['Service stopped', 'Servicio detenido'],
  authority_withdrawn: ['Withdrew authorization', 'Retiró autorización'],
  changes_requested: ['Requested changes', 'Solicitó cambios'],
  resume_checkpoint: ['Resumed at the saved step', 'Retomó el último paso'],
  checkpoint_recovered: ['Recovered after restart', 'Recuperó el estado tras reiniciar'],
  fresh_release_requested: ['Requested fresh release review', 'Pidió nueva revisión de entrega'],
  creator: ['Creator', 'Creador'],
  reviewer: ['Reviewer', 'Revisor'],
  controller: ['Controller', 'Controlador'],
  risk: ['Release risk', 'Riesgo de entrega'],
  scope: ['Scope', 'Alcance'],
  tests: ['Test coverage', 'Cobertura de pruebas'],
  integrity: ['Evidence mismatch', 'Evidencia inconsistente'],
  restart: ['Restart', 'Reinicio'],
  health: ['HTTP check failed', 'Falló la prueba HTTP'],
  work_stopped: ['Execution stopped', 'Ejecución detenida'],
  port_unconfirmed: ['Port still in use', 'Puerto aún en uso'],
  rebuild: ['Rebuild did not match', 'Recompilación inconsistente'],
  child_exited: ['Process ended', 'Proceso detenido'],
  closure_rechecked: ['Rechecked port', 'Verificó el puerto otra vez'],
  restart_reconciled: ['Reconciled after restart', 'Reconcilió tras reiniciar'],
  denied: ['Action not permitted for this session.', 'Acción no permitida para esta sesión.'],
  session: [
    'Session ended. Restart the local command to reconnect.',
    'Sesión cerrada. Reinicia el comando local para conectarte.',
  ],
  invalid: [
    'Check the title, route and status. Use synthetic values only.',
    'Verifica el título, la ruta y el estado. Usa solo datos sintéticos.',
  ],
  stale: [
    'This version is no longer valid. Review the latest evidence.',
    'La versión ya no es válida. Revisa la evidencia vigente.',
  ],
  conflict: [
    'The ticket changed. Review the refreshed version.',
    'El ticket cambió. Revisa la versión actualizada.',
  ],
  busy: ['A job is running. No automatic retry.', 'Hay un trabajo en curso. No habrá reintento automático.'],
  limit: ['The local limit has been reached.', 'Se alcanzó el límite local.'],
  network: [
    'Connection lost. Check that Minka is still running.',
    'Conexión perdida. Comprueba que Minka siga en ejecución.',
  ],
  pending: ['Checking whether the action was saved.', 'Comprobando si la acción se guardó.'],
  reconcile: [
    'No confirmation yet. Check the saved result before retrying.',
    'Falta la confirmación. Verifica el resultado antes de reintentar.',
  ],
  internal: [
    'Unable to verify this operation. Refresh the evidence.',
    'No se pudo verificar la operación. Actualiza la evidencia.',
  ],
}

class ResponseError extends Error {}
const describe = (e: unknown) => (e instanceof ResponseError ? e.message : 'network')

export function useLocal() {
  const auth = ref<Session>()
  const snap = ref<Snapshot>()
  const entry = ref<Entry>()
  const selected = ref('')
  const error = ref('')
  const connected = ref(false)
  const pending = ref(false)
  const loaded = ref(false)
  const form = ref<'create' | 'revise' | ''>('')
  const preview = ref<Review>()
  const now = ref(Date.now())
  const unsure = ref<Command>()
  const replayed = ref(false)
  const sourceNotice = ref<{ provider: Provider; code: string }>()
  const unresolved = ref<SourceCommand>()
  const author = computed(() => auth.value?.session.role === 'creator')
  const scope = computed(() => api + auth.value?.profile.workspace + '/')
  const ticket = computed(() => entry.value?.ticket)
  let timer: ReturnType<typeof setInterval>
  let stream: EventSource | undefined
  let epoch = 0
  let historical = 0
  let disposed = false
  let serverDelta = 0
  const draft = ref<Draft>({ title: 'Readiness signal for a local service', path: '/pulse', status: 'healthy' })

  function report(e: unknown) {
    const id = describe(e)
    if (id === 'session') {
      stream?.close()
      connected.value = false
      auth.value = undefined
      snap.value = undefined
      entry.value = undefined
      epoch++
    }
    error.value = id
  }
  async function request<T>(path: string, body?: unknown): Promise<T> {
    const init: RequestInit = {
      cache: 'no-store',
      credentials: 'same-origin',
      redirect: 'error',
      signal: AbortSignal.timeout(12000),
    }
    if (body !== undefined) {
      init.method = 'POST'
      init.headers = { 'Content-Type': 'application/json', 'X-Minka-CSRF': auth.value?.session.csrf || '' }
      init.body = JSON.stringify(body)
    }
    const res = await fetch(path, init)
    if (!res.ok) {
      const problem = await res.json().catch(() => ({}))
      throw new ResponseError(problem.error || 'internal')
    }
    return res.json() as Promise<T>
  }
  async function refresh(forceLatest = false) {
    if (!auth.value || disposed) return
    if (forceLatest) historical = 0
    const start = ++epoch
    try {
      const fresh = await request<Snapshot>(scope.value + 'snapshot')
      if (start !== epoch || disposed) return
      if (fresh.profile.workspace !== auth.value?.profile.workspace || fresh.sequence < (snap.value?.sequence ?? 0))
        throw new ResponseError('integrity')
      serverDelta = fresh.at - Date.now()
      now.value = fresh.at
      snap.value = fresh
      if (!selected.value && !form.value) selected.value = fresh.tickets[0]?.id || ''
      const row = fresh.tickets.find((r) => r.id === selected.value)
      if (row) {
        const details = await request<Entry>(
          scope.value + 'tickets/' + row.id + (historical ? '/' + historical : ''),
        )
        if (start !== epoch || disposed) return
        if (details.ticket.id !== row.id || (!historical && details.ticket.version < row.version))
          throw new ResponseError('integrity')
        entry.value = details
        if ((details.ticket.version > row.version && !historical) || (!details.current && !historical)) {
          void refresh()
        }
      } else if (!form.value && author.value) {
        form.value = 'create'
      }
      if (error.value === 'network') error.value = ''
    } catch (e) {
      if (start === epoch) report(e)
    }
  }
  function listen() {
    stream?.close()
    if (!auth.value || !snap.value) return
    stream = new EventSource(scope.value + 'events/' + snap.value.sequence)
    stream.onopen = () => {
      connected.value = true
      void refresh()
    }
    stream.addEventListener('checkpoint', () => void refresh())
    stream.onerror = () => {
      connected.value = false
      void refresh()
    }
  }
  async function load() {
    try {
      auth.value = await request<Session>(api + 'session')
      error.value = ''
      await refresh()
      if (!disposed) listen()
    } catch (e) {
      report(e)
    } finally {
      loaded.value = true
    }
  }
  async function choose(id: string, version = 0) {
    if (pending.value || unsure.value) return
    selected.value = id
    historical = version
    entry.value = undefined
    form.value = ''
    preview.value = undefined
    error.value = ''
    replayed.value = false
    await refresh()
  }
  async function previewDraft(source?: Source) {
    if (pending.value) return
    pending.value = true
    try {
      error.value = ''
      preview.value = await request<Review>(scope.value + 'preview', { ...draft.value, origin: source?.origin })
    } catch (e) {
      report(e)
    } finally {
      pending.value = false
    }
  }
  function prepare(action: Action, reason?: string): Command {
    const a: Command = { action, key: crypto.randomUUID(), workspace: auth.value!.profile.workspace }
    if (action !== 'create') {
      const t = ticket.value!
      Object.assign(a, {
        ticket: t.id,
        version: t.version,
        revision: t.revision,
        manifest: t.design.manifest,
        subject: entry.value!.subject,
      })
    }
    if (action === 'create' || action === 'revise') {
      a.draft = { ...preview.value!.draft }
      a.origin = preview.value!.origin
      a.preview = preview.value!.pin
    }
    if (action === 'enqueue') a.expires = ticket.value!.expires
    if (action === 'reject') a.reason = reason
    return a
  }
  async function accepted(result: Delivery) {
    unsure.value = undefined
    replayed.value = result.replay
    selected.value = result.id
    historical = 0
    form.value = ''
    preview.value = undefined
    error.value = ''
    await refresh(true)
  }
  async function reconcile(retry = false) {
    const a = unsure.value
    if (!a || pending.value) return
    pending.value = true
    try {
      try {
        const found = await request<Delivery>(scope.value + 'deliveries/' + a.key)
        await accepted(found)
      } catch (e) {
        if (describe(e) !== 'missing') throw e
        if (!retry) {
          error.value = 'reconcile'
          return
        }
        await accepted(await request<Delivery>(scope.value + 'commands', a))
      }
    } catch (e) {
      report(e)
    } finally {
      pending.value = false
    }
  }
  async function submit(a: Command) {
    if (pending.value || unsure.value) return
    pending.value = true
    error.value = ''
    replayed.value = false
    try {
      await accepted(await request<Delivery>(scope.value + 'commands', a))
    } catch (e) {
      if (['network', 'reconcile', 'internal'].includes(describe(e))) {
        unsure.value = a
        error.value = 'pending'
      } else {
        report(e)
        if (auth.value) await refresh(true)
      }
    } finally {
      pending.value = false
    }
    if (unsure.value) await reconcile()
  }
  async function logout() {
    try {
      await request(scope.value + 'logout', {})
      report(new ResponseError('session'))
    } catch (e) {
      report(e)
    }
  }
  async function sourceCommand(command: SourceCommand, check: boolean) {
    if (pending.value || !author.value || unsure.value) return
    pending.value = true
    error.value = ''
    sourceNotice.value = undefined
    try {
      let result: SourceResult | undefined
      if (check) {
        try {
          result = await request<SourceResult>(scope.value + 'source-deliveries/' + command.key)
        } catch (e) {
          if (describe(e) !== 'missing') throw e
        }
      }
      result ??= await request<SourceResult>(scope.value + 'sources', command)
      unresolved.value = undefined
      sourceNotice.value = { provider: command.provider, code: result.outcome }
    } catch (e) {
      if (['network', 'internal', 'reconcile'].includes(describe(e))) {
        unresolved.value = command
        error.value = 'pending'
      } else {
        unresolved.value = undefined
        report(e)
      }
    } finally {
      if (auth.value) await refresh()
      pending.value = false
    }
  }
  async function syncSource(s: Source, a: SourceAction) {
    if (!auth.value || unresolved.value) return
    const command: SourceCommand = {
      action: a,
      provider: s.target.provider,
      version: s.version,
      mode: 'synthetic',
      workspace: auth.value.profile.workspace,
      key: crypto.randomUUID(),
    }
    await sourceCommand(command, false)
  }
  async function findSourceDelivery() {
    if (unresolved.value) await sourceCommand(unresolved.value, true)
  }
  function download(name: string) {
    const v = entry.value
    return v ? scope.value + 'artifacts/' + v.ticket.id + '/' + v.ticket.version + '/' + v.subject + '/' + name : ''
  }
  onMounted(() => {
    void load()
    timer = setInterval(() => {
      now.value = Date.now() + serverDelta
      if (auth.value && now.value > auth.value.session.expires) report(new ResponseError('session'))
    }, 1000)
  })
  onBeforeUnmount(() => {
    disposed = true
    clearInterval(timer)
    stream?.close()
  })
  return {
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
  }
}
