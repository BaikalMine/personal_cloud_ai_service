[CmdletBinding()]
param([switch]$Execute)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if (!$Execute) { throw 'Explicit -Execute is required.' }
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root ('backups/harness-memory-selection-' + [DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss-fff'))
$baseline = @{
  harness = 'sha256:2ca2401d368df579771c01fb3d3f2a9308ffdf0ffb7d5d8d154497d61c765de5'
  'harness-users' = 'sha256:f11edf07188a8e1fa277031c52d0263262578e91be9b47ae1597e7f44931bb07'
}
$candidate = @{
  harness = 'sha256:fd9a942f293e28890b65ee39c609e67603bee6f5efded20f2de47cc15faeb531'
  'harness-users' = 'sha256:bb091e5f3cb1a3e42a42f98b1adc46389fdd31292ce5a2a5c6426afb7bc1deeb'
}
$tags = @{
  harness = 'ai-gateway-harness-admin:20261111-selection-r2'
  'harness-users' = 'ai-gateway-harness-users:20261111-selection-r3'
}
function Docker([string[]]$Arguments) {
  $result = & docker.exe @Arguments
  if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($Arguments[0])" }
  return ($result -join "`n")
}
function AssertIdle {
  $admin = Docker @('exec', 'ai-gateway-harness', 'node', '--input-type=module', '-e', (Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
  if (($admin | ConvertFrom-Json).running -ne 0) { throw 'Active admin task; deployment deferred.' }
  $probe = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error();const x=await r.json();console.log(JSON.stringify({running:x.running}));process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
  $users = Docker @('exec', 'ai-gateway-harness-users', 'node', '-e', $probe)
  if (($users | ConvertFrom-Json).running -ne 0) { throw 'Active user task; deployment deferred.' }
  $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
  if ((Docker @('exec', 'ai-gateway-postgres', 'psql', '-U', 'ai_gateway', '-d', 'ai_gateway', '-At', '-c', $sql)).Trim() -ne '0') { throw 'Active GPU work; deployment deferred.' }
  Write-Output 'Idle confirmed: admin=0 users=0 GPU-work=0.'
}
function AssertHealthy {
  $end = [DateTime]::UtcNow.AddMinutes(3)
  do {
    $states = (Docker @('inspect', '--format', '{{.State.Health.Status}}', 'ai-gateway-harness', 'ai-gateway-harness-users')) -split "`n"
    if ($states.Count -eq 2 -and @($states | Where-Object { $_ -ne 'healthy' }).Count -eq 0) { return }
    Start-Sleep -Seconds 3
  } while ([DateTime]::UtcNow -lt $end)
  throw 'Harness readiness failed.'
}
function Inspect([string]$Name) {
  return (Docker @('inspect', $Name) | ConvertFrom-Json -DateKind String)[0]
}
function MountSnapshot($Container) {
  return (@($Container.Mounts | Sort-Object Destination | Select-Object Type, Name, Source, Destination, Driver, Mode, RW, Propagation) | ConvertTo-Json -Depth 10 -Compress)
}
$cfg = Get-Content -Raw -LiteralPath $file | ConvertFrom-Json -AsHashtable -DateKind String
$configHash = (Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash
$mounts = @{}
$profiles = @{}
$effectiveUsers = @{ harness='1000:1000'; 'harness-users'='0:0' }
$profileProbe = @'
const fs=require('node:fs'),path=require('node:path'),crypto=require('node:crypto');
const home=process.env.DSH_HOME;
const roots=home?[home]:[];
if(fs.existsSync('/data/users'))roots.push(...fs.readdirSync('/data/users',{withFileTypes:true}).filter(x=>x.isDirectory()&&!x.isSymbolicLink()).map(x=>path.join('/data/users',x.name,'dsh')));
const rows=[];
for(const root of roots.sort())for(const name of ['package.json','cordis.patch.yml']){
 const file=path.join(root,'profiles/web',name);
 try{if(fs.lstatSync(file).isSymbolicLink())throw Error('Profile symlink');rows.push([file,crypto.createHash('sha256').update(fs.readFileSync(file)).digest('hex')]);}
 catch(e){if(e.code!=='ENOENT')throw e;rows.push([file,'absent']);}
}
console.log(crypto.createHash('sha256').update(JSON.stringify(rows)).digest('hex'));
'@
foreach ($name in $baseline.Keys) {
  $current = Inspect "ai-gateway-$name"
  if ($cfg.services[$name].image -ne $baseline[$name] -or $current.Image -ne $baseline[$name] -or !$current.State.Running) { throw "Unexpected baseline: $name" }
  if ($current.Config.User -cne $effectiveUsers[$name]) { throw "Unexpected effective user: $name" }
  if ((Docker @('image', 'inspect', '--format', '{{.Id}}', $tags[$name])).Trim() -ne $candidate[$name]) { throw "Candidate tag changed: $name" }
  if ((Docker @('image', 'inspect', '--format', '{{.Config.User}}', $candidate[$name])).Trim() -ne 'node') { throw "Unexpected candidate user: $name" }
  $mounts[$name] = MountSnapshot $current
  $profiles[$name] = (Docker @('exec', "ai-gateway-$name", 'node', '-e', $profileProbe)).Trim()
}
AssertIdle
$protected = Docker @('inspect', '--format', '{{.Id}} {{.Image}} {{.State.StartedAt}}', 'ai-access-gateway', 'ai-gateway-postgres', 'ai-gateway-harness-ultra', 'ai-gateway-harness-retention')
$native = @(Get-CimInstance Win32_Process | Where-Object { $_.Name -match 'SRBMiner|onezerominer|rigel|lolMiner' -or ($_.Name -eq 'python.exe' -and $_.CommandLine -match 'ComfyUI[\\/]main\.py') } | Select-Object ProcessId, Name, CreationDate)
$null = New-Item -ItemType Directory -Path $backup
$acl = [Security.AccessControl.DirectorySecurity]::new()
$acl.SetAccessRuleProtection($true, $false)
foreach ($sid in @([Security.Principal.WindowsIdentity]::GetCurrent().User.Value, 'S-1-5-18', 'S-1-5-32-544')) {
  $identity = [Security.Principal.SecurityIdentifier]::new($sid)
  $rule = [Security.AccessControl.FileSystemAccessRule]::new($identity, 'FullControl', 'ContainerInherit,ObjectInherit', 'None', 'Allow')
  $acl.AddAccessRule($rule)
}
Set-Acl -LiteralPath $backup -AclObject $acl
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$changed = $false
$stopped = $false
$archives = @{}
try {
  AssertIdle
  if ((Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash -ne $configHash) { throw 'Compose changed concurrently.' }
  foreach ($name in $candidate.Keys) { $cfg.services[$name].image = $candidate[$name] }
  $stopped = $true
  $null = Docker @('compose', '--project-directory', $root, 'stop', '--timeout', '30', 'harness', 'harness-users')
  foreach ($name in $candidate.Keys) {
    $state = Inspect "ai-gateway-$name"
    if ($state.State.Running) { throw 'Harness writer has not stopped.' }
    $archive = "$name-data.tar"
    $null = Docker @('run', '--rm', '--network', 'none', '--read-only', '--user', '0:0',
      '--volumes-from', "ai-gateway-${name}:ro", '--mount', "type=bind,source=$backup,target=/backup",
      '--entrypoint', 'tar', $candidate[$name], '-cf', "/backup/$archive", '-C', '/data', '.')
    $archivePath = Join-Path $backup $archive
    if ((Get-Item -LiteralPath $archivePath).Length -lt 1024) { throw 'Incomplete private data backup.' }
    $null = Docker @('run', '--rm', '--network', 'none', '--read-only',
      '--mount', "type=bind,source=$backup,target=/backup,readonly", '--entrypoint', 'sh',
      $candidate[$name], '-c', "tar -tf /backup/$archive > /dev/null")
    $archives[$name] = @{ file=$archive; bytes=(Get-Item -LiteralPath $archivePath).Length; sha256=(Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash }
  }
  $changed = $true
  [IO.File]::WriteAllText($file, ($cfg | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))
  $null = Docker @('compose', '--project-directory', $root, 'config', '-q')
  $null = Docker @('compose', '--project-directory', $root, 'up', '-d', '--no-deps', '--pull', 'never', 'harness', 'harness-users')
  AssertHealthy
  $probe = @'
import fs from 'node:fs';
import vm from 'node:vm';
import {pathToFileURL} from 'node:url';
const p='/opt/harness/node_modules/@ai-gateway/harness-ui/';
const client=fs.readFileSync(p+'client.js','utf8');new vm.Script(client);
for(const value of ['installTextSelectionBoundary', 'disposeSelection', 'TEXT_SELECTION_START', "sidebarRightTabs.register", "kind='gateway-memory'", "mode==='mnemon'", "mode==='summary'", "useState('facts')", "entriesOfSlot('main')", "selectPanel('mnemon')", 'chatMemoryReadPages', 'includeRevision:true']) {
  if(!client.includes(value))throw Error('Missing memory feature');
}
if(client.includes('gateway.chat-memory-open')||client.includes('function MemoryLauncher'))throw Error('Old memory launcher remains');
const index=fs.readFileSync(p+'index.mjs','utf8');
for(const value of ['registerEditPolicy(ctx)','registerPreciseEditTool(ctx','registerNarrationRecovery(ctx)'])if(!index.includes(value))throw Error('Missing backend registration');
for(const name of ['chat-memory-search.mjs','chat-memory-sources.mjs','chat-memory-awareness.mjs'])if(!fs.existsSync(p+name))throw Error('Missing graph memory module');
const store=fs.readFileSync(p+'chat-memory-store.mjs','utf8');
for(const text of ['CREATE TABLE IF NOT EXISTS relations','relations_from','relations_to'])if(!store.includes(text))throw Error('Missing durable graph schema');
const policy=fs.readFileSync(p+'edit-policy.mjs','utf8');
if(!policy.includes('gateway:edit-policy')||!policy.includes('ollama-local'))throw Error('Missing local edit policy');
const memory=fs.readFileSync(p+'chat-memory-tools.mjs','utf8');
for(const value of ['gateway:chat-memory-update','expected_text',"args.action === 'update'"])if(!memory.includes(value))throw Error('Missing atomic memory update');
const recovery=await import(pathToFileURL(p+'narration-recovery.mjs'));
const classifier=await import(pathToFileURL(p+'narrated-edit.mjs'));
const precise=await import(pathToFileURL(p+'precise-edit-tool.mjs'));
if(typeof recovery.registerNarrationRecovery!=='function'||typeof precise.registerPreciseEditTool!=='function')throw Error('Missing tools');
if(!classifier.detectNarratedEdit('Replace alpha in synthetic.md.','I will replace the final block in synthetic.md.'))throw Error('Recovery classifier probe failed');
const assets='/opt/harness/node_modules/@deepseek-ai/dsh-web-frontend/dist/assets/';
const entries=fs.readdirSync(assets).filter(n=>/^index-gw-[a-f0-9]+\.js$/.test(n));
if(entries.length!==1||!fs.readFileSync(assets+entries[0],'utf8').includes('gatewayWordDiff'))throw Error('Missing native word diff');
const review=fs.readFileSync('/opt/harness/node_modules/@deepseek-ai/dsh-client-ui-deliverables/lib/client.js','utf8');
if(!review.includes('gatewayWordDiff'))throw Error('Missing Review word diff');
console.log(JSON.stringify({selectionBoundary:true,memoryGraph:true,memory:true,atomicUpdate:true,liveMemory:true,preciseEdits:true,narrationRecovery:true,wordDiff:true,review:true,frontend:entries[0]}));
'@
  foreach ($name in $candidate.Keys) {
    $current = Inspect "ai-gateway-$name"
    if ($current.Image -ne $candidate[$name]) { throw "Image mismatch: $name" }
    if ($current.Config.User -cne $effectiveUsers[$name]) { throw "Effective user mismatch: $name" }
    if ((MountSnapshot $current) -cne $mounts[$name]) { throw "Mount bindings mismatch: $name" }
    if ((Docker @('exec', "ai-gateway-$name", 'node', '-e', $profileProbe)).Trim() -cne $profiles[$name]) { throw "Private profile changed unexpectedly: $name" }
    $features = Docker @('exec', "ai-gateway-$name", 'node', '--input-type=module', '-e', $probe)
    Write-Output "$name features: $features"
  }
  if ((Docker @('inspect', '--format', '{{.Id}} {{.Image}} {{.State.StartedAt}}', 'ai-access-gateway', 'ai-gateway-postgres', 'ai-gateway-harness-ultra', 'ai-gateway-harness-retention')) -cne $protected) { throw 'Protected service changed.' }
  foreach ($process in $native) {
    $current = Get-CimInstance Win32_Process -Filter "ProcessId=$($process.ProcessId)"
    if (!$current -or $current.Name -ne $process.Name -or $current.CreationDate -ne $process.CreationDate) { throw 'Protected native process changed.' }
  }
  $status = (Invoke-WebRequest 'https://ai.neurodock.ru/readyz' -TimeoutSec 30).StatusCode
  if ($status -ne 200) { throw 'Public readiness failed.' }
  $receipt = @{ private_data_archives=$archives; workspace_files_untouched=$true; live_chat_inference_not_run=$true; release='20261111-memory-selection-r2'; deployed_at=[DateTime]::UtcNow.ToString('o'); images=$candidate; backup=$backup; health='healthy'; protected_services_unchanged=$true; native_processes_unchanged=$true; mounts_unchanged=$true }
  [IO.File]::WriteAllText((Join-Path $backup 'deployment.json'), ($receipt | ConvertTo-Json -Depth 10), [Text.UTF8Encoding]::new($false))
  "Updated admin and users. Backup: $backup"
} catch {
  $failure = $_
  if ($changed -or $stopped) {
    try {
      Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
      $null = Docker @('compose', '--project-directory', $root, 'up', '-d', '--no-deps', '--pull', 'never', 'harness', 'harness-users')
      AssertHealthy
      foreach ($name in $baseline.Keys) {
        $restored = Inspect "ai-gateway-$name"
        if ($restored.Image -ne $baseline[$name] -or $restored.Config.User -cne $effectiveUsers[$name] -or (MountSnapshot $restored) -cne $mounts[$name]) { throw 'Rollback identity or mount verification failed.' }
      }
    } catch { Write-Warning 'Automatic rollback requires operator attention.' }
  }
  Write-Warning 'Private /data archives were not restored automatically. Image rollback alone is not certified for graph-memory writes; preserve current data and use the backup only after explicit review.'
  throw $failure
}


