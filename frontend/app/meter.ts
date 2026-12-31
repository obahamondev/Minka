import type { Obj, Snapshot, TicketRow } from './types'

export type Meter = TicketRow & { measurement?: Obj | null }
export type Page = Snapshot & { format: string; observed_at: number; tickets: Meter[] }
export type Reading = { rows: Meter[]; through: number }

export function numberOrNull(value: unknown): number | null {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0 ? value : null
}

// A composite report must cover exactly the current authorized snapshot.
// Sequence alone is not a run version. A worker can advance independently
// of the project cursor while a second page is being loaded.
export function reconcile(snapshot: Snapshot, pages: Page[]): Reading | null {
  if (!pages.length || pages.length > 100) return null
  const through = pages[0]!.observed_at
  if (!numberOrNull(through)) return null
  const rows: Meter[] = []
  const seen = new Set<string>()
  for (const [index, p] of pages.entries()) {
    if (
      p.format !== 'minka.project.metrics.v1' ||
      p.workspace !== snapshot.workspace ||
      p.project !== snapshot.project ||
      p.role !== snapshot.role ||
      p.version !== snapshot.version ||
      p.sequence !== snapshot.sequence ||
      p.cursor !== snapshot.cursor ||
      !Array.isArray(p.tickets) ||
      p.tickets.length > 100 ||
      numberOrNull(p.observed_at) === null ||
      p.observed_at < through ||
      (index < pages.length - 1 ? !p.next_after || p.next_after !== p.tickets.at(-1)?.ticket : !!p.next_after)
    )
      return null
    for (const row of p.tickets) {
      const pin = snapshot.tickets[rows.length]
      if (
        !pin ||
        !row.ticket ||
        seen.has(row.ticket) ||
        pin.ticket !== row.ticket ||
        pin.creator !== row.creator ||
        pin.revision !== row.revision ||
        pin.policy_version !== row.policy_version ||
        pin.policy_digest !== row.policy_digest ||
        pin.run_id !== row.run_id ||
        pin.run_version !== row.run_version ||
        pin.run_state !== row.run_state ||
        pin.admission !== row.admission ||
        pin.phase !== row.phase ||
        pin.execution !== row.execution ||
        pin.worker_authorized !== row.worker_authorized
      )
        return null
      if (row.measurement) {
        const pilot = row.execution === 'portable_observation'
        if (
          row.measurement.revision !== row.revision ||
          row.measurement.scope !== (pilot ? 'pilot_revision' : 'current_revision') ||
          row.usage?.scope !== (pilot ? 'pilot_revision' : 'ticket_all_revisions')
        )
          return null
      } else if (row.run_id || row.usage || row.execution === 'portable_observation') return null
      seen.add(row.ticket)
      rows.push(row)
    }
  }
  return rows.length === snapshot.tickets.length ? { rows, through } : null
}

function measured(values: unknown[]) {
  let count = 0,
    sum = 0
  for (const value of values) {
    const n = numberOrNull(value)
    if (n === null) continue
    sum += n
    if (!Number.isSafeInteger(sum)) return { count: 0, value: null }
    count++
  }
  return { count, value: count ? sum : null }
}

export function rollup(rows: Meter[], through: number, days: number) {
  const start = through - days * 86400
  const closed = rows.flatMap((row) => {
    const d = row.measurement?.delivery
    if (
      row.execution === 'portable_observation' ||
      !d ||
      numberOrNull(d.closed_at) === null ||
      d.closed_at < start ||
      d.closed_at > through
    )
      return []
    return [d]
  })
  function mean(key: string) {
    const result = measured(closed.map((d) => d[key]))
    return { ...result, value: result.value === null ? null : result.value / result.count }
  }
  function usage(key: string) {
    return measured(rows.map((t) => (t.usage?.incomplete && key === 'tokens' ? null : t.usage?.[key])))
  }
  return {
    tickets: rows.length,
    queued: rows.filter((t) => t.run_state === 'queued').length,
    active: rows.filter((t) => t.run_state === 'running').length,
    waiting: rows.filter((t) => t.run_state === 'waiting' || t.run_state === 'reconcile').length,
    stopped: rows.filter(
      (t) => t.execution !== 'portable_observation' && (!t.worker_authorized || t.run_state === 'blocked'),
    ).length,
    closed: closed.length,
    lead: mean('lead_seconds'),
    cycle: mean('cycle_seconds'),
    tokens: usage('tokens'),
    spent: usage('settled_usd_micros'),
    reserved: usage('reserved_usd_micros'),
    holds: measured(rows.map((t) => t.usage?.unsettled_operations)),
    remaining: measured(rows.map((t) => t.measurement?.remaining_tokens)),
  }
}
