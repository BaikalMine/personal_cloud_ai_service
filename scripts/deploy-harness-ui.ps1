param(
    [string] $Expected = 'ai-gateway-harness:0.2.1-alpha.2-gateway-ui-r1',
    [string] $Target = 'ai-gateway-harness:0.2.1-alpha.2-gateway-ui-r2',
    [string] $ExpectedImageId = 'sha256:f9a9d220511f2eecc66e6eb8e94b9b19487a1b4cdf98f8686139db617f8ea51f',
    [string] $BackupName = 'harness-ui-20261010-r2'
)
$ErrorActionPreference = 'Stop'
$root = 'C:\ai-access-gateway'
$override = Join-Path $root 'docker-compose.override.yml'
if ($BackupName -notmatch '^harness-ui-[a-z0-9-]+$') { throw 'Invalid backup name.' }
$backup = Join-Path (Join-Path $root 'backups') $BackupName
$restoreScript = Join-Path $PSScriptRoot 'restore-harness-ui-profile.mjs'

function Docker([string[]] $Arguments) {
    $result = & docker.exe @Arguments
    if ($LASTEXITCODE -ne 0) { throw "Docker command failed: $($Arguments[0])" }
    return $result
}
function ProtectedProcesses {
    @(Get-CimInstance Win32_Process | Where-Object {
        $_.Name -match 'miner|ollama|rigel|t-rex|xmrig|inference-worker' -or
        ($_.Name -eq 'python.exe' -and $_.ExecutablePath -like 'C:\Work\Python312\*')
    } | Select-Object ProcessId, Name, CreationDate)
}
function AssertIdle {
    $sql = @'
SELECT
 (SELECT count(*) FROM generation_jobs WHERE state NOT IN ('succeeded','completed','failed','cancelled','expired')) +
 (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled')) +
 (SELECT count(*) FROM prompt_assistant_jobs WHERE state NOT IN ('succeeded','completed','failed','cancelled','expired','applied')) +
 (SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running')) +
 (SELECT count(*) FROM gpu_executor_permits WHERE state NOT IN ('quiesced','not_dispatched','fenced')) +
 (SELECT count(*) FROM lora_training_jobs WHERE state NOT IN ('succeeded','completed','failed','cancelled','expired')) +
 (SELECT count(*) FROM model_install_jobs WHERE state NOT IN ('completed','failed','cancelled')) +
 (SELECT count(*) FROM quick_generation_mining_leases);
'@
    $active = (Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim()
    if ($active -ne '0') { throw "Active work detected ($active); deployment cancelled." }
}
function AssertPreserved {
    if ((Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash -ne $envHash) { throw 'Environment file changed.' }
    if ((Docker @('inspect','--format','{{.Id}}','ai-access-gateway')).Trim() -ne $gatewayId) { throw 'Gateway container identity changed.' }
    foreach ($file in $workerHashes) {
        if ((Get-FileHash -LiteralPath $file.Path).Hash -ne $file.Hash) { throw 'Worker configuration changed.' }
    }
    $after = ProtectedProcesses
    foreach ($process in $before) {
        if (-not @($after | Where-Object { $_.ProcessId -eq $process.ProcessId -and $_.CreationDate -eq $process.CreationDate }).Count) {
            throw "Protected process changed: $($process.Name) PID $($process.ProcessId)"
        }
    }
}
$overlay = Get-Content -LiteralPath $override -Raw | ConvertFrom-Json
if ($overlay.services.harness.image -ne $Expected) { throw 'Compose Harness image differs from expected release.' }
if ((Docker @('inspect','--format','{{.Config.Image}}','ai-gateway-harness')).Trim() -ne $Expected) { throw 'Running Harness image differs from expected release.' }
if ((Docker @('image','inspect','--format','{{.Id}}',$Target)).Trim() -ne $ExpectedImageId) { throw 'Target image changed since verification.' }
foreach ($container in @('ai-gateway-harness','ai-access-gateway')) {
    if ((Docker @('inspect','--format','{{.State.Health.Status}}',$container)).Trim() -ne 'healthy') { throw "$container is not healthy." }
}
$volume = (Docker @('inspect','--format','{{range .Mounts}}{{if eq .Destination "/data"}}{{.Name}}{{end}}{{end}}','ai-gateway-harness')).Trim()
if ($volume -ne 'ai-access-gateway_harness-data') { throw 'Unexpected Harness data volume.' }
AssertIdle
$before = ProtectedProcesses
$envHash = (Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash
$gatewayId = (Docker @('inspect','--format','{{.Id}}','ai-access-gateway')).Trim()
$workerHashes = @(Get-ChildItem -LiteralPath 'C:\ProgramData\AI-Inference-Worker' -File |
    Where-Object { $_.Extension -in '.json','.toml','.env' } | Get-FileHash | Select-Object Path, Hash)
if (Test-Path -LiteralPath $backup) { throw 'Backup directory already exists.' }
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $override -Destination (Join-Path $backup 'docker-compose.override.yml')
$null = Docker @('cp','ai-gateway-harness:/data/dsh/profiles/web/package.json',(Join-Path $backup 'package.json'))
AssertIdle
$changed = $false
try {
    $overlay.services.harness.image = $Target
    [IO.File]::WriteAllText($override, ($overlay | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))
    $changed = $true
    $null = Docker @('compose','--project-directory',$root,'config','-q')
    $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
    $healthy = $false
    for ($i = 0; $i -lt 45; $i++) {
        if ((Docker @('inspect','--format','{{.State.Health.Status}}','ai-gateway-harness')).Trim() -eq 'healthy') { $healthy = $true; break }
        Start-Sleep -Seconds 2
    }
    if (-not $healthy) { throw 'Harness failed health check.' }
    $check = @'
const fs=require('node:fs');
const p=JSON.parse(fs.readFileSync('/data/dsh/profiles/web/package.json','utf8'));
if(p.dependencies['@ai-gateway/harness-ui']!=='file:/opt/harness/node_modules/@ai-gateway/harness-ui')process.exit(1);
const js=fs.readFileSync('/opt/harness/node_modules/@ai-gateway/harness-ui/client.js','utf8');
if(!js.includes('\u0420\u0443\u0441\u0441\u043a\u0438\u0439')||!js.includes('gateway-harness-menu'))process.exit(1);
console.log('Harness Russian/mobile addon verified.');
(async()=>{
const host=new URL(process.env.HARNESS_PUBLIC_URL).host;
const bind=Object.values(require('node:os').networkInterfaces()).flat().find(x=>x.family==='IPv4'&&!x.internal).address;
const b=await fetch('http://'+bind+':3082/session?host='+encodeURIComponent(host),{headers:{authorization:'Bearer '+process.env.HARNESS_BOOTSTRAP_KEY},signal:AbortSignal.timeout(5000)});
if(!b.ok)throw Error('Harness bootstrap not ready');
const cookie=(await b.json()).cookie.split(';')[0];
const r=await new Promise((resolve,reject)=>{
const req=require('node:http').get({hostname:bind,port:3080,path:'/',headers:{Host:host,Cookie:cookie}},res=>{let body='';res.on('data',c=>body+=c);res.on('end',()=>resolve({status:res.statusCode,body}));});
req.on('error',reject);req.setTimeout(5000,()=>req.destroy(Error('timeout')));
});
if(r.status!==200||!r.body.includes('@ai-gateway/harness-ui'))throw Error('Harness UI addon not served');
console.log('Harness serves the UI addon through native bootstrap.');
})().catch(e=>{console.error(e.message);process.exit(1)});
'@
    $null = Docker @('exec','ai-gateway-harness','node','-e',$check)
    AssertPreserved
} catch {
    if ($changed) {
        $null = Docker @('compose','--project-directory',$root,'stop','harness')
        $null = Docker @('run','--rm','--network','none','--user','1000:1000','--entrypoint','node',
            '--mount',"type=volume,source=$volume,target=/data",
            '--mount',"type=bind,source=$backup,target=/restore,readonly",
            '--mount',"type=bind,source=$restoreScript,target=/restore-ui.mjs,readonly",
            $Expected,'/restore-ui.mjs')
        Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $override -Force
        $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
    }
    throw
}
Write-Output "Harness healthy: $Target"
Write-Output "Gateway, environment, worker configuration and $($before.Count) protected processes unchanged."
Write-Output "Rollback backup: $backup"
