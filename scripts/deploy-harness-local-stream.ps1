$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$configPath = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root 'backups/20261104-harness-local-stream-r3'
$oldImage = 'ai-gateway-harness:20261104-stream-idle-r1'
$newImage = 'ai-gateway-harness:20261104-local-stream-r3'
$expected = 'sha256:69a3ff8fad5c49e89c986aa97b2d5d124a4b3ebb1b66386a79053bde4b193ea4'
function Docker([string[]]$argsList) {
  $result = & docker.exe @argsList
  if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($argsList[0])" }
  return ($result -join "`n")
}
function AssertIdle {
  $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
  if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'Active GPU work; deployment deferred.' }
  $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
  $check = @'
import sqlite3
print(sqlite3.connect('file:/data/jobs.sqlite3?mode=ro',uri=True).execute("SELECT count(*) FROM jobs WHERE state NOT IN ('completed','failed','cancelled')").fetchone()[0])
'@
  if ((Docker @('exec','ai-gateway-harness-ultra','python3','-c',$check)).Trim() -ne '0') { throw 'Active image work; deployment deferred.' }
}
function Healthy {
  $deadline = [DateTime]::UtcNow.AddMinutes(2)
  do {
    if ((Docker @('inspect','--format','{{.State.Health.Status}}','ai-gateway-harness')).Trim() -eq 'healthy') { return }
    Start-Sleep -Seconds 2
  } while ([DateTime]::UtcNow -lt $deadline)
  throw 'Harness readiness failed.'
}
if (Test-Path -LiteralPath $backup) { throw 'Backup already exists.' }
$config = Get-Content -Raw -LiteralPath $configPath | ConvertFrom-Json -AsHashtable
if ($config.services.harness.image -ne $oldImage -or (Docker @('inspect','--format','{{.Config.Image}}','ai-gateway-harness')).Trim() -ne $oldImage) { throw 'Production baseline changed.' }
if ((Docker @('image','inspect','--format','{{.Id}}',$newImage)).Trim() -ne $expected) { throw 'Tested image changed.' }
AssertIdle
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $configPath -Destination (Join-Path $backup 'docker-compose.override.yml')
$stopped = $false
try {
  AssertIdle
  $null = Docker @('compose','--project-directory',$root,'stop','harness')
  $stopped = $true
  $null = Docker @('run','--rm','--network','none','--user','0:0','--mount','type=volume,source=ai-access-gateway_harness-data,target=/source,readonly','--mount',"type=bind,source=$backup,target=/backup",'--entrypoint','sh',$newImage,'-c','tar -C /source -czf /backup/admin-data.tar.gz . && tar -tzf /backup/admin-data.tar.gz >/dev/null')
  if ((Get-Item -LiteralPath (Join-Path $backup 'admin-data.tar.gz')).Length -lt 100) { throw 'Backup incomplete.' }
  $config.services.harness.image = $newImage
  $temp = "$configPath.local-stream.tmp"
  [IO.File]::WriteAllText($temp, ($config | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))
  Move-Item -LiteralPath $temp -Destination $configPath -Force
  $null = Docker @('compose','--project-directory',$root,'config','-q')
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
  Healthy
  'Harness local model transport update deployed.'
} catch {
  $failure = $_
  if ($stopped) {
    try {
      Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $configPath -Force
      $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
      Healthy
    } catch { Write-Error "Rollback requires attention: $_" -ErrorAction Continue }
  }
  throw $failure
}
