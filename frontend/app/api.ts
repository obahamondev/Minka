import type { Session } from './types'
export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    public requestId: string = '',
  ) {
    super(`${code} (${status})`)
  }
}
export class Client {
  session: Session | null = null
  failed: { path: string; body: string; key: string } | null = null
  async request<T>(path: string, init: RequestInit = {}): Promise<T> {
    // APIs and exported review documents always stay on the same origin.
    if (!path.startsWith('/api/v1/') || path.startsWith('//')) throw new Error('Invalid API path')
    const res = await fetch(path, {
      ...init,
      mode: 'same-origin',
      credentials: 'same-origin',
      cache: 'no-store',
      redirect: 'error',
    })
    if (!res.ok) {
      let error: Record<string, string> = {}
      try {
        error = await res.json()
      } catch {}
      if (res.status === 401) this.session = null
      throw new ApiError(
        res.status,
        error.code || 'request_failed',
        error.request_id || res.headers.get('X-Request-ID') || '',
      )
    }
    return res.json() as Promise<T>
  }
  get<T>(path: string, signal?: AbortSignal) {
    return this.request<T>(path, { signal })
  }
  async post<T>(path: string, input: unknown, auth = true): Promise<T> {
    const body = JSON.stringify(input)
    const key =
      this.failed?.path === path && this.failed.body === body ? this.failed.key : crypto.randomUUID()
    const headers: Record<string, string> = { 'Content-Type': 'application/json', 'Idempotency-Key': key }
    if (auth && this.session) headers['X-CSRF-Token'] = this.session.csrf
    try {
      const value = await this.request<T>(path, { method: 'POST', headers, body })
      this.failed = null
      return value
    } catch (e) {
      if (!auth || (e instanceof ApiError && e.status < 500)) this.failed = null
      else this.failed = { path, body, key }
      throw e
    }
  }
  clear() {
    this.session = null
    this.failed = null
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
    (provider !== 'github' && !one('nonce')) ||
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
export function receiptLinks(value?: Record<string, any> | null) {
  if (
    !value ||
    value.ci !== 'verified' ||
    value.source !== 'operator_observation' ||
    value.passed !== 3 ||
    !/^sha256:[a-f0-9]{64}$/.test(value.receipt_digest) ||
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
