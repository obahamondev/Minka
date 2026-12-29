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
    const res = await fetch(path, { credentials: 'same-origin', cache: 'no-store', ...init })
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
export const safeReview = (url: any, prefix: string) =>
  (typeof url === 'string' &&
    url.startsWith(prefix + '/tickets/') &&
    !url.startsWith('//') &&
    url.includes('/designs/')) ||
  (typeof url === 'string' && url.startsWith(prefix + '/tickets/') && url.includes('/proposals/'))
