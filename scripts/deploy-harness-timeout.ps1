$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:\ai-access-gateway'
$native = 'C:\ProgramData\AI-Inference-Worker'
$task = 'AI Access Gateway Inference Worker'
$exe = Join-Path $native 'inference-worker.exe'
$candidate = Join-Path $repo 'artifacts/production-release-20261010-harness-timeout-r1/inference-worker.exe'
$override = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root 'backups/harness-timeout-20261010-r2'
$image = 'ai-gateway-harness:0.2.1-alpha.2-rea-timeout-r1'
$expectedImage = 'sha256:d64412e15ed9135f3a5dd68cc9055ab0bc1d18b6ace3ed37bd08cef4357e20be'
$idleCode = Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
function Docker([string[]]$Arguments) {
 $result = & docker.exe @Arguments
 if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($Arguments[0])" }
 return $result
}
function AssertIdle {
 $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases);"
 if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'GPU work active; update deferred.' }
 $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$idleCode)
}
function StopWorker {
 Stop-ScheduledTask -TaskName $task
 for ($i=0;$i -lt 50;$i++) {
  if (!(Get-Process -Name inference-worker -ErrorAction SilentlyContinue)) { return }
  Start-Sleep -Milliseconds 200
 }
 throw 'Worker did not stop; no force termination performed.'
}
function WaitWorker {
 for ($i=0;$i -lt 50;$i++) {
  try { $s=Invoke-RestMethod 'http://192.168.1.86:8096/healthz' -TimeoutSec 2; if ($s.ready -and $s.owned -and $s.ollama_admission) { return } } catch {}
  Start-Sleep -Milliseconds 500
 }
 throw 'Worker readiness failed.'
}
function WaitHarness {
 for ($i=0;$i -lt 45;$i++) {
  if ((Docker @('inspect','--format','{{.State.Health.Status}}','ai-gateway-harness')).Trim() -eq 'healthy') { return }
  Start-Sleep -Seconds 2
 }
 throw 'Harness readiness failed.'
}
$overlay = Get-Content -LiteralPath $override -Raw | ConvertFrom-Json
$container = (Docker @('inspect','ai-gateway-harness') | ConvertFrom-Json)[0]
$modelSetting = @($container.Config.Env | Where-Object { $_.StartsWith('HARNESS_MODELS=') })
if ($modelSetting.Count -ne 1) { throw 'Missing effective Harness model catalog.' }
$models = @($modelSetting[0].Substring('HARNESS_MODELS='.Length) | ConvertFrom-Json)
if (!$models.Count) { throw 'Missing local models.' }
if ($overlay.services.harness.image -ne 'ai-gateway-harness:0.2.1-alpha.2-rea-r4') { throw 'Harness baseline changed.' }
if ((Docker @('image','inspect','--format','{{.Id}}',$image)).Trim() -ne $expectedImage) { throw 'Candidate image changed.' }
if ((Get-FileHash -LiteralPath $exe).Hash -ne '41AA7DA88F7768D53F848168EDB8E750CB82D09E5FFDFFF379EC1F268BD52F9A') { throw 'Worker baseline changed.' }
if (@((Get-ScheduledTask -TaskName $task).Actions).Count -ne 1 -or (Get-ScheduledTask -TaskName $task).Actions.Execute.Replace('\','/') -ne $exe.Replace('\','/')) { throw 'Unexpected worker task.' }
AssertIdle
if (Test-Path -LiteralPath $backup) { throw 'Backup already exists.' }
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $override -Destination (Join-Path $backup 'docker-compose.override.yml')
Copy-Item -LiteralPath $exe -Destination (Join-Path $backup 'inference-worker.exe')
$null = Docker @('cp','ai-gateway-harness:/data/dsh/profiles/web/cordis.patch.yml',(Join-Path $backup 'cordis.patch.yml'))
$gateway = (Docker @('inspect','--format','{{.Id}}','ai-access-gateway')).Trim()
$envHash = (Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash
$configHash = (Get-FileHash -LiteralPath (Join-Path $native 'config.json')).Hash
$protected = @(Get-CimInstance Win32_Process | Where-Object { $_.Name -match 'miner|ollama|rigel|t-rex' -or $_.Name -in @('python.exe','mining-agent.exe') } | Select-Object ProcessId,CreationDate)
$changed = $false
try {
 AssertIdle
 $null = Docker @('compose','--project-directory',$root,'stop','harness')
 $changed = $true
 StopWorker
 Copy-Item -LiteralPath $candidate -Destination $exe -Force
 Start-ScheduledTask -TaskName $task
 WaitWorker
 $overlay.services.harness.image = $image
 $models = @($models | Where-Object id -ne 'huihui_ai/Qwen3.8-abliterated:27b-q8_0')
 if (!($models | Where-Object id -eq 'huihui_ai/Qwen3.8-abliterated:27b-q6_K')) {
  $models += [pscustomobject]@{id='huihui_ai/Qwen3.8-abliterated:27b-q6_K';name='Qwen 27B Q6';contextWindow=131072}
 }
 $overlay.services.harness.environment.HARNESS_MODELS = ConvertTo-Json -InputObject $models -Compress -Depth 20
 [IO.File]::WriteAllText($override,($overlay | ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null = Docker @('compose','--project-directory',$root,'config','-q')
 $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
 WaitHarness
} catch {
 $failure = $_
 if ($changed) {
  $null = Docker @('compose','--project-directory',$root,'stop','harness')
  StopWorker
  Copy-Item -LiteralPath (Join-Path $backup 'inference-worker.exe') -Destination $exe -Force
  Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $override -Force
  $null = Docker @('run','--rm','--network','none','--user','1000:1000','--entrypoint','node',
   '--mount','type=volume,source=ai-access-gateway_harness-data,target=/data',
   '--mount',"type=bind,source=$(Join-Path $backup 'cordis.patch.yml'),target=/restore/cordis.patch.yml,readonly",
   '--mount',"type=bind,source=$(Join-Path $PSScriptRoot 'restore-harness-model-profile.mjs'),target=/restore-profile.mjs,readonly",
   'ai-gateway-harness:0.2.1-alpha.2-rea-r4','/restore-profile.mjs')
  Start-ScheduledTask -TaskName $task
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
 }
 throw $failure
}
if ((Docker @('inspect','--format','{{.Id}}','ai-access-gateway')).Trim() -ne $gateway -or
 (Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash -ne $envHash -or
 (Get-FileHash -LiteralPath (Join-Path $native 'config.json')).Hash -ne $configHash) { throw 'Unrelated configuration changed.' }
$now = @(Get-CimInstance Win32_Process | Select-Object ProcessId,CreationDate)
foreach ($p in $protected) { if (!($now | Where-Object { $_.ProcessId -eq $p.ProcessId -and $_.CreationDate -eq $p.CreationDate })) { throw 'Unrelated process changed.' } }
'Harness REA timeout, native tools and Q6 catalog deployed; miner and ComfyUI preserved.'
