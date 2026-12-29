import { cp, mkdir, readdir, readFile, rename, rm, writeFile } from 'node:fs/promises';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { resolve, join } from 'node:path';
const src=resolve('.output/public'), dst=resolve('bundle');
await mkdir(dst,{recursive:true});
for (const name of await readdir(dst)) if(name!=='BUILD.md') await rm(join(dst,name),{recursive:true,force:true});
await cp(join(src,'index.html'),join(dst,'index.html'));
await cp(join(src,'_minka'),join(dst,'_minka'),{recursive:true});
for (const name of await readdir(join(dst,'_minka'))) {
  if (name.endsWith('.css') && /url\(\s*['"]?data:font\//i.test(await readFile(join(dst,'_minka',name),'utf8'))) {
    throw new Error('Inline fonts violate the appliance CSP');
  }
}
// Include the exact licenses of bundled runtime modules and font assets.
// Vite inventories JavaScript modules, while the two fonts arrive through CSS.
const noticesPath=join(dst,'_minka','notices.json');
const notices=JSON.parse(await readFile(noticesPath,'utf8'));
const lock=JSON.parse(await readFile('package-lock.json','utf8'));
for(const font of ['@fontsource-variable/manrope','@fontsource-variable/jetbrains-mono']) {
  const location=join('node_modules',font);
  const {name,version,license}=JSON.parse(await readFile(join(location,'package.json'),'utf8'));
  if(name!==font || version!==lock.packages['node_modules/'+font]?.version || license!=='OFL-1.1') throw new Error('Unreviewed font asset');
  if(!notices.some(n=>n.name===name)) notices.push({name,version,identifier:license,text:(await readFile(join(location,'LICENSE'),'utf8')).trim()});
}
for(const name of ['nuxt','@vue/runtime-dom','three','lucide-vue-next']) {
  if(!notices.some(n=>n.name===name)) throw new Error('Missing bundled module notice for '+name);
}
if(notices.some(n=>!n.name || !n.version || !n.identifier || !n.text)) throw new Error('Incomplete third-party attribution');
await writeFile(noticesPath,JSON.stringify(notices,null,2)+'\n');
// Nuxt creates a random build ID and two timestamps. Replace only these
// three fields in a clean checkout, before computing the CSP. Source exports
// and development files without a verified revision keep Nuxt's defaults.
function sourceRevision() {
  const git = (...args) => execFileSync('git', args, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }).trim()
  try {
    if (!git('status', '--porcelain', '--untracked-files=normal', '--', ':/')) {
      const [id, seconds] = git('show', '-s', '--format=%H %ct', 'HEAD').split(' ')
      if (/^[a-f0-9]{40}$/.test(id) && /^[1-9]\d{0,11}$/.test(seconds)) {
        return { id, timestamp: Number(seconds) * 1000 }
      }
    }
  } catch { return null }
  return null
}
async function stampBuild(html) {
  const source = sourceRevision()
  if (process.env.GITHUB_ACTIONS === 'true' && (!source || source.id !== process.env.GITHUB_SHA))
    throw new Error('Nuxt bundle needs the clean workflow revision')
  if (!source) return html
  const builds = join(dst,'_minka','builds')
  const latest = JSON.parse(await readFile(join(builds, 'latest.json'), 'utf8'))
  if (!/^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(latest.id))
    throw new Error('Unexpected Nuxt build identity')
  const metaPath = join(builds,'meta',latest.id + '.json')
  const meta = JSON.parse(await readFile(metaPath,'utf8'))
  const clock = /id="__NUXT_DATA__">\[\{"prerenderedAt":1,"serverRendered":2\},\d+,false\]<\/script>/g
  if (meta.id !== latest.id || latest.timestamp !== meta.timestamp ||
      html.split(latest.id).length !== 2 || html.match(clock)?.length !== 1)
    throw new Error('Nuxt build manifest shape changed')
  const next = html.replace(latest.id, source.id).replace(clock, (payload) =>
    payload.replace(/,\d+,false/, ',' + source.timestamp + ',false'))
  await writeFile(join(builds,'latest.json'),JSON.stringify({...latest,...source}))
  await writeFile(metaPath,JSON.stringify({...meta,...source}))
  await rename(metaPath,join(builds,'meta',source.id + '.json'))
  await writeFile(join(dst,'index.html'),next)
  return next
}
const html=await stampBuild(await readFile(join(dst,'index.html'),'utf8'));
const scriptHashes=[...html.matchAll(/<script\b([^>]*)>([\s\S]*?)<\/script>/gi)].filter(m=>!/(?:^|\s)src\s*=/.test(m[1])&&m[2]).map(m=>`'sha256-${createHash('sha256').update(m[2]).digest('base64')}'`);
const styleHashes=[...html.matchAll(/<style\b[^>]*>([\s\S]*?)<\/style>/gi)].filter(m=>m[1]).map(m=>`'sha256-${createHash('sha256').update(m[1]).digest('base64')}'`);
const manifest={version:1,scriptHashes:[...new Set(scriptHashes)],styleHashes:[...new Set(styleHashes)]};
await writeFile(join(dst,'csp.json'),JSON.stringify(manifest,null,2)+'\n');
console.log('Bundled reviewed Nuxt assets and CSP manifest');
