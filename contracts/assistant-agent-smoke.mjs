import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { response } from './validation.mjs'

// Test harness only. It is never an application provider or fallback. Run on an
// isolated Compose project with ASSISTANT_ALLOWED_ORIGINS including
// http://host.docker.internal:19101. The temporary listener has no real API key.
const base=process.env.API_URL||'http://127.0.0.1:18081/api/v1'
const tokens={}
async function call(path,as,method='GET',body,status=200){
 const res=await fetch(base+path,{method,headers:{'Content-Type':'application/json',...(tokens[as]?{Authorization:'Bearer '+tokens[as]}:{})},body:body===undefined?undefined:JSON.stringify(body)})
 const data=await res.json();assert.equal(res.status,status,`${method} ${path}: ${JSON.stringify(data)}`);return data
}
for(const name of ['admin','operations','employee'])tokens[name]=(await call('/login',null,'POST',{login:name,password:process.env.DEMO_PASSWORD||'PostCode-demo1!'})).data.token
let workId='',turnsWithHistory=0
const provider=createServer(async(req,res)=>{
 if(req.url==='/v1/models'){res.setHeader('Content-Type','application/json');res.end(JSON.stringify({data:[{id:'test-tools'}]}));return}
 let raw='';for await(const part of req)raw+=part
 const input=JSON.parse(raw),messages=input.messages
 const lastUser=messages.findLastIndex(m=>m.role==='user'),question=messages[lastUser].content
 if(messages.slice(0,lastUser).some(m=>m.role==='user'))turnsWithHistory++
 assert.equal(input.stream,true)
 assert.equal(req.headers['x-data-logging-enabled'],'false')
 const finished=messages.slice(lastUser+1).some(m=>m.role==='tool')
 let name,args
 if(question.includes('чужое')){name='calculation';args={branch_id:'OPS-47-005'}}
 else if(question.includes('начни')){name='prepare_transition';args={work_id:workId,status:'in_progress'}}
 else{name='prepare_work';args={branch_id:'branch-b',title:'Проверка инструмента помощника (smoke)',work_type:'inspection',assignee:'Проверочная бригада',due_date:'2026-12-02'}}
 res.setHeader('Content-Type','text/event-stream')
 const send=choice=>res.write('data: '+JSON.stringify({choices:[choice]})+'\n\n')
 if(!finished){
   const text=JSON.stringify(args),cut=Math.floor(text.length/2)
   send({delta:{tool_calls:[{index:0,id:'tool-1',type:'function',function:{name,arguments:text.slice(0,cut)}}]}})
   send({delta:{tool_calls:[{index:0,function:{arguments:text.slice(cut)}}]},finish_reason:'tool_calls'})
 }else{
   send({delta:{content:'Предложение подготовлено. '}})
   send({delta:{content:'Проверьте поля перед подтверждением ['+name+'].'},finish_reason:'stop'})
 }
 res.end('data: [DONE]\n\n')
})
await new Promise(resolve=>provider.listen(19101,'0.0.0.0',resolve))
const original=await call('/admin/assistant','admin')
try{
 const settings=structuredClone(original)
 settings.models.push({id:'agent-smoke',name:'Контрактная проверка инструментов',endpoint:'http://host.docker.internal:19101/v1/chat/completions',model:'test-tools',enabled:true,roles:['operations'],auth_scheme:'Bearer'})
 await call('/admin/assistant','admin','PUT',settings)
 response('assistantCatalog',await call('/admin/assistant/catalog/agent-smoke','admin'))
 const path='/branches/branch-b/assistant?resource_id=water&period=2026-10&stream=1'
 let conversation=''
 async function ask(question){
   const res=await fetch(base+path,{method:'POST',headers:{Authorization:'Bearer '+tokens.operations,'Content-Type':'application/json'},body:JSON.stringify({model:'agent-smoke',question,conversation_id:conversation})})
   const events=(await res.text()).split('\n').filter(s=>s.startsWith('data: ')).map(s=>JSON.parse(s.slice(6)))
   const done=events.find(e=>e.type==='done')
   if(!done)return {events}
   const reply=response('assistantAsk',done.data);conversation=reply.conversation_id
   assert.equal(reply.mode,'llm');assert.equal(events.filter(e=>e.type==='delta').length,2)
   return {events,reply,action:reply.sources.find(s=>s.id.startsWith('prepare_'))?.data}
 }
 const before=(await call('/branches/branch-b/works','operations')).length
 const prepared=await ask('Подготовь проверку счётчика воды на 2 декабря 2026 года для проверочной бригады')
 assert.ok(prepared.action?.action_id,JSON.stringify(prepared.events))
 assert.equal((await call('/branches/branch-b/works','operations')).length,before,'proposal mutated DB')
 const confirm='/assistant/actions/'+prepared.action.action_id+'/confirm'
 await call(confirm,'employee','POST',undefined,403)
 const applied=response('assistantConfirm',await call(confirm,'operations','POST'))
 const replay=await call(confirm,'operations','POST')
 workId=applied.result.work_id
 assert.equal(replay.result.work_id,workId)
 assert.equal((await call('/branches/branch-b/works','operations')).length,before+1,'duplicate application')
 const start=await ask('Теперь начни эту работу')
 assert.ok(start.action?.action_id,JSON.stringify(start.events))
 assert.ok(turnsWithHistory>0,'server conversation was not sent to provider')
 await call('/branches/branch-b/works/'+workId,'operations','PATCH',{assignee:'Другая проверочная бригада',due_date:'2026-12-03'})
 await call('/assistant/actions/'+start.action.action_id+'/confirm','operations','POST',undefined,409)
 const fresh=await ask('Проверь актуальное назначение и начни эту работу')
 assert.notEqual(fresh.action.action_id,start.action.action_id,'stale proposal reused')
 const started=await call('/assistant/actions/'+fresh.action.action_id+'/confirm','operations','POST')
 assert.equal(started.result.status,'in_progress')
 const forbidden=await ask('Проверь чужое отделение')
 assert.ok(forbidden.events.some(e=>e.type==='error'))
 assert.ok(!forbidden.events.some(e=>e.type==='source'),'unauthorized source leaked')
 console.log('Assistant agent: streamed tool arguments, server history, no writes before confirmation, role/scope isolation, idempotent creation, stale-state rejection and renewed proposal passed.')
}finally{
 const latest=await call('/admin/assistant','admin');original.revision=latest.revision
 await call('/admin/assistant','admin','PUT',original)
 await new Promise(resolve=>provider.close(resolve))
}
