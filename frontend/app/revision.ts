// Fragments contain only a public routing tuple and the immutable revision pin.
// A link never selects a tenant on the server, carries a session or authorizes a write.
export type RevisionView = 'board' | 'knowledge' | 'threads'
export type RevisionPin = {
  workspace: string
  project: string
  ticket: string
  revision: number
  digest: string
  view: RevisionView
}
const route =
  /^#\/workspaces\/([A-Za-z0-9][\w-]{0,199})\/projects\/([A-Za-z0-9][\w-]{0,199})\/tickets\/([A-Za-z0-9][\w-]{0,199})\/revisions\/([1-9]\d{0,15})\/(sha256:[a-f0-9]{64})\/(board|knowledge|threads)$/
export function readRevision(fragment: string): RevisionPin | null {
  const m = fragment.match(route)
  if (!m || m[0] !== fragment || !Number.isSafeInteger(Number(m[4]))) return null
  return {
    workspace: m[1]!,
    project: m[2]!,
    ticket: m[3]!,
    revision: Number(m[4]),
    digest: m[5]!,
    view: m[6] as RevisionView,
  }
}
export function revisionHref(ticket: any, view: RevisionView): string {
  const s = ticket?.scope
  if (!s || !Number.isSafeInteger(s.revision)) return ''
  const url = `#/workspaces/${s.workspace}/projects/${s.project}/tickets/${s.ticket}/revisions/${s.revision}/${ticket.revision_digest}/${view}`
  const pin = readRevision(url)
  return pin && matchesRevision(pin, ticket) ? url : ''
}
export function matchesRevision(pin: RevisionPin, ticket: any): boolean {
  const scope = ticket?.scope
  return (
    !!scope &&
    scope.ticket === pin.ticket &&
    scope.workspace === pin.workspace &&
    scope.project === pin.project &&
    scope.revision === pin.revision &&
    ticket.revision_digest === pin.digest
  )
}
export function linkInProject(
  pin: RevisionPin,
  snap: { workspace: string; project: string; tickets: { ticket: string; revision: number }[] } | null,
): boolean {
  return (
    !!snap &&
    snap.workspace === pin.workspace &&
    snap.project === pin.project &&
    snap.tickets.some((t) => t.ticket === pin.ticket && t.revision >= pin.revision)
  )
}
