// Invoked only by TestConsoleScale against its new private test directory.
// Timings include the compiled service, loopback HTTPS and the browser. No
// request interception, live provider, fixture UI or external login is used.
import { spawn } from 'node:child_process'
import { createHash, X509Certificate } from 'node:crypto'
import { once } from 'node:events'
import { readFile } from 'node:fs/promises'
import { request } from 'node:https'
import { cpus, arch, platform, availableParallelism } from 'node:os'
import { join, resolve } from 'node:path'
import { json } from 'node:stream/consumers'
import { chromium, expect } from '@playwright/test'

const { root, password, tickets, events } = await json(process.stdin)
const samples = 20
if (tickets !== 1000 || events !== 20000 || typeof password !== 'string' || typeof root !== 'string')
  throw Error('Wrong input shape')
const bin = resolve('../bin/minka')
const proc = spawn(bin, ['serve', '-listen', '127.0.0.1:0', '-state', root], {
  cwd: process.env.HOME,
  stdio: ['ignore', 'pipe', 'ignore'],
})
let browser
let current = 'listen'
let index = 0
const timings = { overview: [], inspector: [], event: [] }
const limit = { overview: 2000, inspector: 1500, event: 2000 }
const round = (ms) => Math.round(ms * 10) / 10
function summarize(values) {
  if (values.length !== samples || values.some((v) => !Number.isFinite(v) || v <= 0))
    throw Error('Insufficient samples')
  const sorted = [...values].sort((a, b) => a - b)
  const pct = (q) => sorted[Math.ceil(q * samples) - 1]
  return {
    p50_ms: round(pct(0.5)),
    p95_ms: round(pct(0.95)),
    max_ms: round(pct(1)),
    samples_ms: values.map(round),
  }
}

try {
  const origin = await new Promise((ok, no) => {
    const timeout = setTimeout(() => no(Error('listen')), 15000)
    const finish = (action) => {
      clearTimeout(timeout)
      action()
    }
    let output = ''
    proc.stdout.on('data', (s) => {
      output = (output + s).slice(-500)
      const match = output.match(/https:\/\/127\.0\.0\.1:\d+/)
      if (match) finish(() => ok(match[0]))
    })
    proc.once('error', () => finish(() => no(Error('spawn'))))
    proc.once('exit', () => finish(() => no(Error('exit'))))
  })
  current = 'tls'
  const cert = await readFile(join(root, 'loopback.crt'))
  const pin = createHash('sha256')
    .update(new X509Certificate(cert).publicKey.export({ type: 'spki', format: 'der' }))
    .digest('base64')
  await new Promise((ok, no) => {
    const r = request(origin + '/readyz', { ca: cert, rejectUnauthorized: true }, (resp) => {
      resp.resume()
      if (resp.statusCode !== 200) no(Error('not ready'))
      else resp.on('end', ok)
    })
    r.on('error', no)
    r.end()
  })
  current = 'chrome'
  browser = await chromium.launch({
    headless: true,
    chromiumSandbox: true,
    executablePath: process.env.CHROMIUM_BIN,
    args: ['--ignore-certificate-errors-spki-list=' + pin],
  })
  const context = await browser.newContext({
    viewport: { width: 1440, height: 950 },
    reducedMotion: 'reduce',
  })
  const page = await context.newPage()
  page.setDefaultTimeout(10000)
  let external = 0,
    errors = 0,
    streams = 0
  page.on('pageerror', () => errors++)
  page.on('request', (r) => {
    const u = new URL(r.url())
    if (/^https?:/.test(u.protocol) && u.origin !== origin) external++
    if (u.pathname.endsWith('/events')) streams++
  })
  current = 'login'
  await page.goto(origin, { waitUntil: 'domcontentloaded' })
  await page.getByLabel('Username').fill('load-member')
  await page.getByLabel('Password').fill(password)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  // Wait for rendered counts, the ticket list and an open SSE connection.
  const ready = async (n) => {
    await page.waitForFunction(
      (count) =>
        Number(document.querySelector('.metric-grid .metric')?.textContent) === count &&
        !!document.querySelector('[data-connection="live"]') &&
        !!document.querySelector('main .ticket-row'),
      n,
    )
  }
  const painted = () =>
    page.evaluate(
      () =>
        new Promise((resolve) =>
          requestAnimationFrame(() => requestAnimationFrame(() => resolve(performance.now()))),
        ),
    )
  await ready(tickets)
  current = 'first 32 tickets'
  await expect(page.locator('main .ticket-row')).toHaveCount(32)
  const first = await page.locator('main .ticket-row strong').first().textContent()
  const pager = page.locator('.ticket-pages')
  current = 'keyboard next page'
  await pager.getByRole('button', { name: 'Next ticket page' }).press('Enter')
  await expect(pager).toContainText('33–64')
  await expect(page.locator('main .ticket-row strong').first()).not.toHaveText(first)
  current = 'filter page'
  const search = page.getByLabel('Search tickets', { exact: true })
  await search.fill(first)
  await expect(page.locator('main .ticket-row')).toHaveCount(1)
  current = 'filter reset'
  await search.fill('')
  await expect(pager).toContainText('1–32')
  current = 'board page'
  await page.getByRole('button', { name: 'Board', exact: true }).click()
  await expect(page.locator('.kanban-ticket')).toHaveCount(32)
  current = 'last board page'
  // The option labelled 31 has value 30. A string may match either its
  // label or its value. Select the last zero-based value explicitly.
  const boardPage = pager.getByRole('combobox', { name: 'Ticket page', exact: true })
  await boardPage.selectOption({ value: '31' })
  await expect(boardPage).toHaveValue('31')
  await expect(pager.getByRole('status')).toHaveText('993–1000 of 1000')
  await expect(page.locator('.kanban-ticket')).toHaveCount(8)
  for (index = 0; index < samples; index++) {
    current = 'overview'
    await page.reload({ waitUntil: 'domcontentloaded' })
    await ready(tickets + index)
    timings.overview.push(await painted())
    current = 'inspector'
    const target = page.locator('main .ticket-row').nth(index)
    const title = await target.locator('strong').innerText()
    await target.scrollIntoViewIfNeeded()
    const before = await page.evaluate(() => performance.now())
    await target.click()
    await page.waitForFunction(
      (value) => document.querySelector('.inspector #ticket-title')?.textContent === value,
      title,
    )
    timings.inspector.push((await painted()) - before)
    await page.getByRole('button', { name: 'Close inspector' }).click()
    await expect(page.locator('.inspector')).toHaveCount(0)
    current = 'live update'
    await page.evaluate(() => window.scrollTo(0, 0))
    const opened = streams
    // A separate API client writes through the normal CSRF and preview
    // endpoints. Only the console's own EventSource can wake its projection.
    const started = await page.evaluate(async (i) => {
      const api = '/api/v1'
      const read = async (path) => {
        const r = await fetch(api + path)
        if (!r.ok) throw Error('scope')
        return r.json()
      }
      const session = await read('/session'),
        state = await read('/onboarding')
      const base =
        api +
        '/workspaces/' +
        encodeURIComponent(state.workspace) +
        '/projects/' +
        encodeURIComponent(state.project)
      const write = async (path, data) => {
        const r = await fetch(base + '/tickets/' + path, {
          method: 'POST',
          headers: {
            'Content-Type': 'application/json',
            'X-CSRF-Token': session.csrf,
            'Idempotency-Key': crypto.randomUUID(),
          },
          body: JSON.stringify(data),
        })
        if (!r.ok) throw Error('command')
        return r.json()
      }
      const preview = await write('preview', {
        expected_version: state.version,
        publish_issue: false,
        draft: {
          title: 'Scale sample ' + i,
          context: 'Synthetic load and timing only',
          requirements: ['Show updated ticket count'],
          criteria: ['Recorded once'],
        },
      })
      const start = performance.now()
      const confirmation = await write('confirm', { digest: preview.digest, publish_issue: false })
      if (!confirmation.accepted) throw Error('missing ticket')
      return start
    }, index + 1)
    await ready(tickets + index + 1)
    timings.event.push((await painted()) - started)
    if (streams !== opened) throw Error('Live sample reconnected')
  }
  current = 'assertions'
  if (external || errors || streams < samples + 1)
    throw Error('Browser error, external request or missing SSE')
  const metrics = Object.fromEntries(Object.entries(timings).map(([key, list]) => [key, summarize(list)]))
  const pass = Object.entries(metrics).every(([k, v]) => v.p95_ms < limit[k])
  console.log(
    JSON.stringify({
      scale_acceptance: {
        profile: 'synthetic-local-intake',
        tickets,
        events,
        added: samples,
        pagination: { page_size: 32, last_page: 32, last_count: 8, keyboard: true, filter_reset: true },
        model_turns: 0,
        external,
        errors,
        browser: browser.version(),
        viewport: '1440x950',
        display: '2d-reduced-motion',
        cpu: cpus()[0]?.model,
        cores: availableParallelism(),
        host: platform() + '-' + arch(),
        limit_ms: limit,
        metrics,
        pass,
      },
    }),
  )
  if (!pass) process.exitCode = 1
} catch (e) {
  // Never include Playwright's DOM snapshots or temporary login data in CI.
  const p = browser?.contexts()?.[0]?.pages()?.[0]
  if (p && !p.isClosed()) {
    const counts = await p
      .evaluate(() => ({
        overviewRows: document.querySelectorAll('main .ticket-row').length,
        boardRows: document.querySelectorAll('.kanban-ticket').length,
        selected: document.querySelector('.ticket-pages select')?.selectedIndex,
      }))
      .catch(() => null)
    if (counts) console.log('Rendered counts', JSON.stringify(counts))
  }
  console.error(
    'Scale check failed at',
    current,
    'sample',
    index + 1,
    e?.name === 'TimeoutError' ? 'timeout' : 'failed assertion or setup',
  )
  process.exitCode = 1
} finally {
  if (browser) await browser.close()
  if (proc.exitCode === null && proc.signalCode === null) {
    const done = once(proc, 'exit')
    proc.kill('SIGINT')
    await done
  }
}
