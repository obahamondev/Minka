// Runs only from TestTrackerBrowserImport. No external provider or real grant.
// Never print the command, session, user data or HTTP bodies on failure.
import { readFileSync } from 'node:fs'
import { chromium, expect } from '@playwright/test'
import assert from 'node:assert/strict'

const trace = { step: 'boot' }
let browser
try {
  const buf = readFileSync(0, 'utf8')
  const input = JSON.parse(buf)
  assert.match(input.origin, /^https:\/\/127\.0\.0\.1:\d+$/)
  assert.match(input.pin, /^[A-Za-z0-9+/]{43}=$/)
  let violations = 0
  browser = await chromium.launch({
    headless: true,
    chromiumSandbox: true,
    executablePath: process.env.CHROMIUM_BIN,
    args: ['--ignore-certificate-errors-spki-list=' + input.pin],
  })
  const ctx = await browser.newContext({ viewport: { width: 1320, height: 900 }, serviceWorkers: 'block' })
  const page = await ctx.newPage()
  page.setDefaultTimeout(9500)
  page.on('pageerror', () => violations++)
  await ctx.route('**/*', (r) => {
    if (
      r
        .request()
        .url()
        .startsWith(input.origin + '/')
    )
      return r.continue()
    violations++
    return r.abort()
  })
  const button = (name, root = page) => root.getByRole('button', { name, exact: true })
  trace.step = 'signin'
  await page.goto(input.origin + '/', { waitUntil: 'domcontentloaded' })
  if (input.single) await expect(page.getByTestId('reader-entry')).toBeVisible()
  await page.getByLabel('Username').fill(input.name)
  await page.getByLabel('Password').fill(input.credential)
  await button('Sign in').click()
  trace.step = 'settings'
  await expect(page.getByRole('heading', { name: 'Settings', exact: true })).toBeVisible()
  const setup = page.getByTestId('setup-journey')
  await expect(setup).toHaveAttribute('data-step', 'configure_project')
  function alterDeadline(mode) {
    // Stay inside the browser's pinned loopback TLS transport. Change one
    // field from one test response without changing the grant on the server.
    return page.evaluate((change) => {
      const send = window.fetch.bind(window)
      window.fetch = async (url, init) => {
        const response = await send(url, init)
        if (!response.ok || !String(url).endsWith('/tracker/bindings')) return response
        window.fetch = send
        const record = await response.json()
        const registration = record.bindings[0].setup
        if (change === 'missing') delete registration.read_until
        if (change === 'milliseconds') registration.read_until *= 1000
        if (change === 'over-limit') registration.read_until = Math.floor(Date.now() / 1000) + 1900
        if (change === 'expired') registration.read_until = Math.floor(Date.now() / 1000) - 1
        return Response.json(record)
      }
    }, mode)
  }
  if (input.single) await alterDeadline('missing')
  await button('Review setup', setup).click()
  trace.step = 'select-reader'
  const binding = page.locator('.binding')
  if (!input.single) await binding.locator('select').first().selectOption('github')
  trace.step = 'select-grant'
  if (input.single) {
    trace.step = 'registration-initial-hold'
    await expect(binding.getByTestId('reader-scope-error')).toBeVisible()
    await expect(button('Pin policy')).toBeDisabled()
    await expect(binding.getByLabel('Approved connection')).toHaveValue('')
    await button('Refresh registration status', binding).click()
    await expect(binding.getByLabel('Approved connection')).toHaveValue('test-reader')
    await expect(binding.getByLabel('Approved connection')).toBeDisabled()
    await expect(page.getByTestId('reader-bounds')).toContainText('One issue')
    await expect(page.locator('#new-workspace')).toHaveCount(0)
  } else await binding.getByLabel('Approved connection').selectOption('test-reader')
  trace.step = 'scope'
  await expect(binding).toContainText('Read only')
  await expect(page.getByLabel('Repository owner/name')).toHaveValue('example/catalog')
  if (input.single) {
    await expect(binding.getByTestId('issue-cap')).toContainText('GitHub #9')
    await expect(binding.getByTestId('reader-permissions')).toContainText('Metadata, Issues and Contents')
    await expect(binding.getByTestId('reader-permissions')).toContainText('Only GitHub can confirm')
    const refresh = button('Refresh registration status', binding)
    await expect(button('Pin policy')).toBeEnabled()
    trace.step = 'registration-over-limit'
    await alterDeadline('over-limit')
    await refresh.click()
    await expect(binding.getByTestId('reader-scope-error')).toBeVisible()
    await expect(button('Pin policy')).toBeDisabled()
    await refresh.click()
    await expect(button('Pin policy')).toBeEnabled()
    trace.step = 'registration-wrong-units'
    await alterDeadline('milliseconds')
    await refresh.press('Enter')
    await expect(binding.getByTestId('reader-scope-error')).toContainText('Refresh registration')
    await expect(binding).not.toContainText('Invalid Date')
    await expect(button('Pin policy')).toBeDisabled()
    trace.step = 'registration-expired'
    await alterDeadline('expired')
    await refresh.click()
    await expect(binding.getByRole('alert')).toContainText('Refreshing cannot extend the session')
    await expect(button('Pin policy')).toBeDisabled()
    await refresh.click()
    await expect(binding.getByTestId('reader-scope-error')).toHaveCount(0)
    await expect(button('Pin policy')).toBeEnabled()
    trace.step = 'registration-restored'
    const base = page.getByLabel('Exact base SHA')
    const pinned = await base.inputValue()
    await base.fill('d'.repeat(40) === pinned ? 'e'.repeat(40) : 'd'.repeat(40))
    await expect(button('Pin policy')).toBeDisabled()
    await button('Restore pinned values', binding).click()
    await expect(base).toHaveValue(pinned)
  }
  trace.step = 'pin-policy'
  await button('Pin policy').click()
  const link = page.locator('#setup-tracker')
  const verifyName = input.single ? 'Verify issue #9' : 'Verify connection'
  const syncName = input.single ? 'Sync #9' : 'Sync issues'
  await expect(button(verifyName, link)).toBeEnabled()
  await expect(button(syncName, link)).toHaveCount(0)
  if (input.single) {
    trace.step = 'mobile-scope'
    await page.setViewportSize({ width: 390, height: 844 })
    await button('ES').click()
    await expect(link).toContainText('Sin escrituras en GitHub')
    await expect(link.getByTestId('reader-clock')).toContainText('Revócalo en GitHub')
    await expect(button('Verificar incidencia #9', link)).toBeEnabled()
    assert.ok(await link.evaluate((el) => el.scrollWidth <= el.clientWidth + 1))
    await button('EN').click()
  }
  trace.step = 'verify-read'
  await button(verifyName, link).press('Enter')
  await expect(link).toContainText('Read only')
  await expect(button(syncName, link)).toBeDisabled()
  const sync = async () => {
    const check = link.getByRole('checkbox', { name: input.single ? /Read only issue #9/ : /Read one provider page/ })
    await check.check()
    await button(syncName, link).click()
  }
  trace.step = 'issue-sync'
  await sync()
  await expect(link).toContainText(input.single ? 'Title withheld' : 'Readiness for catalog')
  if (input.single) {
    await expect(link).not.toContainText('Readiness for catalog')
    await expect(link.locator('[aria-current="step"]')).toContainText('Review import')
    await expect(button('Sync issues', link)).toHaveCount(0)
    assert.ok(await link.evaluate((el) => el.scrollWidth <= el.clientWidth + 1))
    await page.setViewportSize({ width: 1320, height: 900 })
  }
  await expect(link).not.toContainText('Excluded provider text')
  trace.step = 'import-issue'
  await button('Import issue', link).click()
  const editor = link.locator('.intake')
  if (input.single) {
    await expect(editor.getByTestId('reader-draft')).toContainText('example/catalog #9')
    await expect(editor.getByTestId('reader-draft')).toContainText('Local ticket')
    await expect(editor.getByLabel('Local title')).toHaveValue('')
    await button('Use editable TEST criteria', editor).click()
    await expect(editor.getByLabel('Local title')).toHaveValue('Verify GitHub intake #9')
    await expect(editor.getByLabel('Local context')).toHaveValue('Local read-only integration test.')
    await expect(button('Use editable TEST criteria', editor)).toHaveCount(0)
    await expect(button('Preview import', editor)).toBeEnabled()
  }
  await editor.getByLabel('Local title').fill('Check readiness')
  await editor.getByLabel('Local context').fill('A synthetic service needs an explicit health contract.')
  await editor.getByLabel(/Requirements/).fill('Expose a GET readiness response.')
  await editor.getByLabel(/Acceptance criteria/).fill('GET responds 200\nOther methods respond 405')
  await button('Preview import', editor).click()
  const confirm = button('Confirm import', editor)
  await expect(confirm).toBeDisabled()
  trace.step = 'preview-reset'
  const title = editor.getByLabel('Local title')
  await title.fill('Verify readiness response')
  await expect(confirm).toHaveCount(0)
  await button('Preview import', editor).click()
  await editor.getByRole('checkbox').check()
  trace.step = 'accept-once'
  const audit = []
  if (input.single) {
    page.on('response', (resp) => {
      if (resp.url().endsWith('/tracker/imports') && resp.request().method() === 'POST')
        audit.push([resp.status(), resp.headers()['x-minka-import-check'] || 'commit'])
    })
  } else {
    await page.evaluate(() => {
      const send = window.fetch.bind(window)
      window.fetch = async (url, init) => {
        const response = await send(url, init)
        if (String(url).endsWith('/tracker/imports') && init?.method === 'POST' && response.ok) {
          window.fetch = send
          const data = await response.clone().json()
          const replay = await send(url, init)
          const headers = new Headers(init.headers)
          headers.set('Idempotency-Key', crypto.randomUUID())
          const duplicate = await send(url, { ...init, headers })
          window.importObservation = {
            accepted: response.status,
            conflict: duplicate.status,
            ticket: data.ticket,
            replayed:
              replay.ok &&
              (await replay.json()).ticket === data.ticket &&
              data.tracker_write === false &&
              data.execution_authorized === false,
          }
        }
        return response
      }
    })
  }
  await confirm.click()
  trace.step = 'admission'
  if (input.single) await expect(button('New ticket')).toHaveCount(0)
  const inspector = page.locator('.inspector')
  await expect(inspector.locator('h2')).toHaveText('Verify readiness response')
  await expect(page.locator('.kanban-ticket')).toHaveCount(1)
  await expect(page.locator('.kanban-col')).toHaveCount(7)
  await expect(inspector.locator('[data-blocker="worker_not_authorized"]')).toBeVisible()
  trace.step = 'immutable-reference'
  const source = inspector.getByTestId('import-proof')
  await expect(source).toContainText('Issue metadata at import')
  await expect(source).toContainText('Local criteria · 2')
  if (input.single) await expect(inspector.locator('.delivery a')).toHaveCount(0)
  const reference = source.getByTestId('import-reference')
  await source.locator('summary').press('Enter')
  await expect(reference).toHaveText(/^sha256:[0-9a-f]{64}$/)
  const original = await reference.textContent()
  await expect(inspector).toContainText('Local acceptance criteria')
  if (input.single) {
    trace.step = 'check-read-receipt'
    const receipt = inspector.getByTestId('reader-result')
    await expect(receipt).toContainText('200 · Same ticket')
    await expect(receipt).toContainText('409 · Duplicate blocked')
    assert.deepEqual(audit, [[200, 'commit'], [200, 'replay'], [409, 'duplicate']])
    await button('Return to issue', receipt).click()
    const rows = link.locator('li.item')
    await expect(rows).toHaveCount(1)
    const ticket = (await rows.textContent()).match(/Ticket · ([A-Z2-7]{26})/)?.[1]
    assert.ok(ticket)
    Object.assign(trace, { ticket, accepted: audit[0][0], conflict: audit[2][0], replayed: true })
  } else {
    const data = await page.evaluate(() => window.importObservation)
    assert.ok(data.replayed)
    assert.equal(data.conflict, 409)
    Object.assign(trace, data)
    await button('Close inspector').click()
    await button('Settings').click()
  }
  trace.step = 'durable-link'
  await expect(button('Inspect ticket', link)).toBeVisible()
  await expect(button('Import issue', link)).toHaveCount(0)
  trace.step = 'changed-upstream'
  await sync()
  await expect(link).toContainText('Review required')
  if (input.single) await expect(link).not.toContainText('Revised acceptance in source')
  else await expect(link).toContainText('Revised acceptance in source')
  await expect(button('Import issue', link)).toHaveCount(0)
  trace.step = 'revoke-reader'
  await sync()
  await expect(link).toContainText('Access is unavailable')
  if (input.single) await expect(link).toContainText('Metadata, Issues and Contents')
  await expect(button('Import issue', link)).toHaveCount(0)
  await expect(button(syncName, link)).toHaveCount(0)
  trace.step = 'preserved-review'
  await button('Board').click()
  await page.locator('.kanban-ticket').first().click()
  await expect(inspector.locator('h2')).toHaveText('Verify readiness response')
  await expect(inspector.locator('[data-blocker="tracker_refresh_required"]')).toBeVisible()
  await expect(inspector).toContainText('A recorded change still needs review')
  await expect(inspector).not.toContainText('Revised acceptance in source')
  await expect(reference).toHaveText(original)
  if (input.single) {
    await page.setViewportSize({width: 390, height: 844})
    await source.locator('summary').click()
    await expect(reference).toBeVisible()
    assert.ok(await source.evaluate(el => el.scrollWidth <= el.clientWidth + 1))
  }
  assert.equal(violations, 0)
  trace.step = 'complete'
} catch {
  process.exitCode = 1
} finally {
  await browser?.close()
  process.stdout.write(JSON.stringify(trace))
}
