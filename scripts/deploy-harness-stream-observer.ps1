$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$release = Join-Path $repo 'artifacts/production-release-20261104-harness-stream-observer-r1'
$configPath = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root 'backups/20261104-harness-stream-observer-r1'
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
    if ((Docker @('inspect','--format','{{.State.Health.Status}}','ai-access-gateway')).Trim() -eq 'healthy') { return }
    Start-Sleep -Seconds 2
  } while ([DateTime]::UtcNow -lt $deadline)
  throw 'Gateway readiness failed.'
}
$build = Get-Content -Raw (Join-Path $release 'build.json') | ConvertFrom-Json -AsHashtable
$settings = Get-Content -Raw -LiteralPath $configPath | ConvertFrom-Json -AsHashtable
if ($settings.services.app.image -ne "ai-gateway-ready:$($build.baseline)" -or (Docker @('inspect','--format','{{.Config.Image}}','ai-access-gateway')).Trim() -ne $settings.services.app.image) { throw 'Production baseline changed.' }
if ((Docker @('image','inspect','--format','{{.Id}}',$build.image)).Trim() -ne $build.id) { throw 'Candidate image changed.' }
foreach ($entry in $build.sha256.GetEnumerator()) { if ((Get-FileHash -LiteralPath (Join-Path (Join-Path $release 'source') $entry.Key) -Algorithm SHA256).Hash.ToLowerInvariant() -ne $entry.Value) { throw 'Release source changed.' } }
if (Test-Path -LiteralPath $backup) { throw 'Backup already exists.' }
AssertIdle
$protected = @{}
foreach ($container in @('ai-gateway-harness','ai-gateway-harness-ultra','ai-gateway-postgres')) { $protected[$container] = (Docker @('inspect','--format','{{.Id}}',$container)).Trim() }
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $configPath -Destination (Join-Path $backup 'docker-compose.override.yml')
try {
  AssertIdle
  $settings.services.app.image = $build.image
  $temp = "$configPath.stream-observer.tmp"
  [IO.File]::WriteAllText($temp, ($settings | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))
  Move-Item -LiteralPath $temp -Destination $configPath -Force
  $null = Docker @('compose','--project-directory',$root,'config','-q')
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
  Healthy
  foreach ($container in $protected.Keys) { if ((Docker @('inspect','--format','{{.Id}}',$container)).Trim() -ne $protected[$container]) { throw "Protected container changed: $container" } }
  'Harness stream timing diagnostics deployed.'
} catch {
  $failure = $_
  Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $configPath -Force
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
  Healthy
  throw $failure
}
