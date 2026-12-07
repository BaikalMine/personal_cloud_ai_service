import {createServer} from 'node:http';
let calls=0;
createServer((req,res)=>{
 if(req.url==='/metrics'){res.writeHead(200,{'content-type':'application/json'}).end(JSON.stringify({calls}));return;}
 if(!req.url.startsWith('/search?')){res.writeHead(404).end();return;}
 calls++;res.writeHead(200,{'content-type':'application/json'}).end(JSON.stringify({results:[{title:'Synthetic result',url:'https://example.org/',content:'Synthetic excerpt'}]}));
}).listen(8080,'0.0.0.0');
