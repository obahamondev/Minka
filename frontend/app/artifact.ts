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

// The API revalidates all ten artifacts and actor rights. The browser also
// checks the manifest bytes and the selected reader. Never insert that HTML
// into the application origin's DOM or keep a copy in client storage.
export async function verifyReview(r: Inbox, base: string, lang: Locale, signal: AbortSignal) {
  const target = reviewTarget(r, base, lang)
  if (!target) throw Error('invalid_review_binding')
  const { manifest, digest, filename, reader, workspace, project, ticket, revision, source } = target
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
