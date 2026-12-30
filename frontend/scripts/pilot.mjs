// One offline file. Build the exact Vue component that the console loads.
// Nothing uses a CDN, contacts a model, installs a service worker or calls an API.
import { readFile, writeFile, mkdir } from 'node:fs/promises'
import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { resolve } from 'node:path'
import assert from 'node:assert/strict'
import { build } from 'vite'
import vue from '@vitejs/plugin-vue'

const sha = (input, format = 'hex') => createHash('sha256').update(input).digest(format)
const quote = (input) => input.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;')
const history = await readFile('../internal/portable/history/pilot-42.json', 'utf8')
const pin = /historyDigest\s*=\s*['"]sha256:([0-9a-f]{64})['"]/.exec(
  await readFile('pilot/integrity.ts', 'utf8'),
)
assert.equal(sha(history), pin?.[1])
const receipt = JSON.parse(history)
assert.equal(receipt.Candidate, 'sha256:' + sha(await readFile('pilot/main.go.txt')))
const testFile = 'pilots/PILOT-42/main_test.go'
const testSHA = sha(await readFile('../' + testFile))
assert.equal(testSHA, '36668047fc41166469242b3e1f3eddb12607378605ff2391e86f753d9d44f090')
assert.ok((await readFile('pilot/integrity.ts', 'utf8')).includes("testDigest = 'sha256:" + testSHA + "'"))
assert.ok(
  (await readFile('../.github/workflows/pilot-portable.yml', 'utf8'))
    .split('\n')
    .some((line) => line.trim() === testSHA + '  ' + testFile),
)
assert.equal(receipt.ExecutionAuthorized, false)
assert.equal(receipt.JournalVerified, false)
assert.equal(receipt.CostUSD, null)
assert.equal(receipt.Status, 'portable_checks_passed')
assert.equal(receipt.URL, 'https://github.com/obahamondev/Minka/actions/runs/52530045557/attempts/1')
const result = await build({
  configFile: false,
  logLevel: 'warn',
  publicDir: false,
  plugins: [vue()],
  define: {
    'process.env.NODE_ENV': JSON.stringify('production'),
    __VUE_OPTIONS_API__: 'false',
    __VUE_PROD_DEVTOOLS__: 'false',
    __VUE_PROD_HYDRATION_MISMATCH_DETAILS__: 'false',
  },
  build: {
    write: false,
    target: 'es2022',
    license: { fileName: 'licenses.json' },
    sourcemap: false,
    lib: { name: 'MinkaPilot', entry: resolve('pilot/main.ts'), formats: ['iife'] },
  },
})
const files = [result].flat().flatMap((r) => r.output)
const js = files.filter((f) => f.type === 'chunk')
assert.equal(js.length, 1)
const script = js[0].code
const css = files.filter((f) => f.fileName.endsWith('.css')).map((f) => f.source)
assert.equal(css.length, 1)
const licenses = JSON.parse(files.find((f) => f.fileName === 'licenses.json').source)
for (const component of ['@vue/runtime-dom', 'lucide-vue-next'])
  assert.ok(licenses.some((l) => l.name === component))
const fonts = []
for (const [font, family] of [
  ['manrope', 'Manrope Variable'],
  ['jetbrains-mono', 'JetBrains Mono Variable'],
]) {
  const dir = 'node_modules/@fontsource-variable/' + font
  const meta = JSON.parse(await readFile(dir + '/package.json', 'utf8'))
  assert.equal(meta.license, 'OFL-1.1')
  const body = await readFile(dir + '/files/' + font + '-latin-wght-normal.woff2')
  assert.equal(body.toString('ascii', 0, 4), 'wOF2')
  fonts.push(
    `@font-face{font-family:"${family}";font-style:normal;font-weight:200 800;font-display:swap;src:url(data:font/woff2;base64,${body.toString('base64')}) format('woff2')}`,
  )
  licenses.push({
    name: meta.name,
    version: meta.version,
    identifier: meta.license,
    text: (await readFile(dir + '/LICENSE', 'utf8')).trim(),
  })
}
const notices = licenses
  .map((l) => {
    assert.ok(l.name && l.version && l.identifier && l.text)
    return [l.name + ' ' + l.version + ' · ' + l.identifier, l.text].join('\n')
  })
  .join('\n\n')
const style =
  fonts.join('') +
  'body{margin:0;background:#0a101b}#notices-failed{color:white;font:18px/1.5 system-ui;padding:5%}#notices{color:#c5d2e6;background:#0a101b;font:12px/1.5 system-ui;padding:12px 4%}#notices pre{white-space:pre-wrap;overflow-wrap:anywhere}#notices summary{cursor:pointer}' +
  css[0] +
  (await readFile('pilot/fallback.css', 'utf8'))
assert.doesNotMatch(script, /<\/script/i)
assert.doesNotMatch(style, /<\/style/i)
const hash = (data) => "'sha256-" + sha(data, 'base64') + "'"
const csp =
  "default-src 'none'; base-uri 'none'; form-action 'none'; connect-src 'none'; img-src data:; font-src data:; style-src " +
  hash(style) +
  '; script-src ' +
  hash(script)
let revision = ''
try {
  const git = (...args) =>
    execFileSync('git', args, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }).trim()
  if (!git('status', '--porcelain', '--untracked-files=normal', '--', ':/'))
    revision = git('rev-parse', 'HEAD')
} catch {
  /* Source archives omit the revision. */
}
assert.ok(revision === '' || /^[0-9a-f]{40}$/.test(revision))
if (process.env.GITHUB_ACTIONS === 'true') assert.equal(revision, process.env.GITHUB_SHA)
// A readable, inert version travels with the same verified file. It does not
// depend on a downloaded script, the network, or an authenticated account.
const plain = `<main class="pj" data-offline-fallback><div class="pj-wrap pj-nojs">
<div class="pj-kicker">Minka · PILOT-42 · ${quote(receipt.Revision)} · macOS</div>
<h1>One local service, two recorded model turns</h1>
<p>A synthetic request ran with a real model. Read only. No account or network required.</p>
<h2>1 · Need</h2><p>${quote(receipt.Requirement)}. Listen only on loopback.</p>
<h2>2 · Reviewed design</h2><p>${quote(receipt.Design.Summary)} A human decision was recorded against this exact manifest. This copy grants no permissions.</p>
<code>${quote(receipt.Manifest)}</code>
<h2>3 · Implementation</h2><p>${receipt.Spec.Tokens} SPEC tokens + ${receipt.Development.Tokens} development tokens. Price unmeasured. Candidate commit</p>
<code>${quote(receipt.SHA)}</code>
<h2>4 · Independent build and QA</h2><p>GitHub Actions ${receipt.Run}, attempt ${receipt.Attempt}. Build ${receipt.BuildJob} and QA ${receipt.QAJob}. ${receipt.Passed}/${receipt.Criteria.length} passed.</p>
<ol>${receipt.Criteria.map((c) => `<li>${quote(c.Check)} · ${quote(c.Input)} → ${quote(c.Expected)}</li>`).join('')}</ol>
<h2>5 · Release remains closed</h2><p>A target and a separate release decision are required. No deployment was performed. Receipt proof</p>
<code>${quote(receipt.Proof)}</code>
${revision ? `<p>Viewer commit</p><code>${revision}</code>` : ''}
<section lang="es"><h2>Resumen en español</h2><p>Un ticket sintético recorrió dos sesiones reales. Se registró la decisión humana sobre el diseño y se verificaron el build y las tres pruebas sobre el mismo commit. No hay un precio medido ni autorización de despliegue.</p></section>
</div></main>`
const html = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${csp}"><meta name="referrer" content="no-referrer"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Minka · PILOT-42 · Execution review</title><style>${style}</style></head><body><div id="pilot" data-revision="${revision}"><noscript>${plain}</noscript></div><details id="notices"><summary>Open source licenses · Licencias</summary><pre>${quote(notices)}</pre></details><script>${script}</script></body></html>`
assert.ok(Buffer.byteLength(html) < 800_000)
await mkdir('bundle', { recursive: true })
await writeFile('bundle/pilot-42.html', html)
// Both files enter the same Go embed. The index detects stale/partial builds,
// including a previous HTML export left next to a newer public projection.
await writeFile(
  'bundle/pilot-42.index.json',
  JSON.stringify({
    schema: 'minka.viewer.v1',
    viewer_commit: revision,
    sha256: 'sha256:' + sha(html),
    history_sha256: 'sha256:' + sha(history),
  }) + '\n',
)
console.log('Offline PILOT-42 review', revision || 'source preview', sha(html))
