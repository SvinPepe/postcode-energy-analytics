import assert from 'node:assert/strict'
import { response, request } from './validation.mjs'
import { execFileSync } from 'node:child_process'

// Changes AI settings: run only against an isolated local Compose project.
const base=process.env.API_URL||'http://127.0.0.1:18080/api/v1'
const tokens={}
async function call(path,as,method='GET',body,status=200){
  const res=await fetch(base+path,{method,headers:{'Content-Type':'application/json',...(tokens[as]?{Authorization:'Bearer '+tokens[as]}:{})},body:body===undefined?undefined:JSON.stringify(body)})
  const value=await res.json();assert.equal(res.status,status,`${method} ${path}: ${JSON.stringify(value)}`);return value
}
for(const name of ['admin','employee','operations'])tokens[name]=(await call('/login',null,'POST',{login:name,password:process.env.DEMO_PASSWORD||'PostCode-demo1!'})).data.token
await call('/admin/assistant','employee','GET',undefined,403)
const original=response('assistantSettings',await call('/admin/assistant','admin'))
assert.ok(!JSON.stringify(original).includes('api_key'))
try{
  const changed=structuredClone(original)
  changed.policy.history_turns=13
  changed.models.push({id:'workspace-smoke',name:'Проверочная локальная модель',endpoint:'http://host.docker.internal:11434/v1/chat/completions',model:'qwen',api_key:'isolated-test-key',enabled:true,roles:['operations'],auth_scheme:'Bearer'})
  request('assistantSaveSettings',changed)
  const saved=response('assistantSaveSettings',await call('/admin/assistant','admin','PUT',changed))
  assert.equal(saved.policy.history_turns,13)
  assert.equal(saved.models.find(m=>m.id==='workspace-smoke').has_key,true)
  assert.ok(!JSON.stringify(saved).includes('isolated-test-key'))
  if(process.argv.includes('--restart')){
    const project=process.env.COMPOSE_PROJECT_NAME||''
    assert.ok(project.startsWith('postcode-acceptance-'),'restart requires an explicitly named acceptance project')
    const path='/branches/branch-b/assistant?resource_id=water&period=2026-10'
    const first=await call(path,'employee','POST',{question:'Запомни этот вопрос',model:'local'})
    execFileSync('docker',['compose','-p',project,'restart','app'],{stdio:'ignore',windowsHide:true})
    let healthy=false
    for(let i=0;i<240;i++){
      try{healthy=(await fetch(base.replace(/\/api\/v1$/,'')+'/health')).ok}catch{}
      if(healthy)break
      await new Promise(resolve=>setTimeout(resolve,250))
    }
    assert.ok(healthy,'app did not recover after restart')
    const restored=await call('/admin/assistant','admin')
    assert.equal(restored.policy.history_turns,13)
    assert.equal(restored.models.find(m=>m.id==='workspace-smoke').has_key,true)
    await call(path,'employee','POST',{question:'Продолжи',model:'local',conversation_id:first.conversation_id})
  }
  await call('/admin/assistant','admin','PUT',changed,400)
  const unsafe=structuredClone(saved);unsafe.models.at(-1).endpoint='http://169.254.169.254/v1/chat/completions'
  await call('/admin/assistant','admin','PUT',unsafe,400)
  const empModels=response('assistantModels',await call('/assistant/models','employee'))
  assert.ok(!empModels.some(m=>m.id==='workspace-smoke'))
  assert.ok((await call('/assistant/models','operations')).some(m=>m.id==='workspace-smoke'))
  const path='/branches/branch-b/assistant?resource_id=water&period=2026-10'
  await call(path,'employee','POST',{question:'Проверка прав',model:'workspace-smoke'},400)
  const res=await fetch(base+path+'&stream=1',{method:'POST',headers:{'Content-Type':'application/json',Authorization:'Bearer '+tokens.employee},body:JSON.stringify({model:'local',question:'Покажи расход'})})
  assert.equal(res.status,200);assert.match(res.headers.get('content-type'),/^text\/event-stream/)
  const events=(await res.text()).split('\n').filter(s=>s.startsWith('data: ')).map(s=>JSON.parse(s.slice(6)))
  const done=events.find(e=>e.type==='done');assert.ok(done)
  const reply=response('assistantAsk',done.data)
  assert.equal(events.filter(e=>e.type==='source').length,3)
  await call('/assistant/conversations','employee','DELETE')
  await call(path,'employee','POST',{model:'local',question:'Продолжи',conversation_id:reply.conversation_id},409)
  response('assistantActions',await call('/assistant/actions','employee'))
}finally{
  const latest=await call('/admin/assistant','admin')
  original.revision=latest.revision
  await call('/admin/assistant','admin','PUT',original)
}
console.log('Assistant workspace: admin policy, secret redaction, stale revision, origin and role boundaries, SSE and authenticated history cleanup passed.')
