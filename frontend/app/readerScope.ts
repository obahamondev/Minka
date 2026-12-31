import type { Obj } from './types'

// UI guard for a single-issue reader. Only the server can establish authority.
// A local deadline says nothing about upstream token expiry or broader grants.
const integer = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v) && v > 0

function bounded(value: Obj | undefined, nowMs: number) {
  // The private session reader has a stricter 30-minute limit than general
  // grants. Keep past timestamps so the UI can explain an expired session.
  return Number.isSafeInteger(nowMs) && nowMs >= 0 &&
    integer(value?.issue_number) && integer(value?.read_until) &&
    value.read_until <= Math.floor(nowMs / 1000) + 1800
}

export function privateRegistration(options: Obj[], nowMs = Date.now()) {
  if (!Array.isArray(options) || options.length !== 1) return false
  const b = options[0]
  return !!b && b.provider === 'github' && b.setup?.provider === 'github' &&
    b.create_configured === false && b.show_titles === false &&
    b.setup.create === 'not_configured' && b.setup.repository_pinned === true &&
    b.repository === b.scope && typeof b.scope === 'string' && !!b.scope &&
    typeof b.branch === 'string' && !!b.branch && typeof b.base_sha === 'string' &&
    /^[a-f0-9]{40}$/.test(b.base_sha) && bounded(b.setup, nowMs)
}

export function privateLink(link: Obj, nowMs = Date.now()) {
  if (link.provider !== 'github' || !bounded(link, nowMs) || link.create_configured !== false ||
      typeof link.scope !== 'string' || !link.scope) return false
  if (link.status !== 'verified') return true
  const receipt = link.verified
  return !!link.probe_id && integer(link.expires) && link.expires <= link.read_until &&
    receipt?.provider === 'github' && receipt.scope === link.scope &&
    Array.isArray(receipt.verified_reads) && receipt.verified_reads.length === 3 &&
    ['metadata', 'issues', 'contents'].every(read => receipt.verified_reads.includes(read))
}

export function privatePage(page: Obj, issue: number) {
  return integer(issue) && Array.isArray(page?.items) && page.items.length <= 1 && page.more === false &&
    !page.next_offset && page.items.every(row => row && (row.number === String(issue) || row.number === issue) && !row.title)
}
