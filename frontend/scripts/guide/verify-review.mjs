// Exercise the single-file handoff via file://, including the deliberate gap
// between the real pilot and the console's synthetic authorization test.
import assert from 'node:assert/strict'
import { readFile, writeFile, unlink } from 'node:fs/promises'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { expect } from '@playwright/test'
import { auditPage, verifiedScans } from '../accessibility.mjs'
import { hash, readingCopy } from './review.mjs'

export async function verifyReview(browser, out, report) {
  const html = await readingCopy(out, report)
  for (const mismatch of [
    { creatorDecision: 200 },
    { recovery: { ...report.recovery, posts: 2 } },
    { recovery: { ...report.recovery, decided: report.recovery.requested } },
    { denied: { ...report.denied, snapshot: 200 } },
  ])
    await assert.rejects(readingCopy(out, { ...report, ...mismatch }), assert.AssertionError)
  if (report.actions) {
    const screens = report.screens.map((s) =>
      s.file === 'minka-recorded.png' ? { ...s, sha256: '0'.repeat(64) } : s,
    )
    await assert.rejects(readingCopy(out, { ...report, screens }), assert.AssertionError)
  }
  // All three original files stay intact. The joined presentation has a new digest.
  const dest = join(out, 'Minka-review.html')
  const bad = join(out, 'altered-check.html')
  await writeFile(dest, html, { flag: 'wx', mode: 0o600 })
  const url = pathToFileURL(dest).href
  const context = await browser.newContext({
    offline: true,
    serviceWorkers: 'block',
    reducedMotion: 'reduce',
    locale: 'en-US',
    viewport: { width: 1280, height: 720 },
  })
  const page = await context.newPage()
  const requests = [],
    errors = []
  page.on('request', (r) => {
    if (!/^(data:|file:)/i.test(r.url())) requests.push(r.resourceType())
  })
  page.on('console', (m) => {
    if (m.type() === 'error') errors.push('browser')
  })
  page.on('pageerror', (e) => errors.push(e.name))
  const fits = async () =>
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
  const tour = page.locator('[data-console-record]')
  async function screen(slug) {
    await expect(tour).toHaveAttribute('data-current', slug)
    await expect(tour.locator('nav button[aria-current=step]')).toHaveAttribute('data-screen', slug)
    const img = tour.locator('[data-zoom] img')
    await expect(img).toBeVisible()
    await img.evaluate((n) => n.decode())
    await fits()
  }
  try {
    await page.goto(url)
    await expect(page.locator('[data-switch-view]')).toBeInViewport()
    await expect(tour).toHaveCount(0)
    await expect(page.locator('.pj-lead')).toContainText('two real model turns')
    await page.locator('[data-step=design]').click()
    await page.getByRole('tab', { name: 'Architecture' }).click()
    await page.locator('[data-step=approval]').click()
    await expect(page.locator('.pj-content')).toContainText('41c3364f')
    await page.locator('[data-step=development]').click()
    await page.locator('[data-step=qa]').click()
    await page.locator('[data-case=AC-02]').press('Enter')
    await expect(page.locator('#case-AC-02')).toContainText('TestMethod')
    await page.locator('[data-step=evidence]').click()
    await page.locator('[data-pilot-tamper]').press('Space')
    await expect(page.locator('[data-integrity]')).toHaveAttribute('data-integrity', 'rejected')
    await expect(page.locator('[data-tour-next]')).toBeInViewport({ ratio: 1 })
    await page.locator('[data-tour-next]').click()
    await screen('overview')
    await expect(tour).toContainText('Synthetic tickets')
    await expect(tour).toContainText('0 model turns')
    await expect(page.locator('.pj-metrics')).toHaveCount(0)
    await expect(tour.getByRole('heading', { level: 1 })).toBeFocused()
    await auditPage(page, 'review-overview')
    for (const key of ['impact', 'independent', 'inbox', 'recorded']) {
      await page.keyboard.press('ArrowRight')
      await screen(key)
    }
    await expect(tour).toContainText('#' + report.recovery.requested + ' → #' + report.recovery.decided)
    await expect(tour).toContainText('1 POST')
    await expect(tour).toContainText('HTTP 403')
    await expect(tour).toContainText(
      [report.denied.snapshot, report.denied.events, report.denied.metrics].join(' / '),
    )
    await page.reload()
    await screen('recorded')
    await tour.locator('[data-zoom]').press('Enter')
    await expect(page.getByRole('dialog')).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(tour.locator('[data-zoom]')).toBeFocused()
    await screen('recorded')
    await page.locator('[data-pilot-language]').click()
    await page.locator('[data-pilot-theme]').click()
    await expect(tour).toContainText('Tickets sintéticos')
    await expect(page.locator('html')).toHaveAttribute('lang', 'es')
    await page.setViewportSize({ width: 320, height: 720 })
    await auditPage(page, 'review-recovery-es')
    await screen('recorded')
    await tour.locator('[data-review-next]').click()
    await screen('diff')
    await tour.locator('[data-review-next]').click()
    await screen('metrics')
    await page.keyboard.press('Escape')
    await expect(tour).toHaveCount(0)
    await expect(page.locator('.pj-lead')).toContainText('dos turnos reales')
    await fits()
    await page.locator('[data-switch-view]').press('Enter')
    await screen('overview')
    await tour.locator('[data-screen=recorded]').click()
    await screen('recorded')
    await page.locator('[data-switch-view]').click()
    await expect(tour).toHaveCount(0)
    // A one-byte change in the attached record must not produce any panels.
    const changed = html.replace('"posts":1,', '"posts":2,')
    assert.notEqual(hash(changed), hash(html))
    await writeFile(bad, changed, { flag: 'wx', mode: 0o600 })
    try {
      await page.goto(pathToFileURL(bad).href + '#console/recorded')
      await expect(page.getByRole('alert')).toContainText('Console evidence unavailable')
      await expect(tour).toHaveCount(0)
    } finally {
      await unlink(bad)
    }
    assert.deepEqual(requests, [])
    assert.deepEqual(errors, [])
    assert.equal(hash(await readFile(dest)), hash(html))
    return {
      schema: 'minka.review.v1',
      sha256: hash(html),
      bytes: Buffer.byteLength(html),
      requests_external: requests.length,
      browser_errors: errors.length,
      altered_record: 'rejected',
      profiles: ['1280x720 EN dark', '320x720 ES light'],
      checks: [
        'six pilot steps',
        'method test',
        'one-token mutation',
        'synthetic boundary',
        'seven captures',
        'recovery sequences',
        'creator denial distinguished from reviewer submission',
        'zoom and Escape',
        'deep link reload',
        'project denial statuses',
        'keyboard return',
        'record mutation',
        'invalid review, order, access or retry count cannot be packaged',
      ],
      accessibility: verifiedScans(['review-overview', 'review-recovery-es']),
    }
  } finally {
    await context.close()
  }
}
