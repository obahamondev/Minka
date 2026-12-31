// Offline TEST only. This program creates its own two synthetic principals and
// journal. It never accepts a URL, a real operator session or AWS credentials.
import assert from 'node:assert/strict'
import {checkCDView} from '../frontend/scripts/cd-view.mjs'
import { spawn, spawnSync } from 'node:child_process'
import { createHash, randomUUID, X509Certificate } from 'node:crypto'
import { mkdir, mkdtemp, readFile, rm, unlink, writeFile } from 'node:fs/promises'
import { request } from 'node:https'
import { get } from 'node:http'
import { tmpdir } from 'node:os'
import { resolve, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { setTimeout as delay } from 'node:timers/promises'

if (process.argv.length !== 4) throw Error('Usage: node ci/rehearse-cd.mjs /path/to/minka NEW_OUTPUT_DIRECTORY')
process.umask(0o077)
const root = fileURLToPath(new URL('../', import.meta.url))
const bin = resolve(process.argv[2]), out = resolve(process.argv[3])
const sha = data => 'sha256:' + createHash('sha256').update(data).digest('hex')
const run = (cmd, args, options = {}, code = 0) => {
  const r = spawnSync(cmd, args, { cwd: root, timeout: 150000, maxBuffer: 4 << 20, ...options })
  if (r.status !== code) {
    if (cmd === 'go') console.error(r.stdout?.toString().slice(-1100), r.stderr?.toString().slice(-400))
    throw Error(cmd.split('/').at(-1) + ' ' + args[0] + ' failed, exit ' + r.status)
  }
  return r.stdout
}
const head = run('git', ['rev-parse', 'HEAD']).toString().trim()
const version = JSON.parse(run(bin, ['version'], {env: {LANG: 'C'}}))
assert.ok(!version.modified && version.commit === head, 'Rebuild from this clean checkout')
assert.equal(run('git', ['status', '--porcelain', '--untracked-files=normal']).length, 0, 'Use a clean checkout')
await mkdir(out, {mode: 0o700})
const work = await mkdtemp(join(tmpdir(), 'minka-local-cd-'))
const isolated = {HOME: work, TMPDIR: work, LANG:'C', PATH: process.env.PATH}
const write = (name, data) => writeFile(join(out,name), data, {mode:0o600, flag:'wx'})
const state = join(work,'private')
let proc, exit
async function stop() {
  if (!proc) return
  proc.kill('SIGTERM')
  const rc = await exit
  proc = undefined
  assert.equal(rc,0,'controller shutdown failed')
}
async function start() {
  const grant = join(work, 'handoff')
  proc = spawn(bin, ['local', '-state', state, '-handoff', grant], {cwd:work, env:isolated, stdio:'ignore'})
  exit = new Promise(resolve => proc.once('exit',resolve))
  let h
  for (let i=0;i<250 && proc.exitCode===null;i++) {
    try { h = JSON.parse(await readFile(grant)); break } catch(e) { if (e.code!=='ENOENT') throw e }
    await delay(80)
  }
  assert.ok(h,'private local controller did not start')
  await unlink(grant)
  assert.match(h.origin,/^https:\/\/127\.0\.0\.1:\d+$/)
  const leaf = new X509Certificate(Buffer.from(h.leaf,'base64'))
  assert.equal(leaf.checkIP('127.0.0.1'),'127.0.0.1')
  async function open(role) {
    let cookie, csrf, workspace
    async function call(path,data,expected=200) {
      const method = data ? 'POST' : 'GET'
      const headers = cookie ? {Cookie:cookie} : {'X-Minka-Launch':h[role]}
      if (data) Object.assign(headers,{Origin:h.origin,'Content-Type':'application/json','X-Minka-CSRF':csrf})
      const target = path==='local'?'/local':'/api/v1/local/'+(workspace?workspace+'/':'')+path
      const {status,meta,body} = await new Promise((ok,bad)=>{
        const q = request(h.origin+target,{method,headers,agent:false,ca:leaf.toString(),timeout:20000},r=>{
          const chunks=[]
          r.on('data',b=>chunks.push(b)).on('error',bad).on('end',()=>ok({status:r.statusCode,meta:r.headers,body:Buffer.concat(chunks)}))
        })
        q.on('error',bad).on('timeout',()=>q.destroy(Error('operator timeout')))
        q.end(data?JSON.stringify(data):undefined)
      })
      assert.equal(status,expected,method+' '+path.split('/')[0]+' returned '+status)
      if (!cookie) {
        assert.equal(path,'local')
        assert.match(meta['content-type'],/^text\/html/)
        cookie=meta['set-cookie'][0].split(';')[0]
        return
      }
      if (path.startsWith('artifacts/')) {assert.equal(sha(body),meta['x-minka-sha256']);return body}
      return JSON.parse(body)
    }
    await call('local')
    const s=await call('session')
    assert.equal(s.session.role,role); assert.equal(s.runtime,'template')
    workspace=s.profile.workspace; csrf=s.session.csrf
    return {call,workspace}
  }
  return [await open('creator'),await open('reviewer')]
}
const command = (user,action,snapshot,extra={},code=200) => {
  const t=snapshot?.ticket
  const subject=t?{ticket:t.id,revision:t.revision,version:t.version,manifest:t.design.manifest,subject:snapshot.subject}:{}
  return user.call('commands',{workspace:user.workspace,key:randomUUID(),action,...subject,...extra},code)
}
async function ticket(u,status,previous) {
  const draft={title:'Readiness for dispatch',path:'/dispatch',status}
  const preview=await u.call('preview',draft)
  const r=await command(u, previous?'revise':'create',previous,{draft,preview:preview.pin})
  assert.equal(r.id,'LAB-1')
}
async function wait(u,stage) {
  const end = Date.now()+150000
  while(Date.now()<end){
    const x=await u.call('tickets/LAB-1')
    if(x.ticket.stage===stage)return x
    if(['failed','interrupted','closure_unconfirmed'].includes(x.ticket.stage)) throw Error('Stopped at '+x.ticket.stage)
    await delay(300)
  }
  throw Error('Timeout waiting for '+stage)
}
function probe(url) {
  assert.match(url,/^http:\/\/127\.0\.0\.1:\d+\/dispatch$/)
  return new Promise((ok,bad)=>{
    const q=get(url,{agent:false,timeout:3000},r=>{
      let b=''
      r.on('data',c=>b+=c).on('error',bad).on('end',()=>ok([r.statusCode,b.trim()]))
    })
    q.on('error',bad).on('timeout',()=>q.destroy(Error('probe timeout')))
  })
}
function artifacts(u,x) {
  return name=>u.call(['artifacts',x.ticket.id,x.ticket.version,x.subject,name].join('/'))
}
async function exercise() {
  const [author,reviewer]=await start()
  await ticket(author,'pending')
  const original=await wait(reviewer,'awaiting_review')
  await command(author,'approve',original,{},403)
  await command(reviewer,'reject',original,{reason:'scope'})
  const rejected=await wait(author,'rejected')
  assert.ok(!rejected.ticket.candidate)
  await ticket(author,'ready',rejected)
  const spec=await wait(reviewer,'awaiting_review')
  assert.notEqual(spec.ticket.design.manifest, original.ticket.design.manifest)
  await command(reviewer,'approve',original,{},409)
  await command(reviewer,'approve',spec)
  const built=await wait(reviewer,'awaiting_release')
  const t=built.ticket
  assert.equal(t.qa.Passed,3)
  assert.equal(t.build.SHA,t.candidate.Head); assert.equal(t.qa.SHA,t.candidate.Head)
  await command(author,'release',built,{},403)
  await command(reviewer,'release',built)
  const live=await wait(author,'live')
  const url='http://'+live.ticket.launch.address+'/dispatch'
  assert.deepEqual(await probe(url),[200,'{"status":"ready"}'])
  await command(author,'rollback',live)
  const closed=await wait(author,'rolled_back')
  await assert.rejects(probe(url),{code:'ECONNREFUSED'})
  const receipt=await artifacts(author,closed)('cd-receipt.json')
  await stop()
  const [reader]=await start()
  const restored=await wait(reader,'rolled_back')
  const read=artifacts(reader,restored)
  assert.ok((await read('cd-receipt.json')).equals(receipt))
  const evidence=await read('evidence.json'), plan=await read('aws-review.json')
  const bundle=await read('aws-review.zip'), image=await read('service.oci.tar'), review=sha(plan)
  await stop()
  await checkCDView(work, restored, new Map([['aws-review.json',plan],['evidence.json',evidence],['cd-receipt.json',receipt]]))
  const r=JSON.parse(receipt)
  assert.ok(r.local_rollback_verified && r.local_closed && r.synthetic && !r.deployed && !r.cloud_authorized)
  assert.equal(r.plan.service_archive_sha256,sha(image))
  assert.deepEqual(r.local_http,[200,405,404])
  await write('service.oci.tar',image)
  await write('aws-review.zip',bundle)
  await write('cd-receipt.json',receipt)
  const cli=(action,more=[],code=0)=>run(bin,['aws',action,'-review',review,...more,'-service',join(out,'service.oci.tar')],{env:isolated,input:bundle},code)
  assert.ok(cli('status').equals(receipt))
  assert.ok(cli('verify',['-receipt',sha(receipt)]).equals(receipt))
  assert.equal(cli('verify',['-receipt',sha(bundle)],1).length,0)
  const denial=cli('apply',['-plan',r.plan_sha256],1)
  assert.equal(JSON.parse(denial).status,'denied')
  assert.equal(JSON.parse(denial).aws_requests,0)
  await write('denied.json',denial)
  console.log('LOCAL TEMPLATE',r.plan.ticket,'r'+r.plan.revision,r.plan.candidate,'QA 3/3, HTTP 200/405/404, rollback and restart verified')
  const env={...isolated,GOPROXY:'off',GOSUMDB:'off',GOENV:'off',GOTOOLCHAIN:'local',GOWORK:'off',GOTELEMETRY:'off',
    MINKA_CD_DIR:out,MINKA_CD_PIN:sha(receipt),MINKA_CD_HEAD:head}
  for(const key of ['GOCACHE','GOMODCACHE','GOPATH','GOROOT','GOMAXPROCS']) if(process.env[key]) env[key]=process.env[key]
  for(const key of ['GOCACHE','GOMODCACHE']) if(!env[key]) env[key]=run('go',['env',key]).toString().trim()
  const checks=run('go',['test','-mod=readonly','-count=1','-tags=cdrehearsal','-v','-run','^TestCDRehearsal$','.'],{cwd:join(root,'integrations/aws'),env})
  const traces=checks.toString().split('\n').filter(l=>l.includes('CD_CASE ')).map(l=>JSON.parse(l.split('CD_CASE ')[1]))
  assert.deepEqual(traces.map(x=>x.result),['rehearsal-clean','rehearsal-clean','compensated','staging_verified','previous_service_restored'])
  assert.ok(traces.every(x=>x.receipt===sha(receipt)&&x.aws_calls===0&&x.synthetic===true))
  const report={schema:'minka.rehearsal.v1',synthetic:true,provider:'in-memory',operator:head,controller_binary:sha(await readFile(bin)),receipt:sha(receipt),review,
    ticket:t.id,revision:t.revision,candidate:t.candidate.Head,service:r.plan.service_digest,archive:sha(image),handoff:sha(bundle),
    local:{denied_self_approval:403,denied_stale:409,qa:t.qa.Passed,http:r.local_http,closed:true,restarted:true},
    real_aws_requests:0,actual_aws_scan:false,cloud_authorized:false,deployed:false,model_turns:0,scenarios:traces}
  await write('rehearsal.json',JSON.stringify(report,null,2)+'\n')
  console.log('SYNTHETIC AWS',traces.map(x=>x.result).join(', '),'\nNo deployment. Review pin',review,'receipt',sha(receipt))
}
try {await exercise()} finally {
  try {await stop()} finally {await rm(work,{recursive:true,force:true})}
}
