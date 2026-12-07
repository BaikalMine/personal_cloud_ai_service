$ErrorActionPreference='Stop'
$root=Split-Path $PSScriptRoot -Parent
$source=Join-Path $root 'integrations/harness-ultra/WORKFLOW.md'
$baseline='4a1d6c851bf5fcae82ddd84df1be23fdbb4901dd3b0f92631d836c206b49f44f'
$expected=(Get-FileHash -Algorithm SHA256 -LiteralPath $source).Hash.ToLowerInvariant()
$data=[Convert]::ToBase64String([IO.File]::ReadAllBytes($source))
$script=@'
const fs=require('fs'),crypto=require('crypto');
const target='/workspace/services/krea-ultra/WORKFLOW.md',backup=target+'.before-20261029';
const sum=x=>crypto.createHash('sha256').update(x).digest('hex');
const existing=fs.readFileSync(target),next=Buffer.from(process.argv[3],'base64');
if(sum(existing)!==process.argv[1]||sum(next)!==process.argv[2])throw Error('Manual changed since review');
fs.copyFileSync(target,backup,fs.constants.COPYFILE_EXCL);
const temp=target+'.gateway-20261029.tmp';fs.writeFileSync(temp,next,{flag:'wx',mode:0o600});fs.renameSync(temp,target);
console.log('Manual updated; original preserved beside it.');
'@
& docker exec --user 1000:1000 ai-gateway-harness node -e $script $baseline $expected $data
if($LASTEXITCODE){throw 'Manual was not updated'}
