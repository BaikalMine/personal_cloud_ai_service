$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root ('backups/harness-memory-ui-' + [DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss'))
$old = @{ harness = 'ai-gateway-harness-admin:20261109-long-stream-r1'; 'harness-users' = 'ai-gateway-harness-users:20261109-long-stream-r1' }
$new = @{ harness = 'ai-gateway-harness-admin:20261109-memory-ui-r1'; 'harness-users' = 'ai-gateway-harness-users:20261109-memory-ui-r1' }
$sha = @{ harness = 'sha256:c4b329fc3d2419ca94c6c062733394fbb4f91150196cf25db50f13d57d03fb20'; 'harness-users' = 'sha256:a6f63ad30469935376ac308145a95f0a96c64618c19ea5d758ff254b58d7dd21' }
function Docker([string[]]$argsList) {
  $result = & docker.exe @argsList
  if ($LASTEXITCODE -ne 0) { throw "Docker failed: $($argsList[0])" }
  return ($result -join "`n")
}
function AssertIdle {
  $null = Docker @('exec', 'ai-gateway-harness', 'node', '--input-type=module', '-e', (Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
  $check = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error();const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
  $null = Docker @('exec', 'ai-gateway-harness-users', 'node', '-e', $check)
  $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
  if ((Docker @('exec', 'ai-gateway-postgres', 'psql', '-U', 'ai_gateway', '-d', 'ai_gateway', '-At', '-c', $sql)).Trim() -ne '0') { throw 'GPU work active; update deferred.' }
}
function AssertHealthy {
  $end = [DateTime]::UtcNow.AddMinutes(3)
  do {
    $status = (Docker @('inspect', '--format', '{{.State.Health.Status}}', 'ai-gateway-harness', 'ai-gateway-harness-users')) -split "`n"
    if (@($status | Where-Object { $_ -ne 'healthy' }).Count -eq 0) { return }
    Start-Sleep -Seconds 3
  } while ([DateTime]::UtcNow -lt $end)
  throw 'Harness readiness failed.'
}
$cfg = Get-Content -Raw -LiteralPath $file | ConvertFrom-Json -AsHashtable
foreach ($name in $old.Keys) {
  if ($cfg.services[$name].image -ne $old[$name] -or (Docker @('inspect', '--format', '{{.Config.Image}}', "ai-gateway-$name")).Trim() -ne $old[$name]) { throw "Unexpected baseline: $name" }
  if ((Docker @('image', 'inspect', '--format', '{{.Id}}', $new[$name])).Trim() -ne $sha[$name]) { throw "Candidate changed: $name" }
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
  foreach ($name in $new.Keys) { $cfg.services[$name].image = $new[$name] }
  $changed = $true
  [IO.File]::WriteAllText($file, ($cfg | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))
  $null = Docker @('compose', '--project-directory', $root, 'config', '-q')
  $null = Docker @('compose', '--project-directory', $root, 'up', '-d', '--no-deps', 'harness', 'harness-users')
  AssertHealthy
  foreach ($name in $new.Keys) {
    $check = 'const fs=require("node:fs");const p="/opt/harness/node_modules/@ai-gateway/harness-ui/";const s=fs.readFileSync(p+"index.mjs","utf8");for(const n of ["registerChatMemoryHttp(scope)","registerGoalContext(scope)"])if(!s.includes(n))throw Error("Registration missing");for(const n of ["chat-memory-http.mjs","goal-context.mjs"])if(!fs.existsSync(p+n))throw Error("Module missing");'
    $null = Docker @('exec', "ai-gateway-$name", 'node', '-e', $check)
  }
  if ((Docker @('inspect', '--format', '{{.Id}} {{.Image}} {{.State.StartedAt}}', 'ai-access-gateway', 'ai-gateway-postgres', 'ai-gateway-harness-ultra', 'ai-gateway-harness-retention')) -cne $protected) { throw 'Protected service changed.' }
  foreach ($process in $native) {
    $current = Get-CimInstance Win32_Process -Filter "ProcessId=$($process.ProcessId)"
    if (!$current -or $current.Name -ne $process.Name -or $current.CreationDate -ne $process.CreationDate) { throw 'Protected native process changed.' }
  }
  "Updated. Config backup: $backup"
} catch {
  $failure = $_
  if ($changed) {
    try {
      Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
      $null = Docker @('compose', '--project-directory', $root, 'up', '-d', '--no-deps', 'harness', 'harness-users')
      AssertHealthy
    } catch { Write-Warning "Rollback requires attention: $_" }
  }
  throw $failure
}
