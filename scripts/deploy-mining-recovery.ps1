param([Parameter(Mandatory)][string]$ImageId)
$ErrorActionPreference = 'Stop'
$root = 'C:\ai-access-gateway'
$override = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root 'backups/mining-recovery-20261010-r1'
$image = 'ai-gateway-ready:20261010-mining-recovery-r1'
function Docker([string[]]$Arguments) {
 $result = & docker.exe @Arguments
 if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($Arguments[0])" }
 return $result
}
function AssertIdle {
 $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases);"
 if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'GPU work active; deployment deferred.' }
}
$overlay = Get-Content -LiteralPath $override -Raw | ConvertFrom-Json
if ($overlay.services.app.image -ne 'ai-gateway-ready:20261010-assistant-image-r1' -or
 (Docker @('inspect','--format','{{.Image}}','ai-access-gateway')).Trim() -ne 'sha256:4563b9a086fdfe276be01bd780afa16bf409a1601b6bf151856481efb7caea56') { throw 'Production baseline changed.' }
if ((Docker @('image','inspect','--format','{{.Id}}',$image)).Trim() -ne $ImageId) { throw 'Candidate image changed.' }
AssertIdle
if (Test-Path -LiteralPath $backup) { throw 'Backup already exists.' }
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $override -Destination (Join-Path $backup 'docker-compose.override.yml')
$protected = @(Get-CimInstance Win32_Process | Where-Object { $_.Name -match 'miner|ollama' -or $_.Name -in @('python.exe','inference-worker.exe') } | Select-Object ProcessId,CreationDate)
$harnessId = (Docker @('inspect','--format','{{.Id}}','ai-gateway-harness')).Trim()
$envHash = (Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash
try {
 AssertIdle
 $overlay.services.app.image = $image
 [IO.File]::WriteAllText($override,($overlay | ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null = Docker @('compose','--project-directory',$root,'config','-q')
 AssertIdle
 $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
 $ready = $false
 for ($i=0;$i -lt 45;$i++) {
  if ((Docker @('inspect','--format','{{.State.Health.Status}}','ai-access-gateway')).Trim() -eq 'healthy') { $ready=$true;break }
  Start-Sleep -Seconds 2
 }
 if (!$ready) { throw 'Gateway readiness failed.' }
} catch {
 $failure = $_
 Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $override -Force
 $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
 throw $failure
}
$now = @(Get-CimInstance Win32_Process | Select-Object ProcessId,CreationDate)
foreach ($p in $protected) {
 if (!($now | Where-Object { $_.ProcessId -eq $p.ProcessId -and $_.CreationDate -eq $p.CreationDate })) { throw 'Unrelated process changed.' }
}
if ((Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash -ne $envHash -or
 (Docker @('inspect','--format','{{.Id}}','ai-gateway-harness')).Trim() -ne $harnessId) { throw 'Unrelated configuration changed.' }
'Mining recovery deployed; host processes, Harness and environment preserved.'
