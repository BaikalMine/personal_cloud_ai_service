$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$configPath = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root 'backups/20261104-harness-plugin-ru-r1'
$oldImage = 'ai-gateway-harness:0.2.1-rc.5-build-r1'
$newImage = 'ai-gateway-harness:rc5-plugin-ru-r1'
function Docker([string[]]$ArgsList) {
  $result = & docker.exe @ArgsList
  if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($ArgsList[0])" }
  return ($result -join "`n")
}
function CheckIdle {
  $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
  if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'GPU work active; update deferred.' }
  $code = Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')
  $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$code)
  $imageCheck = 'import sqlite3; print(sqlite3.connect("file:/data/jobs.sqlite3?mode=ro",uri=True).execute("SELECT count(*) FROM jobs WHERE state NOT IN (\x27completed\x27,\x27failed\x27,\x27cancelled\x27)").fetchone()[0])'
  if ((Docker @('exec','ai-gateway-harness-ultra','python3','-c',$imageCheck)).Trim() -ne '0') { throw 'Harness image work active; update deferred.' }
}
function Healthy {
  $deadline = [DateTime]::UtcNow.AddMinutes(2)
  do {
    if ((Docker @('inspect','--format','{{.State.Health.Status}}','ai-gateway-harness')).Trim() -eq 'healthy') { return }
    Start-Sleep -Seconds 2
  } while ([DateTime]::UtcNow -lt $deadline)
  throw 'Harness readiness failed.'
}
if (Test-Path -LiteralPath $backup) { throw 'Backup directory already exists; refusing overwrite.' }
$config = Get-Content -Raw -LiteralPath $configPath | ConvertFrom-Json
if ($config.services.harness.image -ne $oldImage) { throw 'Production image baseline changed.' }
if ((Docker @('image','inspect','--format','{{.Id}}',$newImage)).Trim() -ne 'sha256:a27b151f7c7e0125b53dfe6904fb2e912ea23e6490af7b498a45cb3bcb1cec6f') { throw 'Tested image changed.' }
CheckIdle
$null = New-Item -ItemType Directory -Path $backup
Copy-Item -LiteralPath $configPath -Destination (Join-Path $backup 'docker-compose.override.yml')
$stopped = $false; $changed = $false
try {
  CheckIdle
  $stopped = $true
  $null = Docker @('compose','--project-directory',$root,'stop','harness')
  $null = Docker @('run','--rm','--network','none','--user','0:0','--mount','type=volume,source=ai-access-gateway_harness-data,target=/source,readonly','--mount',"type=bind,source=$backup,target=/backup",'--entrypoint','sh',$newImage,'-c','tar -C /source -czf /backup/admin-data.tar.gz . && tar -tzf /backup/admin-data.tar.gz >/dev/null')
  if ((Get-Item -LiteralPath (Join-Path $backup 'admin-data.tar.gz')).Length -lt 100) { throw 'Backup incomplete.' }
  $config.services.harness.image = $newImage
  $temp = "$configPath.plugin-ru.tmp"
  [IO.File]::WriteAllText($temp, ($config | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))
  Move-Item -LiteralPath $temp -Destination $configPath -Force
  $changed = $true
  $null = Docker @('compose','--project-directory',$root,'config','-q')
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
  Healthy
  [pscustomobject]@{ deployedAt = [DateTime]::UtcNow.ToString('o'); image = $newImage; backup = $backup } | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $backup 'deployment.json') -Encoding utf8
  'Harness plugin translations deployed.'
} catch {
  $failure = $_
  if ($stopped) {
    try {
      $null = Docker @('compose','--project-directory',$root,'stop','harness')
      if ($changed) { Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $configPath -Force }
      $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
      Healthy
    } catch { Write-Error "Rollback requires attention: $_" -ErrorAction Continue }
  }
  throw $failure
}
