export type SequenceChange = 'ignore' | 'advance' | 'refresh' | 'reconcile'

// EventSource carries hints, never authorization. A gap, non-integer or
// unexpected scope cannot advance the project cursor.
export function sequenceChange(
  current: number,
  observed: number,
  event: unknown,
  workspace: string,
  project: string,
): SequenceChange {
  if (!event || typeof event !== 'object') return 'reconcile'
  const hint = event as Record<string, unknown>
  const n = hint.sequence
  if (
    hint.workspace !== workspace ||
    hint.project !== project ||
    typeof n !== 'number' ||
    !Number.isSafeInteger(n) ||
    n < 1
  )
    return 'reconcile'
  if (n <= current) return 'ignore'
  if (n !== current + 1) return 'reconcile'
  return observed >= n ? 'advance' : 'refresh'
}

// A burst may advance the target but never postpones the first scheduled
// read. When a hint lands during a read, its completion calls this again.
export function needsRead(
  observed: number,
  target: number,
  connected: boolean,
  busy: boolean,
  scheduled: boolean,
) {
  return connected && !busy && !scheduled && target > observed
}
