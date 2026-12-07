// Screenshot only synthetic loopback fixtures. Never follow links to real services.
const { firefox } = require('@playwright/test');
const fs = require('node:fs/promises');
const path = require('node:path');

const routes = ('app generate gallery gallery-empty tasks model-library lora-library lora-training suggestions profile account-sessions password login invite forbidden not-found bad-gateway admin user users admin-sessions invites audit content media job-trace metrics mining service storage updates release workflows admin-lora-training admin-suggestions admin-password components').split(' ');
const overrides={'mining-script':'/admin/mining/script?id=1','ultra-detail':'/admin/harness-ultra/fixture-ultra-01'};
routes.push('model-catalog','gallery-postprocess','mining-script','harness-ultra','ultra-detail');
const expected={forbidden:403,'not-found':404,'bad-gateway':502};
const escapeHtml=value=>String(value).replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
async function writeIndex(out,rows,base) {
  const previous=path.join(path.dirname(out),'before');
  const names=new Set(await fs.readdir(path.join(previous,'mobile')).catch(()=>[]));
  const panels=rows.filter(v=>v.label==='desktop').map(v=>{
    const key=v.name, filename=key+'.png',title=escapeHtml(v.h1),url=new URL(overrides[key]||'/preview/'+key,base).href;
    const figures=['desktop','mobile'].map(mode=>`<figure><a href="${mode}/${filename}"><img loading="lazy" src="${mode}/${filename}" alt="${title}, ${mode}"></a><figcaption>${mode==='mobile'?'Телефон · 390 px':'ПК · 1440 px'}${out!==previous&&names.has(filename)?` · <a href="../before/${mode}/${filename}">До изменений</a>`:''}</figcaption></figure>`).join('');
    return `<section><header><h2>${title}</h2><a href="${escapeHtml(url)}">Открыть стенд</a></header><div>${figures}</div></section>`;
  });
  await fs.writeFile(path.join(out,'index.html'),`<!doctype html><html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Gateway · Обзор экранов</title><style>*{box-sizing:border-box}body{margin:auto;max-width:1080px;padding:20px;font:16px/1.5 system-ui;color:#202428}header{display:flex;align-items:center;justify-content:space-between;gap:16px;flex-wrap:wrap}h2{font-size:20px}section{border-top:1px solid #bcc3c6;padding:12px 0 30px}section div{display:grid;grid-template-columns:minmax(0,3fr) minmax(0,1fr);gap:16px}figure{margin:0}img{display:block;width:100%;height:auto;border:1px solid #bbc2c6}figcaption{margin-top:6px}a{color:#00695e}@media(max-width:600px){section div{grid-template-columns:1fr}figure:nth-child(2){max-width:260px}}</style><h1>Gateway: обзор экранов</h1><p>${panels.length} экранов и состояний на синтетических данных.</p>${panels.join('')}</html>`);
}
async function main() {
  const base = new URL(process.env.UI_PREVIEW_URL), out = process.argv[2];
  if (base.hostname !== '127.0.0.1' || base.protocol !== 'http:' || !out) throw Error('Specify a local fixture and output directory');
  const browser = await firefox.launch();
  const rows = [];
  try {
    for (const [label,width,height,theme] of [['desktop',1440,900,'light'],['mobile',390,844,'dark']]) {
      const dir=path.join(out,label); await fs.mkdir(dir,{recursive:true});
      const ctx=await browser.newContext({viewport:{width,height},colorScheme:theme,reducedMotion:'reduce',locale:'ru-RU'});
      await ctx.route('**/*', r=>new URL(r.request().url()).origin===base.origin?r.continue():r.abort());
      const page=await ctx.newPage(), errors=[];page.on('pageerror',err=>errors.push(err.message));
      for(const name of routes){
        errors.length=0;
        const res=await page.goto(new URL(overrides[name]||'/preview/'+name,base).href,{waitUntil:'load'});
        await page.evaluate(async()=>{await document.fonts.ready;await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));});
        const meta=await page.evaluate(()=>({path:location.pathname,title:document.title,h1:document.querySelector('h1')?.textContent?.trim()||'', width:document.documentElement.clientWidth,overflow:document.documentElement.scrollWidth-document.documentElement.clientWidth}));
        rows.push({name,label,status:res.status(),...meta,errors:[...errors]});
        await page.screenshot({path:path.join(dir,name+'.png'),animations:'disabled',timeout:12000});
      }
      await ctx.close();
    }
  } finally {await browser.close();await fs.writeFile(path.join(out,'report.json'),JSON.stringify(rows,null,2));}
  await writeIndex(out,rows,base);
  const issues=rows.filter(x=>x.overflow>1||x.status!==(expected[x.name]||200)||!x.h1||x.errors.length||x.path!==(overrides[x.name]||'/preview/'+x.name).split('?')[0]);
  console.log(`${rows.length} captures. Items needing review:`,issues); if(issues.length) process.exitCode=1;
}
main().catch(e=>{console.error(e);process.exitCode=1});
