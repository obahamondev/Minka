// Rebuild one optional, offline reading copy from the two original reports
// in the GitHub browser artifact. This is *not* another run or a CLI receipt.
import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { lstat, readFile, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'

export const hash = (value) => createHash('sha256').update(value).digest('hex')
const selected = ['overview', 'impact', 'independent', 'inbox', 'recorded', 'diff', 'metrics']
async function file(out, name, limit) {
  const path = join(out, name)
  const stat = await lstat(path)
  assert.ok(stat.isFile() && stat.size > 0 && stat.size <= limit, 'Invalid ' + name)
  return readFile(path)
}
export async function readingCopy(out, report) {
  const viewer = (await file(out, 'PILOT-42.html', 800000)).toString('utf8')
  const pilot = JSON.parse(await file(out, 'pilot-browser.json', 64000))
  const { revision, actions, recovery, denied, revoked } = report
  const hosted = actions !== null
  const run =
    hosted &&
    /^https:\/\/github\.com\/obahamondev\/Minka\/actions\/runs\/([1-9]\d{0,17})\/attempts\/([1-9]\d{0,7})$/.exec(
      actions,
    )
  assert.ok(!hosted || run)
  if (revision !== null || hosted) assert.match(revision, /^[a-f0-9]{40}$/)
  assert.equal(pilot.viewer_commit, revision)
  assert.equal(pilot.run, run ? run[1] : null)
  assert.equal(pilot.attempt, run ? run[2] : null)
  assert.equal(pilot.candidate, '719783c0b4fab3e9a6ee652e5aeddeba8118e1f4')
  assert.equal(pilot.report_sha256, '7bf33eee97e427a926eaa7fa6d8df06821be72d337d04a8866724337d04b8a49')
  assert.equal(pilot.viewer_sha256, hash(viewer))
  assert.equal(pilot.altered_copy, 'rejected')
  assert.equal(pilot.qa, 3)
  assert.equal(pilot.offline, true)
  for (const n of [
    pilot.requests_external,
    pilot.browser_errors,
    pilot.provider_calls,
    pilot.deployments,
    report.provider_turns,
    report.deployments,
  ])
    assert.equal(n, 0)
  assert.equal(report.browser, 'Chromium')
  assert.equal(recovery.posts, 1)
  assert.equal(report.creatorDecision, 403)
  assert.ok(Number.isSafeInteger(recovery.requested) && recovery.requested > 0)
  assert.ok(Number.isSafeInteger(recovery.decided) && recovery.decided > recovery.requested)
  const statuses = [denied.snapshot, denied.events, denied.metrics, revoked]
  assert.ok(statuses.every((status) => status === 404 || status === 403))
  assert.ok(Array.isArray(report.checks) && report.checks.length > 0)
  const cards = JSON.parse(await readFile(new URL('./guide.json', import.meta.url), 'utf8'))
  const slides = []
  for (const slug of selected) {
    const name = 'minka-' + slug + '.png'
    const bytes = await file(out, name, 4_000_000)
    assert.equal(bytes.subarray(0, 8).toString('hex'), '89504e470d0a1a0a')
    if (hosted) {
      const matches = report.screens.filter((s) => s.file === name)
      assert.equal(matches.length, 1)
      assert.equal(matches[0].sha256, hash(bytes))
      assert.equal(matches[0].width, bytes.readUInt32BE(16))
      assert.equal(matches[0].height, bytes.readUInt32BE(20))
    }
    const [, en, es, title, heading, body, summary] = cards.find((c) => c[0] === slug)
    slides.push({ slug, en: [en, title, body], es: [es, heading, summary], image: bytes.toString('base64') })
  }
  // Only include known fields and controlled copy. Never inject raw test logs,
  // URLs, identifiers, filenames from disk, user messages or private headers.
  const pack = JSON.stringify({
    revision,
    run: run ? [run[1], run[2]] : null,
    checks: report.checks.length,
    posts: recovery.posts,
    creatorDecision: report.creatorDecision,
    events: [recovery.requested, recovery.decided],
    statuses,
    slides,
  })
    .replaceAll('<', '\\u003c')
    .replaceAll('&', '\\u0026')
  assert.ok(Buffer.byteLength(pack) < 8_000_000)
  const marker = '<div id="pilot" data-revision="' + (revision || '') + '">'
  assert.equal(viewer.split(marker).length, 2)
  // Plain text, inert and under the original script/style CSP. No replacement
  // of executable bytes or of the public pilot projection.
  const data = '<template id="minka-record" data-sha256="' + hash(pack) + '">' + pack + '</template>'
  const html = viewer.replace(marker, () => data + marker)
  assert.equal(html.replace(data, ''), viewer)
  return html
}

async function publish(out, destination) {
  assert.ok(
    out && destination && destination.endsWith('.html'),
    'node scripts/guide/review.mjs <verified CI artifact directory> <new.html>',
  )
  const report = JSON.parse(await file(out, 'evidence.json', 256000))
  assert.ok(report.actions && report.review?.schema === 'minka.review.v1')
  const html = await readingCopy(out, report)
  assert.equal(hash(html), report.review.sha256)
  assert.equal(Buffer.byteLength(html), report.review.bytes)
  assert.equal(report.review.requests_external, 0)
  assert.equal(report.review.browser_errors, 0)
  await writeFile(destination, html, { flag: 'wx', mode: 0o600 })
  console.log(JSON.stringify({ revision: report.revision, actions: report.actions, sha256: hash(html) }))
}
if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href)
  await publish(process.argv[2], process.argv[3])
