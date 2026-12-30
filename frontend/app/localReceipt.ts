import type { Entry } from './local'

export async function hashBytes(bytes: ArrayBuffer) {
  const hash = new Uint8Array(await crypto.subtle.digest('SHA-256', bytes))
  return 'sha256:' + Array.from(hash, (b) => b.toString(16).padStart(2, '0')).join('')
}

export async function readPinnedJSON(url: string, signal: AbortSignal) {
  const response = await fetch(url, {
    method: 'GET',
    signal,
    credentials: 'same-origin',
    mode: 'same-origin',
    cache: 'no-store',
    redirect: 'error',
  })
  if (response.status !== 200 || response.headers.get('content-type') !== 'application/json')
    throw Error('unavailable')
  const bytes = await response.arrayBuffer()
  if (!bytes.byteLength || bytes.byteLength > 512 * 1024) throw Error('invalid_size')
  const digest = await hashBytes(bytes)
  if (response.headers.get('x-minka-sha256') !== digest) throw Error('digest_mismatch')
  const doc: unknown = JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(bytes))
  return { digest, doc }
}

export async function evidenceFor(entry: Entry, url: string, signal: AbortSignal) {
  const t = entry.ticket
  if (!url.endsWith(`/artifacts/${t.id}/${t.version}/${entry.subject}/evidence.json`))
    throw Error('wrong_ticket')
  const { digest, doc } = await readPinnedJSON(url, signal)
  const receipt = doc as Entry & {
    mode: string
    usage: {
      source: string
      model_calls: number
      tokens: number
      usd: null
      additional_cloud_budget_usd: number
    }
  }
  const events = entry.events.slice(0, t.version)
  if (
    receipt.mode !== 'local-review-v1' ||
    receipt.usage?.source !== 'controller_template' ||
    receipt.usage?.model_calls !== 0 ||
    receipt.usage?.tokens !== 0 ||
    receipt.usage?.usd !== null ||
    receipt.usage?.additional_cloud_budget_usd !== 0 ||
    JSON.stringify(receipt.ticket) !== JSON.stringify(t) ||
    JSON.stringify(receipt.delivery) !== JSON.stringify(entry.delivery) ||
    JSON.stringify(receipt.events) !== JSON.stringify(events) ||
    events.length !== t.version ||
    events.at(-1)?.subject !== entry.subject ||
    events.some((e, i) => e.version !== i + 1 || e.previous !== events[i - 1]?.hash)
  )
    throw Error('different_snapshot')
  return digest
}

// Read-only. Ask the local controller to re-read the immutable decisions and
// artifacts, then compare the actual exported bytes to this open snapshot.
// This proves local consistency only. It grants no identity or deployment.
export async function checkReceipt(entry: Entry, url: string, signal: AbortSignal) {
  const t = entry.ticket
  const sha = t.candidate?.Head
  const probes = t.launch.checks
  if (
    !entry.current ||
    t.stage !== 'rolled_back' ||
    t.problem ||
    !t.launch.closed ||
    !sha ||
    t.build?.SHA !== sha ||
    t.qa?.SHA !== sha ||
    t.build.Exit !== 0 ||
    t.qa.Exit !== 0 ||
    t.qa.Passed !== 3 ||
    !t.package ||
    !t.validation_image ||
    !entry.delivery ||
    entry.delivery.controller !== t.profile.operator ||
    entry.delivery.cloud_authorized !== false ||
    !probes ||
    probes.length !== 3 ||
    probes.some(
      (p, i) => p.request !== t.design.checks[i]?.request || p.status !== t.design.checks[i]?.status,
    )
  )
    throw Error('incomplete')
  const digest = await evidenceFor(entry, url, signal)
  const events = entry.events.slice(0, t.version)
  for (const [decision, action] of [
    [t.approval, 'spec_approved'],
    [t.release, 'local_release_approved'],
  ] as const) {
    if (!decision || decision.at >= decision.expires || decision.actor !== 'reviewer')
      throw Error('missing_decision')
    const event = events[decision.version]
    if (
      events[decision.version - 1]?.subject !== decision.subject ||
      event?.actor !== decision.actor ||
      event.action !== action ||
      event.at !== decision.at ||
      event.revision !== t.revision
    )
      throw Error('wrong_decision')
  }
  return digest
}
