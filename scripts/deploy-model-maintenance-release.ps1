$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$path = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root 'backups/20261104-model-maintenance-r1'
$release = Join-Path $repo 'artifacts/production-release-20261104-model-maintenance-r1'
function Docker([string[]]$a) { $out = & docker.exe @a; if ($LASTEXITCODE -ne 0) { throw "Docker failed: $($a[0])" }; return ($out -join "`n") }
function AssertIdle {
  $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
  if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'Active GPU work; deployment deferred.' }
  $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
  $check = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error("idle unavailable");const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
  $null = Docker @('exec','ai-gateway-harness-users','node','-e',$check)
  $imageCheck = @'
import sqlite3
print(sqlite3.connect('file:/data/jobs.sqlite3?mode=ro',uri=True).execute("SELECT count(*) FROM jobs WHERE state NOT IN ('completed','failed','cancelled')").fetchone()[0])
'@
  if ((Docker @('exec','ai-gateway-harness-ultra','python3','-c',$imageCheck)).Trim() -ne '0') { throw 'Active image work; deployment deferred.' }
}
function Healthy {
  $deadline = [DateTime]::UtcNow.AddMinutes(3)
  do {
    $states = @(Docker @('inspect','--format','{{.State.Health.Status}}','ai-access-gateway','ai-gateway-harness','ai-gateway-harness-users'))
    if (($states -split "`n" | Where-Object { $_ -ne 'healthy' }).Count -eq 0) { return }
    Start-Sleep -Seconds 3
  } while ([DateTime]::UtcNow -lt $deadline)
  throw 'Services did not become healthy.'
}
if (Test-Path -LiteralPath $backup) { throw 'Backup already exists.' }
$cfg = Get-Content -Raw -LiteralPath $path | ConvertFrom-Json -AsHashtable
$old = @{app='ai-gateway-ready:20261104-harness-stream-observer-r1';harness='ai-gateway-harness:20261104-enter-r1';'harness-users'='ai-gateway-harness-users:20261104-multiline-stream-r2'}
foreach ($key in $old.Keys) { if ($cfg.services.$key.image -ne $old[$key]) { throw "Unexpected $key image" } }
$build = Get-Content -Raw (Join-Path $release 'build.json') | ConvertFrom-Json -AsHashtable
if ((Docker @('image','inspect','--format','{{.Id}}',$build.image)).Trim() -ne $build.id) { throw 'Gateway image changed.' }
foreach ($entry in $build.sha256.GetEnumerator()) { if ((Get-FileHash -LiteralPath (Join-Path (Join-Path $release 'source') $entry.Key) -Algorithm SHA256).Hash.ToLowerInvariant() -ne $entry.Value) { throw 'Release source changed.' } }
AssertIdle
$protected = Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-gateway-postgres','ai-gateway-harness-ultra','ai-gateway-harness-retention')
$miners = @(Get-CimInstance Win32_Process | Where-Object { $_.Name -match 'SRBMiner|onezerominer|rigel|miner' } | Select-Object ProcessId,Name,CreationDate)
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $path -Destination (Join-Path $backup 'docker-compose.override.yml')
try {
  AssertIdle
  $null = Docker @('compose','--project-directory',$root,'stop','harness','harness-users')
  foreach ($entry in @(@('ai-access-gateway_harness-data','admin-data.tar.gz'),@('ai-access-gateway_harness-users-data','users-data.tar.gz'))) {
    $null = Docker @('run','--rm','--network','none','--user','0:0','--mount',"type=volume,source=$($entry[0]),target=/source,readonly",'--mount',"type=bind,source=$backup,target=/backup",'--entrypoint','sh','ai-gateway-harness-admin:20261104-edit-recovery-r1','-c',"tar -C /source -czf /backup/$($entry[1]) . && tar -tzf /backup/$($entry[1]) >/dev/null")
    if ((Get-Item -LiteralPath (Join-Path $backup $entry[1])).Length -lt 100) { throw 'Harness backup incomplete.' }
  }
  $cfg.services.app.image = $build.image
  $cfg.services.harness.image = 'ai-gateway-harness-admin:20261104-edit-recovery-r1'
  $cfg.services.'harness-users'.image = 'ai-gateway-harness-users:20261104-edit-recovery-r1'
  [IO.File]::WriteAllText($path,($cfg | ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
  $null = Docker @('compose','--project-directory',$root,'config','-q')
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app','harness','harness-users')
  Healthy
  if ((Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-gateway-postgres','ai-gateway-harness-ultra','ai-gateway-harness-retention')) -cne $protected) { throw 'Protected service changed.' }
  foreach ($oldMiner in $miners) { $p = Get-CimInstance Win32_Process -Filter "ProcessId=$($oldMiner.ProcessId)"; if (!$p -or $p.Name -ne $oldMiner.Name -or $p.CreationDate -ne $oldMiner.CreationDate) { throw 'Miner process changed.' } }
  'Gateway and Harness updated successfully.'
} catch {
  $failure = $_
  Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $path -Force
  try { $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app','harness','harness-users'); Healthy } catch { Write-Warning "Rollback requires attention: $_" }
  throw $failure
}
