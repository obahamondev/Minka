// Exercise the installed operator in two independent Chrome storage contexts.
// Only synthetic principals, controller-generated source and a temporary port.
// Neither bearer grants nor cookies are printed, exported or put into URLs.
import assert from 'node:assert/strict'
import { execFileSync, spawn, spawnSync } from 'node:child_process'
import { createHash, X509Certificate } from 'node:crypto'
import { mkdtemp, readFile, mkdir, rm, writeFile } from 'node:fs/promises'
import { get } from 'node:http'
import { join, resolve } from 'node:path'
import { tmpdir } from 'node:os'
import { setTimeout as pause } from 'node:timers/promises'
import { chromium, expect } from '@playwright/test'
import { auditPage, receiptContrast, verifiedScans } from './accessibility.mjs'

const sha = (b) => 'sha256:' + createHash('sha256').update(b).digest('hex')
const ui = (p, id) => p.locator('[data-ui="' + id + '"]')
const stage = (p, state) => expect(p.locator('.lr')).toHaveAttribute('data-stage', state, { timeout: 190000 })
const view = (p, key) => p.locator('[data-view="' + key + '"]').click()
function probe(addr) {
  return new Promise((ok, bad) => {
    const r = get(addr, { agent: false, timeout: 2500 }, (res) => {
      let text = ''
      res.on('data', (b) => (text += b))
      res.on('end', () =>
        ok({ status: res.statusCode, body: text.trim(), cache: res.headers['cache-control'] }),
      )
    })
    r.on('error', bad)
    r.on('timeout', () => r.destroy(new Error('timeout')))
  })
}

export async function localJourney(bin, out) {
  const root = await mkdtemp(join(tmpdir(), 'minka-rehearsal-'))
  const state = join(root, 'private')
  await mkdir(out, { recursive: true })
  const revision = JSON.parse(execFileSync(bin, ['version'], { encoding: 'utf8' }))
  assert.equal(revision.modified, false)
  const log = {
    profile: 'local-review-v1',
    operator: revision.commit,
    principal: 'synthetic',
    runtime: 'local-template',
    external_deployments: 0,
    checks: [],
  }
  let browser,
    proc,
    exit,
    origin,
    sequence = 0
  const issues = []
  async function stop() {
    await browser?.close()
    browser = undefined
    if (proc && !proc.killed) {
      proc.kill('SIGTERM')
      const code = await exit
      assert.equal(code, 0, 'operator did not close cleanly')
    }
  }
  async function start() {
    const path = join(root, 'grant' + ++sequence)
    proc = spawn(bin, ['local', '-state', state, '-handoff', path], {
      cwd: root,
      env: { PATH: process.env.PATH, HOME: root, LANG: 'C', TMPDIR: root },
      stdio: ['ignore', 'ignore', 'pipe'],
    })
    let diagnostic = ''
    proc.stderr.on('data', (b) => (diagnostic += b))
    exit = new Promise((ok) => proc.once('exit', ok))
    const deadline = Date.now() + 25000
    let handoff
    while (Date.now() < deadline) {
      if (proc.exitCode !== null)
        throw Error('Operator startup failed: ' + diagnostic.replaceAll(root, '[private]').slice(0, 260))
      try {
        handoff = JSON.parse(await readFile(path, 'utf8'))
        break
      } catch (e) {
        if (e.code !== 'ENOENT') throw e
        await pause(80)
      }
    }
    assert.ok(handoff, 'missing one-time launch')
    await rm(path)
    origin = handoff.origin
    assert.match(origin, /^https:\/\/127\.0\.0\.1:\d+$/)
    const leaf = new X509Certificate(Buffer.from(handoff.leaf, 'base64'))
    assert.equal(leaf.checkIP('127.0.0.1'), '127.0.0.1')
    const pin = createHash('sha256')
      .update(leaf.publicKey.export({ type: 'spki', format: 'der' }))
      .digest('base64')
    browser = await chromium.launch({
      headless: true,
      chromiumSandbox: true,
      ...(process.env.CHROMIUM_BIN ? { executablePath: process.env.CHROMIUM_BIN } : {}),
      args: ['--ignore-certificate-errors-spki-list=' + pin],
    })
    log.browser = browser.version()
    async function open(role) {
      const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 } })
      const page = await ctx.newPage()
      page.setDefaultTimeout(12000)
      page.on('pageerror', (e) => {
        issues.push('page: ' + e.name)
      })
      page.on('console', (m) => {
        if (/refused to|Content Security Policy/i.test(m.text())) issues.push('CSP rule')
      })
      await ctx.route('**/*', (route) => {
        const url = route.request().url()
        if (url.startsWith(origin + '/')) return route.continue()
        issues.push('external request')
        return route.abort()
      })
      await page.route(
        origin + '/local',
        (r) => r.continue({ headers: { ...r.request().headers(), 'X-Minka-Launch': handoff[role] } }),
        { times: 1 },
      )
      const resp = await page.goto(origin + '/local', { waitUntil: 'domcontentloaded' })
      assert.equal(resp.status(), 200, 'launcher was not accepted')
      await expect(page.locator('.lr')).toHaveAttribute('data-actor', role)
      await expect(page.locator('.lr')).toHaveAttribute('data-connected', 'true')
      return page
    }
    return [await open('creator'), await open('reviewer')]
  }
  async function download(page, name) {
    const a = page.locator('[data-artifact="' + name + '"]')
    const [d] = await Promise.all([page.waitForEvent('download'), a.click()])
    const file = join(root, name)
    await d.saveAs(file)
    return await readFile(file)
  }
  async function observe(page, screen) {
    await page.evaluate(() => document.fonts.ready)
    await page.screenshot({ path: join(out, screen + '.png'), fullPage: true, animations: 'disabled' })
    assert.equal(
      await page.evaluate(() => document.documentElement.scrollWidth > innerWidth + 1),
      false,
      'horizontal overflow ' + screen,
    )
    await auditPage(page, screen)
  }
  try {
    const [a, b] = await start()
    if (process.argv[2] === 'architecture') {
      const { checkArchitecture } = await import('./local-architecture.mjs')
      await checkArchitecture({ a, b, ui, observe, stage, log })
      assert.deepEqual(issues, [])
      log.accessibility = verifiedScans(['architecture-local', 'architecture-service', 'architecture-mobile-es'])
      log.checks.push('no page errors, CSP failures or non-loopback application requests')
      await writeFile(join(out, 'architecture.json'), JSON.stringify(log, null, 2) + '\n', { mode: 0o600 })
      console.log('Architecture journey', log.operator, log.checks)
      return log
    }
    if (process.argv[2] === 'queue') {
      const { verifyQueue } = await import('./local-queue.mjs')
      await verifyQueue({ a, b, stop, start, ui, observe, stage, log })
      assert.deepEqual(issues, [])
      log.checks.push('no page errors, CSP failures or non-loopback application requests')
      await writeFile(join(out, 'queue.json'), JSON.stringify(log, null, 2) + '\n', { mode: 0o600 })
      console.log('Queue journey', log.operator, log.checks)
      return log
    }
    await observe(a, 'local-create')
    await expect(ui(b, 'new')).toHaveCount(0)
    await ui(a, 'path').fill('/pulse')
    await ui(a, 'value').fill('healthy')
    await ui(a, 'preview').focus()
    await a.keyboard.press('Enter')
    await expect(ui(a, 'confirm')).toBeVisible()
    // First inspect a hand-authored request, then import the single issue.
    // Only the test transport is synthetic. Use the installed API and journal.
    await ui(a, 'sources').click()
    await expect(ui(a, 'real-disconnected')).toContainText('Disconnected')
    await expect(a.locator('[data-provider="github"]')).toHaveAttribute('aria-pressed', 'true')
    await ui(a, 'source-connect').focus()
    await a.keyboard.press('Enter')
    await expect(ui(a, 'source-import')).toBeEnabled()
    await a.locator('.lr-experiments summary').click()
    await ui(a, 'source-deliver').click()
    await expect(ui(a, 'hook-count')).toContainText('· 1')
    await ui(a, 'source-deliver').click()
    await expect(ui(a, 'source-note')).toContainText('Duplicate ignored')
    await expect(ui(a, 'hook-count')).toContainText('· 1')
    await ui(a, 'source-refresh').click()
    await expect(ui(a, 'source-note')).toContainText('Up to date')
    await observe(a, 'local-sources')
    await ui(a, 'source-import').click()
    await expect(ui(a, 'preview-source')).toContainText('GitHub Issues')
    // Drop only the browser's return value after the real API commits. No
    // substitute response is constructed. The client must query its delivery.
    await a.evaluate(() => {
      const original = window.fetch
      window.fetch = async (...args) => {
        const r = await original(...args)
        if (r.url.endsWith('/commands') && r.ok) {
          window.fetch = original
          const command = JSON.parse(args[1].body)
          const same = await original(...args)
          const again = await original(args[0], {
            ...args[1],
            body: JSON.stringify({ ...command, key: crypto.randomUUID() }),
          })
          window.importChecks = [same.status, (await same.json()).replay, again.status]
          throw new TypeError('lost acknowledgement')
        }
        return r
      }
    })
    await ui(a, 'confirm').click()
    await expect(ui(a, 'reconciled')).toBeVisible()
    assert.deepEqual(await a.evaluate(() => window.importChecks), [200, true, 409])
    await expect(ui(b, 'ticket-source')).toContainText('GitHub Issues')
    await expect(a.locator('[data-ticket]')).toHaveCount(1)
    await stage(b, 'awaiting_review')
    await expect(ui(a, 'approve')).toHaveCount(0)
    await observe(b, 'local-review')
    log.checks.push('one ticket after lost acknowledgement', 'reviewer sees the update over SSE')
    await expect(ui(a, 'handoff')).toContainText('LAB-1')
    await expect(b.locator('[data-stage-link]')).toHaveCount(7)
    await b.locator('[data-stage-link=technical]').press('Enter')
    await expect(b.locator('[data-design=technical]')).toBeFocused()
    await expect(b.locator('.lr-reader')).toContainText('GET /pulse')
    await expect(ui(b, 'spec-budget')).toContainText('no model calls')
    await expect(ui(b, 'decision-identity')).toContainText('LAB-1 · r1 · v3')
    await expect(ui(b, 'reader-decision')).toContainText('LAB-1 · r1')
    await ui(b, 'reader-decision').press('Enter')
    await expect(b.locator('.lr-gate')).toBeFocused()
    await ui(b, 'back-decision').press('Enter')
    await expect(b.locator('.lr-gate')).toBeFocused()
    await view(b, 'design')
    for (const which of ['technical', 'data_model', 'functional', 'architecture'])
      await b.locator('[data-design="' + which + '"]').click()
    await observe(b, 'local-design')
    // Browsers enqueue the close event. Reopen in the same task to force the late event.
    await ui(b, 'approve').click()
    await expect(b.locator('#lr-decision-title')).toHaveText('Approve design')
    const firstPin = await b.locator('.lr-decision-data code').first().textContent()
    const reopened = await b.evaluate(async () => {
      const dialog = document.querySelector('dialog[aria-labelledby="lr-decision-title"]')
      const late = new Promise((done) => {
        dialog.addEventListener('close', () => done(dialog.open), { once: true })
      })
      dialog.querySelector('button[aria-label="Close"]').click()
      document.querySelector('[data-ui="reject"]').click()
      const firedAfterReopen = await late
      await new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)))
      return {
        firedAfterReopen, open: dialog.open, confirmation: !!dialog.querySelector('[data-ui=decide]'),
        action: dialog.querySelector('#lr-decision-title')?.textContent.trim() || '',
        hash: dialog.querySelector('.lr-decision-data code')?.textContent || '',
      }
    })
    assert.match(firstPin, /^sha256:[0-9a-f]{64}$/)
    assert.deepEqual(reopened, {
      firedAfterReopen: true,
      open: true,
      confirmation: true,
      action: 'Request changes',
      hash: firstPin,
    })
    await expect(b.locator('#lr-decision-title')).toBeFocused()
    await stage(a, 'awaiting_review')
    log.checks.push('a late close cannot clear the second decision or approve the first')
    await ui(b, 'reason').selectOption('tests')
    await ui(b, 'decide').click()
    await stage(a, 'rejected')
    await ui(a, 'revise').click()
    await a.locator('.lr-experiments summary').click()
    await ui(a, 'source-change').click()
    await ui(a, 'source-accept').click()
    await expect(a.locator('.lr-issue')).toContainText('r2')
    await ui(a, 'source-import').click()
    await expect(ui(a, 'preview-source')).toContainText('r2')
    await ui(a, 'confirm').click()
    await stage(b, 'awaiting_review')
    const review = await download(b, 'review.zip')
    await ui(b, 'approve').click()
    const manifest = await b.locator('.lr-decision-data code').first().textContent()
    assert.match(manifest, /^sha256:[a-f0-9]{64}$/)
    const summary = execFileSync(bin, ['verify-design', '-manifest', manifest], {
      input: review,
      encoding: 'utf8',
    })
    assert.equal(JSON.parse(summary).manifest, manifest)
    assert.equal(JSON.parse(summary).verified_files, 10)
    assert.equal(JSON.parse(summary).execution_authorized, false)
    await observe(b, 'local-decision')
    await ui(b, 'decide').click()
    await stage(a, 'awaiting_release')
    await stage(b, 'awaiting_release')
    await view(b, 'code')
    await expect(b.locator('.lr-code pre')).toContainText('func routes()')
    await observe(b, 'local-code')
    await b.locator('[data-stage-link=build]').press('Enter')
    await expect(b.locator('[data-result=build]')).toBeFocused()
    await b.locator('[data-stage-link=qa]').press('Enter')
    await expect(b.locator('[data-result=qa]')).toBeFocused()
    await expect(b.locator('.lr-receipt').first()).toContainText('exit 0')
    await observe(b, 'local-checks')
    const pack = await download(a, 'package.zip')
    const receipt = JSON.parse((await download(a, 'evidence.json')).toString())
    assert.equal(receipt.ticket.revision, 2)
    const source = receipt.ticket.design.origin
    assert.equal(source.mode, 'synthetic')
    assert.equal(source.provider, 'github')
    assert.equal(source.serial, 2)
    assert.equal(source.external, '21')
    assert.equal(receipt.ticket.design.draft.status, 'ready')
    log.issue = {
      mode: source.mode,
      provider: source.provider,
      native: source.native,
      external: source.external,
      revision: source.revision,
      content: source.content,
    }
    log.checks.push(
      'signed event delivered twice, normalized once',
      'idempotent import replay and HTTP 409 under a new key',
      'revised issue bound to the same ticket',
    )
    assert.equal(receipt.ticket.design.manifest, manifest)
    assert.equal(receipt.ticket.design.archive, sha(review))
    assert.equal(receipt.ticket.package, sha(pack))
    assert.equal(receipt.ticket.approval.actor, 'reviewer')
    assert.equal(receipt.ticket.candidate.Head, receipt.ticket.build.SHA)
    assert.equal(receipt.ticket.candidate.Head, receipt.ticket.qa.SHA)
    assert.equal(receipt.ticket.build.Exit, 0)
    assert.equal(receipt.ticket.qa.Exit, 0)
    assert.equal(receipt.ticket.qa.Passed, 3)
    assert.equal(receipt.ticket.profile.operator, log.operator)
    assert.equal(receipt.usage.usd, null)
    assert.equal(receipt.usage.tokens, 0)
    log.checks.push(
      'rejection preserved and linked to revised request',
      'manifest verified via CLI',
      'independent checkouts on one SHA',
      'downloaded package hash',
    )
    log.manifest = manifest
    log.candidate = receipt.ticket.candidate.Head
    log.build = receipt.ticket.build
    log.qa = receipt.ticket.qa
    log.package = receipt.ticket.package
    log.usage = receipt.usage
    await view(a, 'delivery')
    const image = receipt.ticket.validation_image
    assert.equal(image.platform, 'linux/arm64')
    assert.equal(image.purpose, 'acceptance-only')
    assert.equal(image.compile.SHA, receipt.ticket.candidate.Head)
    assert.equal(image.tests, receipt.ticket.design.test_hash)
    assert.match(image.manifest, /^sha256:[0-9a-f]{64}$/)
    assert.equal(sha(await download(a, 'validation.oci.tar')), image.archive)
    assert.equal(receipt.delivery.controller, log.operator)
    assert.equal(receipt.delivery.cloud_authorized, false)
    assert.equal(receipt.delivery.cloud_budget_usd, 0)
    assert.equal(receipt.delivery.estimate.actual_usd, null)
    assert.equal(receipt.delivery.estimate.total_usd, null)
    // The test transport changes the response from healthy to ready. A CI
    // record for /pulse -> healthy cannot qualify this new candidate.
    await expect(ui(a, 'ci-match')).toHaveCount(0)
    await expect(ui(a, 'no-ci-match')).toBeVisible()
    await observe(a, 'local-delivery')
    log.validation = {
      manifest: image.manifest,
      test_digest: image.tests,
      archive: image.archive,
      scan: receipt.delivery.image_state,
    }
    await expect(ui(a, 'last-event')).toContainText('6/7 local stages')
    await expect(ui(a, 'last-event')).toContainText('Sealed the package')
    await expect(ui(a, 'last-event')).toHaveAccessibleName(/Open activity.*6\/7/)
    await expect(ui(a, 'jump-cloud')).toHaveAccessibleName(/Open offline.*AWS plan/)
    await ui(a, 'last-event').press('Enter')
    await expect(a.locator('[data-view=history]')).toBeFocused()
    await ui(a, 'jump-cloud').press('Enter')
    await expect(ui(a, 'target-service')).toBeFocused()
    await expect(ui(a, 'cloud-status')).toContainText('Disconnected')
    await expect(ui(a, 'cloud-status')).toContainText('Not granted')
    await expect(ui(a, 'cloud-status')).toContainText('Not deployed')
    await expect(a.locator('[data-artifact="aws-review.zip"]')).toHaveCount(0)
    await ui(a, 'delivery-local').press('Enter')
    await expect(ui(a, 'native-target')).toContainText('Native binary')
    await ui(a, 'service-plan').press('Enter')
    await expect(ui(a, 'target-service')).toBeFocused()
    await expect(ui(a, 'target-service')).toHaveAttribute('aria-pressed', 'true')
    await expect(ui(a, 'service-no-match')).toBeVisible()
    await ui(a, 'delivery-local').press('Enter')
    await ui(a, 'delivery-aws').focus()
    await a.keyboard.press('Enter')
    await expect(ui(a, 'aws-blocked')).toBeVisible()
    await expect(ui(a, 'example-cost')).toContainText('0.000493749')
    await expect(a.locator('.lr-hold li')).toHaveCount(10)
    await expect(a.locator('.lr-hold')).not.toContainText('Service image')
    await ui(a, 'plan-check').focus()
    await a.keyboard.press('Enter')
    await expect(ui(a, 'plan-match')).toHaveText('2/2 templates match locally')
    await expect(ui(a, 'bound-image')).toContainText('OCI')
    const bytes = await download(a, 'aws-review.json')
    const preview = JSON.parse(bytes.toString())
    assert.equal(sha(bytes), await ui(a, 'plan-digest').textContent())
    assert.equal(preview.evidence_sha256, sha(await download(a, 'evidence.json')))
    assert.equal(preview.source.content, receipt.ticket.design.origin.content)
    assert.equal(preview.check.bound.Candidate, log.candidate)
    assert.equal(preview.check.bound.Design, log.manifest)
    assert.equal(preview.check.bound.ManifestDigest, image.manifest)
    const service = receipt.ticket.service_image
    assert.equal(service.platform, 'linux/arm64')
    assert.equal(service.purpose, 'http-service')
    assert.equal(service.compile.SHA, log.candidate)
    assert.equal(service.tests, image.tests)
    assert.equal(service.material.health_path, '/pulse')
    assert.equal(service.material.candidate_source, receipt.ticket.candidate.Files['main.go'])
    assert.notEqual(service.material.service_source, service.material.candidate_source)
    for (const field of ['manifest', 'config', 'archive', 'executable', 'layer']) {
      assert.match(service[field], /^sha256:[0-9a-f]{64}$/)
      assert.notEqual(service[field], image[field])
    }
    assert.deepEqual(preview.service_image, service)
    assert.equal(preview.service.bound.ManifestDigest, service.manifest)
    assert.ok(!preview.delivery.matched_service)
    assert.equal(preview.delivery.cloud_authorized, false)
    assert.equal(preview.delivery.cloud_budget_usd, 0)
    for (const target of [preview.check, preview.service]) {
      // Compare with the actual repository bytes independently of the UI serializer.
      const label = target === preview.check ? 'CHECK' : 'SERVICE'
      const pinned = await readFile(
        new URL('../../ci/plans/review-' + label + '.template.json', import.meta.url),
      )
      assert.equal(sha(pinned), target.template_sha256)
      assert.deepEqual(JSON.parse(pinned.toString()), target.template)
      assert.deepEqual(target.template.Rules.NoExecution.Assertions[0].Assert, {
        'Fn::Equals': ['preview', 'authorized'],
      })
      assert.ok(target.blocked_by.includes('release_decision'))
    }
    await observe(a, 'local-plan')
    await ui(a, 'target-service').focus()
    await a.keyboard.press('Space')
    await expect(ui(a, 'no-service-price')).toBeVisible()
    await expect(a.locator('.lr-hold li')).toHaveCount(11)
    await expect(a.locator('.lr-hold')).not.toContainText('Service image')
    await expect(a.locator('.lr-hold')).toContainText('Rollback target')
    await expect(ui(a, 'example-cost')).toHaveCount(0)
    await expect(ui(a, 'bound-image')).toHaveText('OCI · ' + service.manifest.slice(7, 17))
    await expect(ui(a, 'service-no-match')).toBeVisible()
    await expect(ui(a, 'service-ci')).toHaveCount(0)
    const serviceSummary = ui(a,'service-evidence').locator('summary')
    await serviceSummary.press('Enter')
    await expect(ui(a, 'service-digest')).toHaveText(service.manifest)
    await expect(ui(a, 'service-pin')).toContainText('@' + service.manifest)
    await expect(ui(a,'service-evidence')).toContainText('/service check · GET /pulse')
    const serviceBytes = await download(a, 'service.oci.tar')
    assert.equal(sha(serviceBytes), service.archive)
    await expect(ui(a, 'plan-unresolved')).not.toContainText('ManifestDigest')
    await expect(ui(a, 'plan-unresolved')).toContainText('TargetGroup')
    await expect(ui(a, 'handoff-command')).toContainText(sha(bytes))
    const handoff = await download(a, 'aws-review.zip')
    const runAWS = (argv, code, input = handoff) => {
      const result = spawnSync(bin, ['aws', ...argv], {
        cwd: root, input, timeout: 15000, env: { HOME: root, LANG: 'C', TMPDIR: root },
      })
      assert.equal(result.status, code, 'Unexpected offline AWS command exit')
      return result.stdout.length ? JSON.parse(result.stdout.toString()) : null
    }
    const args = ['-review', sha(bytes)]
    const imageArgs = ['-service', 'service.oci.tar']
    const decision = runAWS(['plan', ...args, ...imageArgs], 0)
    const cdBytes = await download(a, 'cd-receipt.json')
    const cd = JSON.parse(cdBytes.toString())
    await expect(ui(a, 'cd-status')).toContainText('QA 3/3')
    await expect(ui(a, 'cd-verify')).toContainText(sha(cdBytes))
    assert.deepEqual(cd, runAWS(['status', ...args, ...imageArgs], 0))
    assert.deepEqual(cd, runAWS(['verify', ...args, '-receipt', sha(cdBytes), ...imageArgs], 0))
    assert.equal(runAWS(['verify', ...args, '-receipt', sha(handoff), ...imageArgs], 1), null)
    assert.equal(cd.plan_sha256, decision.plan_sha256)
    assert.equal(cd.deployed, false)
    assert.equal(cd.aws_requests, 0)
    assert.equal(decision.status, 'offline_blocked')
    assert.equal(decision.plan.controller, revision.commit)
    assert.equal(decision.plan.candidate, receipt.ticket.candidate.Head)
    assert.equal(decision.plan.evidence_sha256, preview.evidence_sha256)
    assert.equal(decision.plan.service_digest, service.manifest)
    assert.equal(decision.plan.acceptance_only_digest, image.manifest)
    assert.equal(decision.plan.service_bytes_verified, true)
    assert.equal(decision.plan.total_cost_usd, null)
    assert.deepEqual(decision.plan.test_limits, {
      desired_tasks: 1, peak_tasks: 2, max_seconds: 900, verified_previous_digest: null,
      first_failure: 'stop_and_verify_cleanup', cloud_stop_verified: false, cloud_cleanup_verified: false,
    })
    await expect(ui(a, 'cloud-recovery')).toContainText('Prior release unverified')
    const apply = ['apply', ...args, '-plan', decision.plan_sha256, ...imageArgs]
    const denied = runAWS(apply, 1)
    assert.equal(denied.status, 'denied')
    assert.equal(denied.aws_requests, 0)
    assert.equal(denied.cloud_authorized, false)
    assert.deepEqual(denied, runAWS(apply, 1), 'same subject must replay the same denial')
    assert.equal(runAWS(['plan', ...args, '-service', 'validation.oci.tar'], 1), null)
    assert.equal(runAWS(['plan', ...args], 1, handoff.subarray(0, handoff.length - 1)), null)
    log.offline = {
      handoff: sha(handoff), plan: decision.plan_sha256, denial: denied.receipt_sha256,
      service: decision.plan.service_digest, candidate: decision.plan.candidate, aws_requests: 0,
    }
    log.releaseContrast = { desktop: await receiptContrast(a, 'release') }
    await observe(a, 'local-service-plan')
    const planURL = await a.locator('[data-artifact="aws-review.json"]').evaluate((el) => el.href)
    assert.ok(planURL.startsWith(origin + '/'))
    // These negative browser cases cannot change any journal entry or CI data.
    for (const edit of [
      (doc) => {
        doc.service.bound.ManifestDigest = doc.check.bound.ManifestDigest
      },
      (doc) => {
        doc.service_image.material.handler = sha('another route')
      },
      (doc) => {
        doc.service_image.executable = doc.validation_image.executable
      },
      (doc) => {
        doc.check.template.Resources.ExecutionRole.Properties.ManagedPolicyArns = ['unapproved']
      },
      (doc) => {
        doc.delivery.cloud_authorized = true
      },
      (doc) => {
        doc.evidence_sha256 = sha('other')
      },
    ]) {
      const altered = structuredClone(preview)
      edit(altered)
      const corrupt = Buffer.from(JSON.stringify(altered))
      await a.route(
        planURL,
        (r) =>
          r.fulfill({
            status: 200,
            headers: { 'Content-Type': 'application/json', 'X-Minka-SHA256': sha(corrupt) },
            body: corrupt,
          }),
        { times: 1 },
      )
      const seen = a.waitForResponse(planURL)
      await ui(a, 'plan-check').click()
      await seen
      await expect(ui(a, 'plan-failed')).toBeVisible()
      await expect(a.locator('[data-artifact="aws-review.json"]')).toHaveCount(0)
      await expect(a.locator('[data-artifact="aws-review.zip"]')).toHaveCount(0)
    }
    await ui(a, 'plan-check').click()
    await expect(ui(a, 'plan-match')).toBeVisible()
    await expect(ui(a, 'plan-digest')).toHaveText(sha(bytes))
    log.aws = {
      review: sha(bytes),
      evidence: preview.evidence_sha256,
      check: preview.check.template_sha256,
      service: preview.service.template_sha256,
      account_contacted: false,
      release_authorized: false,
      service_image: {
        manifest: service.manifest,
        archive: service.archive,
        handler: service.material.handler,
        service_source: service.material.service_source,
        binary: service.executable,
        scan: receipt.delivery.service_image_state,
      },
      modified_inputs_rejected: 6,
    }
    log.checks.push(
      'compare two pinned, inert CDK templates to exact ticket evidence',
      'deny altered IAM, service digest, permission and evidence even with a fresh checksum',
      'same SHA and locked tests in the QA-only OCI archive',
      'separate service archive, source, handler, executable and digest',
      'unrelated service cannot inherit an archived CI scan',
      'cloud plan shows zero budget and no activation',
    )
    await stop()
    const [c, d] = await start()
    await stage(d, 'awaiting_release')
    await view(d, 'delivery')
    await ui(d, 'delivery-aws').click()
    await ui(d, 'plan-check').click()
    await expect(ui(d, 'plan-match')).toBeVisible()
    await expect(ui(d, 'plan-digest')).toHaveText(log.aws.review)
    await expect(c.locator('[data-ticket]')).toHaveCount(1)
    await ui(d, 'release').click()
    await expect(d.locator('.lr-decision-data')).toContainText(receipt.ticket.package)
    await ui(d, 'decide').click()
    await stage(c, 'live')
    await stage(d, 'live')
    const url = await ui(c, 'address').textContent()
    assert.match(url, /^http:\/\/127\.0\.0\.1:\d+\/pulse$/)
    const observed = await probe(url)
    assert.deepEqual(observed, { status: 200, body: '{"status":"ready"}', cache: 'no-store' })
    await view(c, 'checks')
    await observe(c, 'local-live')
    await ui(c, 'lang').click()
    await ui(c, 'theme').click()
    const animatedColors = await c.evaluate(() =>
      [...document.querySelectorAll('.lr .button')].some((el) =>
        getComputedStyle(el).transitionProperty.split(',').some((key) =>
          ['color', 'background-color', 'background', 'all'].includes(key.trim()),
        ),
      ),
    )
    assert.equal(animatedColors, false, 'A theme must switch text and button backgrounds together')
    await c.setViewportSize({ width: 390, height: 844 })
    await expect(c.locator('html')).toHaveAttribute('lang', 'es')
    await expect(c.locator('html')).toHaveAttribute('data-theme', 'light')
    await observe(c, 'local-mobile-es')
    await view(c, 'delivery')
    await ui(c, 'delivery-aws').click()
    await expect(ui(c, 'aws-blocked')).toContainText('bloqueada')
    await ui(c, 'target-service').click()
    await ui(c, 'plan-check').click()
    await expect(ui(c, 'plan-match')).toContainText('2/2 plantillas')
    await expect(ui(c, 'no-service-price')).toHaveText('Sin cotizar')
    await expect(ui(c, 'bound-image')).toHaveText('OCI · ' + service.manifest.slice(7, 17))
    await expect(ui(c, 'service-evidence')).toContainText('Identidad y salud del servicio')
    await expect(ui(c, 'service-digest')).toHaveText(service.manifest)
    await expect(ui(c, 'service-no-match')).toBeVisible()
    await expect(ui(c, 'last-event')).toContainText('7/7 etapas locales')
    await expect(ui(c, 'cloud-status')).toContainText('Sin conexión')
    await expect(ui(c, 'cloud-recovery')).toContainText('Sin release anterior')
    await expect(ui(c, 'cloud-status')).toContainText('Sin desplegar')
    await expect(c.locator('[data-artifact="aws-review.zip"]')).toBeVisible()
    await expect(ui(c, 'cd-status')).toContainText('HTTP 200 / 405 / 404')
    log.releaseContrast.mobile = await receiptContrast(c, 'release')
    await observe(c, 'local-plan-mobile-es')
    await ui(c, 'rollback').click()
    await stage(d, 'rolled_back')
    await assert.rejects(() => probe(url), { code: 'ECONNREFUSED' })
    await expect(ui(d, 'last-event')).toContainText('Verified rollback')
    await expect(d.locator('[data-stage-link=delivery]')).toContainText('Rolled back')
    await expect(c.locator('[data-artifact="aws-review.zip"]')).toHaveCount(0)
    await view(d, 'history')
    await observe(d, 'local-history')
    const finalData = await download(d, 'evidence.json')
    const final = JSON.parse(finalData.toString())
    assert.equal(final.ticket.launch.closed, true)
    assert.equal(final.ticket.package, log.package)
    assert.equal(final.ticket.validation_image.manifest, log.validation.manifest)
    assert.deepEqual(final.ticket.service_image, service)
    assert.equal(final.delivery.cloud_authorized, false)
    assert.equal(final.ticket.launch.checks.length, 3)
    assert.equal(final.events.filter((e) => e.action === 'spec_approved').length, 1)
    assert.equal(final.events.filter((e) => e.action === 'candidate_recorded').length, 1)
    assert.equal(final.events.filter((e) => e.action === 'local_release_approved').length, 1)
    log.evidence = sha(finalData)
    log.events = final.events.length
    log.http = final.ticket.launch.checks
    await ui(d, 'receipt-link').press('Enter')
    await expect(ui(d, 'trace-check')).toBeFocused()
    // Alter a single intercepted, synthetic read. Leave the journal intact.
    // A fresh hash of the wrong decision must also fail the snapshot check.
    const endpoint = await d.locator('[data-artifact="evidence.json"]').evaluate((a) => a.href)
    assert.ok(endpoint.startsWith(origin + '/'))
    const changed = structuredClone(final)
    changed.ticket.release.actor = 'creator'
    const swapped = Buffer.from(JSON.stringify(changed))
    for (const [data, digest] of [
      [finalData, sha(swapped)],
      [swapped, sha(swapped)],
    ]) {
      await d.route(
        endpoint,
        (r) =>
          r.fulfill({
            status: 200,
            headers: { 'Content-Type': 'application/json', 'X-Minka-SHA256': digest },
            body: data,
          }),
        { times: 1 },
      )
      const seen = d.waitForResponse(endpoint)
      await ui(d, 'trace-check').click()
      await seen
      await expect(ui(d, 'trace-failed')).toBeVisible()
      await expect(ui(d, 'trace-digest')).toHaveCount(0)
    }
    await ui(d, 'trace-check').focus()
    await d.keyboard.press('Enter')
    await expect(ui(d, 'trace-digest')).toHaveText(log.evidence)
    await observe(d, 'local-receipt')
    await stage(c, 'rolled_back')
    await ui(c, 'delivery-local').click()
    await ui(c, 'trace-check').click()
    await expect(ui(c, 'trace-digest')).toHaveText(log.evidence)
    await expect(c.locator('.lr-check-trace')).toContainText('Recibo local verificado')
    await observe(c, 'local-receipt-mobile-es')
    log.receiptContrast = { dark: await receiptContrast(d), light: await receiptContrast(c) }
    for (const width of [320, 390, 440]) {
      await c.setViewportSize({ width, height: 844 })
      for (const locale of ['es', 'en']) {
        await expect(c.locator('html')).toHaveAttribute('lang', locale)
        const toolbar = await c.locator('.lr-tabs button').evaluateAll((items) => {
          const rows = new Map()
          for (const button of items) {
            const box = button.getBoundingClientRect()
            if (
              box.left < 0 ||
              box.right > innerWidth ||
              box.height < 44 ||
              box.width < 44 ||
              button.scrollWidth > button.clientWidth + 1
            )
              return []
            const y = Math.round(box.top)
            rows.set(y, (rows.get(y) || 0) + 1)
          }
          return Array.from(rows.values())
        })
        assert.deepEqual(toolbar, [3, 3], 'All ticket actions accessible at ' + width + ' in ' + locale)
        await ui(c, 'lang').click()
      }
    }
    await c.setViewportSize({ width: 390, height: 844 })
    await view(d, 'history')
    log.checks.push(
      'restart at release gate',
      'real loopback health',
      'keyboard navigation from last event to a disconnected AWS service plan',
      'desktop and mobile contrast on release controls and local stages',
      'exported AWS evidence checked against the actual SERVICE bytes and controller',
      'idempotent apply denial, wrong OCI type and truncated handoff rejected',
      'mobile Spanish and light theme',
      'manual rollback and independent ECONNREFUSED',
      'wrong checksum and changed reviewer rejected, original event log matches both roles',
      'balanced 44px controls at 320, 390 and 440 CSS pixels in ES and EN, receipt contrast in both themes',
    )
    await d.locator('[data-event="changes_requested"]').click()
    await expect(ui(d, 'latest')).toBeVisible()
    await ui(d, 'latest').click()
    await stage(d, 'rolled_back')
    await ui(c, 'sources').click()
    await observe(c, 'local-source-mobile')
    await ui(c, 'source-revoke').click()
    await ui(c, 'source-accept').click()
    await expect(ui(c, 'source-connect')).toBeVisible()
    await expect(ui(c, 'source-note')).toHaveClass(/lr-warning/)
    await expect(ui(c, 'source-import')).toHaveCount(0)
    await ui(d, 'sources').click()
    await expect(d.locator('[data-provider="github"]')).toContainText('Reader revoked')
    await expect(ui(d, 'source-connect')).toHaveCount(0)
    for (const provider of ['jira', 'linear']) {
      await c.locator('[data-provider="' + provider + '"]').click()
      await ui(c, 'source-connect').click()
      await ui(c, 'source-import').click()
      await ui(c, 'confirm').click()
      await stage(c, 'awaiting_review')
      if (provider === 'jira') {
        await expect(ui(d, 'queued')).toContainText('LAB-2')
        await expect(ui(d, 'approve')).toHaveCount(0)
        await ui(d, 'queued-open').press('Enter')
        await expect(d.locator('[data-design=technical]')).toBeFocused()
        await stage(d, 'awaiting_review')
        await ui(d, 'approve').click()
        await expect(ui(d, 'decide')).toBeEnabled()
      }
      await ui(c, 'ticket-source').click()
      await c.locator('.lr-experiments summary').click()
      if (provider === 'jira') {
        await ui(c, 'source-change').click()
      } else {
        await ui(c, 'source-expire').click()
      }
      await ui(c, 'source-accept').click()
      await stage(c, 'canceled')
      if (provider === 'jira') {
        await expect(ui(d, 'decide')).toBeDisabled()
        await expect(d.locator('dialog[open] [role="alert"]')).toBeVisible()
        await d.keyboard.press('Escape')
        await expect(ui(d, 'decide')).toHaveCount(0)
        log.checks.push('changed source disables open review via SSE')
      }
    }
    await ui(d, 'board').click()
    await expect(d.locator('[data-card]')).toHaveCount(3)
    await observe(d, 'local-board')
    await ui(d, 'board-search').fill('OPS-22')
    await expect(d.locator('[data-card]')).toHaveCount(1)
    await d.locator('[data-card="LAB-2"]').click()
    await stage(d, 'canceled')
    await expect(ui(d, 'approve')).toHaveCount(0)
    log.checks.push(
      'revoked source propagated across sessions',
      'Jira change and Linear expiry fence pending decisions',
      'board filters by original external ID',
    )
    await ui(c, 'runtime').click()
    await ui(c, 'logout').click()
    await expect(c.getByRole('alert')).toBeVisible()
    assert.equal(await c.evaluate(() => fetch('/api/v1/local/session').then((r) => r.status)), 401)
    assert.equal(await d.evaluate(() => fetch('/api/v1/local/session').then((r) => r.status)), 200)
    assert.deepEqual(issues, [])
    log.checks.push(
      'immutable earlier version',
      'revocation scoped to one session',
      'no CSP errors or remote requests',
    )
    if (process.env.MINKA_VERIFY_TOUR === '1')
      log.accessibility = verifiedScans([
        'local-create',
        'local-sources',
        'local-source-mobile',
        'local-board',
        'local-review',
        'local-design',
        'local-decision',
        'local-code',
        'local-checks',
        'local-delivery',
        'local-plan',
        'local-service-plan',
        'local-plan-mobile-es',
        'local-live',
        'local-mobile-es',
        'local-history',
        'local-receipt',
        'local-receipt-mobile-es',
      ])
    // Optional private reproducibility sample. Restrict to the scripted synthetic
    // ticket and only keep the pre-release snapshot after the whole run passed.
    if (process.env.MINKA_REVIEW_EXAMPLE === '1') {
      assert.equal(log.principal, 'synthetic')
      assert.equal(decision.synthetic, true)
      assert.equal(denied.synthetic, true)
      assert.equal(decision.aws_requests, 0)
      assert.equal(decision.plan.review_sha256, sha(bytes))
      assert.equal(decision.plan.service_archive_sha256, sha(serviceBytes))
      const example = join(out, 'offline')
      await mkdir(example, { mode: 0o700 })
      for (const [file, content] of [
        ['Minka-aws-review.zip', handoff],
        ['cd-receipt.json', cdBytes],
        ['Minka-service.oci.tar', serviceBytes],
        ['plan.json', JSON.stringify(decision, null, 2) + '\n'],
        ['denied.json', JSON.stringify(denied, null, 2) + '\n'],
      ]) await writeFile(join(example, file), content, { flag: 'wx', mode: 0o600 })
    }
    await writeFile(join(out, 'local-receipt.json'), JSON.stringify(log, null, 2) + '\n', { mode: 0o600 })
    console.log(
      'Local journey',
      JSON.stringify({ ...log, accessibility: log.accessibility?.observations.length }),
    )
    return log
  } finally {
    try {
      await stop()
    } finally {
      await rm(root, { recursive: true, force: true })
    }
  }
}
if (process.argv[1] && resolve(process.argv[1]) === new URL(import.meta.url).pathname)
  await localJourney(
    resolve(process.env.MINKA_BINARY || '../bin/minka'),
    resolve(process.env.MINKA_UI_EVIDENCE || 'test-results'),
  )
