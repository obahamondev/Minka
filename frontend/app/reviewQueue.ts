import type { Client } from './api'
import type { ReviewIndex, ReviewRef, Inbox } from './types'

const digest = /^sha256:[a-f0-9]{64}$/
const slug = /^[\w-]+$/
const scoped = /^\/api\/v1\/workspaces\/[\w-]+\/projects\/[\w-]+$/
type Source = Pick<Client, 'get'>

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
    new Set(page.requests.map((row) => row.id)).size !== page.requests.length
  )
    throw Error('invalid_index')
  return page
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
