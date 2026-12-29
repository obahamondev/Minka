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
const html=await readFile(join(dst,'index.html'),'utf8');
const scriptHashes=[...html.matchAll(/<script\b([^>]*)>([\s\S]*?)<\/script>/gi)].filter(m=>!/(?:^|\s)src\s*=/.test(m[1])&&m[2]).map(m=>`'sha256-${createHash('sha256').update(m[2]).digest('base64')}'`);
const styleHashes=[...html.matchAll(/<style\b[^>]*>([\s\S]*?)<\/style>/gi)].filter(m=>m[1]).map(m=>`'sha256-${createHash('sha256').update(m[1]).digest('base64')}'`);
const manifest={version:1,scriptHashes:[...new Set(scriptHashes)],styleHashes:[...new Set(styleHashes)]};
await writeFile(join(dst,'csp.json'),JSON.stringify(manifest,null,2)+'\n');
console.log('Bundled reviewed Nuxt assets and CSP manifest');
