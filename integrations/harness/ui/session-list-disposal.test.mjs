import {readFileSync} from 'node:fs';
import {setImmediate} from 'node:timers/promises';
import assert from 'node:assert/strict';
import test from 'node:test';

const path = process.env.CONTROLLER_BUNDLE ?? '/opt/harness/node_modules/@deepseek-ai/dsh-api-session-controller/lib/index.js';
const bundle = readFileSync(path,'utf8');
const anchor = '\t\t\tctx.on("session/disposed", (session) => {\n';
const stop = '\n\t\t\tconst publishAgentAvailability';
const last = bundle.indexOf(stop);
const first = bundle.lastIndexOf(anchor,last);
assert.ok(first!==-1 && last>first,'expected one session-list host handler');
const register = new Function('ctx',bundle.slice(first,last));

test('installed event handler distinguishes unloading, deletion, reopening and unavailable storage',async()=>{
  const id = 'synthetic-disposal';
  const record = {header:{id,cwd:'/workspace'},formatStatus:'current'};
  for (const [persist,reopened,expected] of [
    [async()=>record,false,'api-session/added'],
    [async()=>undefined,false,'api-session/removed'],
    [async()=>record,true,null],
    [async()=>{throw Error('synthetic read failure')},false,null],
  ]) {
    let onDispose;
    const events=[];
    const ctx={
      on:(name,handler)=>{assert.equal(name,'session/disposed');onDispose=handler;},
      emit:(name,value)=>events.push([name,value]),
      sessionPersistence:{stat:key=>{assert.equal(key,id);return persist();}},
      sessions:{get:()=>reopened?{}:undefined},
      logger:{warn(){}},
    };
    register.call({listState:{summarizeCold:(known)=>{
      assert.equal(known,record);
      return {sessionId:id,agentAvailable:false,blank:false,formatStatus:known.formatStatus};
    }}},ctx);
    onDispose({id});
    await setImmediate();
    assert.equal(events.length,expected===null?0:1);
    if (expected!==null) assert.equal(events[0][0],expected);
    if (expected==='api-session/added') assert.deepEqual(events[0][1],{sessionId:id,agentAvailable:false,blank:false,formatStatus:'current'});
  }
});
