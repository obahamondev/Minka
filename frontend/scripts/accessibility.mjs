// Test harness only. The private console and offline viewer never ship this
// dependency or turn off CSP. Audit rendered DOM in the isolated Chrome job.
import { readFile } from 'node:fs/promises'
import assert from 'node:assert/strict'

const rules = ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa']
const reports = []
let inspector

export async function auditPage(page, name) {
  if (process.env.MINKA_VERIFY_TOUR !== '1') return
  inspector ??= await readFile(
    new URL('../quality/node_modules/axe-core/axe.min.js', import.meta.url),
    'utf8',
  )
  await page.evaluate(() => document.fonts.ready)
  if (!(await page.evaluate(() => typeof window.axe !== 'undefined'))) await page.evaluate(inspector)
  const result = await page.evaluate(async (tags) => {
    const report = await window.axe.run(document, {
      runOnly: { type: 'tag', values: tags },
      resultTypes: ['violations', 'incomplete'],
      iframes: false,
    })
    // Never export page contents, user inputs, DOM fragments, URLs, log
    // bodies, generated IDs or selector attributes from a running console.
    return {
      version: report.testEngine.version,
      passes: report.passes.length,
      manual: report.incomplete.map((v) => v.id).sort(),
      failures: report.violations.map((v) => ({
        rule: v.id,
        count: v.nodes.length,
        checks: [...new Set(v.nodes.flatMap((n) => [...n.any, ...n.all, ...n.none].map((c) => c.id)))],
        kinds: [...new Set(v.nodes.map((n) => n.html.match(/^<([a-z0-9-]+)/i)?.[1] ?? 'element'))],
      })),
    }
  }, rules)
  assert.equal(result.version, '4.14.1')
  assert.ok(result.passes > 0)
  assert.ok(!reports.some((r) => r.name === name))
  reports.push({ name, ...result })
  console.log('Accessibility check', JSON.stringify({ name, ...result }))
}

export function verifiedScans(names) {
  const selected = reports.filter((r) => names.includes(r.name))
  assert.equal(new Set(names).size, names.length)
  assert.equal(selected.length, names.length, 'Missing accessibility observation')
  assert.equal(
    selected.reduce((n, r) => n + r.failures.length, 0),
    0,
    'Accessibility rules failed. Review the per-screen results.',
  )
  return { engine: 'axe-core', rules, observations: selected }
}
