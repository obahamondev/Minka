import type { Inbox } from './types'

const digestPattern = /^sha256:[0-9a-f]{64}$/
const projectPath = /^\/api\/v1\/workspaces\/([\w-]+)\/projects\/([\w-]+)$/
type Locale = 'en' | 'es'

export function hasPackage(r: Inbox) {
  return r.kind === 'design' || r.proposal?.package != null
}

// Rebuild the three permitted URLs from the exact review. A valid document
// in the same workspace can still belong to the wrong ticket or decision.
export function reviewTarget(r: Inbox, base: string, lang: Locale) {
  const m = projectPath.exec(base)
  if (
    !hasPackage(r) ||
    !m ||
    !/^[\w-]+$/.test(r.ticket) ||
    !/^[\w-]+$/.test(r.id) ||
    !Number.isSafeInteger(r.revision) ||
    r.revision < 1
  )
    return null
  const initial = r.kind === 'design'
  const doc = initial ? r.proposal : r.proposal.package
  const rev = r.revision + (initial ? 0 : 1)
  const digest = doc?.manifest_digest
  if (
    !Number.isSafeInteger(rev) ||
    !digestPattern.test(digest) ||
    !digestPattern.test(doc?.spec_digest) ||
    doc.links?.manifest !== digest ||
    (!initial && doc.diff?.after !== digest)
  )
    return null
  const mode = initial ? 'designs' : 'proposals/' + r.id
  const path = `${base}/tickets/${r.ticket}/${mode}/${rev}/${digest}/`
  if (
    doc.links?.manifest_url !== path + 'review-manifest.json' ||
    doc.links?.reader !== path + 'review.html' ||
    doc.links?.reader_es !== path + 'review.es.html'
  )
    return null
  const filename = lang === 'es' ? 'review.es.html' : 'review.html'
  return {
    manifest: doc.links.manifest_url as string,
    archive: path + 'review.zip',
    reader: path + filename,
    filename,
    revision: rev,
    digest: digest as string,
    source: doc.spec_digest as string,
    workspace: m[1],
    project: m[2],
    ticket: r.ticket,
  }
}

function readerBytes(digest: string, signal: AbortSignal) {
  async function bytes(url: string, expected: string, media: string) {
    const response = await fetch(url, {
      credentials: 'same-origin',
      mode: 'same-origin',
      cache: 'no-store',
      redirect: 'error',
      signal,
    })
    if (
      response.status !== 200 ||
      response.headers.get('x-minka-manifest') !== digest ||
      response.headers.get('x-minka-digest') !== expected ||
      response.headers.get('content-type')?.split(';')[0] !== media
    )
      throw Error('invalid_review_response')
    const data = await response.arrayBuffer()
    if (!data.byteLength || data.byteLength > 256 * 1024) throw Error('invalid_review_length')
    const sum = await crypto.subtle.digest('SHA-256', data)
    if (
      'sha256:' + Array.from(new Uint8Array(sum), (b) => b.toString(16).padStart(2, '0')).join('') !==
      expected
    )
      throw Error('review_digest_mismatch')
    return data
  }
  return bytes
}
// The API revalidates all ten artifacts and actor rights. The browser also
// checks the manifest bytes and the selected reader. Never insert that HTML
// into the application origin's DOM or keep a copy in client storage.
export async function verifyReview(r: Inbox, base: string, lang: Locale, signal: AbortSignal) {
  const target = reviewTarget(r, base, lang)
  if (!target) throw Error('invalid_review_binding')
  const { manifest, digest, filename, reader, workspace, project, ticket, revision, source } = target
  const bytes = readerBytes(digest, signal)
  const index = JSON.parse(
    new TextDecoder('utf-8', { fatal: true }).decode(await bytes(manifest, digest, 'application/json')),
  )
  const scope = index?.scope
  const entry = index?.artifacts?.[filename]
  if (
    index?.schema !== 'design-review.v1' ||
    index.renderer !== 'minka-design.v1' ||
    index.status !== 'planned' ||
    index.spec_digest !== source ||
    scope?.workspace !== workspace ||
    scope?.project !== project ||
    scope?.ticket !== ticket ||
    scope?.revision !== 'r' + revision ||
    index.artifacts?.['architecture.json']?.sha256 !== source ||
    entry?.media_type !== 'text/html' ||
    !digestPattern.test(entry?.sha256)
  )
    throw Error('invalid_review_manifest')
  const page = await bytes(reader, entry.sha256, 'text/html')
  if (page.byteLength !== entry.bytes) throw Error('invalid_review_length')
  signal.throwIfAborted()
  return digest
}

// Only offer a private, editable copy of an existing manual review. No
// authority, gate decision or evidence migrates to the next revision.
export async function designDraft(
  base: string,
  ticket: string,
  revision: number,
  digest: string,
  criteria: string[],
  signal: AbortSignal,
) {
  const m = projectPath.exec(base)
  if (
    !m ||
    !/^[\w-]+$/.test(ticket) ||
    !Number.isSafeInteger(revision + 1) ||
    revision < 1 ||
    !digestPattern.test(digest)
  )
    throw Error('invalid_review_binding')
  const path = `${base}/tickets/${ticket}/designs/${revision}/${digest}/`
  const bytes = readerBytes(digest, signal)
  const decode = (b: ArrayBuffer) =>
    JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(b), (_key, val) => {
      if (typeof val === 'number' && !Number.isSafeInteger(val)) throw Error('unsafe_value')
      return val
    })
  const index = decode(await bytes(path + 'review-manifest.json', digest, 'application/json'))
  const scope = index?.scope
  const entry = index?.artifacts?.['architecture.json']
  if (
    index?.schema !== 'design-review.v1' ||
    index.renderer !== 'minka-design.v1' ||
    index.status !== 'planned' ||
    scope?.workspace !== m[1] ||
    scope?.project !== m[2] ||
    scope?.ticket !== ticket ||
    scope?.revision !== 'r' + revision ||
    entry?.media_type !== 'application/json' ||
    !digestPattern.test(entry?.sha256) ||
    entry.sha256 !== index.spec_digest
  )
    throw Error('invalid_review_manifest')
  const raw = await bytes(path + 'architecture.json', entry.sha256, 'application/json')
  if (raw.byteLength !== entry.bytes) throw Error('invalid_review_length')
  const draft = decode(raw)
  if (
    draft?.Project !== scope.project ||
    draft.Revision !== scope.revision ||
    !Array.isArray(draft.Criteria) ||
    (criteria.length && criteria.length !== draft.Criteria.length)
  )
    throw Error('invalid_revision')
  draft.Revision = 'r' + (revision + 1)
  for (const [i, expected] of criteria.entries()) {
    const criterion = draft.Criteria[i]
    if (
      criterion?.ID !== 'AC-' + String(i + 1).padStart(2, '0') ||
      typeof expected !== 'string' ||
      !expected.trim()
    )
      throw Error('invalid_criterion')
    criterion.Expected = expected
  }
  signal.throwIfAborted()
  return JSON.stringify(draft, null, 2)
}

export type DownloadTarget = { archive: string; digest: string; revision: number }
export function designTarget(
  base: string,
  ticket: string,
  revision: number,
  links: Record<string, unknown>,
): DownloadTarget | null {
  const digest = links?.manifest
  if (
    !projectPath.test(base) ||
    typeof ticket !== 'string' ||
    !/^[\w-]+$/.test(ticket) ||
    !Number.isSafeInteger(revision) ||
    revision < 1 ||
    typeof digest !== 'string' ||
    !digestPattern.test(digest)
  )
    return null
  const path = `${base}/tickets/${ticket}/designs/${revision}/${digest}/`
  if (
    links.reader !== path + 'review.html' ||
    links.reader_es !== path + 'review.es.html' ||
    links.manifest_url !== path + 'review-manifest.json'
  )
    return null
  return { archive: path + 'review.zip', digest, revision }
}

// The transport hash protects the download. The operator command verifies
// each inner file against the independently pinned manifest offline.
export async function archiveBytes(target: DownloadTarget, signal: AbortSignal) {
  const { archive, digest, revision } = target
  const pattern =
    /^\/api\/v1\/workspaces\/[\w-]+\/projects\/[\w-]+\/tickets\/[\w-]+\/(?:designs|proposals\/[\w-]+)\/([1-9]\d*)\/(sha256:[a-f0-9]{64})\/review\.zip$/
  const match = pattern.exec(archive)
  if (!match || match[1] !== String(revision) || match[2] !== digest) throw Error('invalid_archive_target')
  const response = await fetch(archive, {
    credentials: 'same-origin',
    mode: 'same-origin',
    cache: 'no-store',
    redirect: 'error',
    signal,
  })
  const expected = response.headers.get('x-minka-digest')
  if (
    response.status !== 200 ||
    response.headers.get('x-minka-manifest') !== digest ||
    response.headers.get('content-type') !== 'application/zip' ||
    !expected ||
    !digestPattern.test(expected) ||
    !response.body
  )
    throw Error('invalid_archive_headers')
  const stream = response.body.getReader()
  const data: Uint8Array<ArrayBuffer>[] = []
  let count = 0
  for (;;) {
    const chunk = await stream.read()
    if (chunk.done) break
    count += chunk.value.byteLength
    if (count > 8 * 1024 * 1024) {
      await stream.cancel()
      throw Error('invalid_archive_size')
    }
    data.push(chunk.value.slice())
  }
  const file = new Blob(data, { type: 'application/zip' })
  const bytes = await file.arrayBuffer()
  const sum = await crypto.subtle.digest('SHA-256', bytes)
  if (
    !count ||
    'sha256:' + Array.from(new Uint8Array(sum), (b) => b.toString(16).padStart(2, '0')).join('') !== expected
  )
    throw Error('invalid_archive_digest')
  signal.throwIfAborted()
  return { file, checksum: expected }
}
