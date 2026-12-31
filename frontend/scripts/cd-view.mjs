// Render the actual inspector in memory with exports from the operator.
// This checks behavior without a browser engine. Layout remains a browser test.
import { strict as assert } from 'node:assert'
import { createHash } from 'node:crypto'
import { createRequire } from 'node:module'
import { readFile, writeFile } from 'node:fs/promises'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { build } from 'esbuild'
import { compileScript, parse } from 'vue/compiler-sfc'
import { createRenderer, h, nextTick } from 'vue'

const require = createRequire(import.meta.url)
const hash = bytes => 'sha256:' + createHash('sha256').update(bytes).digest('hex')
const host = (tag, text = '') => ({ tag, text, props: {}, children: [] })
const renderer = createRenderer({
  createElement: (tag) => host(tag),
  createText: text => host('#text', text),
  createComment: () => host('#comment'),
  patchProp: (node, name, _, value) => { node.props[name] = value },
  setElementText: (node, text) => { node.text = text; node.children = [] },
  setText: (node, text) => { node.text = text },
  parentNode: node => node.parent,
  nextSibling(node) {
    const list = node.parent.children
    return list[list.indexOf(node) + 1] || null
  },
  insert(node, parent, anchor) {
    const list = parent.children
    parent.children.splice(anchor ? list.indexOf(anchor) : list.length, 0, node)
    node.parent = parent
  },
  remove(node) {
    const list = node.parent.children
    list.splice(list.indexOf(node), 1)
  },
})
const flatten = el => [el, ...el.children.flatMap(flatten)]
const content = el => flatten(el).map(v => v.text).join('').replace(/\s+/g, ' ')

export async function checkCDView(tmp, entry, responses) {
  const file = fileURLToPath(new URL('../app/components/LocalCloudReview.vue', import.meta.url))
  const sfc = parse(await readFile(file, 'utf8'), {filename: file})
  assert.deepEqual(sfc.errors, [])
  const {content: code} = compileScript(sfc.descriptor, {id: 'cd-inspector', inlineTemplate: true})
  const compiled = await build({
    stdin: {contents: code, loader: 'ts', resolveDir: dirname(file)},
    bundle: true, write: false, format: 'cjs', platform: 'node',
    plugins: [{ name: 'local-vue', setup(b) {
      b.onResolve({filter:/^(vue|lucide-vue-next)$/}, a => ({path:require.resolve(a.path),external:true}))
    }}],
  })
  const path = join(tmp, 'inspector.cjs')
  await writeFile(path, compiled.outputFiles[0].contents, {flag:'wx',mode:0o600})
  const component = require(path).default
  const t = entry.ticket
  const download = name => '/artifacts/' + t.id + '/' + t.version + '/' + entry.subject + '/' + name
  const original = globalThis.fetch
  let fault
  try {
    globalThis.fetch = async (url, options) => {
      const name = url.split('/').at(-1)
      assert.ok(responses.has(name) && download(name) === url)
      assert.equal(options.mode, 'same-origin')
      let bytes = responses.get(name)
      if (name === 'cd-receipt.json' && fault) {
        const r = JSON.parse(bytes)
        fault(r)
        bytes = Buffer.from(JSON.stringify(r))
      }
      return new Response(bytes, {headers:{'content-type':'application/json','x-minka-sha256':hash(bytes)}})
    }
    for (const lang of ['en','es']) {
      const root = host('root')
      const ui = k => flatten(root).find(n => n.props['data-ui'] === k)
      const confirm = async () => { await ui('plan-check').props.onClick(); await nextTick() }
      const app = renderer.createApp({render:()=>h(component,{entry,lang,download,p:entry.delivery,initialService:true})})
      app.mount(root)
      try {
        fault = undefined
        assert.ok(ui('aws-blocked') && !ui('cd-status'))
        await confirm()
        assert.ok(ui('plan-match'), 'Inspector rejected the local receipt')
        assert.match(content(ui('cd-status')), /QA 3\/3 · HTTP 200 \/ 405 \/ 404/)
        assert.ok(content(ui('cd-status')).includes(lang==='en'?'Local rollback verified':'Reversión local verificada'))
        assert.ok(content(ui('cd-verify')).includes(hash(responses.get('cd-receipt.json'))))
        for (fault of [r => { r.qa_sha256 = r.build_sha256 }, r => { r.deployed = true }, r => { r.plan.service_digest = r.plan.acceptance_only_digest },
          r => { r.local_rollback_verified = false }, r => { r.plan.event = r.plan.evidence_sha256 }]) {
          await confirm()
          assert.ok(ui('plan-failed') && !ui('cd-status') && !ui('cd-verify') && ui('aws-blocked'))
        }
        fault = undefined
        await confirm()
        assert.ok(ui('plan-match') && ui('cd-status') && ui('aws-blocked'))
      } finally { app.unmount() }
    }
  } finally { globalThis.fetch = original }
  console.log('Vue inspector: EN/ES, pinned receipt, 5 rejected substitutions per locale, recovery. In-memory renderer.')
}
