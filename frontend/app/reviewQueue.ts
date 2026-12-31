import type { Client } from './api'
import type { ReviewIndex, ReviewRef, Inbox, TicketRow, ReviewMoment } from './types'

const digest = /^sha256:[a-f0-9]{64}$/
const slug = /^[\w-]+$/
const scoped = /^\/api\/v1\/workspaces\/[\w-]+\/projects\/[\w-]+$/
type Source = Pick<Client, 'get'>
const validDeadline = (n: number) => Number.isSafeInteger(n) && n > 0 && n <= 8640000000000

export async function readIndex(
  client: Source,
  base: string,
  cursor: string,
  offset = 0,
  prior?: ReviewIndex,
) {
  if (
    !scoped.test(base) ||
    !cursor ||
    !Number.isSafeInteger(offset) ||
    offset < 0 ||
    (offset && !prior) ||
    (prior &&
      (prior.cursor !== cursor || !digest.test(prior.pin) || offset >= prior.total || offset % prior.limit))
  )
    throw Error('invalid_page')
  const query = new URLSearchParams({ at: cursor })
  if (prior) {
    query.set('offset', String(offset))
    query.set('pin', prior.pin)
  }
  const page = await client.get<ReviewIndex>(base + '/inbox/index?' + query)
  if (
    page.cursor !== cursor ||
    !digest.test(page.pin) ||
    page.offset !== offset ||
    (prior && (page.pin !== prior.pin || page.limit !== prior.limit || page.total !== prior.total)) ||
    ![page.limit, page.total, page.pending, page.as_of, page.next_expiry].every(
      (x) => Number.isSafeInteger(x) && x >= 0,
    ) ||
    !page.limit ||
    page.pending > page.total ||
    !Array.isArray(page.requests) ||
    page.requests.length !== Math.min(page.total - offset, page.limit) ||
    page.requests.some((row) => !validDeadline(row.expires)) ||
    new Set(page.requests.map((row) => row.id)).size !== page.requests.length
  )
    throw Error('invalid_index')
  return page
}

// The server projects the same ledger rows as Threads. Equal timestamps
// are valid because events have second precision. Sequence determines order.
function validHistory(item: Inbox) {
  const h = item.history
  if (!h || typeof h.title !== 'string' || !h.title.trim() || !digest.test(h.revision_digest)) return false
  const { requested, decided } = h
  const valid = (event: ReviewMoment) =>
    !!event &&
    Number.isSafeInteger(event.sequence) &&
    event.sequence > 0 &&
    validDeadline(event.occurred) &&
    event.occurred < item.expires
  if (!valid(requested)) return false
  const done = ['approved', 'rejected', 'answered'].includes(item.status)
  if (!done) return decided === undefined
  return (
    !!decided &&
    valid(decided) &&
    decided.sequence > requested.sequence &&
    decided.occurred >= requested.occurred
  )
}

export async function readReview(client: Source, base: string, cursor: string, r: ReviewRef) {
  if (
    !scoped.test(base) ||
    !cursor ||
    !/^[\w-]{26}$/.test(r.id) ||
    !slug.test(r.ticket) ||
    !Number.isSafeInteger(r.revision) ||
    r.revision < 1 ||
    !digest.test(r.subject)
  )
    throw Error('invalid_request')
  const detail = await client.get<Inbox & { allowed_decisions: string[] }>(
    base + '/inbox/' + r.id + '?at=' + encodeURIComponent(cursor),
  )
  if (
    detail.id !== r.id ||
    detail.ticket !== r.ticket ||
    detail.subject !== r.subject ||
    detail.revision !== r.revision ||
    !validDeadline(detail.expires) ||
    !validHistory(detail) ||
    ('expires' in r && detail.expires !== r.expires) ||
    ('author' in r && detail.author !== r.author) ||
    ('kind' in r && detail.kind !== r.kind) ||
    !Array.isArray(detail.allowed_decisions) ||
    detail.allowed_decisions.some((d) => !['approve', 'reject', 'answer'].includes(d)) ||
    (detail.status !== 'pending' && detail.allowed_decisions.length)
  )
    throw Error('stale_review')
  return detail
}

// A missing reply is resolved only by the freshly authorized, final record
// of this same actor, exact immutable subject and complete answer.
export function recordedDecision(
  ref: ReviewRef,
  actor: string,
  body: Record<string, unknown>,
  item: Inbox & { allowed_decisions: string[] },
) {
  const state =
    body.decision === 'approve'
      ? 'approved'
      : body.decision === 'reject'
        ? 'rejected'
        : body.decision === 'answer'
          ? 'answered'
          : ''
  const value = item.answer
  return !!(
    state &&
    actor &&
    item.responder === actor &&
    item.id === ref.id &&
    item.ticket === ref.ticket &&
    item.subject === ref.subject &&
    item.revision === ref.revision &&
    item.status === state &&
    item.allowed_decisions.length === 0 &&
    value &&
    body.subject === ref.subject &&
    body.revision === ref.revision &&
    typeof body.reason === 'string' &&
    body.reason.trim() &&
    typeof body.answer === 'string' &&
    ['subject', 'revision', 'decision', 'reason', 'answer', 'manifest_digest'].every(
      (key) => body[key] === value[key],
    )
  )
}

// The list has no ticket title. Join only the exact revision from the same
// project snapshot. Never label a past decision with a later revision's title.
export function reviewTitle(ref: ReviewRef, titles: ReadonlyMap<string, TicketRow>) {
  const row = titles.get(ref.ticket)
  return row?.ticket === ref.ticket && row.revision === ref.revision ? row.title : ''
}

// Describe the server's existing permissions. No state in this projection
// supplies a permission, extends a deadline or submits a decision.
export function reviewHint(r: Inbox, actor: string, options: string[], fresh: boolean) {
  if (!fresh) return 'sync'
  if (r.status === 'expired' || r.status === 'superseded') return r.status
  if (r.status !== 'pending') return 'history'
  if (r.kind === 'needs_input') {
    if (r.author !== actor) return 'waiting'
    return options.includes('answer') ? 'input' : 'readOnly'
  }
  if (r.author === actor) return 'independent'
  if (options.includes('approve')) return 'review'
  return options.includes('reject') ? 'rejectOnly' : 'readOnly'
}

// Project only bound public fields from the existing decision record. A
// mismatched answer is not evidence for this subject, even in read-only UI.
export function recordedOutcome(r: Inbox) {
  const a = r.answer
  const action =
    r.status === 'approved'
      ? 'approve'
      : r.status === 'rejected'
        ? 'reject'
        : r.status === 'answered'
          ? 'answer'
          : ''
  if (
    !action ||
    !a ||
    !r.responder ||
    !r.author ||
    a.decision !== action ||
    a.subject !== r.subject ||
    !digest.test(r.subject) ||
    a.revision !== r.revision ||
    typeof a.reason !== 'string' ||
    !a.reason.trim()
  )
    return null
  if (action === 'answer') {
    if (
      r.kind !== 'needs_input' ||
      r.responder !== r.author ||
      typeof a.answer !== 'string' ||
      !a.answer.trim() ||
      a.manifest_digest !== undefined
    )
      return null
    return { reason: a.reason, reply: a.answer }
  }
  if (!['change', 'design'].includes(r.kind) || r.responder === r.author || a.answer !== '') return null
  const packageReview = r.kind === 'design' ? r.proposal : r.proposal?.package
  if (action === 'approve' && (r.kind === 'design' || packageReview != null)) {
    if (!digest.test(a.manifest_digest) || a.manifest_digest !== packageReview?.manifest_digest) return null
  } else if (a.manifest_digest !== undefined) return null
  return { reason: a.reason, reply: '' }
}
