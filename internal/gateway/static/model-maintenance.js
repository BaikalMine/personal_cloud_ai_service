(function(root,factory){
 const api=factory();
 if(typeof module==='object'&&module.exports) module.exports=api;
 if(root) root.ModelMaintenance=api;
})(typeof window!=='undefined'?window:null,function(){
 'use strict';
 function create({check,save=()=>{},onState=()=>{},initial=null}){
  const empty=kind=>({kind,revision:'',total:0,processed:0,unconfirmed:0,updates:null,status:'idle',error:''});
  const validKind=kind=>['loras','checkpoints'].includes(kind);
  const nonnegative=n=>Number.isSafeInteger(n)&&n>=0;
  let state=empty('loras'),running=false,paused=false;
  if(initial&&validKind(initial.kind)&&['total','processed','unconfirmed'].every(k=>nonnegative(initial[k]))
    &&initial.unconfirmed<=initial.processed&&initial.processed<=initial.total
    &&(initial.revision===''?initial.total===0:/^[a-f0-9]{64}$/.test(initial.revision))
    &&(initial.updates===null||(nonnegative(initial.updates)&&initial.processed===initial.total))
    &&initial.status!=='idle'){
   const {kind,revision,total,processed,unconfirmed,updates}=initial;
   state={...empty(kind),revision,total,processed,unconfirmed,updates,status:updates===null?'paused':'completed'};
  }
  const pending=()=>state.status!=='idle'&&state.updates===null;
  const snapshot=()=>({...state,running,canResume:pending()});
  const publish=()=>{save(snapshot());onState(snapshot());};
  async function run(){
   if(running||!pending())return;
   running=true;paused=false;state.status='running';state.error='';publish();
   try{
    while(pending()&&!paused){
     try{
      const result=await check({kind:state.kind,offset:state.processed,revision:state.revision});
      const {revision,total,processed,unconfirmed,updates=null}=result;
      if(!/^[a-f0-9]{64}$/.test(revision)||(state.revision&&(state.revision!==revision||state.total!==total))
        ||![total,processed,unconfirmed].every(nonnegative)||processed<state.processed||processed>total
        ||unconfirmed>processed-state.processed||(updates===null?(processed===state.processed||processed===total):(!nonnegative(updates)||processed!==total))){
       throw new Error('Сервер не подтвердил ход проверки.');
      }
      state={...state,revision,total,processed,unconfirmed:state.unconfirmed+unconfirmed,updates};
     }
     catch(error){state.error=error.message||'Проверка не завершена.';paused=true;break;}
     publish();
    }
    state.status=pending()?'paused':'completed';
   }finally{running=false;publish();}
  }
  function start(kind){
   if(running||!validKind(kind))return false;
   state={...empty(kind),status:'paused'};
   publish();return true;
  }
  function pause(){paused=true;if(pending())state.status='paused';publish();}
  return {start,run,pause,snapshot,refresh:publish};
 }
 return {create};
});
