// Generated solely by the authenticated synthetic smoke test. No console
// endpoint, browser storage, user credentials or unrestricted run payload.
import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { readFile, lstat, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { expect } from '@playwright/test'
import { verifyReview } from './verify-review.mjs'

const sha = (input, encoding = 'hex') => createHash('sha256').update(input).digest(encoding)
const esc = (value) =>
  String(value)
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
const tr = (en, es) => `<span class="en">${esc(en)}</span><span class="es">${esc(es)}</span>`
const read = (f) => readFile(new URL(f, import.meta.url), 'utf8')
const data = (mime, bytes) => `data:image/${mime};base64,${bytes.toString('base64')}`
const pin = (s) => `'sha256-${sha(s, 'base64')}'`
const repo = 'https://github.com/obahamondev/Minka'
const link = (url, label) =>
  `<a href="${esc(url)}" target="_blank" rel="noopener noreferrer">${esc(label)}</a>`

function proofFrom(result) {
  const { checks, renderer, manual, denied, revoked, recovery } = result
  assert.equal(result.provider_turns, 0)
  assert.equal(result.deployments, 0)
  assert.equal(result.browser, 'Chromium')
  assert.ok(['webgl', 'svg'].includes(renderer))
  assert.ok(manual.verifiedReader && manual.reviewedBySecondActor && manual.executionAuthorized === false)
  assert.notEqual(manual.manifest, manual.replacement)
  for (const digest of [manual.manifest, manual.replacement]) assert.match(digest, /^sha256:[a-f0-9]{64}$/)
  assert.ok(checks.length > 0 && checks.every((c) => typeof c === 'string' && c.length < 250))
  for (const status of [denied.snapshot, denied.metrics, denied.events, revoked])
    assert.ok([403, 404].includes(status))
  assert.equal(recovery.posts, 1)
  assert.equal(result.creatorDecision, 403)
  assert.ok(Number.isSafeInteger(recovery.requested) && recovery.requested > 0)
  assert.ok(Number.isSafeInteger(recovery.decided) && recovery.decided > recovery.requested)
  // Keep an allowlist. In particular do not copy the cursor, runtime
  // identifiers, headers, server logs or private temp directories.
  return {
    browser: 'Chromium',
    renderer,
    checks,
    provider_turns: 0,
    deployments: 0,
    reviews: [manual.manifest, manual.replacement],
    denied: { snapshot: denied.snapshot, metrics: denied.metrics, events: denied.events },
    creatorDecision: result.creatorDecision,
    recovery: { posts: recovery.posts, requested: recovery.requested, decided: recovery.decided },
    revoked,
  }
}

export async function assemble(out, result, revision, run, attempt) {
  assert.match(revision, /^[a-f0-9]{40}$/)
  assert.match(run, /^[1-9][0-9]{0,17}$/)
  assert.match(attempt, /^[1-9][0-9]{0,7}$/)
  const proof = proofFrom(result)
  const source = repo + '/commit/' + revision
  const actions = repo + '/actions/runs/' + run + '/attempts/' + attempt
  const cards = JSON.parse(await read('./guide.json'))
  const css = await read('./guide.css')
  const script = (await read('./viewer.js')).replace(
    'TOURNAV',
    JSON.stringify(cards).replaceAll('<', '\\u003c'),
  )
  assert.doesNotMatch(css, /<\/style/i)
  assert.doesNotMatch(script, /<\/script/i)
  const logo = await readFile(new URL('../../../assets/brand/svg/mark-dark.svg', import.meta.url))
  const screens = [],
    figures = [],
    options = []
  for (const [index, [slug, name, , title]] of cards.entries()) {
    assert.match(slug, /^[a-z0-9-]+$/)
    const file = `minka-${slug}.png`,
      path = join(out, file)
    const info = await lstat(path)
    assert.ok(info.isFile() && info.size < 4000000)
    const image = await readFile(path)
    assert.equal(image.subarray(0, 8).toString('hex'), '89504e470d0a1a0a')
    const width = image.readUInt32BE(16),
      height = image.readUInt32BE(20),
      hash = sha(image)
    assert.ok(width >= 320 && height >= 320 && width <= 4096 && height <= 8192)
    screens.push({ file, width, height, sha256: hash })
    figures.push(`<figure${index ? ' hidden' : ''}><div class="screen" tabindex="0">
        <img class="${width < 600 ? 'portrait' : ''}" src="${data('png', image)}" width="${width}" height="${height}" alt="${esc(title)}">
        </div><figcaption class="meta">${file} · ${width} × ${height} px · SHA-256 ${hash}</figcaption></figure>`)
    options.push(`<option value="${index}">${index + 1}  ${esc(name)}</option>`)
  }
  const rows = [
    ['Source revision', 'Revisión de código', revision],
    ['Renderer', 'Visualización', proof.renderer],
    ['Reviewed manifest · r1', 'Manifiesto revisado · r1', proof.reviews[0]],
    ['Reviewed manifest · r2', 'Manifiesto revisado · r2', proof.reviews[1]],
    [
      'Project access denied',
      'Acceso a otro proyecto',
      Object.entries(proof.denied)
        .map(([k, v]) => k + ' HTTP ' + v)
        .join(' · '),
    ],
    ['Membership revoked', 'Membresía revocada', 'HTTP ' + proof.revoked],
    ['Creator self-approval', 'Autoaprobación del creador', 'HTTP ' + proof.creatorDecision],
    [
      'Recovered decision',
      'Decisión recuperada',
      '#' +
        proof.recovery.requested +
        ' → #' +
        proof.recovery.decided +
        ' · ' +
        proof.recovery.posts +
        ' POST',
    ],
  ]
  const csp = `default-src 'none'; base-uri 'none'; form-action 'none'; connect-src 'none'; img-src data:; style-src ${pin(css)}; script-src ${pin(script)}`
  const n = proof.checks.length
  const html = `<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="referrer" content="no-referrer">
<meta http-equiv="Content-Security-Policy" content="${csp}">
<title>Minka · Console evidence · ${revision.slice(0, 12)}</title>
<style>${css}</style></head>
<body><header><div class="brand"><img alt="" src="${data('svg+xml', logo)}">Minka <span>Software Factory</span></div>
<div class="language"><button id="en" lang="en" aria-pressed="true">English</button><button id="es" lang="es" aria-pressed="false">Español</button></div></header>
<div class="bar"><span class="flag">${tr('Recorded tour · Synthetic tickets', 'Recorrido grabado · Tickets sintéticos')}</span>
<p>${tr('Go console captured in Chrome. No live agent or deployment.', 'Consola Go capturada en Chrome. Sin agente en vivo ni despliegue.')}</p><button id="size" aria-pressed="false">Enlarge</button></div>
<main><section class="guide"><select id="select" aria-label="Choose a screen">${options.join('')}</select>
<div aria-live="polite" aria-atomic="true"><div id="counter" class="count"></div>
<progress id="step" value="1" max="${cards.length}"></progress>
<h1 id="title">${esc(cards[0][3])}</h1><p id="caption">${esc(cards[0][5])}</p></div>
<div class="commands"><button id="prev" disabled>← ${tr('Back', 'Atrás')}</button><button class="next" id="next">${tr('Next', 'Siguiente')} →</button></div>
<div class="rule"><span class="case">${tr(n + ' browser checks passed', n + ' comprobaciones de navegador aprobadas')}</span>
<p class="hint">${tr('Choose a view or use ← and →. Select an image to enlarge it. Screenshots keep their original language.', 'Elige una vista o usa ← y →. Selecciona una imagen para ampliarla. Las capturas conservan su idioma original.')}</p></div>
</section><div class="scene">${figures.join('')}</div></main>
<details id="receipts"><summary>${tr('How to verify this run', 'Cómo verificar la ejecución')}</summary>
<p>${tr('These screens and results come from a single browser run with synthetic accounts. Live sign-in providers, tracker sync, model turns and production delivery need separate evidence.', 'Las capturas y los resultados provienen de una ejecución en Chrome con cuentas sintéticas. El acceso con proveedores externos, la sincronización de tickets, el modelo y la entrega en producción requieren evidencias aparte.')}</p>
<dl>${rows.map(([en, es, v]) => `<dt>${tr(en, es)}</dt><dd><code>${esc(v)}</code></dd>`).join('')}</dl>
<h2>${tr('Browser assertions · original log', 'Comprobaciones de Chrome · registro original')}</h2>
<ul class="checks" lang="en">${proof.checks.map((c) => `<li>${esc(c)}</li>`).join('')}</ul>
</details><footer>${link(source, 'GitHub · ' + revision.slice(0, 12))}${link(actions, 'Actions · ' + run + ' / ' + attempt)}</footer>
<noscript>Enable JavaScript to browse the other local screenshots. No network connection is needed.</noscript>
<script>${script}</script></body></html>`
  return { html, report: { revision, source, actions, ...proof, screens, html_sha256: sha(html) } }
}

// Reuse the test browser in a fresh signed-out, offline context. Publish only
// if the exported HTML itself renders all captures with its CSP intact.
export async function verifyTour(browser, out, result) {
  const env = process.env
  // A local rehearsal can exercise the reader without borrowing a hosted
  // run ID. It is never accepted by the Actions artifact packager.
  if (!env.GITHUB_ACTIONS && !env.CI && !env.GITHUB_RUN_ID && !env.GITHUB_SHA) {
    const pilot = JSON.parse(await readFile(join(out, 'pilot-browser.json')))
    const report = { ...proofFrom(result), revision: pilot.viewer_commit, actions: null }
    const review = await verifyReview(browser, out, report)
    await writeFile(join(out, 'local-review.json'), JSON.stringify({ ...report, review }, null, 2) + '\n', {
      flag: 'wx',
      mode: 0o600,
    })
    return
  }
  assert.equal(env.GITHUB_REPOSITORY, 'obahamondev/Minka')
  const { html, report } = await assemble(
    out,
    result,
    env.GITHUB_SHA,
    env.GITHUB_RUN_ID,
    env.GITHUB_RUN_ATTEMPT,
  )
  const pageFile = join(out, 'Minka.html')
  await writeFile(pageFile, html, { flag: 'wx', mode: 0o600 })
  const ctx = await browser.newContext({
    offline: true,
    serviceWorkers: 'block',
    locale: 'es-PE',
    viewport: { width: 1412, height: 948 },
  })
  try {
    const page = await ctx.newPage()
    const issues = []
    page.on('pageerror', () => issues.push('script error'))
    page.on('console', (m) => {
      if (m.type() === 'error') issues.push('console error')
    })
    page.on('request', (request) => {
      if (/^https?:/i.test(request.url())) issues.push('network attempt')
    })
    await page.goto(pathToFileURL(pageFile).href)
    await expect(page.locator('html')).toHaveAttribute('lang', 'es')
    await expect(page.locator('#select')).toHaveAccessibleName('Elegir captura')
    await page.getByRole('button', { name: 'English' }).click()
    await expect(page.locator('html')).toHaveAttribute('lang', 'en')
    for (const [i, screen] of report.screens.entries()) {
      const image = page.locator('figure:visible img')
      await expect(image).toHaveCount(1)
      const dims = await image.evaluate(async (el) => {
        await el.decode()
        return [el.naturalWidth, el.naturalHeight]
      })
      assert.deepEqual(dims, [screen.width, screen.height])
      await expect(page.locator('figure:visible figcaption')).toContainText(screen.sha256)
      if (i < report.screens.length - 1) await page.keyboard.press('ArrowRight')
    }
    await expect(page.locator('#next')).toBeDisabled()
    await page.locator('#size').click()
    await expect(page.locator('#size')).toHaveAttribute('aria-pressed', 'true')
    await page.keyboard.press('Escape')
    await expect(page.locator('#size')).toHaveAttribute('aria-pressed', 'false')
    await page.locator('#select').selectOption('4')
    await page.setViewportSize({ width: 390, height: 844 })
    await page.getByRole('button', { name: 'Español' }).click()
    await page.locator('#receipts summary').click()
    await expect(page.locator('.checks li')).toHaveCount(report.checks.length)
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true)
    assert.deepEqual(issues, [])
  } finally {
    await ctx.close()
  }
  // The pilot has its own receipt. Bind both distinct offline files and
  // every published screenshot to this exact browser run in SHA256SUMS.
  const pilotJSON = await readFile(join(out, 'pilot-browser.json'))
  const pilot = JSON.parse(pilotJSON)
  assert.equal(pilot.viewer_commit, report.revision)
  assert.equal(pilot.run, env.GITHUB_RUN_ID)
  assert.equal(pilot.viewer_sha256, sha(await readFile(join(out, 'PILOT-42.html'))))
  for (const [file, hash] of Object.entries(pilot.screenshots)) {
    assert.match(file, /^pilot-[a-z-]+\.png$/)
    assert.equal(hash, sha(await readFile(join(out, file))))
  }
  report.accessibility = result.accessibility
  report.review = await verifyReview(browser, out, report)
  const json = JSON.stringify(report, null, 2) + '\n'
  await writeFile(join(out, 'evidence.json'), json, { flag: 'wx', mode: 0o600 })
  const sums = [
    report.html_sha256 + '  Minka.html',
    sha(json) + '  evidence.json',
    pilot.viewer_sha256 + '  PILOT-42.html',
    sha(pilotJSON) + '  pilot-browser.json',
    ...Object.entries(pilot.screenshots).map(([file, hash]) => hash + '  ' + file),
    ...report.screens.map((s) => s.sha256 + '  ' + s.file),
  ]
  await writeFile(join(out, 'SHA256SUMS'), sums.join('\n') + '\n', { flag: 'wx', mode: 0o600 })
  console.log(
    JSON.stringify({
      offline_guide: report.html_sha256,
      images: report.screens.length,
      languages: ['es', 'en'],
      network_attempts: 0,
    }),
  )
}
