$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root 'backups/20261105-private-diagnostics-r2'
$image = 'ai-gateway-harness-admin:20261105-private-diagnostics-r2'
$baseline = 'ai-gateway-harness-admin:20261105-long-chat-r1'
function Docker([string[]]$arguments) {
  $result = & docker.exe @arguments
  if ($LASTEXITCODE -ne 0) { throw "Docker failed: $($arguments[0])" }
  return ($result -join "`n")
}
function AssertIdle {
  $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
  $sql = "SELECT (SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases);"
  if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'GPU activity detected; diagnostics deployment deferred.' }
}
function Healthy {
  $deadline = [DateTime]::UtcNow.AddMinutes(3)
  do {
    if ((Docker @('inspect','--format','{{.State.Health.Status}}','ai-gateway-harness')).Trim() -eq 'healthy') { return }
    Start-Sleep -Seconds 3
  } while ([DateTime]::UtcNow -lt $deadline)
  throw 'Administrative Harness did not become healthy.'
}
function SettingsBackup([string]$mode) {
  $null = Docker @('run','--rm','--network','none','--user','0:0','--mount','type=volume,source=ai-access-gateway_harness-data,target=/source','--mount',"type=bind,source=$backup,target=/backup",'--mount',"type=bind,source=$repo/integrations/harness/tools/profile-settings-backup.mjs,target=/settings-backup.mjs,readonly",'--entrypoint','node',$image,'/settings-backup.mjs',$mode,'admin')
}
if (Test-Path -LiteralPath $backup) { throw 'Backup already exists.' }
$config = Get-Content -Raw -LiteralPath $file | ConvertFrom-Json -AsHashtable
if ($config.services.harness.image -ne $baseline -or (Docker @('inspect','--format','{{.Config.Image}}','ai-gateway-harness')).Trim() -ne $baseline) { throw 'Production baseline changed.' }
if ((Docker @('image','inspect','--format','{{.Id}}',$image)).Trim() -ne 'sha256:253d19b0e1b26a06694a2bff4fe9381055719a433a827db8c5dc523c4568ecac') { throw 'Tested diagnostics image changed.' }
AssertIdle
$protectedNames = @('ai-access-gateway','ai-gateway-harness-users','ai-gateway-harness-ultra','ai-gateway-postgres','ai-gateway-harness-retention')
$protected = Docker (@('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}') + $protectedNames)
$native = @(Get-CimInstance Win32_Process | Where-Object { $_.Name -match 'SRBMiner|onezerominer|rigel|miner' -or ($_.Name -eq 'python.exe' -and $_.CommandLine -match 'ComfyUI') } | Select-Object ProcessId,Name,CreationDate)
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$saved = $false
try {
  AssertIdle
  $null = Docker @('compose','--project-directory',$root,'stop','harness')
  SettingsBackup 'snapshot'
  $saved = $true
  $config.services.harness.image = $image
  [IO.File]::WriteAllText($file,($config | ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
  $null = Docker @('compose','--project-directory',$root,'config','-q')
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
  Healthy
  $report = Docker @('exec','ai-gateway-harness','node','/opt/harness/private-diagnostics-report.mjs')
  $counts = ($report -split "`n" | Select-Object -First 1) | ConvertFrom-Json
  if ($counts.invalid -ne 0 -or $counts.totals.diagnostics_started -lt 1) { throw 'Private metadata journal did not start.' }
  if ((Docker (@('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}') + $protectedNames)) -cne $protected) { throw 'Protected container changed.' }
  foreach ($old in $native) { $current = Get-CimInstance Win32_Process -Filter "ProcessId=$($old.ProcessId)"; if (!$current -or $current.Name -ne $old.Name -or $current.CreationDate -ne $old.CreationDate) { throw 'Protected native process changed.' } }
  'Private metadata diagnostics enabled only for administrative Harness; no chat history was read or copied.'
} catch {
  $failure = $_
  try {
    $null = Docker @('compose','--project-directory',$root,'stop','harness')
    if ($saved) { SettingsBackup 'restore' }
    Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
    $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
    Healthy
  } catch { Write-Warning "Rollback requires attention: $_" }
  throw $failure
}
