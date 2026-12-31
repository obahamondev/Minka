import { readFile } from 'node:fs/promises'
import {
  readIndex,
  readReview,
  recordedDecision,
  recordedOutcome,
  reviewHint,
  reviewTitle,
} from '../app/reviewQueue.ts'
import { ref, nextTick } from 'vue'
import { waitForProjection } from '../app/draftGate.ts'
import { changedFields } from '../app/delta.ts'
import { reviewTarget, verifyReview, designDraft, designTarget, archiveBytes } from '../app/artifact.ts'
import { createHash } from 'node:crypto'
import { reconcile, rollup } from '../app/meter.ts'
import { linkInProject, matchesRevision, readRevision, revisionHref } from '../app/revision.ts'
import test from 'node:test'
import assert from 'node:assert/strict'
import { Client, safeReview, authorizationTarget, issueURL, receiptLinks } from '../app/api.ts'
import { checkBundle } from '../pilot/integrity.ts'
import { privateRegistration, privateLink, privatePage } from '../app/readerScope.ts'

test('Private reader registration requires one pinned issue, read-only rights and a valid local deadline', () => {
  const setup = { provider: 'github', repository_pinned: true, issue_number: 9, read_until: 2000, create: 'not_configured' }
  const binding = { provider: 'github', scope: 'demo/test', repository: 'demo/test', branch: 'main',
    base_sha: 'a'.repeat(40), setup, create_configured: false, show_titles: false }
  assert.ok(privateRegistration([binding]))
  const inWindow = until => privateRegistration([{ ...binding, setup: { ...setup, read_until: until } }], 1800000000000)
  assert.equal(inWindow(1800001800), true)
  assert.equal(inWindow(1800001801), false)
  assert.equal(inWindow(1800003600), false)
  assert.equal(inWindow(1800003600000), false)
  for (const patch of [{ create_configured: true }, { show_titles: true }, { repository: 'demo/other' }, { base_sha: '' }])
    assert.equal(privateRegistration([{ ...binding, ...patch }]), false)
  for (const patch of [{ read_until: undefined }, { read_until: '2000' }, { read_until: 9e14 }, { issue_number: 0 },
    { issue_number: 1.5 }, { repository_pinned: false }, { create: 'metadata_checked' }])
    assert.equal(privateRegistration([{ ...binding, setup: { ...setup, ...patch } }]), false)
  for (const options of [[], [binding, binding], [null], null]) assert.equal(privateRegistration(options), false)
})

test('Private reader rejects inconsistent receipts and wider or unredacted issue pages', () => {
  const verified = { scope: 'demo/test', provider: 'github', verified_reads: ['issues', 'metadata', 'contents'] }
  const proof = { verified, scope: 'demo/test', provider: 'github', issue_number: 9, probe_id: 'a',
    read_until: 2000, expires: 1700, status: 'verified', create_configured: false }
  assert.equal(privateLink(proof), true)
  assert.equal(privateLink({ ...proof, read_until: 1800001800 }, 1800000000999), true)
  assert.equal(privateLink({ ...proof, read_until: 1800001801 }, 1800000000999), false)
  assert.equal(privateLink(proof, Infinity), false)
  assert.equal(privateLink({ ...proof, read_until: 1800000000000 }, 1800000000000), false)
  for (const patch of [{ issue_number: undefined }, { create_configured: true }, { read_until: 0 },
    { expires: 2001 }, { scope: 'demo/other' }, { provider: 'local' }, { verified: { ...verified, verified_reads: ['issues'] } }])
    assert.equal(privateLink({ ...proof, ...patch }), false)
  const page = { items: [{ number: '9' }], more: false }
  assert.equal(privatePage(page, 9), true)
  assert.equal(privatePage(page, 1), false)
  for (const patch of [{ more: true }, { next_offset: 10 }, { items: [{ number: '9', title: 'withheld' }] },
    { items: [page.items[0], page.items[0]] }, { items: [{ number: ['9'] }] }])
    assert.equal(privatePage({ ...page, ...patch }, 9), false)
})

test('The offline review rejects any substituted report, implementation or QA input', async () => {
  const read = path => readFile(new URL(path, import.meta.url), 'utf8')
  const files = await Promise.all([
    read('../../internal/portable/history/pilot-42.json'),
    read('../pilot/main.go.txt'),
    read('../../pilots/PILOT-42/main_test.go'),
  ])
  assert.ok(await checkBundle(...files))
  for (const [i, body] of files.entries()) {
    const changed = files.with(i, body.slice(0, -1) + ' ')
    assert.equal(await checkBundle(...changed), null)
  }
})

function installReaderOrigin(t) {
  for (const prop of ['location', 'origin']) {
    const descriptor = Object.getOwnPropertyDescriptor(globalThis, prop)
    t.after(() => {
      if (descriptor) Object.defineProperty(globalThis, prop, descriptor)
      else delete globalThis[prop]
    })
  }
  return (url, origin = new URL(url).origin) => {
    globalThis.location = new URL(url)
    globalThis.origin = origin
  }
}

test('WebKit keeps the document policy outside the local private reader and its authenticated routes', async (t) => {
  const setOrigin = installReaderOrigin(t)
  const local = 'https://127.0.0.1:18222'
  const login = '/api/v1/auth/login'
  const base = '/api/v1/workspaces/' + 'B'.repeat(26) + '/projects/' + 'C'.repeat(26)
  const client = new Client(() => true)
  let last
  t.mock.method(globalThis, 'fetch', async (_, options) => {
    last = options
    return Response.json({})
  })
  async function check(c, url, root, headers) {
    last = null
    await c.request(url, { method: 'POST', headers, referrerPolicy: 'unsafe-url',
      referrer: '/never-share?test=1', mode: 'cors', credentials: 'include', redirect: 'follow' })
    assert.equal(last.mode, 'same-origin')
    assert.equal(last.credentials, 'same-origin')
    assert.equal(last.redirect, 'error')
    assert.equal(last.referrer, root ? '/' : undefined)
    assert.equal(last.referrerPolicy, root ? 'same-origin' : undefined)
  }
  for (const invalid of [
    'https://hosted.invalid', 'http://127.0.0.1:18222', 'https://127.0.0.1',
    'https://127.0.0.1:1023', 'https://localhost:18222', 'https://127.0.0.1.invalid:18222',
  ]) {
    setOrigin(invalid)
    await check(client, login, false)
  }
  for (const origin of ['null', 'https://127.0.0.1:18223']) {
    setOrigin(local, origin)
    await check(client, login, false)
  }
  setOrigin(local)
  await check(new Client(), login, false)
  await check(client, login, true)
  const csrf = { 'X-CSRF-Token': 'fixture' }
  const sync = base + '/tracker/sync'
  await check(client, sync, false, csrf)
  client.session = { user: { id: 'reader' }, csrf: 'fixture' }
  await check(client, sync, false)
  await check(client, sync, false, { 'X-CSRF-Token': 'stale' })
  await check(client, sync, false, [['X-CSRF-Token', 'fixture'], ['X-CSRF-Token', 'fixture']])
  for (const path of [sync, base + '/configure', base + '/select', base + '/connection',
    base + '/tracker/imports/preview', '/api/v1/auth/renew', '/api/v1/auth/logout'])
    await check(client, path, true, csrf)
  for (const path of ['/api/v1/auth/github/start', base + '/inbox/x/decision', sync + '?test=1',
    base + '/tracker/../tracker/sync', base + '/tickets/confirm'])
    await check(client, path, false, csrf)
  client.clear()
  await check(client, sync, false, csrf)
})

test('WebKit gets only the origin root on login, import, replay and duplicate checks', async (t) => {
  installReaderOrigin(t)('https://127.0.0.1:18222/private?sample=1')
  const client = new Client(() => true)
  const ticket = 'A'.repeat(26)
  const path = '/api/v1/workspaces/' + 'B'.repeat(26) + '/projects/' + 'C'.repeat(26) + '/tracker/imports'
  const input = { observed_revision: 'sample' }
  const imported = { ...input, ticket, revision: 1, tracker_write: false, execution_authorized: false }
  const keys = []
  t.mock.method(globalThis, 'fetch', async (url, options) => {
    assert.equal(options.mode, 'same-origin')
    assert.equal(options.credentials, 'same-origin')
    assert.equal(options.redirect, 'error')
    assert.equal(options.cache, 'no-store')
    if (url === '/api/v1/session') {
      assert.equal(options.referrer, undefined)
      assert.equal(options.referrerPolicy, undefined)
      return Response.json({})
    }
    assert.equal(options.method, 'POST')
    assert.equal(options.referrerPolicy, 'same-origin')
    assert.equal(options.referrer, '/')
    if (url === '/api/v1/auth/login') return Response.json({})
    assert.equal(url, path)
    assert.equal(options.headers['X-CSRF-Token'], 'fixture')
    keys.push(options.headers['Idempotency-Key'])
    if (keys.length === 1) return Response.json(imported)
    assert.equal(options.headers['X-Minka-Import-Check'], ticket)
    return keys.length === 2
      ? Response.json(imported, { headers: { 'X-Minka-Import-Check': 'replay' } })
      : Response.json({ code: 'review_current_version' }, { status: 409, headers: { 'X-Minka-Import-Check': 'duplicate' } })
  })
  await client.request('/api/v1/session')
  await client.request('/api/v1/auth/login', {
    method: 'POST', referrerPolicy: 'unsafe-url', referrer: '/private?code=example', redirect: 'follow',
  })
  await assert.rejects(client.request('https://external.invalid/api/v1/session'), /Invalid API path/)
  client.session = { user: { id: 'reader' }, csrf: 'fixture', expires: Math.floor(Date.now() / 1000) + 60 }
  const result = await client.checkReadImport(path, input)
  assert.deepEqual(result.check, { ticket, replay: true, conflict: true })
  assert.equal(keys.length, 3)
  assert.equal(keys[0], keys[1])
  assert.notEqual(keys[0], keys[2])
})

test('A link refusal rechecks only the current session, never the password or the provider', async (t) => {
  let response
  let calls
  const c = new Client()
  const s = { user: { id: 'test-actor' }, csrf: 'fresh' }
  t.mock.method(globalThis, 'fetch', async (path, options) => {
    calls.push(path)
    if (path.endsWith('/start') || path.endsWith('/confirm')) {
      assert.equal(options.method, 'POST')
      return Response.json({ code: 'authentication_required' }, { status: 401 })
    }
    assert.equal(path, '/api/v1/session')
    assert.equal(options.body, undefined)
    assert.equal(options.mode, 'same-origin')
    assert.equal(options.cache, 'no-store')
    return response()
  })
  const start = '/api/v1/auth/link/github/start'
  const attempt = async (providerReply, code, path = start) => {
    calls = []
    c.session = s
    response = providerReply
    await assert.rejects(c.request(path, { method: 'POST', body: '{}' }), { code })
    assert.deepEqual(calls, path === start ? [path, '/api/v1/session'] : [path])
  }
  await attempt(() => Response.json(s), 'link_not_started')
  assert.equal(c.session, s)
  for (const read of [
    () => Response.json({ ...s, csrf: 'rotated' }),
    () => Response.json({ ...s, user: { id: 'other' } }),
    () => Response.json({}, { status: 401 }),
    () => { throw Error('offline') },
  ]) {
    await attempt(read, 'authentication_required')
    assert.equal(c.session, null)
  }
  const replacement = { ...s, csrf: 'renewed' }
  await attempt(() => {
    c.session = replacement
    return Response.json(s)
  }, 'session_changed')
  assert.equal(c.session, replacement)
  await attempt(null, 'authentication_required', '/api/v1/auth/link/github/confirm')
  assert.equal(c.session, null)
})

import { sequenceChange, needsRead } from '../app/eventCursor.ts'
test('SSE echoes stay quiet, gaps reconcile, and bursts retain a newer target during reads', () => {
  const event = { workspace: 'w', project: 'p', sequence: 9 }
  const check = (hint, observed = 8) => sequenceChange(8, observed, hint, 'w', 'p')
  assert.equal(check(event), 'refresh')
  assert.equal(check(event, 9), 'advance')
  assert.equal(check({ ...event, sequence: 8 }), 'ignore')
  for (const change of [
    { workspace: 'x' },
    { project: 'q' },
    { sequence: 10 },
    { sequence: '9' },
    { sequence: 9.2 },
    { sequence: NaN },
    { sequence: -1 },
  ]) {
    assert.equal(check({ ...event, ...change }), 'reconcile')
  }
  assert.equal(needsRead(8, 9, true, false, false), true)
  assert.equal(needsRead(8, 10, true, false, true), false)
  assert.equal(needsRead(8, 11, true, true, false), false)
  assert.equal(needsRead(10, 11, true, false, false), true)
  assert.equal(needsRead(11, 11, true, false, false), false)
  assert.equal(needsRead(8, 12, false, false, false), false)
})
const origin = 'https://console.example'
const endpoints = {
  github: 'https://github.com/login/oauth/authorize',
  google: 'https://accounts.google.com/o/oauth2/v2/auth',
  microsoft: 'https://login.microsoftonline.com/12345678-1234-1234-1234-123456789012/oauth2/v2.0/authorize',
}

test('Sign-in and linking stay on the pinned provider and callback with S256', () => {
  for (const [provider, target] of Object.entries(endpoints)) {
    const u = new URL(target)
    u.search = new URLSearchParams({
      state: 'opaque',
      code_challenge: 'challenge',
      code_challenge_method: 'S256',
      response_type: 'code',
      client_id: 'example',
      redirect_uri: origin + '/api/v1/auth/' + provider + '/callback',
      ...(provider === 'github' ? {} : { nonce: 'challenge', scope: 'openid' }),
    }).toString()
    assert.equal(authorizationTarget(provider, u.href, origin), u.href)
    u.searchParams.set('prompt', 'select_account')
    assert.equal(authorizationTarget(provider, u.href, origin), u.href)
    for (const change of [
      (a) => (a.hostname += '.' + 'example'),
      (a) => (a.username = 'other'),
      (a) => (a.protocol = 'http:'),
      (a) => a.searchParams.set('redirect_uri', origin + '/another'),
      (a) => a.searchParams.delete('state'),
      (a) => a.searchParams.append('state', 'unexpected'),
      (a) => a.searchParams.set('code_challenge_method', 'plain'),
      (a) => a.searchParams.delete('code_challenge'),
      (a) => a.searchParams.delete('client_id'),
      (a) => a.searchParams.set('prompt', 'none'),
      (a) => a.searchParams.append('prompt', 'select_account'),
      (a) => a.searchParams.set('scope', provider === 'github' ? 'repo' : 'openid profile email'),
      (a) => a.searchParams.append('scope', 'openid'),
      (a) => a.searchParams.set('access_type', 'offline'),
      (a) => a.searchParams.set('request_uri', 'https://other.invalid/'),
      (a) => (a.pathname += '/extra'),
      (a) => (a.hash = 'new'),
    ]) {
      const copy = new URL(u)
      change(copy)
      assert.throws(() => authorizationTarget(provider, copy.href, origin))
    }
    if (provider !== 'github') {
      u.searchParams.delete('nonce')
      assert.throws(() => authorizationTarget(provider, u.href, origin))
    }
  }
})

test('Only canonical, revision-scoped readers can leave the inspector', () => {
  const parent = '/api/v1/workspaces/team/projects/project'
  for (const area of ['designs', 'proposals/request-1']) {
    const base = parent + '/tickets/PILOT-42/' + area + '/1/sha256:' + 'a'.repeat(64) + '/'
    for (const name of ['review.html', 'review.es.html', 'review-manifest.json']) {
      assert.equal(safeReview(base + name, parent), true)
      assert.equal(safeReview(base + name, parent + '2'), false)
    }
    for (const path of [
      '../review.html',
      '%2e%2e/review.html',
      'review.html?target=/',
      'review.html#html',
      'private.txt',
      'review.html/next',
    ])
      assert.equal(safeReview(base + path, parent), false)
  }
})

test('Tracker receipts deep-link only to the approved provider, tenant and issue', () => {
  for (const [target, provider, scope, number, tenant] of [
    ['https://github.com/org/example/issues/19', 'github', 'org/example', '19', ''],
    ['https://sample.atlassian.net/browse/DEMO-1', 'jira', 'DEMO', 'DEMO-1', 'sample'],
    ['https://linear.app/team/issue/TEAM-9', 'linear', 'team', 'TEAM-9', ''],
  ]) {
    assert.equal(issueURL(target, provider, scope, number, tenant), target)
    assert.equal(issueURL(target, provider, scope, number + '1', tenant), '')
    for (const other of [
      target + '?redirect=1',
      target + '#ref',
      target.replace('https://', 'https://test@'),
      target.replace('https:', 'http:'),
    ])
      assert.equal(issueURL(other, provider, scope, number, tenant), '')
  }
})

test('A CI link set is indivisible and stays on one authorized candidate run', () => {
  const root = 'https://github.com/obahamondev/Minka/'
  const run = root + 'actions/runs/9/'
  const c = 'a'.repeat(40)
  const observation = {
    source: 'operator_observation',
    ci: 'verified',
    passed: 3,
    receipt_digest: 'sha256:' + 'c'.repeat(64),
    candidate_sha: c,
    commit_url: root + 'commit/' + c,
    actions_url: run + 'attempts/2',
    build_url: run + 'job/11',
    qa_url: run + 'job/12',
  }
  assert.equal(receiptLinks(observation, 'PILOT-42')?.Build, observation.build_url)
  for (const patch of [
    { candidate_sha: 'b'.repeat(40) },
    { ci: 'unverified' },
    { qa_url: observation.build_url },
    { build_url: root + 'actions/runs/1/job/11' },
    { actions_url: run + 'attempts/1?other' },
    { receipt_digest: null },
  ])
    assert.equal(receiptLinks({ ...observation, ...patch }, 'PILOT-42'), null)
  const catalog = {
    ...observation,
    passed: undefined,
    checks_kind: 'catalog_pair',
    verified_jobs: 2,
    inventory_digest: 'sha256:' + '4'.repeat(64),
    dependency_receipt: 'sha256:' + '5'.repeat(64),
    deployment: 'release_pending',
  }
  assert.equal(receiptLinks(catalog, 'CAT-18')?.QA, observation.qa_url)
  const stage = {
    basis: 'github_actions_stage',
    source_sha: c,
    spec_digest: 'sha256:' + '6'.repeat(64),
    inventory_digest: catalog.inventory_digest,
    target: 'production',
    provider_state: 'READY',
    traffic_promoted: false,
    live_probe: false,
    deployment_authorized: false,
    http_checks: 25,
    direct_checks: 10,
    run: 20471,
    attempt: 1,
    deployment_id: 'dpl_example',
    url: 'https://example-test.vercel.app',
    verified_at: 400,
    finished_at: 430,
    receipt_digest: 'sha256:' + '7'.repeat(64),
    approvals_digest: 'sha256:' + '8'.repeat(64),
    stage_archive_digest: 'sha256:' + '9'.repeat(64),
    smoke_archive_digest: 'sha256:' + 'a'.repeat(64),
    artifact_digest: 'sha256:' + 'b'.repeat(64),
    release_url: root + 'actions/runs/20471/attempts/1',
  }
  const staged = {
    ...catalog,
    completed_at: 330,
    deployment: 'staged_smoke_verified',
    manifest_digest: stage.spec_digest,
    stage,
  }
  assert.equal(receiptLinks(staged, 'CAT-18')?.QA, catalog.qa_url)
  assert.equal(receiptLinks({ ...catalog, stage }, 'CAT-18'), null)
  assert.equal(receiptLinks({ ...observation, stage }, 'PILOT-42'), null)
  for (const patch of [
    { url: 'https://example-test.vercel.app.invalid' },
    { url: 'https://example-test.vercel.app/x' },
    { url: 'https://someone@example-test.vercel.app' },
    { release_url: catalog.actions_url },
    { attempt: 2 },
    { source_sha: 'b'.repeat(40) },
    { spec_digest: catalog.receipt_digest },
    { traffic_promoted: true },
    { live_probe: true },
    { provider_state: 'BUILDING' },
    { direct_checks: 0 },
    { verified_at: 123 },
    { finished_at: 392 },
    { approvals_digest: null },
  ]) {
    assert.equal(receiptLinks({ ...staged, stage: { ...stage, ...patch } }, 'CAT-18'), null)
  }

  assert.equal(receiptLinks(observation, 'CAT-18'), null)
  assert.equal(receiptLinks(catalog, 'PILOT-42'), null)
  assert.equal(receiptLinks(observation, 'another'), null)
  for (const patch of [
    { receipt_digest: null },
    { verified_jobs: 1 },
    { inventory_digest: undefined },
    { dependency_receipt: null },
    { deployment: 'ready' },
    { passed: 3 },
    { qa_url: catalog.build_url },
  ])
    assert.equal(receiptLinks({ ...catalog, ...patch }, 'CAT-18'), null)
})

test('A link pins workspace, project, ticket, revision, and digest without switching scope', () => {
  const data = {
    scope: { workspace: 'W', project: 'P', ticket: 'PILOT-42', revision: 1 },
    revision_digest: 'sha256:' + 'b'.repeat(64),
  }
  const url = revisionHref(data, 'board')
  const pin = readRevision(url)
  assert.ok(pin)
  assert.equal(pin.view, 'board')
  assert.equal(matchesRevision(pin, data), true)
  assert.equal(matchesRevision(pin, { ...data, revision_digest: 'sha256:' + 'e'.repeat(64) }), false)
  assert.equal(matchesRevision(pin, { ...data, scope: { ...data.scope, revision: 2 } }), false)
  const snap = { workspace: 'W', project: 'P', tickets: [{ ticket: 'PILOT-42', revision: 2 }] }
  assert.ok(linkInProject(pin, snap))
  for (const modified of [
    null,
    { ...snap, workspace: 'X' },
    { ...snap, project: 'NO' },
    { ...snap, tickets: [] },
  ])
    assert.equal(linkInProject(pin, modified), false)
  for (const bad of [
    url + '?',
    url + '\n',
    'https://example.test/' + url,
    url.replace('/1/', '/0/'),
    url.replace('/1/', '/9007199254740992/'),
    url.replace('/W/', '/../'),
    url.replace('/P/', '/A%2FB/'),
    url.replace('/board', '/publish'),
  ])
    assert.equal(readRevision(bad), null)
  assert.equal(readRevision(revisionHref(data, 'knowledge')).view, 'knowledge')
  assert.equal(readRevision(revisionHref(data, 'threads')).view, 'threads')
})

test('Meters cover one authorized snapshot and refuse torn, partial and duplicate pages', () => {
  const ticket = {
    ticket: 'T1',
    creator: 'a',
    phase: 'intake',
    revision: 2,
    run_id: 'r',
    run_version: 3,
    run_state: 'queued',
    policy_version: 1,
  }
  const snap = {
    workspace: 'W',
    project: 'P',
    role: 'viewer',
    version: 1,
    sequence: 6,
    cursor: 'W.P.6',
    tickets: [ticket, { ...ticket, ticket: 'T2', run_id: 'r2' }],
  }
  const [a, b] = snap.tickets.map((t, i) => ({
    ...snap,
    format: 'minka.project.metrics.v1',
    observed_at: 900 + i,
    next_after: i === 0 ? 'T1' : null,
    tickets: [
      {
        ...t,
        usage: {
          scope: 'ticket_all_revisions',
          recorded_revisions: 2,
          tokens: i ? null : 78,
          settled_usd_micros: i ? 0 : null,
          reserved_usd_micros: i ? 0 : 2300,
        },
        measurement: { scope: 'current_revision', revision: 2 },
      },
    ],
  }))
  const current = reconcile(snap, [a, b])
  assert.equal(current.rows.length, 2)
  for (const override of [
    { cursor: 'W.Q.6' },
    { role: 'editor' },
    { project: 'Q' },
    { workspace: 'X' },
    { observed_at: 899 },
    { tickets: a.tickets },
    { tickets: [{ ...b.tickets[0], run_version: 4 }] },
    { tickets: [{ ...b.tickets[0], revision: 3 }] },
    { tickets: [{ ...b.tickets[0], measurement: { scope: 'current_revision', revision: 1 } }] },
  ])
    assert.equal(reconcile(snap, [a, { ...b, ...override }]), null)
  assert.equal(reconcile(snap, [a]), null)
  const r = rollup(current.rows, current.through, 7)
  assert.equal(r.queued, 2)
  assert.deepEqual(r.tokens, { count: 1, value: 78 })
  assert.deepEqual(r.spent, { count: 1, value: 0 })
  assert.deepEqual(r.reserved, { count: 2, value: 2300 })
  assert.deepEqual(r.remaining, { count: 0, value: null })
  assert.equal(r.closed, 0)
  assert.equal(r.lead.value, null)
})
test('Only current verified closures contribute to delivery times and uncertain usage stays unknown', () => {
  const at = 1_800_000_000
  const row = {
    measurement: { delivery: { closed_at: at - 1, lead_seconds: 75, cycle_seconds: 40 } },
    usage: { tokens: 900, incomplete: true },
  }
  const old = {
    measurement: { delivery: { closed_at: at - 86400 * 10, lead_seconds: 120, cycle_seconds: 60 } },
  }
  const pilot = { ...row, execution: 'portable_observation' }
  const r = rollup([row, pilot, old], at, 7)
  assert.equal(r.closed, 1)
  assert.equal(r.lead.value, 75)
  assert.equal(r.cycle.value, 40)
  assert.equal(r.tokens.value, null)
  assert.equal(rollup([old, row], at, 30).lead.value, 97.5)
  assert.equal(
    rollup([{ usage: { tokens: Number.MAX_SAFE_INTEGER } }, { usage: { tokens: 1 } }], at, 7).tokens.value,
    null,
  )
})

test('An uncertain command survives a reload only for its own actor, scope and bytes', async (t) => {
  const storage = new Map()
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'sessionStorage')
  const originalFetch = globalThis.fetch
  t.after(() => {
    globalThis.fetch = originalFetch
    if (previous) Object.defineProperty(globalThis, 'sessionStorage', previous)
    else delete globalThis.sessionStorage
  })
  const session = {
    user: { id: 'example-subject' },
    csrf: 'example-session-nonce',
    expires: Math.floor(Date.now() / 1000) + 600,
  }
  function actor(id = session.user.id, csrf = session.csrf) {
    const c = new Client()
    c.session = { ...session, user: { id }, csrf }
    return c
  }
  Object.defineProperty(globalThis, 'sessionStorage', {
    value: {
      getItem: (k) => storage.get(k),
      setItem: (k, v) => storage.set(k, v),
      removeItem: (k) => storage.delete(k),
    },
    configurable: true,
  })
  const keys = []
  let lost = true
  globalThis.fetch = async (_path, { headers }) => {
    keys.push(headers['Idempotency-Key'])
    if (lost) throw new TypeError('transport interrupted')
    return Response.json({ ok: true })
  }
  const url = '/api/v1/workspaces/w/projects'
  const body = { name: 'Sensitive example project text' }
  const first = actor()
  await assert.rejects(first.post(url, body), { code: 'command_unconfirmed' })
  assert.equal(storage.size, 1)
  const saved = JSON.parse([...storage.values()][0])
  assert.deepEqual(Object.keys(saved[0]).sort(), ['expires', 'fingerprint', 'key'])
  for (const text of [body.name, url, session.user.id, session.csrf])
    assert.ok(!JSON.stringify(saved).includes(text))
  await assert.rejects(first.post('/api/v1/auth/login', { password: 'dummy' }, false))
  assert.deepEqual(JSON.parse([...storage.values()][0]), saved)
  lost = false
  const other = actor('different')
  await other.post(url, body)
  await actor().post(url + '2', body)
  await actor().post(url, { ...body, extra: true })
  await actor(undefined, 'new-nonce').post(url, body)
  assert.ok(keys.slice(1).every((k) => k !== keys[0]))
  const reload = actor()
  await reload.post(url, body)
  assert.equal(keys.at(-1), keys[0])
  assert.equal(storage.size, 0)
  await reload.post(url, body)
  assert.notEqual(keys.at(-1), keys[0])
  lost = true
  await assert.rejects(reload.post(url, body))
  reload.clear()
  assert.equal(storage.size, 0)
  Object.defineProperty(globalThis, 'sessionStorage', {
    get() {
      throw Error('storage disabled')
    },
    configurable: true,
  })
  const memory = actor()
  await assert.rejects(memory.post(url, body), { code: 'command_unconfirmed_in_memory' })
  lost = false
  await memory.post(url, body)
  assert.equal(keys.at(-1), keys.at(-2))
})

test('design approval binds the project, revision, request and both actual file hashes', async (t) => {
  const base = '/api/v1/workspaces/w/projects/p'
  const hash = (bytes) => 'sha256:' + createHash('sha256').update(bytes).digest('hex')
  const page = '<article>Only the reviewed four-view reader</article>'
  const source = hash('design')
  const index = JSON.stringify({
    schema: 'design-review.v1',
    renderer: 'minka-design.v1',
    status: 'planned',
    spec_digest: source,
    scope: { workspace: 'w', project: 'p', ticket: 'T', revision: 'r2' },
    artifacts: {
      'architecture.json': { sha256: source },
      'review.es.html': { media_type: 'text/html', bytes: page.length, sha256: hash(page) },
    },
  })
  const digest = hash(index)
  const path = base + '/tickets/T/proposals/req/2/' + digest + '/'
  const doc = {
    spec_digest: source,
    manifest_digest: digest,
    diff: { after: digest },
    links: {
      manifest: digest,
      reader: path + 'review.html',
      reader_es: path + 'review.es.html',
      manifest_url: path + 'review-manifest.json',
    },
  }
  const item = { ticket: 'T', revision: 1, id: 'req', kind: 'change', proposal: { package: doc } }
  for (const mutation of [{ id: 'elsewhere' }, { ticket: 'X' }, { revision: 2 }, { kind: 'design' }])
    assert.equal(reviewTarget({ ...item, ...mutation }, base, 'es'), null)
  assert.equal(reviewTarget(item, base + '2', 'es'), null)
  assert.equal(
    reviewTarget(
      {
        ...item,
        proposal: { package: { ...doc, links: { ...doc.links, reader_es: 'https://elsewhere.invalid' } } },
      },
      base,
      'es',
    ),
    null,
  )
  let tamper = ''
  const calls = []
  t.mock.method(globalThis, 'fetch', async (url, opts) => {
    assert.equal(opts.credentials, 'same-origin')
    assert.equal(opts.redirect, 'error')
    assert([doc.links.manifest_url, doc.links.reader_es].includes(url))
    calls.push(url)
    const raw = url === doc.links.manifest_url ? index : page
    return new Response(raw + (url === tamper ? ' ' : ''), {
      headers: {
        'Content-Type': raw === page ? 'text/html' : 'application/json',
        'X-Minka-Digest': hash(raw),
        'X-Minka-Manifest': digest,
      },
    })
  })
  const execute = () => verifyReview(item, base, 'es', new AbortController().signal)
  assert.equal(await execute(), digest)
  assert.deepEqual(calls, [doc.links.manifest_url, doc.links.reader_es])
  for (tamper of [doc.links.manifest_url, doc.links.reader_es])
    await assert.rejects(execute(), /review_digest_mismatch/)
})

test('design delta pairs ER rows by stable identity and keeps explicit empty values', () => {
  const before = {
    entities: [
      {
        id: 'products',
        fields: [
          { id: 'sku', constraint: 'unique' },
          { id: 'color', constraint: '' },
        ],
      },
    ],
  }
  const after = {
    entities: [
      {
        id: 'products',
        fields: [
          { id: 'size', constraint: 'positive' },
          { id: 'color', constraint: '' },
          { id: 'sku', constraint: 'stable' },
        ],
      },
    ],
  }
  const rows = changedFields({ before, after })
  assert.equal(rows.length, 3)
  assert.deepEqual(
    rows.find((v) => v.name.endsWith('sku · constraint')),
    { name: 'entities · products · fields · sku · constraint', before: 'unique', after: 'stable' },
  )
  assert.equal(
    rows.some((r) => r.name.includes('color')),
    false,
  )
  assert.equal(changedFields({ before: '', after: undefined })[0].before, '""')
})

test('a verified source creates an editable draft without carrying an approval or accepting a stale ticket', async (t) => {
  const base = '/api/v1/workspaces/w/projects/p',
    signal = new AbortController().signal
  const hash = (bytes) => 'sha256:' + createHash('sha256').update(bytes).digest('hex')
  const input = {
    Project: 'p',
    Revision: 'r1',
    Criteria: [{ ID: 'AC-01', Expected: 'Old', Check: 'preserved' }],
  }
  const doc = JSON.stringify(input)
  const index = JSON.stringify({
    schema: 'design-review.v1',
    renderer: 'minka-design.v1',
    status: 'planned',
    spec_digest: hash(doc),
    scope: { workspace: 'w', project: 'p', ticket: 'T', revision: 'r1' },
    artifacts: {
      'architecture.json': { media_type: 'application/json', bytes: doc.length, sha256: hash(doc) },
    },
  })
  const digest = hash(index)
  let count = 0
  t.mock.method(globalThis, 'fetch', async (path, opts) => {
    assert.equal(opts.redirect, 'error')
    assert.equal(opts.cache, 'no-store')
    assert.equal(opts.method, undefined)
    const data = path.endsWith('/architecture.json') ? doc : index
    count++
    return new Response(data, {
      headers: {
        'Content-Type': 'application/json',
        'X-Minka-Manifest': digest,
        'X-Minka-Digest': hash(data),
      },
    })
  })
  await assert.rejects(designDraft(base, 'T', 2, digest, [], signal), /invalid_review_manifest/)
  await assert.rejects(designDraft(base, 'Other', 1, digest, [], signal), /invalid_review_manifest/)
  await assert.rejects(designDraft(base, 'T', 1, digest, ['New', 'Extra'], signal), /invalid_revision/)
  const result = JSON.parse(await designDraft(base, 'T', 1, digest, ['New'], signal))
  assert.deepEqual(result, {
    Project: 'p',
    Revision: 'r2',
    Criteria: [{ ID: 'AC-01', Expected: 'New', Check: 'preserved' }],
  })
  assert.equal(count, 6)
})

test('copy waits for a reconciled projection and cancels on scope disposal', async () => {
  const fresh = ref(false)
  const signal = new AbortController()
  let visible = false
  const copy = waitForProjection(() => fresh.value, signal.signal).then(() => {
    visible = true
  })
  await nextTick()
  assert.equal(visible, false)
  fresh.value = true
  await copy
  assert.equal(visible, true)
  fresh.value = false
  const invalidated = waitForProjection(() => fresh.value, signal.signal)
  signal.abort()
  await assert.rejects(invalidated, /stale_snapshot/)
  fresh.value = true
  await assert.rejects(
    waitForProjection(() => fresh.value, signal.signal),
    /stale_snapshot/,
  )
})

test('Inbox pages and decisions stay pinned to the exact cursor and subject', async () => {
  const base = '/api/v1/workspaces/test/projects/project',
    cursor = 'test.project.99'
  const history = {
    title: 'Original',
    revision_digest: 'sha256:' + '3'.repeat(64),
    requested: { sequence: 40, occurred: 9 },
  }
  const item = {
    history,
    id: 'z'.repeat(26),
    subject: 'sha256:' + '1'.repeat(64),
    ticket: 'T-7',
    revision: 3,
    expires: 20,
    author: 'requester',
    kind: 'change',
    status: 'pending',
    allowed_decisions: ['reject'],
  }
  const index = {
    cursor,
    offset: 0,
    total: 2,
    pending: 1,
    limit: 1,
    pin: 'sha256:' + '2'.repeat(64),
    as_of: 10,
    next_expiry: 20,
    requests: [{ ...item, history: undefined, allowed_decisions: undefined }],
  }
  const calls = []
  const client = (result) => ({
    get: async (url) => {
      calls.push(url)
      return result
    },
  })
  for (const expires of [0, -1, 1.5, 8640000000001]) {
    await assert.rejects(readIndex(client({ ...index, requests: [{ ...item, expires }] }), base, cursor))
  }
  const first = await readIndex(client(index), base, cursor)
  const second = await readIndex(client({ ...index, offset: 1 }), base, cursor, 1, first)
  assert.equal(second.offset, 1)
  assert.equal(
    calls.pop(),
    base + '/inbox/index?at=' + cursor + '&offset=1&pin=' + encodeURIComponent(index.pin),
  )
  await assert.rejects(readIndex(client({ ...index, offset: 1, total: 3 }), base, cursor, 1, index))
  await assert.rejects(readIndex(client(index), base, 'another.tenant.1', 1, index))
  assert.equal(await readReview(client(item), base, cursor, item), item)
  assert.equal(calls.pop(), base + '/inbox/' + item.id + '?at=' + cursor)
  const recorded = {
    ...item,
    status: 'approved',
    allowed_decisions: [],
    history: { ...history, decided: { sequence: 41, occurred: 9 } },
  }
  assert.equal(await readReview(client(recorded), base, cursor, item), recorded)
  for (const decided of [
    undefined,
    { sequence: 40, occurred: 10 },
    { sequence: 39, occurred: 10 },
    { sequence: 41, occurred: 20 },
    { sequence: 41, occurred: 8 },
  ]) {
    await assert.rejects(
      readReview(client({ ...recorded, history: { ...history, decided } }), base, cursor, item),
    )
  }
  for (const delta of [
    { id: 'y'.repeat(26) },
    { revision: 4 },
    { subject: 'sha256:' + '0'.repeat(64) },
    { ticket: 'T-8' },
    { history: null },
    { history: { ...history, title: '' } },
    { history: { ...history, revision_digest: 'bad' } },
    { history: { ...history, requested: { sequence: 0, occurred: 9 } } },
    { history: recorded.history },
    { expires: 30 },
    { expires: 8640000000001 },
    { kind: 'needs_input' },
    { author: 'other' },
    { status: 'approved' },
    { allowed_decisions: ['execute'] },
  ]) {
    await assert.rejects(readReview(client({ ...item, ...delta }), base, cursor, item))
  }
  const before = calls.length
  await assert.rejects(readReview(client(item), base, cursor, { ...item, id: '../other' }))
  await assert.rejects(readReview(client(item), 'https://other.example', cursor, item))
  assert.equal(calls.length, before)
})

test('Review guidance distinguishes expired, independent, restricted and stale views without granting decisions', () => {
  const ref = { ticket: 'T', revision: 4, status: 'pending', kind: 'change', author: 'owner' }
  const titles = new Map([['T', { ticket: 'T', revision: 4, title: 'Current' }]])
  assert.equal(reviewTitle(ref, titles), 'Current')
  assert.equal(reviewTitle({ ...ref, revision: 3 }, titles), '')
  assert.equal(reviewTitle({ ...ref, ticket: 'Other' }, titles), '')
  assert.equal(reviewHint(ref, 'owner', [], true), 'independent')
  assert.equal(reviewHint(ref, 'admin', ['reject'], true), 'rejectOnly')
  assert.equal(reviewHint(ref, 'admin', ['approve', 'reject'], true), 'review')
  assert.equal(reviewHint(ref, 'viewer', [], true), 'readOnly')
  assert.equal(reviewHint(ref, 'admin', ['approve'], false), 'sync')
  for (const status of ['expired', 'superseded'])
    assert.equal(reviewHint({ ...ref, status }, 'admin', [], true), status)
  const ask = { ...ref, kind: 'needs_input' }
  assert.equal(reviewHint(ask, 'owner', ['answer'], true), 'input')
  assert.equal(reviewHint(ask, 'admin', [], true), 'waiting')
  assert.equal(reviewHint(ask, 'owner', [], true), 'readOnly')
})

test('A historical reason belongs to one exact subject, actor relationship, revision and manifest', () => {
  const subject = 'sha256:' + '1'.repeat(64),
    digest = 'sha256:' + '2'.repeat(64)
  const answer = {
    subject,
    revision: 4,
    reason: 'Scope reviewed',
    decision: 'approve',
    answer: '',
    manifest_digest: digest,
  }
  const r = {
    subject,
    revision: 4,
    status: 'approved',
    kind: 'design',
    author: 'creator',
    responder: 'reviewer',
    proposal: { manifest_digest: digest },
    answer,
  }
  assert.deepEqual(recordedOutcome(r), { reason: answer.reason, reply: '' })
  assert.equal(reviewHint(r, 'creator', [], true), 'history')
  for (const delta of [
    { subject: digest },
    { revision: 3 },
    { status: 'expired' },
    { status: 'rejected' },
    { responder: 'creator' },
    { author: '' },
    { answer: null },
    { answer: { ...answer, manifest_digest: subject } },
    { answer: { ...answer, answer: 'changed' } },
  ]) {
    assert.equal(recordedOutcome({ ...r, ...delta }), null)
  }
  const change = { ...r, kind: 'change', proposal: { package: r.proposal } }
  assert.equal(recordedOutcome(change)?.reason, answer.reason)
  assert.equal(recordedOutcome({ ...change, proposal: {} }), null)
  const reject = {
    ...change,
    status: 'rejected',
    answer: { ...answer, decision: 'reject', manifest_digest: undefined },
  }
  assert.equal(recordedOutcome(reject)?.reason, answer.reason)
  const ask = {
    ...r,
    kind: 'needs_input',
    status: 'answered',
    responder: 'creator',
    answer: { ...answer, decision: 'answer', answer: 'Add a check', manifest_digest: undefined },
  }
  assert.equal(recordedOutcome(ask)?.reply, 'Add a check')
  assert.equal(recordedOutcome({ ...ask, responder: 'other' }), null)
})

test('Design archive checks the selected route, digest and transport before download', async (t) => {
  const base = '/api/v1/workspaces/w/projects/p'
  const hash = (b) => 'sha256:' + createHash('sha256').update(b).digest('hex')
  const manifest = hash('pinned design')
  const path = base + '/tickets/T/designs/2/' + manifest + '/'
  const links = {
    manifest,
    reader: path + 'review.html',
    reader_es: path + 'review.es.html',
    manifest_url: path + 'review-manifest.json',
  }
  const target = designTarget(base, 'T', 2, links)
  assert.equal(target.archive, path + 'review.zip')
  assert.equal(designTarget(base, 'T', 1, links), null)
  assert.equal(designTarget(base, 'T', 2, { ...links, reader: 'https://other.invalid/' }), null)
  assert.equal(designTarget(base + '2', 'T', 2, links), null)
  const expected = hash('archive')
  const signal = new AbortController().signal
  let changed = false,
    calls = 0
  t.mock.method(globalThis, 'fetch', async (url, opts) => {
    calls++
    assert.equal(url, target.archive)
    assert.equal(opts.redirect, 'error')
    assert.equal(opts.mode, 'same-origin')
    return new Response(changed ? 'other' : 'archive', {
      headers: {
        'X-Minka-Manifest': manifest,
        'X-Minka-Digest': expected,
        'Content-Type': 'application/zip',
      },
    })
  })
  await assert.rejects(archiveBytes({ ...target, revision: 3 }, signal))
  await assert.rejects(
    archiveBytes({ ...target, archive: 'https://other.invalid/' + target.archive }, signal),
  )
  assert.equal(calls, 0)
  assert.equal((await archiveBytes(target, signal)).checksum, expected)
  changed = true
  await assert.rejects(archiveBytes(target, signal), /invalid_archive_digest/)
})
test('A lost decision requires the same responder, subject, revision, complete answer and final state', () => {
  const ref = { id: 'id', ticket: 'T', subject: 'sha256:' + '1'.repeat(64), revision: 2 }
  const body = {
    revision: 2,
    subject: ref.subject,
    decision: 'approve',
    reason: 'Reviewed',
    answer: '',
    manifest_digest: 'sha256:' + '2'.repeat(64),
  }
  const item = { ...ref, status: 'approved', responder: 'actor', allowed_decisions: [], answer: { ...body } }
  assert.equal(recordedDecision(ref, 'actor', body, item), true)
  for (const change of [
    { status: 'pending' },
    { responder: 'other' },
    { id: 'new' },
    { ticket: 'other' },
    { revision: 1 },
    { allowed_decisions: ['approve'] },
    { answer: null },
  ]) {
    assert.equal(recordedDecision(ref, 'actor', body, { ...item, ...change }), false)
  }
  for (const k of Object.keys(body))
    assert.equal(
      recordedDecision(ref, 'actor', body, { ...item, answer: { ...body, [k]: 'mismatch' } }),
      false,
    )
})

test('Reconciliation notices require a successful scoped response and safe request id', async (t) => {
  const client = new Client(),
    notices = []
  client.session = { user: { id: 'member' } }
  client.onReconcile = (path, id) => notices.push([path, id])
  const key = 'A'.repeat(26),
    path = '/api/v1/workspaces/w/projects/p/tickets/confirm'
  let id = key
  t.mock.method(globalThis, 'fetch', async () =>
    Response.json(
      { accepted: true },
      { headers: { 'X-Minka-Reconciliation': 'pending', 'X-Request-ID': id } },
    ),
  )
  await client.get(path)
  await client.request('/api/v1/auth/login', { method: 'POST' })
  await client.request(path, { method: 'POST' })
  id = 'unexpected field'
  await client.request(path, { method: 'POST' })
  assert.deepEqual(notices, [
    [path, key],
    [path, ''],
  ])
})

test('Core text, active navigation and input boundaries meet contrast thresholds in both themes', async () => {
  const css = await readFile(new URL('../app/assets/main.css', import.meta.url), 'utf8')
  const luminance = (hex) => {
    const [r, g, b] = (hex.length === 3 ? hex.replace(/./g, (c) => c + c) : hex)
      .match(/../g)
      .map((pair) => parseInt(pair, 16) / 255)
      .map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4))
    return r * 0.2126 + g * 0.7152 + b * 0.0722
  }
  for (const selector of [':root', "html[data-theme='light']"]) {
    const body = css.split(selector + ' {')[1].split('}')[0]
    const tokens = Object.fromEntries(
      [...body.matchAll(/--([\w-]+): #([\da-f]{3}|[\da-f]{6});/g)].map(([, key, hex]) => [
        key,
        luminance(hex),
      ]),
    )
    function contrast(a, b, min) {
      const ratio = (Math.max(tokens[a], tokens[b]) + 0.05) / (Math.min(tokens[a], tokens[b]) + 0.05)
      assert.ok(ratio >= min, selector + ' ' + a + ' on ' + b + ' = ' + ratio.toFixed(3))
    }
    for (const bg of ['bg', 'active', 'surface', 'input', 'card']) {
      for (const fg of ['text', 'muted', 'brand', 'brand2', 'success', 'warn', 'danger'])
        contrast(fg, bg, 4.5)
      contrast('field', bg, 3)
    }
  }
})
