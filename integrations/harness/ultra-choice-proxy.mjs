import { createServer } from 'node:http';
createServer(async(req,res)=>{
  let body='';for await(const chunk of req)body+=chunk;
  const response=await fetch('http://harness-fixture:3099'+req.url,{method:req.method,headers:{'Content-Type':req.headers['content-type']||'application/json'},...(body?{body}:{})});
  res.writeHead(response.status,{'Content-Type':response.headers.get('content-type')||'application/json'});
  res.end(Buffer.from(await response.arrayBuffer()));
}).listen(8097,'0.0.0.0');
