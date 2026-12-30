import { sha256 } from './integrity'

type Copy = [string, string, string]
type Slide = { slug: string; en: Copy; es: Copy; image: string }
export type ConsoleRecord = {
  revision: string | null
  run: [string, string] | null
  checks: number
  posts: number
  creatorDecision: number
  events: [number, number]
  statuses: [number, number, number, number]
  slides: Slide[]
}

// Corruption check within a reading copy. The external Actions artifact and
// its published digest, not this embedded checksum, establish provenance.
export async function readRecord(body: string, digest: string, revision: string) {
  if (!body || body.length > 8_000_000 || (await sha256(body)) !== 'sha256:' + digest) return null
  const record: ConsoleRecord = JSON.parse(body)
  const { run, events, statuses, slides, checks, posts } = record
  if (record.revision !== (revision || null)) return null
  if (
    run !== null &&
    (!/^[a-f0-9]{40}$/.test(revision) ||
      !Array.isArray(run) ||
      run.length !== 2 ||
      !run.every((id) => typeof id === 'string' && /^[1-9][0-9]{0,17}$/.test(id)))
  )
    return null
  if (
    !Number.isSafeInteger(checks) ||
    checks < 1 ||
    posts !== 1 ||
    record.creatorDecision !== 403 ||
    !Array.isArray(events) ||
    events.length !== 2 ||
    !events.every(Number.isSafeInteger) ||
    events[0] < 1 ||
    events[1] <= events[0]
  )
    return null
  if (!Array.isArray(statuses) || statuses.length !== 4 || statuses.some((n) => n !== 403 && n !== 404))
    return null
  const names = ['overview', 'impact', 'independent', 'inbox', 'recorded', 'diff', 'metrics']
  if (!Array.isArray(slides) || slides.length !== names.length) return null
  for (const [i, s] of slides.entries()) {
    if (s.slug !== names[i] || typeof s.image !== 'string' || !/^iVBORw0KGgo[a-zA-Z0-9+/]+=*$/.test(s.image))
      return null
    for (const copy of [s.en, s.es])
      if (
        !Array.isArray(copy) ||
        copy.length !== 3 ||
        !copy.every((v) => typeof v === 'string' && v.length < 600)
      )
        return null
  }
  return record
}
