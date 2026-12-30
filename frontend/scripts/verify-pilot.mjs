import assert from 'node:assert/strict'
import { auditPage } from './accessibility.mjs'
import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { readFile, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { expect } from '@playwright/test'

const digest = (bytes) => createHash('sha256').update(bytes).digest('hex')
const read = async (path) => readFile(path, 'utf8')

export async function checkPilot(browser, bin, root, out) {
  const file = join(out, 'PILOT-42.html')
  const htmlFlag = ['evidence', '-out', file]
  const run = (args, input) =>
    spawnSync(bin, args, {
      input,
      cwd: root,
      encoding: 'utf8',
      env: { LANG: 'C', HOME: root, PATH: process.env.PATH },
    })
  const generated = run(htmlFlag)
  assert.equal(generated.status, 0, generated.stderr)
  const archived = JSON.parse(generated.stdout)
  const source = await read(file)
  assert.equal(source, await read('bundle/pilot-42.html'))
  assert.equal(archived.sha256, 'sha256:' + digest(source))
  assert.equal(archived.execution_authorized, false)
  assert.equal(archived.operation, 'export')
  if (process.env.GITHUB_SHA) assert.equal(archived.viewer_commit, process.env.GITHUB_SHA)
  const checkFile = ['evidence', '-verify-viewer-stdin']
  const verified = run(checkFile, source)
  assert.equal(verified.status, 0)
  assert.deepEqual(JSON.parse(verified.stdout), { ...archived, operation: 'verify' })
  const altered = run(checkFile, source.replace('PILOT-42', 'PILOT-43'))
  assert.equal(altered.status, 1)
  assert.equal(altered.stdout, '')
  assert.match(altered.stderr, /does not match this build/)
  assert.notEqual(run(htmlFlag).status, 0)
  assert.equal(await read(file), source)
  const projection = run(['evidence'])
  assert.equal(projection.status, 0)
  assert.equal(archived.history_sha256, 'sha256:' + digest(projection.stdout))
  const h = JSON.parse(projection.stdout)
  assert.equal(h.SHA, '719783c0b4fab3e9a6ee652e5aeddeba8118e1f4')
  assert.equal(h.ReceiptSHA256, 'sha256:6ccddef381b35663251ee78b807b91a28c47173f5930b63738c148a00cf771ad')
  assert.equal(h.Tokens, 1373)
  assert.equal(h.Passed, 3)
  assert.equal(h.CostUSD, null)
  const context = await browser.newContext({
    offline: true,
    locale: 'es-PE',
    viewport: { width: 1440, height: 980 },
    reducedMotion: 'reduce',
  })
  const page = await context.newPage()
  const errors = []
  const externals = []
  const images = {}
  page.on('pageerror', (e) => errors.push(e.name))
  page.on('request', (request) => {
    if (!/^(data:|file:)/.test(request.url())) externals.push(request.resourceType())
  })
  page.on('console', (m) => {
    if (m.type() === 'error')
      errors.push(
        m
          .text()
          .slice(0, 110)
          .replace(/data:.*/, '[resource]'),
      )
  })
  page.setDefaultTimeout(6000)
  const noOverflow = async () =>
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true)
  const capture = async (name) => {
    await noOverflow()
    await page.evaluate(() => document.fonts.ready)
    const png = await page.screenshot({
      path: join(out, name + '.png'),
      animations: 'disabled',
      fullPage: true,
    })
    images[name + '.png'] = digest(png)
  }
  try {
    const url = pathToFileURL(file).href
    await page.goto(url)
    const viewer = page.locator('[data-pilot-review]')
    await expect(viewer).toHaveAttribute('lang', 'en')
    await expect(viewer).toContainText('1,373')
    await expect(viewer).toContainText('Unmeasured')
    if (process.env.GITHUB_SHA)
      await expect(viewer.locator('[data-pilot-revision]')).toHaveAttribute(
        'href',
        'https://github.com/obahamondev/Minka/commit/' + process.env.GITHUB_SHA,
      )
    await expect(viewer.locator('button:not([aria-label]):empty')).toHaveCount(0)
    await capture('pilot-ticket')
    await auditPage(page, 'pilot-ticket')
    await page.setViewportSize({ width: 1280, height: 720 })
    const first = page.locator('[data-step="ticket"]')
    await first.press('End')
    await expect(page.locator('[data-step="evidence"]')).toBeFocused()
    await expect(first).toHaveAttribute('aria-current', 'step')
    await page.keyboard.press('Home')
    await expect(first).toBeFocused()
    await expect(page.locator('[data-pilot-next]')).toBeInViewport({ ratio: 1 })
    await capture('pilot-laptop')
    await page.setViewportSize({ width: 1440, height: 980 })
    await page.locator('[data-pilot-next]').press('Enter')
    await expect(page.locator('article h2')).toBeFocused()
    const tabs = page.getByRole('tab')
    await tabs.first().press('ArrowRight')
    await expect(tabs.nth(1)).toBeFocused()
    await expect(page.getByRole('tabpanel')).toContainText('127.0.0.1:8080')
    await expect(page.getByRole('img', { name: /probe sends a GET/ })).toBeVisible()
    await capture('pilot-design')
    await auditPage(page, 'pilot-design')
    await tabs.nth(1).press('ArrowRight')
    await expect(page.getByRole('tabpanel')).toContainText('Stateless')
    await tabs.nth(2).press('End')
    await expect(page.getByRole('tabpanel')).toContainText(h.Design.Rollback)
    await page.locator('[data-step="approval"]').click()
    await expect(viewer).toContainText(h.Manifest)
    await page.locator('[data-pilot-next]').click()
    assert.equal('sha256:' + digest(await page.locator('pre code').textContent()), h.Candidate)
    await page.locator('[data-pilot-next]').click()
    await expect(viewer.locator('.pj-check')).toHaveCount(3)
    for (const job of [h.BuildJob, h.QAJob])
      await expect(viewer.locator('a[href$="/job/' + job + '"]')).toHaveCount(1)
    await capture('pilot-qa')
    await auditPage(page, 'pilot-qa')
    const handler = await read('pilot/main.go.txt')
    const suite = await read('../pilots/PILOT-42/main_test.go')
    for (const ac of h.Criteria) {
      const button = viewer.locator('[data-case="' + ac.ID + '"]')
      await button.press('Enter')
      const selected = viewer.locator('#case-' + ac.ID)
      await expect(selected).toBeVisible()
      await expect(viewer.locator('.pj-trace:visible')).toHaveCount(1)
      assert.equal(new URL(page.url()).hash, '#qa/' + ac.ID)
      for (const [i, file, text] of [
        [0, 'main.go', handler],
        [1, 'main_test.go', suite],
      ]) {
        const href = await selected.locator('a').nth(i).getAttribute('href')
        const [, a, b] = /#L(\d+)-L(\d+)$/.exec(href)
        assert.equal(
          href,
          'https://github.com/obahamondev/Minka/blob/' +
            h.SHA +
            '/pilots/PILOT-42/' +
            file +
            '#L' +
            a +
            '-L' +
            b,
        )
        const excerpt = await selected.locator('pre code').nth(i).textContent()
        assert.equal(
          excerpt,
          text
            .split('\n')
            .slice(Number(a) - 1, Number(b))
            .join('\n'),
        )
        if (i === 1) {
          assert.ok(excerpt.startsWith('func ' + ac.Check + '('))
          assert.ok(excerpt.includes(ac.ID))
        } else
          assert.ok(
            excerpt.includes(
              { 'AC-01': 'StatusOK', 'AC-02': 'StatusMethodNotAllowed', 'AC-03': 'NotFound' }[ac.ID],
            ),
          )
      }
      if (ac.ID === 'AC-02') {
        await capture('pilot-trace')
        await auditPage(page, 'pilot-trace')
      }
    }
    await page.locator('[data-case="AC-03"]').press('Space')
    await expect(viewer.locator('.pj-trace:visible')).toHaveCount(0)
    await page.locator('[data-offline-tests] summary').press('Space')
    const testBody = await page.locator('[data-offline-tests] pre code').textContent()
    assert.equal(testBody, await read('../pilots/PILOT-42/main_test.go'))
    assert.equal(digest(testBody), '36668047fc41166469242b3e1f3eddb12607378605ff2391e86f753d9d44f090')
    await page.locator('[data-offline-tests] summary').press('Space')
    await page.locator('[data-pilot-next]').click()
    await page.locator('[data-pilot-times] summary').press('Enter')
    await expect(page.locator('.pj-periods rect')).toHaveCount(4)
    await expect(page.locator('.pj-periods .measured')).toHaveCount(2)
    await expect(page.locator('[data-pilot-times]')).toContainText('154.6 s')
    await expect(page.locator('[data-pilot-times]')).toContainText('49.5 s')
    for (const point of [
      h.Spec.Started,
      h.Spec.Completed,
      h.Development.Started,
      h.Development.Completed,
      h.Completed,
    ])
      await expect(page.locator('[data-pilot-times] time[datetime="' + point + '"]')).toBeVisible()
    await page.locator('[data-pilot-times] summary').press('Enter')
    await page.locator('[data-pilot-tamper]').press('Space')
    await expect(page.locator('[data-integrity]')).toHaveAttribute('data-integrity', 'rejected')
    const pins = viewer.locator('[data-verified-files] code')
    const mutated = projection.stdout.replace('"Tokens": 1373,', '"Tokens": 1374,')
    assert.notEqual(mutated, projection.stdout)
    assert.deepEqual(
      await pins.evaluateAll((xs) => xs.map((x) => x.title)),
      [projection.stdout, handler, suite, mutated].map((v) => 'sha256:' + digest(v)),
    )
    await expect(viewer.locator('[data-verified-files]')).toContainText('1,374')
    await expect(viewer).toContainText('Release stays closed')
    const [download] = await Promise.all([page.waitForEvent('download'), page.locator('a[download]').click()])
    assert.equal(await read(await download.path()), projection.stdout)
    await capture('pilot-rejection')
    await auditPage(page, 'pilot-rejection')
    await page.locator('[data-pilot-language]').click()
    await page.locator('[data-pilot-theme]').click()
    await expect(viewer).toHaveAttribute('data-tone', 'light')
    await expect(viewer).toHaveAttribute('lang', 'es')
    await expect(page.locator('html')).toHaveAttribute('lang', 'es')
    await page.setViewportSize({ width: 390, height: 850 })
    await page.locator('[data-step="qa"]').click()
    await expect(viewer).toContainText('Sin medir')
    await capture('pilot-mobile-es')
    await auditPage(page, 'pilot-mobile-es')
    await page.setViewportSize({ width: 320, height: 740 })
    await page.goto(url + '#qa/AC-02')
    await expect(page.locator('#case-AC-02')).toContainText('TestMethod')
    await expect(page.locator('[data-case="AC-02"]')).toHaveAttribute('aria-expanded', 'true')
    await noOverflow()
    for (const name of ['ticket', 'design', 'approval', 'development', 'qa', 'evidence']) {
      await page.locator('[data-step="' + name + '"]').click()
      await noOverflow()
    }
    await page.locator('[data-pilot-artifacts] summary').click()
    await expect(viewer.locator('.pj-hash')).toHaveCount(18)
    await noOverflow()
    await page.goto(url + '#design/architecture')
    await expect(tabs.nth(1)).toHaveAttribute('aria-selected', 'true')
    await noOverflow()
    const plainContext = await browser.newContext({
      offline: true,
      javaScriptEnabled: false,
      viewport: { width: 390, height: 844 },
    })
    try {
      const fallback = await plainContext.newPage()
      fallback.on('request', (r) => {
        if (!/^(data:|file:)/.test(r.url())) externals.push(r.resourceType())
      })
      fallback.on('pageerror', (e) => errors.push(e.name))
      await fallback.goto(url)
      const summary = fallback.locator('[data-offline-fallback]')
      await expect(summary).toBeVisible()
      await expect(summary).toHaveCSS('color', 'rgb(241, 246, 255)')
      await expect(summary).toHaveCSS('background-color', 'rgb(10, 16, 27)')
      await expect(summary.locator('code').first()).toHaveCSS('color', 'rgb(101, 235, 188)')
      const size = await summary.boundingBox()
      assert.ok(size && size.width <= 390)
      for (const hash of await summary.locator('code').all()) {
        const box = await hash.boundingBox()
        assert.ok(box && box.x >= 0 && box.x + box.width <= 390)
        if ((await hash.textContent()).startsWith('sha256:')) assert.ok(box.height > 53)
      }
      for (const expected of [
        h.Manifest,
        h.SHA,
        h.Proof,
        '3/3 passed',
        'Release remains closed',
        'Resumen en español',
      ])
        await expect(summary).toContainText(expected)
      await expect(summary.locator('li')).toHaveCount(3)
      await expect(summary.locator('button,a,form')).toHaveCount(0)
      const png = await fallback.screenshot({ path: join(out, 'pilot-fallback.png'), fullPage: true })
      images['pilot-fallback.png'] = digest(png)
    } finally {
      await plainContext.close()
    }
    assert.deepEqual(externals, [])
    assert.deepEqual(errors, [])
  } finally {
    await context.close()
  }
  const record = {
    schema: 'minka.history.browser.v1',
    viewer_commit: archived.viewer_commit || null,
    run: process.env.GITHUB_RUN_ID ?? null,
    attempt: process.env.GITHUB_RUN_ATTEMPT ?? null,
    viewer_sha256: digest(source),
    report_sha256: digest(projection.stdout),
    candidate: h.SHA,
    proof: h.Proof,
    qa: h.Passed,
    offline: true,
    requests_external: externals.length,
    browser_errors: errors.length,
    altered_copy: 'rejected',
    checks: [
      'exact file verification and same-size altered HTML rejected by CLI',
      'isolated source',
      'six steps',
      'keyboard focus',
      'stateless design',
      'approval manifest',
      'source digest',
      'two jobs',
      'release barrier',
      'exact report download',
      'intentional mutation',
      'Spanish and light mode',
      '320px',
      'fragment navigation',
      'laptop navigation above fold',
      'keyboard review shortcuts',
      'two directions in the design',
      'exact offline test source',
      'three criteria map to exact candidate and acceptance source lines',
      'QA deep link at 320px',
      'browser hashes the source, independent tests, original and one-token mutation',
      'four intervals keep unknown time separate from model turns',
      'receipt intervals',
      'inert fallback with JavaScript disabled',
      'readable fallback colors and mobile digest wrapping',
    ],
    screenshots: images,
    provider_calls: 0,
    deployments: 0,
  }
  await writeFile(join(out, 'pilot-browser.json'), JSON.stringify(record, null, 2) + '\n', {
    flag: 'wx',
    mode: 0o600,
  })
  console.log('PILOT-42 offline browser verification', JSON.stringify(record))
}

// The login preview lazy loads the same public content. No session or ticket
// changes are allowed in the preview, including on Escape and keyboard return.
export async function checkPilotDialog(page) {
  const button = page.locator('[data-open-pilot]')
  const writes = []
  const watch = (request) => {
    if (request.method() !== 'GET') writes.push(request.method())
  }
  page.on('request', watch)
  try {
    await button.press('Enter')
    const dialog = page.getByRole('dialog', { name: /PILOT-42/ })
    await expect(dialog.locator('[data-pilot-close]')).toBeFocused()
    await expect(dialog).toContainText('1,373')
    await dialog.locator('[data-step="evidence"]').click()
    await dialog.locator('[data-pilot-tamper]').click()
    await expect(dialog.locator('[data-integrity]')).toHaveAttribute('data-integrity', 'rejected')
    await page.keyboard.press('Escape')
    await expect(dialog).not.toBeVisible()
    await expect(button).toBeFocused()
    assert.deepEqual(writes, [])
  } finally {
    page.off('request', watch)
  }
}
