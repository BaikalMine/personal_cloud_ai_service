$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root 'backups/20261105-harness-long-chat-r1'
$adminImage = 'ai-gateway-harness-admin:20261105-long-chat-r1'
$usersImage = 'ai-gateway-harness-users:20261105-long-chat-r1'
function Docker([string[]]$arguments) {
  $out = & docker.exe @arguments
  if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($arguments[0])" }
  return ($out -join "`n")
}
function AssertIdle {
  $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
  $check = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error("idle unavailable");const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
  $null = Docker @('exec','ai-gateway-harness-users','node','-e',$check)
  $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
  if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'Active GPU work; update deferred.' }
}
function Healthy {
  $deadline = [DateTime]::UtcNow.AddMinutes(3)
  do {
    $states = (Docker @('inspect','--format','{{.State.Health.Status}}','ai-gateway-harness','ai-gateway-harness-users')) -split "`n"
    if (@($states | Where-Object { $_ -ne 'healthy' }).Count -eq 0) { return }
    Start-Sleep -Seconds 3
  } while ([DateTime]::UtcNow -lt $deadline)
  throw 'Harness readiness failed.'
}
function SettingsBackup([string]$mode,[string]$kind,[string]$volume) {
  $null = Docker @('run','--rm','--network','none','--user','0:0','--mount',"type=volume,source=$volume,target=/source",'--mount',"type=bind,source=$backup,target=/backup",'--mount',"type=bind,source=$repo/integrations/harness/tools/profile-settings-backup.mjs,target=/settings-backup.mjs,readonly",'--entrypoint','node',$adminImage,'/settings-backup.mjs',$mode,$kind)
}
if (Test-Path -LiteralPath $backup) { throw 'Backup already exists.' }
$config = Get-Content -Raw -LiteralPath $file | ConvertFrom-Json -AsHashtable
$oldAdmin = 'ai-gateway-harness-admin:20261104-mnemon-r3'
$oldUsers = 'ai-gateway-harness-users:20261104-mnemon-r3'
if ($config.services.harness.image -ne $oldAdmin -or $config.services.'harness-users'.image -ne $oldUsers -or (Docker @('inspect','--format','{{.Config.Image}}','ai-gateway-harness')).Trim() -ne $oldAdmin -or (Docker @('inspect','--format','{{.Config.Image}}','ai-gateway-harness-users')).Trim() -ne $oldUsers) { throw 'Unexpected production baseline.' }
if ((Docker @('image','inspect','--format','{{.Id}}',$adminImage)).Trim() -ne 'sha256:a235b9569cb9bab023aca66df33ab3d2f5692c957b322be5ed27737f8557a243' -or (Docker @('image','inspect','--format','{{.Id}}',$usersImage)).Trim() -ne 'sha256:cc4262f1cc367717af66e543c61091bbca9dedeeb0528656b2724de988951e75') { throw 'Candidate image changed.' }
AssertIdle
$protected = Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-harness-ultra','ai-gateway-postgres','ai-gateway-harness-retention')
$native = @(Get-CimInstance Win32_Process | Where-Object { $_.Name -match 'SRBMiner|onezerominer|rigel|miner' -or ($_.Name -eq 'python.exe' -and $_.CommandLine -match 'ComfyUI') } | Select-Object ProcessId,Name,CreationDate)
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$settingsSaved = $false
try {
  AssertIdle
  $null = Docker @('compose','--project-directory',$root,'stop','harness','harness-users')
  foreach ($entry in @(@('ai-access-gateway_harness-data','admin'),@('ai-access-gateway_harness-users-data','users'))) {
    $null = Docker @('run','--rm','--network','none','--user','0:0','--mount',"type=volume,source=$($entry[0]),target=/source,readonly",'--mount',"type=bind,source=$backup,target=/backup",'--entrypoint','sh',$adminImage,'-c',"tar -C /source -czf /backup/$($entry[1])-data.tar.gz . && tar -tzf /backup/$($entry[1])-data.tar.gz >/dev/null")
    SettingsBackup 'snapshot' $entry[1] $entry[0]
  }
  $settingsSaved = $true
  $config.services.harness.image = $adminImage
  $config.services.'harness-users'.image = $usersImage
  [IO.File]::WriteAllText($file,($config | ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
  $null = Docker @('compose','--project-directory',$root,'config','-q')
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users')
  Healthy
  $null = Docker @('exec','-e','MNEMON_PRODUCTION_CHECK=true','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/mnemon-rpc-check.mjs')))
  $verify = @'
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {createRequire} from 'node:module';
const require=createRequire('/opt/harness/package.json');
const p=require('yaml').parse(await readFile(process.env.DSH_HOME+'/profiles/web/cordis.patch.yml','utf8'));
const c=p.find(x=>x.id==='compaction-basic').config;
assert.equal(c.thresholdRatio,0.6);assert.equal(c.retainTokens,24576);
const models=p.find(x=>x.id==='llm-pi-ai').config.providers['ollama-local'].models;
assert.ok(models.some(x=>x.contextWindow===131072&&x.maxTokens===32768));
assert.ok((await readFile('/opt/harness/node_modules/@deepseek-ai/dsh-command-compact/lib/index.js','utf8')).includes('signal: AbortSignal.timeout(15 * 60 * 1000)'));
console.log('Long-chat policy and durable manual compact verified');
'@
  $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$verify)
  if ((Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-harness-ultra','ai-gateway-postgres','ai-gateway-harness-retention')) -cne $protected) { throw 'Protected service changed.' }
  foreach ($old in $native) { $p = Get-CimInstance Win32_Process -Filter "ProcessId=$($old.ProcessId)"; if (!$p -or $p.Name -ne $old.Name -or $p.CreationDate -ne $old.CreationDate) { throw 'Protected native process changed.' } }
  'Long-chat update deployed to administrator and users; mining, ComfyUI and Gateway unchanged.'
} catch {
  $failure = $_
  try {
    $null = Docker @('compose','--project-directory',$root,'stop','harness','harness-users')
    if ($settingsSaved) { SettingsBackup 'restore' 'admin' 'ai-access-gateway_harness-data'; SettingsBackup 'restore' 'users' 'ai-access-gateway_harness-users-data' }
    Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
    $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users'); Healthy
  } catch { Write-Warning "Rollback requires attention: $_" }
  throw $failure
}
