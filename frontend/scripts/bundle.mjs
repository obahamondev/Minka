import { cp, mkdir, readdir, readFile, rm, writeFile } from 'node:fs/promises';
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
const html=await readFile(join(dst,'index.html'),'utf8');
const scriptHashes=[...html.matchAll(/<script\b([^>]*)>([\s\S]*?)<\/script>/gi)].filter(m=>!/(?:^|\s)src\s*=/.test(m[1])&&m[2]).map(m=>`'sha256-${createHash('sha256').update(m[2]).digest('base64')}'`);
const styleHashes=[...html.matchAll(/<style\b[^>]*>([\s\S]*?)<\/style>/gi)].filter(m=>m[1]).map(m=>`'sha256-${createHash('sha256').update(m[1]).digest('base64')}'`);
const manifest={version:1,scriptHashes:[...new Set(scriptHashes)],styleHashes:[...new Set(styleHashes)]};
await writeFile(join(dst,'csp.json'),JSON.stringify(manifest,null,2)+'\n');
console.log('Bundled reviewed Nuxt assets and CSP manifest');
