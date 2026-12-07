[CmdletBinding()]
param([switch]$Execute)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if (!$Execute) { throw 'Explicit -Execute is required.' }
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root ('backups/harness-narration-recovery-' + [DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss-fff'))
$baseline = @{
  harness = 'sha256:78caa347a4a26530e0cd0e040019f15c275969ab194d7b6e8223e166b52a90e0'
  'harness-users' = 'sha256:2607aa02791523b4db109c97c82058a3a69804c07a2d97d75a64b5501c9355ea'
}
$candidate = @{
  harness = 'sha256:2ca2401d368df579771c01fb3d3f2a9308ffdf0ffb7d5d8d154497d61c765de5'
  'harness-users' = 'sha256:f11edf07188a8e1fa277031c52d0263262578e91be9b47ae1597e7f44931bb07'
}
$tags = @{
  harness = 'ai-gateway-harness-admin:20261111-narration-recovery-r3'
  'harness-users' = 'ai-gateway-harness-users:20261111-narration-recovery-r3'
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
foreach ($name in $baseline.Keys) {
  $current = Inspect "ai-gateway-$name"
  if ($cfg.services[$name].image -ne $baseline[$name] -or $current.Image -ne $baseline[$name] -or !$current.State.Running) { throw "Unexpected baseline: $name" }
  if ((Docker @('image', 'inspect', '--format', '{{.Id}}', $tags[$name])).Trim() -ne $candidate[$name]) { throw "Candidate tag changed: $name" }
  if ((Docker @('image', 'inspect', '--format', '{{.Config.User}}', $candidate[$name])).Trim() -ne 'node') { throw "Unexpected candidate user: $name" }
  $mounts[$name] = MountSnapshot $current
}
AssertIdle
$protected = Docker @('inspect', '--format', '{{.Id}} {{.Image}} {{.State.StartedAt}}', 'ai-access-gateway', 'ai-gateway-postgres', 'ai-gateway-harness-ultra', 'ai-gateway-harness-retention')
$native = @(Get-CimInstance Win32_Process | Where-Object { $_.Name -match 'SRBMiner|onezerominer|rigel|lolMiner' -or ($_.Name -eq 'python.exe' -and $_.CommandLine -match 'ComfyUI[\\/]main\.py') } | Select-Object ProcessId, Name, CreationDate)
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$changed = $false
try {
  AssertIdle
  if ((Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash -ne $configHash) { throw 'Compose changed concurrently.' }
  foreach ($name in $candidate.Keys) { $cfg.services[$name].image = $candidate[$name] }
  $changed = $true
  [IO.File]::WriteAllText($file, ($cfg | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))
  $null = Docker @('compose', '--project-directory', $root, 'config', '-q')
  AssertIdle
  $null = Docker @('compose', '--project-directory', $root, 'up', '-d', '--no-deps', '--pull', 'never', 'harness', 'harness-users')
  AssertHealthy
  $probe = @'
import fs from 'node:fs';
import vm from 'node:vm';
import {pathToFileURL} from 'node:url';
const p='/opt/harness/node_modules/@ai-gateway/harness-ui/';
const client=fs.readFileSync(p+'client.js','utf8');new vm.Script(client);
for(const value of ["sidebarRightTabs.register", "kind='gateway-memory'", "mode==='mnemon'", "mode==='summary'", "useState('facts')", "entriesOfSlot('main')", "selectPanel('mnemon')", 'chatMemoryReadPages', 'includeRevision:true']) {
  if(!client.includes(value))throw Error('Missing memory feature');
}
if(client.includes('gateway.chat-memory-open')||client.includes('function MemoryLauncher'))throw Error('Old memory launcher remains');
const index=fs.readFileSync(p+'index.mjs','utf8');
for(const value of ['registerEditPolicy(ctx)','registerPreciseEditTool(ctx','registerNarrationRecovery(ctx)'])if(!index.includes(value))throw Error('Missing backend registration');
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
console.log(JSON.stringify({memory:true,atomicUpdate:true,liveMemory:true,preciseEdits:true,narrationRecovery:true,wordDiff:true,review:true,frontend:entries[0]}));
'@
  foreach ($name in $candidate.Keys) {
    $current = Inspect "ai-gateway-$name"
    if ($current.Image -ne $candidate[$name]) { throw "Image mismatch: $name" }
    if ((MountSnapshot $current) -cne $mounts[$name]) { throw "Mount bindings mismatch: $name" }
    $features = Docker @('exec', "ai-gateway-$name", 'node', '--input-type=module', '-e', $probe)
    Write-Output "$name features: $features"
  }
  if ((Docker @('inspect', '--format', '{{.Id}} {{.Image}} {{.State.StartedAt}}', 'ai-access-gateway', 'ai-gateway-postgres', 'ai-gateway-harness-ultra', 'ai-gateway-harness-retention')) -cne $protected) { throw 'Protected service changed.' }
  foreach ($process in $native) {
    $current = Get-CimInstance Win32_Process -Filter "ProcessId=$($process.ProcessId)"
    if (!$current -or $current.Name -ne $process.Name -or $current.CreationDate -ne $process.CreationDate) { throw 'Protected native process changed.' }
  }
  $receipt = @{ release='20261111-narration-recovery-r3'; deployed_at=[DateTime]::UtcNow.ToString('o'); images=$candidate; backup=$backup; health='healthy'; protected_services_unchanged=$true; native_processes_unchanged=$true; mounts_unchanged=$true }
  [IO.File]::WriteAllText((Join-Path $backup 'deployment.json'), ($receipt | ConvertTo-Json -Depth 10), [Text.UTF8Encoding]::new($false))
  "Updated admin and users. Backup: $backup"
} catch {
  $failure = $_
  if ($changed) {
    try {
      Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
      $null = Docker @('compose', '--project-directory', $root, 'up', '-d', '--no-deps', '--pull', 'never', 'harness', 'harness-users')
      AssertHealthy
    } catch { Write-Warning 'Automatic rollback requires operator attention.' }
  }
  throw $failure
}
