import { createServer,request } from 'node:http';
const origin=new URL(process.env.HARNESS_PUBLIC_URL),host=process.env.HARNESS_BIND_HOST;
const paired=await fetch(`http://${host}:3082/session?host=${origin.host}`,{headers:{authorization:`Bearer ${process.env.HARNESS_BOOTSTRAP_KEY}`}});
const cookie=(await paired.json()).cookie.split(';')[0];
const server=createServer((req,res)=>{
  const headers={...req.headers,host:origin.host,origin:origin.origin,cookie};
  const upstream=request({hostname:host,port:3080,path:req.url.replace(/^\/harness\//,'/'),method:req.method,headers},out=>{res.writeHead(out.statusCode,out.headers);out.pipe(res)});
  upstream.on('error',()=>{if(!res.headersSent)res.writeHead(502);res.end()});req.pipe(upstream);
});
server.on('upgrade',(req,socket,head)=>{
 const upstream=request({hostname:host,port:3080,path:req.url.replace(/^\/harness\//,'/'),method:req.method,headers:{...req.headers,host:origin.host,origin:origin.origin,cookie}});
 upstream.on('upgrade',(res,peer,remoteHead)=>{
  socket.on('error',()=>peer.destroy());peer.on('error',()=>socket.destroy());
  socket.write(`HTTP/1.1 ${res.statusCode} ${res.statusMessage}\r\n${res.rawHeaders.reduce((s,v,i,a)=>i%2?s:`${s}${v}: ${a[i+1]}\r\n`,'')}\r\n`);
  if(head.length)peer.write(head);if(remoteHead.length)socket.write(remoteHead);socket.pipe(peer).pipe(socket);
 });upstream.on('error',()=>socket.destroy());upstream.end();
});
server.listen(8096,'127.0.0.1');
