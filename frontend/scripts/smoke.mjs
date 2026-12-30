// This is an actual browser-to-packaged-Go integration test. No API mocks,
// no external providers, no model calls and no deployment. A temporary local
// owner and second actor are provisioned only for this isolated test.
import { spawn, spawnSync } from 'node:child_process'
import { mkdtemp, readFile, writeFile, mkdir, rm } from 'node:fs/promises'
import { pathToFileURL } from 'node:url'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { createHash, randomBytes, X509Certificate } from 'node:crypto'
import { request } from 'node:https'
import { chromium, expect } from '@playwright/test'
import { checkPilot, checkPilotDialog } from './verify-pilot.mjs'
import { checkEntry, checkRejectedLogin, checkRejectedLink } from './verify-entry.mjs'
import { verifyTour } from './guide/export.mjs'
import { auditPage, verifiedScans } from './accessibility.mjs'
const bin = resolve(process.env.MINKA_BINARY || '../bin/minka')
const root = await mkdtemp(join(tmpdir(), 'minka-ui-test-'))
const out = resolve(process.env.MINKA_UI_EVIDENCE || 'test-results')
await mkdir(out, { recursive: true })
const privateState = join(root, 'control')
const pw = () => randomBytes(25).toString('hex')
const owner = pw(),
  other = pw()
function provision(action, name, password) {
  const r = spawnSync(bin, ['user', action, '-state', privateState, '-name', name, '-password-stdin'], {
    input: password + '\n',
    cwd: root,
    encoding: 'utf8',
    env: { PATH: process.env.PATH, HOME: root, LANG: 'C' },
  })
  if (r.status !== 0) throw Error('Local user provisioning failed: ' + r.status)
}
async function checkRegistration(browser) {
  const ctx = await browser.newContext({ offline: true, viewport: { width: 390, height: 844 } })
  const page = await ctx.newPage()
  const url = pathToFileURL(join(root, 'register.html'))
  const errors = []
  const cli = (...args) => spawnSync(bin, ['access-check', ...args], {
    cwd: root, encoding: 'utf8', env: { HOME: root, LANG: 'C', PATH: process.env.PATH },
  })
  page.on('request', (r) => { if (r.url() !== url.href) errors.push('network') })
  page.on('pageerror', () => errors.push('script'))
  page.on('console', (m) => { if (m.type() === 'error') errors.push('browser') })
  const source = cli('-form', '-origin', 'https://operator.example.invalid')
  expect(source.status).toBe(0)
  await writeFile(url, source.stdout, { mode: 0o600 })
  await page.goto(url.href)
  const el = (id) => page.locator('#' + id)
  const fill = async (values) => {
    for (const [id, value] of Object.entries(values)) await el(id).fill(value)
  }
  const tenant = '12345678-0000-4000-8000-123456789012'
  const ms = '11111111-0000-4000-8000-123456789012'
  for (const [key, client] of Object.entries({
    google: '1234-synthetic.apps.googleusercontent.com', microsoft: ms, github: 'A'.repeat(20),
  })) {
    await el('login').selectOption(key)
    await expect(el('callback')).toHaveText('https://operator.example.invalid/api/v1/auth/' + key + '/callback')
    await expect(el('client')).toHaveValue('')
    await fill({ client })
    if (key === 'microsoft') {
      await expect(el('draftLogin')).not.toContainText(ms)
      await fill({ tenant })
    }
    const draft = JSON.parse(await el('draftLogin').textContent())
    expect(Object.keys(draft)).toEqual([key])
    expect(draft[key].client_id).toBe(client)
    expect(draft[key].client_secret_file).toBe('PRIVATE_PATH/' + key + '.secret')
    expect(draft[key].tenant_id).toBe(key === 'microsoft' ? tenant : undefined)
  }
  await el('lang').click()
  await expect(page.locator('html')).toHaveAttribute('lang', 'es')
  const ids = { workspace: 'w'.repeat(26), project: 'p'.repeat(26), actor: 'a'.repeat(26) }
  await fill(ids)
  for (const [provider, fields] of Object.entries({
    jira: { site: 'test', scope: 'TEST', resource: '25', extra: '7', repo: 'test/products' },
    linear: { scope: tenant, extra: ms, repo: 'test/products' },
    github: { scope: 'test/products', resource: '42' },
  })) {
    await el('tracker').selectOption(provider)
    await expect(el('draftTracker')).not.toContainText('read_ref')
    await fill({ ...fields, alias: 'review', branch: 'test', base: 'c'.repeat(40) })
    const draft = await el('draftTracker').textContent()
    const [grant] = JSON.parse(draft)
    expect(grant.create_ref).toBeUndefined()
    expect(grant.provider).toBe(provider)
    const dir = join(root, 'reader-' + provider)
    await mkdir(dir, { mode: 0o700 })
    await writeFile(join(dir, 'bindings.json'), draft, { mode: 0o600 })
    const check = cli('-tracker-bindings', dir, '-alias', 'review',
      '-workspace', ids.workspace, '-project', ids.project, '-actor', ids.actor)
    expect(check.status).toBe(1)
    expect(JSON.parse(check.stdout)).toMatchObject({
      provider_requests: 0, live_verified: false, tracker: {
        provider, read: 'reference_unavailable', create: 'not_configured', repository_pinned: true,
      },
    })
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await auditPage(page, 'offline-registration')
  await el('reset').focus()
  await page.keyboard.press('Enter')
  await expect(el('draftTracker')).not.toContainText('read_ref')
  await expect(el('draftLogin')).not.toContainText('client_id')
  expect(errors).toEqual([])
  await ctx.close()
  result.checks.push('Offline registration for three login providers and three read-only grants, no credentials or network')
}
let proc, browser
const messages = []
let origin
const result = { browser: 'Chromium', provider_turns: 0, deployments: 0, checks: [] }
try {
  provision('init', 'operator', owner)
  provision('add', 'observer', other)
  // A throwaway registration exercises local reauthentication only. The test
  // never approves an identity, follows a provider URL or installs a reader.
  const providersFile = join(root, 'providers.json')
  const testReference = join(root, 'test-only.ref')
  await writeFile(testReference, pw(), { mode: 0o600, flag: 'wx' })
  await writeFile(
    providersFile,
    JSON.stringify({ github: { client_id: 'synthetic-only', client_secret_file: testReference } }),
    { mode: 0o600, flag: 'wx' },
  )
  proc = spawn(bin, ['serve', '-listen', '127.0.0.1:0', '-state', privateState, '-login-providers', providersFile], {
    cwd: root,
    env: { PATH: process.env.PATH, HOME: root, LANG: 'C' },
    stdio: ['ignore', 'pipe', 'pipe'],
  })
  origin = await new Promise((ok, no) => {
    const t = setTimeout(() => no(Error('Go listen timeout')), 15000)
    proc.stdout.on('data', (s) => {
      const m = s.toString().match(/https:\/\/127\.0\.0\.1:\d+/)
      if (m) {
        clearTimeout(t)
        ok(m[0])
      }
    })
    proc.once('exit', (code) => {
      clearTimeout(t)
      no(Error('Go process exited ' + code))
    })
  })
  // Pin exactly this generated test leaf, never disable certificate checking.
  const cert = await readFile(join(privateState, 'loopback.crt'))
  const x509 = new X509Certificate(cert)
  const spki = createHash('sha256')
    .update(x509.publicKey.export({ type: 'spki', format: 'der' }))
    .digest('base64')
  await new Promise((ok, no) => {
    const r = request(origin + '/readyz', { ca: cert, rejectUnauthorized: true }, (resp) => {
      if (resp.statusCode !== 200) no(Error('Readiness HTTP ' + resp.statusCode))
      else {
        resp.resume()
        resp.on('end', ok)
      }
    })
    r.on('error', no)
    r.end()
  })
  result.checks.push('TLS verified with exact loopback leaf')
  browser = await chromium.launch({
    headless: true,
    chromiumSandbox: true,
    ...(process.env.CHROMIUM_BIN ? { executablePath: process.env.CHROMIUM_BIN } : {}),
    args: ['--ignore-certificate-errors-spki-list=' + spki],
  })
  await checkRegistration(browser)
  if (process.env.MINKA_VERIFY_TOUR === '1') await checkPilot(browser, bin, root, out)
  const context = await browser.newContext({ viewport: { width: 1440, height: 950 } })
  const page = await context.newPage()
  page.on('pageerror', (e) => messages.push('page: ' + e.message))
  page.on('console', (e) => {
    if (/refused to|Content Security Policy/i.test(e.text())) messages.push('csp: ' + e.text())
  })
  await checkEntry(page, origin, out, result.checks)
  await expect(page.getByRole('button', { name: 'Change theme' })).toBeVisible()
  await expect(page.getByRole('button', { name: /^$/ })).toHaveCount(0)
  await checkPilotDialog(page)
  result.checks.push('Read-only historical example rejects a changed copy and returns focus without writing')
  await checkRejectedLogin(page, origin, pw())
  result.checks.push(
    'Rejected local sign-in clears the password, keeps credentials out of the view and restores focus',
  )
  await page.getByLabel('Username').fill('operator')
  await page.getByLabel('Password').fill(owner)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Settings', exact: true })).toBeVisible()
  const setup = page.getByTestId('setup-journey')
  await expect(setup).toHaveAttribute('data-step', 'create_or_select_workspace')
  await auditPage(page, 'onboarding')
  await page.screenshot({ path: join(out, 'minka-onboarding.png'), animations: 'disabled' })
  await checkRejectedLink(page, origin, pw())
  result.checks.push('A rejected local link confirmation rechecks the same session once without an OAuth redirect or password replay')
  await setup.getByRole('button', { name: 'Choose workspace' }).click()
  await expect(page.getByLabel('Workspace name')).toBeFocused()
  result.checks.push('Packaged SPA login against Go session API')
  // Inject a lost acknowledgement only after the real local Go transaction
  // succeeded. The browser must re-submit explicitly, with the original key.
  await page.evaluate(() => {
    const send = window.fetch.bind(window)
    window.fetch = async (url, init) => {
      const response = await send(url, init)
      if (url === '/api/v1/workspaces' && init?.method === 'POST' && response.ok) {
        window.fetch = send
        await response.arrayBuffer()
        throw new TypeError('Synthetic acknowledgement loss')
      }
      return response
    }
  })
  async function createWorkspace() {
    const pending = page.waitForRequest(
      (r) => r.url() === origin + '/api/v1/workspaces' && r.method() === 'POST',
    )
    await page.getByLabel('Workspace name').fill('Minka UI test')
    await page.getByRole('button', { name: 'Create', exact: true }).first().click()
    return (await pending).headerValue('idempotency-key')
  }
  const originalKey = await createWorkspace()
  await expect(page.getByText(/Result unconfirmed/)).toBeVisible()
  if (
    !(await page.evaluate(() => {
      const data = sessionStorage.getItem('minka.commands.v1')
      return (
        !!data &&
        !data.includes('Minka UI test') &&
        !data.includes('workspaces') &&
        JSON.parse(data).length === 1
      )
    }))
  )
    throw Error('Pending command was not isolated')
  await page.reload({ waitUntil: 'domcontentloaded' })
  await expect(page.getByRole('heading', { name: 'Settings', exact: true })).toBeVisible()
  const retryKey = await createWorkspace()
  await expect(page.getByLabel('Project name')).toBeVisible()
  if (!originalKey || retryKey !== originalKey) throw Error('Command identity lost on reload')
  await expect.poll(() => page.evaluate(() => sessionStorage.getItem('minka.commands.v1'))).toBeNull()
  const created = await page.evaluate(
    async () => (await (await fetch('/api/v1/workspaces')).json()).workspaces.length,
  )
  if (created !== 1) throw Error('Duplicate workspace created')
  result.checks.push(
    'Injected response loss after Go commit, explicit same-tab retry after reload, one workspace',
  )

  await expect(setup).toHaveAttribute('data-step', 'create_or_select_project')
  await setup.getByRole('button', { name: 'Choose project' }).click()
  await expect(page.getByLabel('Project name')).toBeFocused()
  await page.getByLabel('Project name').fill('Readiness pilot')
  await page.getByRole('button', { name: 'Create', exact: true }).last().click()
  await expect(page.getByLabel('Repository owner/name')).toBeVisible()
  await expect(setup).toHaveAttribute('data-step', 'configure_project')
  await page.reload({ waitUntil: 'domcontentloaded' })
  await expect(setup).toHaveAttribute('data-step', 'configure_project')
  await setup.getByRole('button', { name: 'Review setup' }).click()
  const tracker = page.locator('.binding select').first()
  await expect(tracker).toBeFocused()
  await tracker.selectOption('github')
  await expect(page.locator('.binding')).toContainText('No registration for your account')
  await expect(page.getByRole('button', { name: 'Pin policy', exact: true })).toBeDisabled()
  const registration = page.locator('.operator-details')
  await registration.locator('summary').click()
  const refs = await registration.locator('dd').allTextContents()
  if (refs.length !== 3 || refs.some((x) => !x || x.length !== 26) || new Set(refs).size !== 3)
    throw Error('Invalid registration scope')
  await expect(registration).toContainText('GitHub Issues requires')
  for (const [key, label] of [
    ['jira', 'Jira Cloud requires'],
    ['linear', 'Linear requires'],
  ]) {
    await tracker.selectOption(key)
    await expect(registration).toContainText(label)
    await expect(page.getByRole('button', { name: 'Pin policy', exact: true })).toBeDisabled()
  }
  await page.getByRole('button', { name: 'Refresh registration status' }).click()
  await expect(page.locator('.binding')).toContainText('No registration for your account')
  await registration.locator('summary').click()
  result.checks.push(
    'Actor-specific registration guidance for GitHub, Jira and Linear remains separate from sign-in',
  )
  await tracker.selectOption('local')
  await expect(page.locator('.binding')).toContainText('No tracker is contacted')
  result.checks.push('Unregistered tracker blocked before policy save without external calls')
  await page.getByLabel('Repository owner/name').fill('obahamondev/Minka')
  await page.getByLabel('Exact base SHA').fill('0123456789012345678901234567890123456789')
  await expect(page.getByRole('button', { name: 'Pin policy', exact: true })).toBeEnabled({ timeout: 10000 })
  await page.getByRole('button', { name: 'Pin policy', exact: true }).click()
  await expect(page.getByText('Policy pinned; this does not authorize a worker.')).toBeVisible()
  result.checks.push('Workspace/project created, local policy pinned via UI')
  await expect(setup).toHaveAttribute('data-step', 'preview_ticket')
  const dst = page.getByTestId('evidence-target')
  const field = dst.getByLabel('Private destination JSON')
  await expect(field).toHaveCount(0)
  await dst.getByRole('button', { name: 'Show destination' }).click()
  await dst.getByRole('button', { name: 'Select JSON' }).click()
  await expect(field).toBeFocused()
  const matches = await field.evaluate(async (el) => {
    const dst = JSON.parse(el.value)
    const o = await (await fetch('/api/v1/onboarding')).json()
    const s = await (await fetch('/api/v1/session')).json()
    return (
      el.readOnly &&
      el.selectionStart === 0 &&
      el.selectionEnd === el.value.length &&
      Object.keys(dst).sort().join(',') === 'digest,owner,policy,project,schema,workspace' &&
      dst.schema === 'minka.evidence.destination.v1' &&
      dst.workspace === o.workspace &&
      dst.project === o.project &&
      dst.owner === s.user.id &&
      dst.policy === o.plan.digest &&
      dst.digest === o.evidence_target.digest
    )
  })
  if (!matches) throw Error('Unexpected private handoff')
  await dst.getByRole('button', { name: 'Hide' }).click()
  await expect(field).toHaveCount(0)
  await setup.getByRole('button', { name: 'Prepare ticket' }).click()
  result.checks.push(
    'Server-guided setup restores unfinished project at policy and opens a local ticket without a tracker grant',
  )
  await page.getByLabel('Title', { exact: true }).fill('Verify health endpoint')
  await page.getByLabel('Context', { exact: true }).fill('Synthetic local integration test only')
  await page.getByLabel('Requirements (one per line)').fill('Expose GET /healthz')
  await page.getByLabel('Acceptance criteria (one per line)').fill('GET /healthz returns JSON status ok')
  await page.getByRole('button', { name: 'Preview', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Review ticket preview' })).toBeVisible()
  const savedDigest = await page.getByRole('dialog').locator('p.mono').innerText()
  await page.reload({ waitUntil: 'domcontentloaded' })
  await expect(page.getByRole('dialog').locator('p.mono')).toHaveText(savedDigest)
  result.checks.push('Session reload restores the exact saved preview before confirmation')
  await page.getByRole('button', { name: 'Confirm ticket', exact: true }).click()
  await expect(
    page.getByText('Ticket confirmed. Execution remains subject to operator authorization.'),
  ).toBeVisible()
  await expect(page.locator('.inspector h2')).toHaveText('Verify health endpoint')
  result.checks.push('Explicit ticket preview/confirmation returns persisted inspector')
  await expect(page.locator('.kanban-ticket')).toHaveCount(1)
  await expect(page.locator('.inspector [data-blocker="worker_not_authorized"]')).toHaveText(
    'Worker not authorized',
  )
  const pin = await page.getByRole('link', { name: 'Revision link · r1' }).getAttribute('href')
  if (!pin || !pin.startsWith('#/workspaces/')) throw Error('No local revision link')
  const lanes = page.getByRole('region', { name: 'Ticket stages', exact: true })
  await expect(lanes.locator('.kanban-col')).toHaveCount(7)
  await expect(lanes).toHaveAttribute('tabindex', '0')
  await lanes.press('End')
  await expect(lanes.locator('.kanban-col').last()).toBeInViewport()
  await lanes.press('Home')
  await expect(lanes.locator('.kanban-ticket')).toBeInViewport()
  await page.getByRole('button', { name: 'Stage list', exact: true }).click()
  await expect(lanes).toHaveClass(/stage-list/)
  await page.evaluate(() => window.scrollTo(0, 0))
  await auditPage(page, 'inspector')
  await page.screenshot({ path: join(out, 'minka-inspector.png'), fullPage: true, animations: 'disabled' })
  await page.getByRole('button', { name: 'Columns', exact: true }).click()
  await page.getByRole('button', { name: 'Close inspector' }).click()
  await expect(lanes.locator('.kanban-col').last()).toBeInViewport()
  await page.evaluate(() => window.scrollTo(0, 0))
  await auditPage(page, 'board')
  await page.screenshot({ path: join(out, 'minka-board.png'), fullPage: true, animations: 'disabled' })
  result.checks.push(
    'Seven board columns support keyboard panning and a full-width stage list without changing the ticket',
  )
  await page.getByRole('button', { name: 'Review stage', exact: true }).click()
  const change = page.getByRole('dialog', { name: 'Stage change request' })
  await expect(change).toBeVisible()
  await change.getByLabel('Requested stage').selectOption('build')
  await change.getByLabel('Scope of change').fill('Review the build entry conditions')
  await change
    .getByLabel('Justification')
    .fill('Verify prerequisites before requesting another release review')
  await change.getByRole('button', { name: 'Preview impact' }).click()
  await expect(change.getByText('Blocked by policy')).toBeVisible()
  await expect(change.getByRole('button', { name: 'Send to inbox' })).toHaveCount(0)
  await auditPage(page, 'impact')
  await page.screenshot({ path: join(out, 'minka-impact.png') })
  await change.getByLabel('Requested stage').selectOption('intake')
  await change.getByLabel('Scope of change').fill('Clarify the intake evidence')
  const [previewResponse] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/transitions/preview') && r.request().method() === 'POST'),
    change.getByRole('button', { name: 'Preview impact' }).click(),
  ])
  const stagePreview = await previewResponse.json()
  if (!previewResponse.ok() || stagePreview.next !== 'confirm_change' || !stagePreview.preview_digest)
    throw Error('No eligible intake preview')
  const submit = change.getByRole('button', { name: 'Send to inbox' })
  await expect(submit).toBeDisabled()
  const consent = change.getByRole('checkbox')
  await expect(consent).toBeVisible()
  await consent.check()
  await expect(submit).toBeEnabled()
  const [sent] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/transitions') && r.request().method() === 'POST', {
      timeout: 10000,
    }),
    submit.click(),
  ])
  if (!sent.ok()) throw Error('Transition request rejected. HTTP ' + sent.status())
  const acknowledged = await sent.json()
  if (
    sent.request().postDataJSON().preview_digest !== stagePreview.preview_digest ||
    acknowledged.request?.proposal?.preview_digest !== stagePreview.preview_digest ||
    acknowledged.request?.status !== 'pending' ||
    acknowledged.execution_authorized !== false
  )
    throw Error('Wrong change acknowledgement or unexpected execution authority')
  await expect(page.getByRole('heading', { name: 'Decision inbox' })).toBeVisible()
  const index = await page.evaluate(async (scope) => {
    const cursor = (await (await fetch(scope + '/snapshot')).json()).cursor
    const data = await (await fetch(scope + '/inbox/index?at=' + encodeURIComponent(cursor))).json()
    return (
      data.cursor === cursor &&
      data.pending === 1 &&
      data.total === 1 &&
      data.requests.length === 1 &&
      data.requests.every((x) => !('proposal' in x || 'answer' in x || 'allowed_decisions' in x))
    )
  }, sent.url().split('/tickets/')[0].slice(origin.length))
  if (!index) throw Error('Expanded or stale inbox index')
  const [selected] = await Promise.all([
    page.waitForResponse(
      (resp) =>
        resp.url().includes('/inbox/' + acknowledged.request.id + '?at=') &&
        resp.request().method() === 'GET',
    ),
    page.locator('.ticket-row').first().click(),
  ])
  const item = await selected.json()
  if (!selected.ok() || item.subject !== acknowledged.request.subject || item.allowed_decisions.length !== 0)
    throw Error('Wrong subject or self decision advice')
  result.checks.push(
    'Lightweight scoped inbox index and server-authorized request detail share the same subject',
  )
  await expect(page.getByRole('dialog').getByText('Impact review')).toBeVisible()
  const authorReview = page.getByRole('dialog')
  await expect(
    authorReview.getByRole('heading', { name: 'Verify health endpoint', exact: true }),
  ).toBeVisible()
  await expect(authorReview.getByRole('region', { name: 'Review context' })).toContainText(
    'Another reviewer must decide.',
  )
  await authorReview.locator('.decision-brief summary').click()
  await expect(authorReview.locator('.decision-brief dd')).toContainText([acknowledged.request.subject])
  await expect(authorReview.locator('.decision-brief .deadline time')).toHaveAttribute(
    'datetime',
    new Date(item.expires * 1000).toISOString(),
  )
  await auditPage(page, 'creator-request')
  await page.screenshot({ path: join(out, 'minka-independent.png'), animations: 'disabled' })
  await expect(
    page.getByRole('dialog').getByRole('button', { name: 'Approve reviewed request', exact: true }),
  ).toHaveCount(0)
  // Exercise the Go guard separately from the hidden control. Only the
  // synthetic creator on this run's throwaway loopback project is used.
  const detail = new URL(selected.url())
  if (detail.origin !== origin || !detail.pathname.endsWith('/inbox/' + item.id) ||
      item.status !== 'pending' || item.revision !== 1) throw Error('Wrong synthetic decision target')
  result.creatorDecision = await page.evaluate(async ({ path, revision, subject }) => {
    const session = await (await fetch('/api/v1/session')).json()
    if (!session.csrf) throw Error('Missing local session')
    const response = await fetch(path + '/decision', {
      method: 'POST', redirect: 'error', mode: 'same-origin',
      headers: { 'Content-Type':'application/json','X-CSRF-Token':session.csrf,'Idempotency-Key':crypto.randomUUID() },
      body:JSON.stringify({revision, subject, decision:'approve', reason:'Synthetic author denial check', answer:''}),
    })
    return response.status
  }, {path: detail.pathname, revision: item.revision, subject: item.subject})
  if (result.creatorDecision !== 403) throw Error('Expected creator decision denial')
  result.checks.push('The synthetic creator submitted the exact request to Go and received HTTP 403 before a different actor reviewed it')
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.locator('.ticket-row').first()).toBeFocused()
  result.checks.push('Missing dependencies block advancement, explicit revision request cannot self-approve')
  await page.getByRole('button', { name: 'Monitoring', exact: true }).click()
  const report = page.getByRole('region', { name: 'Project metrics' })
  await expect(report.locator('tbody tr')).toHaveCount(1)
  await expect(report.locator('tbody tr td').nth(2)).toHaveText('Not measured')
  await expect(report.locator('tbody tr td').last()).toHaveText('Not measured')
  await expect(report).toContainText('No production closure')
  await report.getByLabel('Current stage').selectOption('deploy')
  await expect(report).toContainText('No tickets match this selection.')
  await report.getByLabel('Current stage').selectOption('')
  await report.getByLabel('Delivery window').selectOption('30')
  await expect(report.locator('tbody tr')).toHaveCount(1)
  await report.evaluate((el) => el.closest('.project-meter').scrollIntoView({ block: 'start' }))
  await page.screenshot({ path: join(out, 'minka-metrics.png'), animations: 'disabled' })
  result.checks.push('Authorized project meters distinguish unknown usage, queue, stage and delivery window')
  const events = page.locator('.project-events')
  const toggle = events.getByLabel('All project events')
  await expect(toggle).not.toBeChecked()
  await toggle.check()
  await events.getByLabel('Ticket, action or digest').fill('review_requested')
  await expect(events.locator('.feed li')).toHaveCount(1)
  const file = page.waitForEvent('download', { timeout: 10000 })
  await events.getByRole('button', { name: 'Export visible events' }).click()
  const evidence = JSON.parse(await readFile(await (await file).path(), 'utf8'))
  if (
    evidence.payload.events.length !== 1 ||
    evidence.payload.events[0].kind !== 'review_requested' ||
    'actor' in evidence.payload.events[0] ||
    !/^sha256:[a-f0-9]{64}$/.test(evidence.digest)
  )
    throw Error('Export not scoped to visible rows')
  await events.locator('.target').first().click()
  await expect(page.locator('.inspector')).toContainText('Latest evidence by stage')
  await page.getByRole('button', { name: 'Open attempt history' }).click()
  await expect(page.getByText('No recorded agent attempts for this revision.')).toBeVisible()
  result.checks.push('Scoped timeline export, cited status and empty run history without invented usage')
  const conversation = page.locator('.conversation')
  await expect(conversation.getByText('Clarify the intake evidence', { exact: true })).toBeVisible()
  await expect(conversation.getByRole('link', { name: 'Thread link · r1' })).toHaveAttribute(
    'href',
    pin.replace('/board', '/threads'),
  )
  await page.evaluate(() => window.scrollTo(0, 0))
  await page.screenshot({ path: join(out, 'minka-threads.png'), animations: 'disabled' })
  await conversation.getByRole('button', { name: 'Ask or propose a change' }).click()
  await conversation.getByLabel('Question or instruction').fill('What should I check?')
  await conversation.getByRole('button', { name: 'Preview impact' }).click()
  await expect(conversation.getByText(/These are the current criteria/)).toBeVisible()
  await expect(conversation.getByRole('button', { name: 'Send to inbox' })).toHaveCount(0)
  await conversation.getByRole('button', { name: 'Discard draft' }).click()
  result.checks.push('Revision-pinned public messages and inline clarification without a new request or turn')
  await page.getByRole('button', { name: 'Overview', exact: true }).click()
  await page.getByRole('button', { name: 'Close inspector' }).click()
  await expect(page.getByRole('heading', { name: 'From intent to evidence' })).toBeVisible()
  await expect(page.locator('.orbit-stop')).toHaveCount(7)
  await expect(page.locator('.orbit-stop').first()).toHaveAccessibleName('01 · Intake · 1 ticket')
  await expect(page.getByRole('button', { name: 'Approvals · 1', exact: true })).toBeVisible()
  const markerName = async (marker, title) => {
    const code = (await marker.locator('.orbit-code').first().textContent()).trim()
    expect(code).toMatch(/^.{12} · r[1-9][0-9]*$/u)
    await expect(marker).toHaveAccessibleName('Open ticket ' + code + ' ' + title)
  }
  await markerName(page.locator('.orbit-card'), 'Verify health endpoint')
  await page.locator('.orbit-card').press('Enter')
  await expect(page.locator('.inspector h2')).toHaveText('Verify health endpoint')
  await page.getByRole('button', { name: 'Close inspector' }).click()
  await page.getByRole('button', { name: 'Zoom in' }).click()
  await expect(page.locator('.orbit')).toHaveClass(/magnified/)
  await page.locator('.orbit-overlay').press('ArrowRight')
  await page.getByRole('button', { name: 'Reset map' }).click()
  await expect(page.locator('.orbit')).not.toHaveClass(/magnified/)
  await page.evaluate(() => window.scrollTo(0, 0))
  await expect(page.locator('.topbar')).toBeInViewport()
  await auditPage(page, 'overview')
  await page.screenshot({ path: join(out, 'minka-overview.png'), fullPage: true, animations: 'disabled' })
  result.renderer = await page.locator('.orbit').getAttribute('data-renderer')
  await page.getByRole('button', { name: '2D view' }).click()
  await expect(page.locator('.orbit')).toHaveAttribute('data-renderer', 'svg')
  await expect(page.locator('.orbit-tube')).toHaveCount(7)
  await page.locator('.phase-select').first().press('Enter')
  await expect(page.locator('.phase-select').first()).toHaveAttribute('aria-pressed', 'true')
  await expect(page.locator('.ticket-row')).toHaveCount(1)
  result.checks.push('Seven stage keyboard map, actual ticket inspector, zoom and SVG fallback')
  // Snapshot for real scope IDs, not injected state. A fresh independent actor
  // receives no project data; authenticated actor's missing scope is denied.
  const scoped = await page.evaluate(async () => {
    const r = await fetch('/api/v1/onboarding')
    const j = await r.json()
    return `/api/v1/workspaces/${j.workspace}/projects/${j.project}`
  })
  const observed = await page.evaluate(async (p) => {
    const r = await fetch(p + '/snapshot')
    const s = await r.json()
    return {
      count: s.tickets.length,
      worker: s.worker_authorized,
      phase: s.tickets[0].phase,
      admission: s.tickets[0].admission,
    }
  }, scoped)
  if (observed.count !== 1 || observed.worker !== false || observed.phase !== 'intake')
    throw Error('Unexpected actual worker state')
  await page.reload({ waitUntil: 'domcontentloaded' })
  await expect(page.locator('.ticket-row').getByText('Verify health endpoint', { exact: true })).toBeVisible({
    timeout: 15000,
  })
  await expect(page.locator('.top-controls')).toContainText('Live', { timeout: 15000 })
  result.checks.push('Reload reconciles actual snapshot and live SSE connection without duplicate tickets')
  // Verify reflow at a tablet width and the layout viewport equivalent of
  // 1440 CSS px viewed at 200%. This does not simulate a screen reader.
  async function layout(lang, theme) {
    const initial = page.viewportSize()
    await expect(page.locator('html')).toHaveAttribute('lang', lang)
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme)
    const skip = page.getByRole('button', {
      name: lang === 'es' ? 'Saltar al contenido' : 'Skip to content',
      exact: true,
    })
    await skip.focus()
    await expect(skip).toBeInViewport()
    await skip.press('Enter')
    await expect(page.locator('main h1')).toBeFocused()
    for (const [width, height] of [
      [1440, 950],
      [1024, 768],
      [720, 475],
      [390, 844],
    ]) {
      await page.setViewportSize({ width, height })
      await expect(page.locator('nav [aria-current="page"]')).toBeVisible()
      await expect(page.locator('nav .nav-count')).toBeVisible()
      await expect(page.locator('nav .nav-count')).toHaveText('1')
      await expect(page.getByRole('button', { name: /^$/ })).toHaveCount(0)
      const fit = await page.evaluate(async () => {
        await document.fonts.ready
        await new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)))
        const scope = document.documentElement
        const controls = Array.from(
          document.querySelectorAll('nav button,.top-controls button,.selectors select'),
        )
        return (
          scope.scrollWidth <= scope.clientWidth + 1 &&
          controls.every((el) => {
            const b = el.getBoundingClientRect()
            return b.width >= 24 && b.height >= 24 && b.left >= -1 && b.right <= scope.clientWidth + 1
          })
        )
      })
      if (!fit) throw Error('Control size or horizontal overflow at ' + width + ' px in ' + lang)
    }
    await page.setViewportSize(initial)
  }
  await layout('en', 'dark')
  await page.getByRole('button', { name: 'ES', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Resumen', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Cambiar tema' }).click()
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light')
  await expect(page.locator('[data-connection="live"]')).toHaveText('En vivo')
  await expect(page.locator('.ticket-row').first()).toContainText('En cola')
  await layout('es', 'light')
  result.checks.push(
    'Named controls, keyboard skip, approval count, reflow and navigation targets at 390, 720, 1024 and 1440 px in both languages',
  )
  await page.screenshot({ path: join(out, 'minka-overview-es.png'), fullPage: true, animations: 'disabled' })
  await page.setViewportSize({ width: 390, height: 844 })
  await expect(page.locator('.orbit-compact')).toBeVisible()
  await page.locator('.orbit-compact').click()
  await expect(page.locator('.inspector h2')).toHaveText('Verify health endpoint')
  await expect(page.locator('.inspector [data-blocker="worker_not_authorized"]')).toHaveText(
    'Worker sin autorización',
  )
  await expect(page.locator('.inspector [data-blocker="repository_unverified"]')).toHaveText(
    'Repositorio sin verificar',
  )
  await auditPage(page, 'mobile-es')
  await page.screenshot({ path: join(out, 'minka-mobile-es.png'), animations: 'disabled' })
  result.checks.push('Spanish, light mode and mobile ticket navigation')
  const panel = page.getByRole('dialog', { name: 'Verify health endpoint' })
  await expect(panel).toHaveAttribute('aria-modal', 'true')
  await expect(panel.getByRole('button', { name: 'Cerrar inspector' })).toBeFocused()
  // A modal makes the background inert without removing it from the DOM.
  // Test the native property and an actual focus attempt for each surface.
  for (const selector of ['.sidebar', '.workspace-shell']) {
    const keptFocus = await page.locator(selector).evaluate((el) => {
      const before = document.activeElement
      const control = el.querySelector('button:not(:disabled),select:not(:disabled)')
      if (!el.inert || !control || !before?.closest('[role=dialog]')) return false
      control.focus()
      return document.activeElement === before
    })
    if (!keptFocus) throw Error('Background accepted focus behind mobile inspector: ' + selector)
  }
  await page.keyboard.press('Shift+Tab')
  await expect(panel.getByRole('link', { name: /Enlace de revisión/ })).toBeFocused()
  await page.keyboard.press('Shift+Tab')
  if (!(await panel.evaluate((el) => el.contains(document.activeElement))))
    throw Error('Focus escaped mobile inspector')
  await page.keyboard.press('Escape')
  await expect(panel).toHaveCount(0)
  await expect(page.locator('.orbit-compact')).toBeFocused()
  await expect(page.getByRole('button', { name: 'Salir', exact: true })).toBeVisible()
  const primary = page.getByRole('navigation', { name: 'Navegación principal' })
  await expect(primary.getByRole('button', { name: /./ })).toHaveCount(8)
  await primary.getByRole('button', { name: 'Tablero', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Tablero', exact: true })).toBeFocused()
  result.checks.push(
    'Keyboard focus stays inside mobile inspector, Escape restores the trigger and all eight navigation controls have names',
  )
  const mobileBoard = page.getByRole('region', { name: 'Etapas del ticket', exact: true })
  await expect(mobileBoard).toHaveClass(/stage-list/)
  await expect(mobileBoard.locator('.kanban-col')).toHaveCount(7)
  if (!(await mobileBoard.evaluate((b) => b.scrollWidth <= b.clientWidth + 1)))
    throw Error('Mobile stage list overflow')
  await page.screenshot({ path: join(out, 'minka-board-mobile.png'), animations: 'disabled' })
  const c2 = await browser.newContext()
  const p2 = await c2.newPage()
  p2.on('pageerror', (e) => messages.push('reviewer: ' + e.message))
  p2.on('console', (e) => {
    if (/refused to|Content Security Policy/i.test(e.text())) messages.push('reviewer csp: ' + e.text())
  })
  await p2.goto(origin, { waitUntil: 'domcontentloaded' })
  await p2.getByLabel('Username').fill('observer')
  await p2.getByLabel('Password').fill(other)
  await p2.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(p2.getByRole('heading', { name: 'Settings', exact: true })).toBeVisible()
  const denied = await p2.evaluate(
    async (p) => ({
      snapshot: (await fetch(p + '/snapshot')).status,
      metrics: (await fetch(p + '/metrics?at=other')).status,
      events: (await fetch(p + '/events?once=1')).status,
    }),
    scoped,
  )
  if (
    ![403, 404].includes(denied.snapshot) ||
    ![403, 404].includes(denied.events) ||
    ![403, 404].includes(denied.metrics)
  )
    throw Error('Cross-project scope not denied')
  result.checks.push('Second authenticated actor denied project read, metrics and SSE')
  // Grant and revoke actual project access through owner UI. Only the
  // temporary second actor may review the synthetic stage request.
  await page.setViewportSize({ width: 1440, height: 1024 })
  await page.getByRole('button', { name: 'EN', exact: true }).click()
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  const membership = page.locator('.members')
  await membership.getByLabel('Member username').fill('observer')
  async function access(role) {
    await membership.getByLabel('Workspace role').selectOption(role)
    await membership.getByRole('button', { name: 'Review access', exact: true }).click()
    const apply = membership.getByRole('button', { name: 'Apply access', exact: true })
    await expect(apply).toBeDisabled()
    await membership.getByLabel('I confirm this access change').check()
    await apply.click()
    await expect(membership.getByText('Membership updated.', { exact: true })).toBeVisible()
  }
  await access('admin')
  await expect(membership.getByRole('button', { name: 'Edit access for observer' })).toBeVisible()
  await p2.reload({ waitUntil: 'domcontentloaded' })
  await p2.locator('#workspace').selectOption({ label: 'Minka UI test' })
  const resume = p2.getByTestId('setup-journey')
  await expect(resume).toHaveAttribute('data-step', 'create_or_select_project')
  await p2.reload({ waitUntil: 'domcontentloaded' })
  await expect(resume).toHaveAttribute('data-step', 'create_or_select_project')
  await expect(p2.locator('#workspace option:checked')).toHaveText('Minka UI test')
  await expect(p2.locator('#project')).toHaveValue('')
  result.checks.push('Second actor resumes at the selected workspace without inheriting an owner project')
  await p2.locator('#project').selectOption({ label: 'Readiness pilot' })
  await expect(p2.locator('.top-controls')).toContainText('Live', { timeout: 15000 })
  if (await p2.evaluate(async () => !!(await (await fetch('/api/v1/onboarding')).json()).evidence_target))
    throw Error('Owner destination disclosed to administrator')
  result.checks.push(
    'Owner-only destination matches the local policy and remains absent for a second project administrator',
  )
  await p2.getByRole('button', { name: /^Approvals/ }).click()
  await p2.locator('.ticket-row').first().click()
  const review = p2.getByRole('dialog')
  await review.getByLabel('Decision reason').fill('Reviewed the affected inputs in this synthetic intake')
  const approve = review.getByRole('button', { name: 'Approve reviewed request' })
  await expect(approve).toBeEnabled()
  await expect(review.getByRole('heading', { name: 'Verify health endpoint', exact: true })).toBeInViewport()
  await p2.screenshot({ path: join(out, 'minka-inbox.png') })
  // Drop only the response after the second actor's real POST has landed.
  // Reconciliation must use the authorized read path, with no repeat POST.
  let decisionsSent = 0
  const countDecisions = (r) => {
    if (r.method() === 'POST' && r.url().endsWith('/decision')) decisionsSent++
  }
  p2.on('request', countDecisions)
  await p2.evaluate(() => {
    const send = window.fetch.bind(window)
    window.fetch = async (url, init) => {
      const reply = await send(url, init)
      if (typeof url === 'string' && url.endsWith('/decision') && init?.method === 'POST' && reply.ok) {
        window.fetch = send
        await reply.arrayBuffer()
        throw new TypeError('Synthetic decision acknowledgement loss')
      }
      return reply
    }
  })
  await approve.click()
  await expect(review).toHaveCount(0)
  await expect(p2.getByText(/Decision confirmed from the server record/)).toBeVisible()
  await expect(p2.locator('.ticket-row').first()).toContainText('Approved')
  p2.off('request', countDecisions)
  if (decisionsSent !== 1 || (await p2.evaluate(() => !!sessionStorage.getItem('minka.commands.v1'))))
    throw Error('Unresolved or repeated decision')
  result.checks.push(
    'A dropped reply after a real decision recovers the exact answer and responder with one POST',
  )
  // Reopen the actual recorded subject. The ticket has advanced to r2, so
  // the UI must not present the new revision's title as an r1 fact.
  const approvedRow = p2.locator('.ticket-row').first()
  await approvedRow.focus()
  await p2.keyboard.press('Enter')
  await expect(review.getByRole('heading', { name: 'Verify health endpoint', exact: true })).toBeVisible()
  await expect(review.locator('.outcome')).toContainText(
    'Reviewed the affected inputs in this synthetic intake',
  )
  await expect(review.getByLabel('Decision reason')).toHaveCount(0)
  await expect(review.getByRole('button', { name: 'Approve reviewed request' })).toHaveCount(0)
  const firstMoment = item.history.requested
  const trail = review.locator('.review-stamps li')
  await expect(trail).toHaveCount(2)
  await expect(trail.first()).toHaveAttribute('data-review-seq', String(firstMoment.sequence))
  const lastSequence = Number(await trail.last().getAttribute('data-review-seq'))
  if (!Number.isSafeInteger(lastSequence) || lastSequence <= firstMoment.sequence)
    throw Error('Unordered decision history')
  const openThread = review.getByRole('link', { name: 'View thread · r1' })
  await expect(openThread).toHaveAttribute('href', pin.replace('/board', '/threads'))
  const [oldThread] = await Promise.all([c2.waitForEvent('page', { timeout: 10000 }), openThread.click()])
  try {
    const timeline = oldThread.locator('.conversation')
    await expect(timeline.getByRole('link', { name: 'Thread link · r1' })).toHaveAttribute(
      'href',
      pin.replace('/board', '/threads'),
      { timeout: 12000 },
    )
    for (const seq of [firstMoment.sequence, lastSequence]) {
      const entry = timeline.locator(`[data-seq="${seq}"]`)
      const stamp = review.locator(`[data-review-seq="${seq}"] time`)
      const expected = await stamp.getAttribute('datetime')
      if (!expected) throw Error('Missing event time')
      await expect(entry.locator('time')).toHaveAttribute('title', expected)
    }
    await expect(timeline.locator(`[data-seq="${lastSequence}"]`)).toContainText(
      'Reviewed the affected inputs in this synthetic intake',
    )
  } finally {
    await oldThread.close()
  }
  result.recovery = { posts: decisionsSent, requested: firstMoment.sequence, decided: lastSequence }
  result.checks.push(
    'The historical approval opens the r1 thread and both event sequences and times agree after r2',
  )
  await p2.screenshot({ path: join(out, 'minka-recorded.png'), animations: 'disabled' })
  await p2.setViewportSize({ width: 390, height: 844 })
  await review.locator('.decision-brief summary').click()
  await expect(review.locator('.decision-brief dd')).toContainText([item.subject])
  if (
    await review.evaluate((el) =>
      [el, el.querySelector('.review-content')].some((n) => n.scrollWidth > n.clientWidth + 1),
    )
  )
    throw Error('Historical decision overflows at mobile width')
  await auditPage(p2, 'recorded-mobile')
  await p2.keyboard.press('Escape')
  await expect(approvedRow).toBeFocused()
  await p2.setViewportSize({ width: 1280, height: 720 })
  result.checks.push(
    'Read-only history restores the original subject and reason after a lost reply and returns keyboard focus at 390 px',
  )

  const versions = await p2.evaluate(async (p) => {
    const snapshot = await (await fetch(p + '/snapshot')).json()
    const ticket = snapshot.tickets[0]
    const { revisions } = await (await fetch(p + '/tickets/' + ticket.ticket + '/revisions')).json()
    return {
      head: ticket.revision,
      history: revisions.map((r) => r.revision),
      authorized: snapshot.worker_authorized,
      distinct: revisions.length === 2 && revisions[0].digest !== revisions[1].digest,
    }
  }, scoped)
  if (
    versions.authorized !== false ||
    versions.head !== 2 ||
    versions.history.join() !== '2,1' ||
    !versions.distinct
  )
    throw Error('Review should create exactly one immutable successor and no authorization')
  result.checks.push(
    'Versioned workspace grant and independent decision preserve both revisions without dispatching',
  )
  await p2.goto(origin + '/' + pin, { waitUntil: 'domcontentloaded' })
  await expect(p2.locator('.inspector h2')).toHaveText('Verify health endpoint')
  await expect(p2.getByRole('link', { name: 'Revision link · r1' })).toHaveAttribute('href', pin)
  await p2.reload({ waitUntil: 'domcontentloaded' })
  await expect(p2.getByRole('link', { name: 'Revision link · r1' })).toHaveAttribute('href', pin)
  const wrong = pin.replace(/\/projects\/[^/]+\//, '/projects/Elsewhere/')
  let dereferenced = false
  p2.on('request', (r) => {
    if (r.url().includes('/projects/Elsewhere/')) dereferenced = true
  })
  await p2.goto(origin + '/' + wrong, { waitUntil: 'domcontentloaded' })
  await expect(p2.getByText('Select the authorized project for this revision.')).toBeVisible()
  await expect(p2.locator('.inspector')).toHaveCount(0)
  if (dereferenced) throw Error('Link attempted a cross-project selection')
  result.checks.push('Pinned r1 reload survives r2 and an out-of-scope link performs no project request')
  // Inspect a real change at v1 before authorizing an independent admin to pin v2.
  await page.getByRole('button', { name: 'Edit policy', exact: true }).click()
  await page.getByLabel('Max tokens', { exact: true }).fill('6500')
  const simulate = page.getByRole('button', { name: 'Simulate policy' })
  const [simulated] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/configure/preview') && r.request().method() === 'POST', {
      timeout: 10000,
    }),
    simulate.click(),
  ])
  const proposed = await simulated.json()
  if (
    !simulated.ok() ||
    proposed.impact?.affected_tickets !== 1 ||
    !proposed.impact.independent_review ||
    proposed.impact.blocked ||
    proposed.applied !== false ||
    proposed.model_turns !== 0 ||
    proposed.provider_requests !== 0 ||
    proposed.impact.after.config.max_tokens !== 6500 ||
    proposed.impact.changed_fields.join() !== 'max_tokens'
  )
    throw Error('Policy simulation must describe one isolated change and leave the version untouched')
  const confirmation = page.getByRole('region', { name: 'Review simulation' })
  await expect(confirmation.getByText('Independent review', { exact: true })).toBeVisible()
  const requestReview = confirmation.getByRole('button', { name: 'Request policy review' })
  await confirmation.getByLabel('Policy change reason').fill('Reduce the maximum for future local tickets')
  await expect(requestReview).toBeDisabled()
  await confirmation.getByLabel('I accept the impact of this policy change.').check()
  const [reconciled] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/guardrails') && r.request().method() === 'GET', {
      timeout: 10000,
    }),
    page.getByRole('button', { name: 'Refresh', exact: true }).click(),
  ])
  if (!reconciled.ok()) throw Error('Cannot reconcile policy history')
  await expect(requestReview).toBeEnabled({ timeout: 10000 })
  await expect(confirmation.getByLabel('Policy change reason')).toHaveValue(
    'Reduce the maximum for future local tickets',
  )
  await requestReview.click()
  await expect(page.locator('.policy-row')).toContainText('Pending')
  await page.locator('.policy-row').click()
  const policyOwner = page.getByRole('dialog', { name: 'Review policy change' })
  await expect(policyOwner.getByRole('button', { name: 'Approve policy' })).toHaveCount(0)
  await expect(policyOwner.getByRole('button', { name: 'Withdraw request' })).toBeVisible()
  await policyOwner.getByRole('button', { name: 'Close policy review' }).click()
  await page.getByRole('button', { name: 'Guardrails', exact: true }).click()
  await expect(page.locator('details.version')).toHaveCount(1)
  await p2.getByRole('button', { name: /^Approvals/ }).click()
  await expect(p2.locator('.policy-row')).toContainText('Pending', { timeout: 15000 })
  await p2.locator('.policy-row').click()
  const policyReviewer = p2.getByRole('dialog', { name: 'Review policy change' })
  const acceptPolicy = policyReviewer.getByRole('button', { name: 'Approve policy' })
  await expect(acceptPolicy).toBeDisabled()
  await policyReviewer.evaluate((el) => (el.scrollTop = 0))
  await p2.screenshot({ path: join(out, 'minka-policy.png'), animations: 'disabled' })
  await policyReviewer
    .getByLabel('Policy decision reason')
    .fill('Reviewed the old ticket and stricter limits')
  await policyReviewer.getByLabel('I reviewed this exact policy and its impact.').check()
  await expect(acceptPolicy).toBeEnabled()
  const [decided] = await Promise.all([
    p2.waitForResponse(
      (r) =>
        r.url().includes('/guardrails/') && r.url().endsWith('/decision') && r.request().method() === 'POST',
      { timeout: 10000 },
    ),
    acceptPolicy.click(),
  ])
  const acceptedPolicy = await decided.json()
  if (
    !decided.ok() ||
    acceptedPolicy.applied !== true ||
    acceptedPolicy.worker_authorized !== false ||
    acceptedPolicy.execution_authorized !== false ||
    acceptedPolicy.plan?.digest !== proposed.impact.after.digest
  )
    throw Error('Independent reviewer must pin only the previewed policy without enabling execution')
  await expect(p2.locator('.policy-row')).toContainText('Approved')
  await expect(page.locator('details.version')).toHaveCount(2, { timeout: 15000 })
  await expect(page.locator('details.version').first()).toContainText('Active')
  const frozen = await page.evaluate(async (p) => {
    const s = await (await fetch(p + '/snapshot')).json()
    const row = s.tickets[0]
    const t = await (await fetch(p + '/tickets/' + row.ticket)).json()
    return (
      s.version === 2 &&
      s.tickets.length === 1 &&
      row.revision === 2 &&
      row.policy_version === 1 &&
      row.read_only === true &&
      row.policy_superseded === true &&
      t.read_only === true &&
      t.policy_superseded === true
    )
  }, scoped)
  if (!frozen) throw Error('Prior revision must retain its policy without becoming executable')
  result.checks.push(
    'Policy diff and owner consent precede a separate admin decision, live history and a read-only prior ticket',
  )
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  await membership.getByRole('button', { name: 'Edit access for observer' }).click()
  await access('remove')
  await expect(p2.getByText('Project access changed. Select an authorized workspace.')).toBeVisible({
    timeout: 15000,
  })
  await expect(p2.locator('.ticket-row')).toHaveCount(0)
  await expect(p2.locator('#project')).toBeDisabled()
  const revoked = await p2.evaluate(async (p) => (await fetch(p + '/snapshot')).status, scoped)
  if (![403, 404].includes(revoked)) throw Error('Revocation did not block new reads')
  result.checks.push('Revocation closes SSE, clears scoped UI and blocks subsequent API calls')
  result.independentReview = versions
  result.revoked = revoked
  await membership.getByLabel('Member username').fill('observer')
  await access('admin')
  await expect(membership.getByRole('button', { name: 'Edit access for observer' })).toBeVisible()
  // A second, independent project uses an operator-supplied architecture.
  // No design, actor, network response, session or DOM is injected into Go.
  const design = JSON.parse(await readFile('../testdata/catalog-design.json', 'utf8'))
  const policy = JSON.parse(await readFile('../testdata/catalog-policy.json', 'utf8'))
  await page.getByLabel('Project name', { exact: true }).fill('Catalog review')
  await page.locator('form:has(#new-project)').getByRole('button', { name: 'Create' }).click()
  await page.getByLabel('Repository owner/name').fill('example/catalog')
  await page.getByLabel('Exact base SHA').fill(design.Base)
  await page.getByLabel('Deployment target').selectOption(design.Target)
  await page.getByLabel('Build', { exact: true }).fill(design.Build)
  await page.getByLabel('Max turns').fill(String(design.Budget.Turns))
  await page.getByLabel('Max tokens').fill(String(design.Budget.Tokens))
  await page.getByLabel('Max wall seconds').fill(String(design.Budget.Seconds))
  await page.getByLabel('Allowed checks (one per line)').fill(policy.AllowedChecks.join('\n'))
  await page.getByLabel('Allowed files (one per line)').fill(policy.AllowedFiles.join('\n'))
  await page.getByRole('button', { name: 'Pin policy', exact: true }).click()
  await expect(page.getByText('Policy pinned; this does not authorize a worker.')).toBeVisible()
  design.Project = await page.locator('#project').inputValue()
  if (!design.Project || scoped.endsWith('/' + design.Project)) throw Error('Wrong synthetic scope')
  await page.getByRole('button', { name: 'Board', exact: true }).click()
  await page.getByRole('button', { name: 'New ticket', exact: true }).click()
  await page.getByLabel('Title', { exact: true }).fill('Catalog lookup')
  await page
    .getByLabel('Context', { exact: true })
    .fill('Manual design review on an isolated synthetic project')
  await page.getByLabel('Requirements (one per line)').fill(design.Requirement)
  await page
    .getByLabel('Acceptance criteria (one per line)')
    .fill(design.Criteria.map((c) => c.Expected).join('\n'))
  await page.getByRole('button', { name: 'Preview', exact: true }).click()
  await page.getByRole('button', { name: 'Confirm ticket', exact: true }).click()
  await expect(page.locator('.inspector h2')).toHaveText('Catalog lookup')
  await page.getByRole('button', { name: 'Knowledge', exact: true }).click()
  const form = page.locator('details.submission')
  await form.locator('summary').click()
  await form.getByLabel('Local JSON file').setInputFiles({
    name: 'design.json',
    mimeType: 'application/json',
    buffer: Buffer.from(JSON.stringify(design)),
  })
  await form.getByRole('button', { name: 'Preview design' }).click()
  await expect(form.getByRole('status')).toContainText('10 artifacts')
  const confirmDesign = form.getByRole('button', { name: 'Request design review' })
  await expect(confirmDesign).toBeDisabled()
  await form.getByLabel('I confirm this exact design for independent review').check()
  await confirmDesign.click()
  const knowledge = page.locator('.knowledge-grid')
  await expect(knowledge.getByRole('link')).toHaveCount(4)
  const manifest = await knowledge.locator('.mono').innerText()
  if (!/^sha256:[a-f0-9]{64}$/.test(manifest)) throw Error('Missing manifest identity')
  await page.evaluate(() => window.scrollTo(0, 0))
  await page.screenshot({ path: join(out, 'minka-knowledge.png'), fullPage: true, animations: 'disabled' })

  const [archive] = await Promise.all([
    page.waitForEvent('download', { timeout: 15000 }),
    knowledge.getByRole('button', { name: 'Download design ZIP' }).click(),
  ])
  if (archive.suggestedFilename() !== 'minka-design-r1-' + manifest.slice(7, 19) + '.zip')
    throw Error('Wrong archive name')
  const zipData = await readFile(await archive.path())
  await archive.delete()
  const verify = spawnSync(bin, ['verify-design', '-manifest', manifest], {
    input: zipData,
    cwd: root,
    env: { PATH: process.env.PATH, HOME: root, LANG: 'C' },
  })
  if (verify.status !== 0) throw Error('Offline verification failed')
  const receipt = JSON.parse(verify.stdout.toString())
  if (
    receipt.manifest !== manifest ||
    receipt.verified_files !== 10 ||
    receipt.execution_authorized !== false ||
    receipt.status !== 'planned'
  )
    throw Error('Unexpected review archive')
  await knowledge.getByText('Verify offline', { exact: true }).click()
  await expect(knowledge.locator('code')).toContainText(manifest)
  await expect(knowledge.locator('.archive-link details')).toContainText(
    'sha256:' + createHash('sha256').update(zipData).digest('hex'),
  )
  await knowledge.getByText('Verify offline', { exact: true }).click()
  result.checks.push(
    'Private design ZIP downloaded in Chrome and verified by the packaged offline CLI against the recorded manifest',
  )
  const destination = await knowledge
    .getByRole('link', { name: 'Architecture', exact: true })
    .getAttribute('href')
  if (!destination?.includes('/' + manifest + '/review.html#architecture')) throw Error('Wrong document')
  const reader = await context.newPage()
  const response = await reader.goto(origin + destination, { waitUntil: 'domcontentloaded' })
  if (response?.status() !== 200 || response.headers()['x-minka-manifest'] !== manifest)
    throw Error('Wrong reader binding')
  await expect(reader.locator('article')).toHaveCount(4)
  await expect(reader.locator('#architecture svg').first()).toBeVisible()
  await expect(reader.locator('#data-model svg').first()).toBeVisible()
  await reader.screenshot({ path: join(out, 'minka-architecture.png') })
  await reader.close()
  result.checks.push(
    'Manual JSON review across a second local project, exact manifest and four protected views',
  )
  result.manual = { projectCount: 2, manifest, verifiedReader: true, executionAuthorized: false }

  // A new explicit grant lets a different actor review the manual package.
  await p2.goto(origin + '/?review', { waitUntil: 'domcontentloaded' })
  await expect(p2.locator('#workspace')).toBeEnabled()
  await p2.locator('#workspace').selectOption({ label: 'Minka UI test' })
  await p2.locator('#project').selectOption({ label: 'Catalog review' })
  await expect(p2.locator('.top-controls')).toContainText('Live', { timeout: 15000 })
  await p2.getByRole('button', { name: /^Approvals/ }).click()
  await p2.locator('.ticket-row').first().click()
  const packageDialog = p2.getByRole('dialog')
  const exact = packageDialog.getByLabel('I reviewed the four views for this exact manifest.')
  await packageDialog
    .getByLabel('Decision reason')
    .fill('Checked the planned catalog design and its acceptance criteria')
  await expect(exact).toBeDisabled()
  await expect(approve).toBeDisabled()
  await expect(packageDialog.getByRole('link', { name: 'Open all four views' })).toHaveAttribute(
    'href',
    destination.split('#')[0],
  )
  const [documentPage] = await Promise.all([
    c2.waitForEvent('page'),
    packageDialog.getByRole('link', { name: 'Open all four views' }).click(),
  ])
  await expect(documentPage.locator('article')).toHaveCount(4)
  await documentPage.close()
  const evidencePanel = packageDialog.getByRole('region', { name: 'Design evidence', exact: true })
  const guidancePanel = packageDialog.getByRole('region', { name: 'Review context', exact: true })
  await expect(guidancePanel.getByRole('status')).toContainText('Review the exact request and its impact.')
  await evidencePanel.getByRole('button', { name: 'Verify review files' }).click()
  await expect(evidencePanel.getByRole('status')).toHaveText('Manifest and reader hashes match')
  await expect(exact).toBeEnabled()
  await expect(approve).toBeDisabled()
  await exact.check()
  await expect(approve).toBeEnabled()
  await p2.screenshot({ path: join(out, 'minka-manifest.png'), animations: 'disabled' })
  const [approved] = await Promise.all([
    p2.waitForResponse((r) => r.url().endsWith('/decision') && r.request().method() === 'POST'),
    approve.click(),
  ])
  const resolved = await approved.json()
  if (
    approved.status() !== 200 ||
    resolved.status !== 'approved' ||
    resolved.review_digest !== manifest ||
    resolved.execution_authorized !== false ||
    approved.request().postDataJSON().manifest_digest !== manifest
  )
    throw Error('Decision was not bound to the exact design')
  await expect(packageDialog).toHaveCount(0)
  result.manual.reviewedBySecondActor = true
  result.checks.push(
    'Independent reviewer checks both SHA-256 hashes and confirms the exact package before approval',
  )
  // Wait for the owner's live view to observe the independent approval.
  // A successful POST in another session is not a projection barrier.
  const approvedSequence = await page.evaluate(async (workspacePath) => {
    const r = await fetch(workspacePath + '/snapshot', { cache: 'no-store' })
    if (!r.ok) throw Error('Missing post-decision projection')
    return (await r.json()).sequence
  }, destination.split('/tickets/')[0])
  if (!Number.isSafeInteger(approvedSequence)) throw Error('Missing post-decision sequence')
  await expect(page.locator('.top-controls')).toHaveAttribute('data-sequence', String(approvedSequence), {
    timeout: 12000,
  })
  result.manual.approvalReconciled = true
  // Propose a material change against the recorded package. The controller
  // computes the diff and issues a new review, keeping the old reader intact.
  const draftPanel = page.locator('.design-edit')
  await draftPanel.locator('summary').first().click()
  await draftPanel.getByLabel('Question or instruction').fill('I want to change the error response')
  await draftPanel.getByLabel('Justification').fill('A more specific error should be visible')
  await draftPanel.getByText('Propose a revision', { exact: true }).click()
  await draftPanel.getByLabel('First affected node').selectOption('implement')
  const edited = structuredClone(design)
  edited.Revision = 'r2'
  edited.Decision = 'Document the missing-item result and preserve compatibility.'
  edited.Criteria[1].Expected = 'Missing item returns an explicit error'
  edited.review.functional_overview.journeys[0].output = 'Explicit error on a missing item'
  edited.review.architecture.nodes[1].purpose = 'Emit a clear missing-item response.'
  edited.review.architecture.edges[0].purpose = 'Return a uniform missing-item response.'
  edited.review.data_stores[0].entities[0].fields[0].constraint = 'Retain a stable catalog identifier.'
  await draftPanel
    .getByLabel('Proposed acceptance criteria, one per line')
    .fill(edited.Criteria.map((c) => c.Expected).join('\n'))
  const compare = draftPanel.getByRole('button', { name: 'Preview impact' })
  await compare.click()
  await expect(draftPanel.getByRole('button', { name: 'Send to inbox' })).toHaveCount(0)
  const documentField = draftPanel.getByLabel('Proposed design JSON')
  await draftPanel.getByRole('button', { name: 'Copy current design and apply proposed criteria' }).click()
  try {
    await expect(documentField).toHaveValue(/"Revision":\s*"r2"/, { timeout: 13000 })
  } catch (err) {
    const state = await documentField.getAttribute('data-copy-state', { timeout: 1000 }).catch(() => null)
    console.log('Draft verification', state && /^[a-z_]{1,32}$/.test(state) ? state : 'unavailable')
    throw err
  }
  const prefilled = JSON.parse(await documentField.inputValue())
  if (
    prefilled.Criteria[1].Expected !== edited.Criteria[1].Expected ||
    prefilled.Criteria[1].Check !== design.Criteria[1].Check ||
    prefilled.Decision !== design.Decision
  )
    throw Error('Incorrect revision seed')
  await documentField.fill(JSON.stringify(edited))
  await compare.click()
  const difference = draftPanel.locator('.design-diff')
  await expect(difference).toBeVisible()
  for (const kind of ['node', 'edge', 'journey', 'technical', 'data_store'])
    await expect(difference.locator('[data-change="' + kind + '"]')).toHaveCount(1)
  const table = difference.locator('[data-change="data_store"]')
  await table.locator('summary').first().click()
  await expect(table.getByText('Retain a stable catalog identifier.', { exact: true })).toBeVisible()
  const before = await difference.locator('.ids .mono').first().innerText()
  const after = await difference.locator('.ids .mono').last().innerText()
  if (before !== manifest || before === after || !/^sha256:[a-f0-9]{64}$/.test(after))
    throw Error('Invalid immutable comparison')
  await draftPanel.getByLabel('I reviewed the impact and want an independent decision.').check()
  await draftPanel.getByRole('button', { name: 'Send to inbox' }).click()
  await expect(page.getByRole('heading', { name: 'Decision inbox' })).toBeVisible()
  const pendingChange = p2.locator('.ticket-row').filter({ hasText: 'Pending' })
  await pendingChange.click()
  await expect(packageDialog.locator('.design-diff .ids .mono').last()).toHaveText(after)
  await packageDialog.locator('[data-change="data_store"] summary').first().click()
  await packageDialog
    .locator('[data-change="data_store"]')
    .evaluate((el) => el.scrollIntoView({ block: 'center' }))
  await p2.screenshot({ path: join(out, 'minka-diff.png'), animations: 'disabled' })
  await packageDialog
    .getByLabel('Decision reason')
    .fill('Reviewed changed behavior, dependencies and field constraints')
  const [nextReader] = await Promise.all([
    c2.waitForEvent('page'),
    packageDialog.getByRole('link', { name: 'Open all four views' }).click(),
  ])
  await expect(nextReader.locator('article')).toHaveCount(4)
  await nextReader.close()
  await packageDialog.getByRole('button', { name: 'Verify review files' }).click()
  await exact.check()
  const [r2] = await Promise.all([
    p2.waitForResponse((r) => r.url().endsWith('/decision') && r.request().method() === 'POST'),
    approve.click(),
  ])
  const outcome = await r2.json()
  if (r2.status() !== 200 || outcome.review?.manifest !== after || outcome.execution_authorized !== false)
    throw Error('Wrong revision after approval')
  const original = await page.evaluate(async (path) => {
    const r = await fetch(path.split('#')[0], { redirect: 'error', cache: 'no-store' })
    return r.ok && r.headers.get('X-Minka-Manifest')
  }, destination)
  if (original !== manifest) throw Error('Original design lost')
  result.manual.replacement = after
  result.checks.push(
    'Material change compares five semantic groups, approves r2 independently and preserves the original r1 reader',
  )
  // One real stage has four local tickets. Bound the graph and verify that
  // the label, inspector and search all resolve the same server-backed rows.
  await page.getByRole('button', { name: 'Board', exact: true }).click()
  const extraTitles = ['Review catalog permissions', 'Check archived files', 'Explain a missing image']
  for (const title of extraTitles) {
    await page.getByRole('button', { name: 'New ticket', exact: true }).click()
    await page.getByLabel('Title', { exact: true }).fill(title)
    await page.getByLabel('Context', { exact: true }).fill('Local catalog acceptance')
    await page.getByLabel('Requirements (one per line)').fill(title)
    await page
      .getByLabel('Acceptance criteria (one per line)')
      .fill('Document the result for the catalog owner')
    await page.getByRole('button', { name: 'Preview', exact: true }).click()
    await page.getByRole('button', { name: 'Confirm ticket', exact: true }).click()
    await expect(page.locator('.inspector h2')).toHaveText(title)
    await page.getByRole('button', { name: 'Close inspector' }).click()
  }
  await page.getByRole('button', { name: 'Overview', exact: true }).click()
  const groupMap = page.locator('.orbit')
  const markers = groupMap.locator('.orbit-card')
  const pager = page.getByRole('group', { name: 'Stage tickets', exact: true })
  await expect(markers).toHaveCount(3)
  await expect(groupMap.locator('.lead')).toHaveCount(3)
  await expect(pager).toContainText('1–3 of 4')
  const labels = async () =>
    markers.evaluateAll((nodes) => nodes.map((n) => n.querySelector('.orbit-label').textContent.trim()))
  const visibleNames = await labels()
  await page.screenshot({ path: join(out, 'minka-grouped.png'), animations: 'disabled' })
  await pager.getByRole('button', { name: 'Next tickets in stage' }).press('Enter')
  await expect(pager).toContainText('4 of 4')
  await expect(markers).toHaveCount(1)
  const [lastTitle] = await labels()
  if ([...visibleNames, lastTitle].sort().join('|') !== [...extraTitles, 'Catalog lookup'].sort().join('|'))
    throw Error('Stage paging lost a persisted ticket')
  await markers.press('Enter')
  await expect(page.locator('.inspector h2')).toHaveText(lastTitle)
  await page.getByRole('button', { name: 'Close inspector' }).click()
  await page.getByLabel('Search tickets', { exact: true }).fill(extraTitles[0])
  await expect(pager).toHaveCount(0)
  await markerName(markers, extraTitles[0])
  result.checks.push(
    'Three stage nodes page across four real local tickets, open by keyboard and follow the search filter',
  )
  await c2.close()
  await context.close()
  if (messages.length)
    throw Error(
      'Browser errors: ' +
        messages.map((m) => m.replace(/data:[^'"]+/g, '[inline resource]').slice(0, 300)).join('; '),
    )
  result.checks.push('No CSP or uncaught runtime errors')
  result.actual = observed
  result.denied = denied
  if (process.env.MINKA_VERIFY_TOUR === '1') {
    result.accessibility = verifiedScans([
      'offline-registration',
      'pilot-ticket',
      'pilot-design',
      'pilot-qa',
      'pilot-trace',
      'pilot-rejection',
      'pilot-mobile-es',
      'entry',
      'entry-mobile-es',
      'onboarding',
      'inspector',
      'board',
      'impact',
      'overview',
      'mobile-es',
      'creator-request',
      'recorded-mobile',
    ])
    result.checks.push(
      'Automated WCAG checks across ' + result.accessibility.observations.length +
        ' rendered states, with incomplete rules kept for manual review',
    )
    await verifyTour(browser, out, result)
  }
  console.log(JSON.stringify(result))
} finally {
  await browser?.close()
  if (proc) {
    proc.kill('SIGTERM')
    await new Promise((ok) => {
      if (proc.exitCode !== null) ok()
      else {
        proc.once('exit', ok)
        setTimeout(ok, 3000)
      }
    })
  }
  await rm(root, { recursive: true, force: true })
}

// A dedicated installation exercises bounded code generation and a local
// release. It shares no state, credentials or proof with the recorded pilot.
if (process.env.MINKA_VERIFY_TOUR === '1') {
  const { localJourney } = await import('./local-live.mjs')
  await localJourney(bin, out)
}
