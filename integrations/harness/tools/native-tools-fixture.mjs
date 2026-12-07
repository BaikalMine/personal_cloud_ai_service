import { createServer } from 'node:http';
let calls=0;
const sequence=[['skill',{name:'reverse-engineer-anything'}],
  ['mcp__rea__tool_schema',{name:'binary_session'}],
  ['mcp__rea__invoke',{name:'binary_session',argumentsJson:'{}'}]];
createServer(async (req,res)=>{
  if(req.method==='GET') {res.writeHead(200,{'Content-Type':'application/json'}).end(JSON.stringify({object:'list',data:[{id:'fixture',object:'model'}]}));return;}
  let body='';for await(const chunk of req)body+=chunk;
  const input=JSON.parse(body);
  const names=input.tools?.map(row=>row.function?.name)||[];
  if(!names.includes('skill')||names.includes('run_code')) {
    console.log(JSON.stringify({nativeTools:false,names}));
    res.writeHead(500).end('Wrong tool presentation');return;
  }
  const item=sequence[calls++];
  console.log(JSON.stringify({nativeTools:true,step:calls,skillVisible:true,toolCount:names.length}));
  res.writeHead(200,{'Content-Type':'text/event-stream'});
  const send=(delta,finish_reason)=>res.write(`data: ${JSON.stringify({id:'fixture-'+calls,object:'chat.completion.chunk',created:1,model:'fixture',choices:[{index:0,delta,finish_reason}]})}\n\n`);
  if(item){send({role:'assistant',tool_calls:[{index:0,id:'call-'+calls,type:'function',function:{name:item[0],arguments:JSON.stringify(item[1])}}]},null);send({},'tool_calls');}
  else {send({role:'assistant',content:'REA skill and binary session tools completed successfully.'},null);send({},'stop');}
  res.end('data: [DONE]\n\n');
}).listen(3999,'127.0.0.1');
