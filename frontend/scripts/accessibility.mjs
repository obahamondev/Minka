// Test harness only. The private console and offline viewer never ship this
// dependency or turn off CSP. Audit rendered DOM in the isolated Chrome job.
import { readFile } from 'node:fs/promises'
import assert from 'node:assert/strict'

const rules = ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa']
const reports = []
let inspector

// The generic audit leaves color-mix() backgrounds for review. Check the
// actual solid-color layers on the receipt and navigation in each theme.
// Report aggregate ratios only. Never serialize text or selectors.
export async function receiptContrast(page, area = 'receipt') {
  const stats = await page.evaluate((target) => {
    const canvas = document.createElement('canvas')
    canvas.width = canvas.height = 1
    const ctx = canvas.getContext('2d', { willReadFrequently: true })
    const luminance = () => {
      const [r, g, b, a] = ctx.getImageData(0, 0, 1, 1).data
      if (a !== 255) throw Error('unknown background')
      const linear = (v) => (v <= 10 ? v / 3294.6 : ((v / 255 + 0.055) / 1.055) ** 2.4)
      return 0.2126 * linear(r) + 0.7152 * linear(g) + 0.0722 * linear(b)
    }
    const pick = target === 'release'
      ? '.lr-cloud-recovery :is(b,p,span), .lr-cloud-status :is(b,small,p), .lr-cloud-review :is(strong,b,p,button,a,summary), .lr-cloud-map :is(small,span), .lr-quote :is(b,small), .lr-hold li, .lr-activity-strip :is(b,button,[aria-live]), .lr-stages b'
      : '.lr-tabs button, .lr-check-trace :is(p,code,b,button)'
    const elements = [...document.querySelectorAll(pick)].filter((el) => el.getClientRects().length > 0)
    const ratios = Array.from(elements, (el) => {
      const stack = []
      for (let ancestor = el; ancestor; ancestor = ancestor.parentElement) {
        const style = getComputedStyle(ancestor)
        if (style.backgroundImage !== 'none' || style.opacity !== '1') throw Error('manual contrast check required')
        stack.unshift(style.backgroundColor)
      }
      ctx.clearRect(0, 0, 1, 1)
      function paint(color) {
        ctx.fillStyle = color
        ctx.fillRect(0, 0, 1, 1)
      }
      stack.forEach(paint)
      const bg = luminance()
      paint(getComputedStyle(el).color)
      const fg = luminance()
      return (Math.max(fg, bg) + 0.05) / (Math.min(fg, bg) + 0.05)
    })
    return { samples: ratios.length, minimum: Math.floor(Math.min(...ratios) * 100) / 100 }
  }, area)
  assert.ok(stats.samples >= (area === 'release' ? 36 : 11) && stats.minimum >= 4.5,
    area + ' text contrast below WCAG AA or missing samples ' + JSON.stringify(stats))
  return stats
}

export async function auditPage(page, name) {
  if (process.env.MINKA_VERIFY_TOUR !== '1') return
  inspector ??= await readFile(new URL('../quality/node_modules/axe-core/axe.min.js', import.meta.url), 'utf8')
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
