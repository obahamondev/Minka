import type { Session } from './types'

export type ImportCheck = { ticket: string; replay: boolean; conflict: boolean }
export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    public requestId: string = '',
  ) {
    super(`${code} (${status})`)
  }
}
// An uncertain response is a pending command, not permission to send
// anything. Keep only a session-keyed fingerprint and its opaque key.
// Neither login data nor the submitted ticket enters browser storage.
const pendingKey = 'minka.commands.v1'
type PendingCommand = { fingerprint: string; key: string; expires: number }
const workspaceCommand = (path: string) =>
  path === '/api/v1/workspaces' || path.startsWith('/api/v1/workspaces/')

async function fingerprint(session: Session, path: string, body: string) {
  const utf8 = new TextEncoder()
  const material = await crypto.subtle.importKey(
    'raw',
    utf8.encode(session.csrf),
    { name: 'HMAC', hash: 'SHA-256' },
    false,
    ['sign'],
  )
  const value = await crypto.subtle.sign(
    'HMAC',
    material,
    utf8.encode(JSON.stringify([pendingKey, session.user.id, path, body])),
  )
  return Array.from(new Uint8Array(value), (v) => v.toString(16).padStart(2, '0')).join('')
}

class CommandJournal {
  private memory = new Map<string, PendingCommand>()
  private persistent = true
  private loaded = false
  private load() {
    const now = Date.now() / 1000
    if (!this.loaded) {
      this.loaded = true
      try {
        const text = sessionStorage.getItem(pendingKey)
        const entries: unknown = text && text.length < 65536 ? JSON.parse(text) : []
        if (Array.isArray(entries)) {
          for (const entry of entries) {
            if (
              !entry ||
              typeof entry.fingerprint !== 'string' ||
              !/^[a-f0-9]{64}$/.test(entry.fingerprint) ||
              typeof entry.key !== 'string' ||
              !/^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/.test(entry.key) ||
              !Number.isSafeInteger(entry.expires) ||
              entry.expires <= now
            )
              continue
            const { fingerprint, key, expires } = entry
            this.memory.set(fingerprint, { fingerprint, key, expires })
          }
        }
      } catch {
        this.persistent = false
      }
    }
    for (const [fp, entry] of this.memory) if (entry.expires <= now) this.memory.delete(fp)
  }
  private save() {
    try {
      if (!this.memory.size) sessionStorage.removeItem(pendingKey)
      else if (this.persistent) {
        const data = JSON.stringify([...this.memory.values()])
        if (data.length >= 65536) {
          this.persistent = false
          return
        }
        sessionStorage.setItem(pendingKey, data)
      }
    } catch {
      this.persistent = false
    }
  }
  begin(fp: string, expires: number) {
    this.load()
    const pending = this.memory.get(fp)
    if (pending) return pending
    const entry = { fingerprint: fp, key: crypto.randomUUID(), expires }
    this.memory.set(fp, entry)
    this.save()
    return entry
  }
  acknowledge(p: PendingCommand) {
    if (this.memory.get(p.fingerprint)?.key !== p.key) return
    this.memory.delete(p.fingerprint)
    this.save()
  }
  clear() {
    this.loaded = true
    this.memory.clear()
    this.save()
  }
  get survivesReload() {
    return this.persistent
  }
}

// WKWebView can send Origin: null under the document's no-referrer policy.
// Only a private reader on the exact loopback origin needs a root referrer.
// The server still checks the actual Origin, grant, session and CSRF token.
function readerPost(path: string, init: RequestInit, session: Session | null) {
  const origin = globalThis.origin
  if (!origin || origin !== globalThis.location?.origin || !/^https:\/\/127\.0\.0\.1:[1-9]\d{3,4}$/.test(origin))
    return false
  const port = Number(globalThis.location.port)
  if (port < 1024 || port > 65535) return false
  if (path === '/api/v1/auth/login') return true
  if (!session?.csrf || new Headers(init.headers).get('X-CSRF-Token') !== session.csrf) return false
  if (path === '/api/v1/auth/renew' || path === '/api/v1/auth/logout') return true
  if (/^\/api\/v1\/workspaces\/[A-Z2-7]{26}\/select$/.test(path)) return true
  return /^\/api\/v1\/workspaces\/[A-Z2-7]{26}\/projects\/[A-Z2-7]{26}\/(select|configure|connection|tracker\/(sync|imports(\/preview)?))$/.test(path)
}

export class Client {
  constructor(private readonly isPrivateReader: () => boolean = () => false) {}
  session: Session | null = null
  private journal = new CommandJournal()
  private unresolved = new WeakMap<ApiError, PendingCommand>()
  onReconcile?: (path: string, requestId: string) => void
  acknowledgeObservation(error: ApiError) {
    const pending = this.unresolved.get(error)
    if (!pending) return
    this.journal.acknowledge(pending)
    this.unresolved.delete(error)
  }
  private send(path: string, init: RequestInit) {
    if (!path.startsWith('/api/v1/')) throw new Error('Invalid API path')
    const options = { ...init }
    // A caller cannot supply a page URL, weaken policy or opt into redirects.
    delete options.referrer
    delete options.referrerPolicy
    if (options.method?.toUpperCase() === 'POST' && this.isPrivateReader() && readerPost(path, options, this.session)) {
      options.referrer = '/'
      options.referrerPolicy = 'same-origin'
    }
    return fetch(path, {
      ...options,
      mode: 'same-origin',
      credentials: 'same-origin',
      cache: 'no-store',
      redirect: 'error',
    })
  }
  async request<T>(path: string, init: RequestInit = {}): Promise<T> {
    const sent = this.session
    const res = await this.send(path, init)
    if (sent !== this.session && workspaceCommand(path)) throw new ApiError(409, 'session_changed')
    if (!res.ok) {
      let error: Record<string, string> = {}
      try {
        error = await res.json()
      } catch {}
      if (res.status === 401 && sent === this.session) {
        // A denied password confirmation need not invalidate the browser's
        // existing session. Re-read it once. Never retry a credential POST.
        if (sent && init.method === 'POST' && /^\/api\/v1\/auth\/link\/(github|google|microsoft)\/start$/.test(path)) {
          const check = await this.get<Session>('/api/v1/session').catch(() => null)
          if (this.session && this.session !== sent) throw new ApiError(409, 'session_changed')
          if (this.session === sent && check?.user?.id === sent.user.id && check?.csrf === sent.csrf)
            throw new ApiError(401, 'link_not_started')
        }
        this.clear()
      }
      throw new ApiError(
        res.status,
        error.code || 'request_failed',
        error.request_id || res.headers.get('X-Request-ID') || '',
      )
    }
    if (
      sent &&
      sent === this.session &&
      init.method === 'POST' &&
      workspaceCommand(path) &&
      res.headers.get('X-Minka-Reconciliation') === 'pending'
    ) {
      const id = res.headers.get('X-Request-ID') || ''
      this.onReconcile?.(path, /^[A-Z2-7]{26}$/.test(id) ? id : '')
    }
    return res.json() as Promise<T>
  }
  get<T>(path: string, signal?: AbortSignal) {
    return this.request<T>(path, { signal })
  }
  async post<T>(path: string, input: unknown, auth = true): Promise<T> {
    return (await this.submit<T>(path, input, auth)).value
  }
  private async submit<T>(path: string, input: unknown, auth: boolean) {
    const body = JSON.stringify(input)
    const actor = this.session
    let pending: PendingCommand | undefined
    if (auth && actor && workspaceCommand(path)) {
      const fp = await fingerprint(actor, path, body)
      if (this.session !== actor) throw new ApiError(409, 'session_changed')
      pending = this.journal.begin(fp, actor.expires)
    }
    const headers: Record<string, string> = {
      'Content-Type': 'application/json',
      'Idempotency-Key': pending?.key || crypto.randomUUID(),
    }
    if (auth && actor) headers['X-CSRF-Token'] = actor.csrf
    try {
      const value = await this.request<T>(path, { method: 'POST', headers, body })
      if (pending) this.journal.acknowledge(pending)
      return { value, key: pending?.key, actor, body }
    } catch (e) {
      if (pending) {
        if (
          e instanceof ApiError &&
          e.status >= 400 &&
          e.status < 500 &&
          ![408, 425, 429].includes(e.status)
        ) {
          this.journal.acknowledge(pending)
        } else if (!(e instanceof ApiError)) {
          const unconfirmed = new ApiError(
            0,
            this.journal.survivesReload ? 'command_unconfirmed' : 'command_unconfirmed_in_memory',
          )
          this.unresolved.set(unconfirmed, pending)
          throw unconfirmed
        }
      }
      throw e
    }
  }
  // A completed import stays completed if either optional check is interrupted.
  // Neither diagnostic request can create a ticket or contact the provider.
  async checkReadImport(path: string, input: Record<string, unknown>) {
    if (!this.session || !/^\/api\/v1\/workspaces\/[A-Z2-7]{26}\/projects\/[A-Z2-7]{26}\/tracker\/imports$/.test(path))
      throw new ApiError(403, 'invalid_scope')
    const { value, key, actor, body } = await this.submit<Record<string, unknown>>(path, input, true)
    const ticket = value.ticket
    if (!actor || !key || typeof ticket !== 'string' || !/^[A-Z2-7]{26}$/.test(ticket) ||
        value.observed_revision !== input.observed_revision || value.revision !== 1 ||
        value.tracker_write !== false || value.execution_authorized !== false)
      throw new ApiError(409, 'review_scope')
    const check: ImportCheck = { ticket, replay: false, conflict: false }
    const compare = async (id: string, status: number, result: string) => {
      if (actor !== this.session) return false
      const response = await this.send(path, {
        method: 'POST', body, signal: AbortSignal.timeout(5000),
        headers: {
          'Content-Type': 'application/json', 'Idempotency-Key': id,
          'X-Minka-Import-Check': ticket, 'X-CSRF-Token': actor.csrf,
        },
      })
      if (actor !== this.session || response.status !== status ||
          response.headers.get('X-Minka-Import-Check') !== result) return false
      const checked = await response.json()
      return status === 409 ? checked.code === 'review_current_version' :
        checked.ticket === ticket && checked.revision === 1 && checked.observed_revision === input.observed_revision &&
        checked.execution_authorized === false && checked.tracker_write === false
    }
    try {
      check.replay = await compare(key, 200, 'replay')
      if (check.replay) check.conflict = await compare(crypto.randomUUID(), 409, 'duplicate')
    } catch {
      // Report only the responses observed by this session. Never retry a POST here.
    }
    return { value, check }
  }
  clear() {
    this.session = null
    this.journal.clear()
    this.unresolved = new WeakMap()
  }
}
export const api = '/api/v1'
export const enc = (id: string) => encodeURIComponent(id)
export function scoped(w: string, p: string) {
  return `${api}/workspaces/${enc(w)}/projects/${enc(p)}`
}
// Only opened from an authenticated, project-bound API response. Reject escapes,
// navigation segments, alternate origins and unexpected artifacts.
export function safeReview(url: unknown, prefix: string): url is string {
  if (
    typeof url !== 'string' ||
    !/^\/api\/v1\/workspaces\/[\w-]+\/projects\/[\w-]+$/.test(prefix) ||
    !url.startsWith(prefix + '/tickets/')
  )
    return false
  return /^\/tickets\/[\w-]+\/(?:designs|proposals\/[\w-]+)\/[1-9]\d*\/sha256:[a-f0-9]{64}\/(?:review(?:\.es)?\.html|review-manifest\.json)$/.test(
    url.slice(prefix.length),
  )
}

export type PendingLink = { subject_hint: string; expires: number; confirmation_id: string }
export type Provider = { provider: string; linked: boolean; pending?: PendingLink }

// The Go discovery layer already pins endpoints and verifies the callback.
// Keep the browser's only external navigation equally narrow.
export function authorizationTarget(provider: string, target: string, origin: string): string {
  const url = new URL(target)
  const one = (key: string) => url.searchParams.getAll(key).length === 1 && url.searchParams.get(key)
  const allowed = new Set([
    'response_type', 'client_id', 'state', 'redirect_uri', 'code_challenge', 'code_challenge_method', 'prompt',
  ])
  if (provider !== 'github') {
    allowed.add('scope')
    allowed.add('nonce')
  }
  const ok =
    (provider === 'google' &&
      url.hostname === 'accounts.google.com' &&
      url.pathname === '/o/oauth2/v2/auth') ||
    (provider === 'github' && url.hostname === 'github.com' && url.pathname === '/login/oauth/authorize') ||
    (provider === 'microsoft' &&
      url.hostname === 'login.microsoftonline.com' &&
      /^\/[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}\/oauth2\/v2\.0\/authorize$/.test(url.pathname))
  if (
    !ok ||
    url.protocol !== 'https:' ||
    url.username ||
    url.password ||
    url.port ||
    url.hash ||
    one('response_type') !== 'code' ||
    !one('client_id') ||
    !one('state') ||
    !one('code_challenge') ||
    one('code_challenge_method') !== 'S256' ||
    [...url.searchParams.keys()].some((key) => !allowed.has(key)) ||
    (url.searchParams.has('prompt') && one('prompt') !== 'select_account') ||
    (provider !== 'github' && (one('scope') !== 'openid' || !one('nonce'))) ||
    one('redirect_uri') !== `${origin}${api}/auth/${provider}/callback`
  )
    throw new Error('Invalid authorization target')
  return url.href
}

export function issueURL(
  target: string,
  provider: string,
  scope: string,
  number: string,
  tenant = '',
): string {
  if (!target || !number || !scope) return ''
  if (
    provider === 'github' &&
    /^[\w.-]+\/[\w.-]+$/.test(scope) &&
    scope.split('/').every((p) => !['.', '..'].includes(p)) &&
    /^[1-9]\d*$/.test(number) &&
    target === `https://github.com/${scope}/issues/${number}`
  )
    return target
  if (
    provider === 'jira' &&
    /^[a-z0-9][a-z0-9-]*$/.test(tenant) &&
    /^[A-Z0-9_]+-[1-9]\d*$/.test(number) &&
    number.startsWith(scope + '-') &&
    target === `https://${tenant}.atlassian.net/browse/${number}`
  )
    return target
  if (
    provider === 'linear' &&
    /^https:\/\/linear\.app\/[a-zA-Z0-9_-]+\/issue\/[A-Za-z0-9_-]+-[1-9]\d*$/.test(target) &&
    target.endsWith('/issue/' + number)
  )
    return target
  return ''
}

// The read-only pilot receipt names one exact candidate, one workflow
// attempt and two independent jobs. Suppress partial or mixed-run links.
// Only display explicit, historical staging evidence for the reviewed CAT-18
// candidate. Neither links nor a READY record can enable production controls.
function hasStagedEvidence(value: Record<string, any>) {
  const s = value.stage
  if (
    !s ||
    value.deployment !== 'staged_smoke_verified' ||
    s.basis !== 'github_actions_stage' ||
    s.source_sha !== value.candidate_sha ||
    s.inventory_digest !== value.inventory_digest ||
    s.spec_digest !== value.manifest_digest ||
    s.provider_state !== 'READY' ||
    (s.target !== 'staging' && s.target !== 'production') ||
    s.traffic_promoted !== false ||
    s.live_probe !== false ||
    s.deployment_authorized !== false ||
    s.http_checks !== 25 ||
    s.direct_checks !== 10 ||
    !Number.isSafeInteger(s.run) ||
    s.run < 1 ||
    s.attempt !== 1 ||
    typeof s.deployment_id !== 'string' ||
    !/^dpl_[A-Za-z0-9_-]{1,120}$/.test(s.deployment_id) ||
    typeof s.url !== 'string' ||
    !/^https:\/\/[a-z0-9][a-z0-9-]{1,100}\.vercel\.app$/.test(s.url) ||
    !Number.isSafeInteger(value.completed_at) ||
    value.completed_at <= 0 ||
    !Number.isSafeInteger(s.verified_at) ||
    !Number.isSafeInteger(s.finished_at) ||
    s.verified_at < value.completed_at ||
    s.finished_at < s.verified_at ||
    s.finished_at > 8640000000000
  )
    return false
  if (
    ![
      s.receipt_digest,
      s.approvals_digest,
      s.stage_archive_digest,
      s.smoke_archive_digest,
      s.artifact_digest,
      s.spec_digest,
    ].every((v) => typeof v === 'string' && /^sha256:[a-f0-9]{64}$/.test(v)) ||
    s.stage_archive_digest === s.smoke_archive_digest ||
    s.receipt_digest === value.receipt_digest
  )
    return false
  const run = 'https://github.com/obahamondev/Minka/actions/runs/' + s.run + '/'
  return (
    s.release_url === run + 'attempts/1' &&
    typeof value.actions_url === 'string' &&
    !value.actions_url.startsWith(run)
  )
}

export function receiptLinks(value: Record<string, any> | null, ticket: string) {
  if (!value) return null
  const digest = (v: unknown) => typeof v === 'string' && /^sha256:[a-f0-9]{64}$/.test(v)
  if (ticket === 'CAT-18') {
    if (
      value.checks_kind !== 'catalog_pair' ||
      value.verified_jobs !== 2 ||
      value.passed !== undefined ||
      !digest(value.inventory_digest) ||
      !digest(value.dependency_receipt) ||
      (value.deployment === 'release_pending' ? value.stage !== undefined : !hasStagedEvidence(value))
    )
      return null
  } else if (
    ticket !== 'PILOT-42' ||
    value.stage !== undefined ||
    value.passed !== 3 ||
    value.checks_kind !== undefined
  )
    return null
  if (
    value.ci !== 'verified' ||
    value.source !== 'operator_observation' ||
    !digest(value.receipt_digest) ||
    !/^[a-f0-9]{40}$/.test(value.candidate_sha)
  )
    return null
  const root = 'https://github.com/obahamondev/Minka/'
  const run =
    /^https:\/\/github\.com\/obahamondev\/Minka\/actions\/runs\/([1-9]\d*)\/attempts\/[1-9]\d*$/.exec(
      value.actions_url,
    )
  if (!run || value.commit_url !== root + 'commit/' + value.candidate_sha) return null
  const jobs = root + 'actions/runs/' + run[1] + '/job/'
  const valid = (u: unknown) =>
    typeof u === 'string' && u.startsWith(jobs) && /^[1-9]\d*$/.test(u.slice(jobs.length))
  if (!valid(value.build_url) || !valid(value.qa_url) || value.build_url === value.qa_url) return null
  return { Commit: value.commit_url, Actions: value.actions_url, Build: value.build_url, QA: value.qa_url }
}
