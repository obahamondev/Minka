// A cold, isolated installation makes the first build observable. Never
// simulate a lane, edit SQLite, pause a worker or touch an existing install.
import assert from 'node:assert/strict'
import { expect } from '@playwright/test'
import { verifiedScans } from './accessibility.mjs'

export async function verifyQueue({ a, b, stop, start, ui, observe, stage, log }) {
  const lab = (i) => 'LAB-' + i
  const card = (p, i) => p.locator('[data-card="' + lab(i) + '"]')
  const select = async (p, i) => {
    await p.locator('[data-ticket="' + lab(i) + '"]').click()
    await expect(ui(p, 'decision-identity')).toContainText(lab(i) + ' ·')
  }
  const read = (p, route) => p.evaluate(async (path) => {
    const api = '/api/v1/local/'
    const { profile } = await (await fetch(api + 'session')).json()
    const res = await fetch(api + profile.workspace + '/' + path)
    if (!res.ok) throw Error('Local read failed ' + res.status)
    return res.json()
  }, route)
  const decide = async (p, action) => {
    await expect(ui(p, action)).toBeEnabled()
    await ui(p, action).press('Enter')
    if (action === 'enqueue') await expect(ui(p, 'queue-deadline')).toBeVisible()
    await expect(ui(p, 'decide')).toBeEnabled()
    await ui(p, 'decide').press('Enter')
  }
  const requests = ['anchor', 'parcel', 'harbor', 'fleet']
  for (const [i, name] of requests.entries()) {
    if (i) await ui(a, 'new').click()
    await ui(a, 'title').fill('Read ' + name + ' state')
    await ui(a, 'path').fill('/' + name)
    await ui(a, 'value').fill(name + '_ready')
    await ui(a, 'preview').click()
    await ui(a, 'confirm').click()
    await expect(ui(a, 'decision-identity')).toContainText(lab(i + 1) + ' ·')
    await expect(ui(a, 'approve')).toHaveCount(0)
  }
  await select(b, 1)
  await decide(b, 'approve')
  await expect(b.locator('.lr')).toHaveAttribute('data-stage', /^(developing|building|testing|packaging)$/)
  // Approval order intentionally differs from ID order.
  for (const i of [3, 2, 4]) {
    await select(b, i)
    await expect(ui(b, 'queue-offer')).toContainText('LAB-1')
    await expect(ui(b, 'approve')).toHaveCount(0)
    await decide(b, 'enqueue')
    await stage(b, 'queued')
    await expect(ui(b, 'position')).toContainText('LAB-1')
  }
  await decide(b, 'reject')
  await stage(b, 'rejected')
  await expect(ui(a, 'decision-identity')).toContainText('LAB-4')
  await stage(a, 'rejected')
  await ui(a, 'board').click()
  await expect(ui(a, 'lane')).toContainText('2 / 4')
  await expect(card(a, 3)).toContainText('Queued · #1')
  await expect(card(a, 2)).toContainText('Queued · #2')
  await observe(a, 'fifo-board')
  await ui(b, 'board').click()
  await card(b, 2).click()
  await expect(ui(b, 'position')).toContainText('2 / 2')
  await ui(b, 'lang').click()
  await b.setViewportSize({ width: 390, height: 844 })
  await expect(ui(b, 'withdraw')).toContainText('Retirar aprobación')
  await expect(ui(b, 'position')).toContainText('Posición')
  await observe(b, 'fifo-queued-es')
  const snapshot = await read(a, 'snapshot')
  assert.equal(snapshot.active, lab(1))
  assert.equal(snapshot.queue_limit, 4)
  assert.equal(snapshot.queue_blocked, false)
  assert.deepEqual(snapshot.queue, [lab(3), lab(2)])
  const approvals = []
  for (const id of snapshot.queue) {
    const { ticket } = await read(a, 'tickets/' + id)
    assert.equal(ticket.stage, 'queued')
    assert.equal(ticket.attempt, 0)
    assert.ok(!ticket.candidate && !ticket.release)
    assert.equal(ticket.approval.expires, ticket.expires)
    approvals.push(ticket.approval)
  }
  log.queue_before_stop = { active: snapshot.active, order: snapshot.queue, cursor: snapshot.sequence }
  log.checks.push('one active, two explicit approvals in FIFO order and one rejection', 'creator and reviewer synchronized over SSE')
  await stop()
  const [c, d] = await start()
  await select(c, 1)
  await stage(c, 'interrupted')
  await expect(ui(c, 'retry')).toBeDisabled()
  await select(d, 2)
  await stage(d, 'awaiting_release')
  await expect(ui(d, 'release')).toBeEnabled()
  await expect(c.locator('[data-ticket="LAB-2"]')).toContainText('Release review')
  const end = await read(c, 'snapshot')
  assert.deepEqual(end.queue, [])
  assert.ok(!end.active && !end.queue_blocked)
  const proof = []
  let previous = 0
  for (const [k, id] of snapshot.queue.entries()) {
    const { ticket: t, events } = await read(d, 'tickets/' + id)
    const one = (name) => {
      const found = events.filter((ev) => ev.action === name)
      assert.equal(found.length, 1, name)
      return found[0]
    }
    const decision = one('spec_approved')
    const started = one('queue_started')
    assert.equal(t.profile.operator, log.operator)
    assert.equal(t.stage, 'awaiting_release')
    assert.equal(t.attempt, 1)
    assert.deepEqual(t.approval, approvals[k])
    assert.equal(t.approval.actor, 'reviewer')
    assert.equal(t.approval.subject, events[t.approval.version - 1].subject)
    assert.equal(decision.stage, 'queued')
    assert.equal(started.previous, decision.hash)
    assert.ok(started.at < t.approval.expires && started.sequence > Math.max(previous, snapshot.sequence))
    previous = one('archive_sealed').sequence
    assert.ok(previous > started.sequence)
    assert.equal(t.candidate.Head, t.build.SHA)
    assert.equal(t.candidate.Head, t.qa.SHA)
    assert.deepEqual([t.build.Exit, t.qa.Exit, t.qa.Passed], [0, 0, 3])
    assert.ok(!t.release && !t.launch.address)
    for (const name of ['candidate_recorded', 'build_passed', 'acceptance_passed']) one(name)
    proof.push({ id, path: t.design.draft.path, approval: t.approval, manifest: t.design.manifest,
      sha: t.candidate.Head, build: t.build, qa: t.qa, package: t.package, stage: t.stage, attempt: t.attempt,
      service: t.service_image.manifest, check: t.validation_image.manifest, events })
  }
  for (const key of ['sha', 'manifest', 'package', 'service', 'check']) {
    assert.ok(proof[0][key] && proof[1][key] && proof[0][key] !== proof[1][key])
  }
  log.completed = proof
  for (const [id, expected] of [[lab(1), 'interrupted'], [lab(4), 'rejected']]) {
    const { ticket, events } = await read(c, 'tickets/' + id)
    assert.equal(ticket.stage, expected)
    assert.equal(ticket.attempt, expected === 'interrupted' ? 1 : 0)
    assert.ok(!ticket.release && !events.some((ev) => ['queue_started', 'resume_checkpoint'].includes(ev.action)))
    if (expected === 'rejected') assert.ok(!ticket.approval && !ticket.candidate)
    log[expected] = { id, attempt: ticket.attempt, events }
  }
  log.usage = await c.evaluate(async () => (await (await fetch('/api/v1/local/session')).json()).usage)
  assert.deepEqual([log.usage.model_calls, log.usage.tokens, log.usage.usd], [0, 0, null])
  log.checks.push('one graceful SIGTERM and reopen of the same installation', 'no implicit retry of interrupted work',
    'two independent builds, 3/3 QA each and two distinct packages', 'both stopped at the separate local launch gate')
  if (process.env.MINKA_VERIFY_TOUR === '1') log.accessibility = verifiedScans(['fifo-board', 'fifo-queued-es'])
}
