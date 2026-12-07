$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:\ai-access-gateway'
$override = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root 'backups/harness-environment-20261011-r2'
$image = 'ai-gateway-harness:0.2.1-alpha.2-agent-env-r1'
$proxyImage = 'ai-gateway-harness-egress:20261011-r1'
$utf8 = [Text.UTF8Encoding]::new($false)
function Docker([string[]]$Arguments) {
  $result = & docker.exe @Arguments
  if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($Arguments[0])" }
  return $result
}
function AssertIdle {
  $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
  $check = Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
  $result = & docker.exe exec ai-gateway-harness node --input-type=module -e $check
  if ($LASTEXITCODE -eq 2) { throw 'Active Harness task exists; deployment deferred without interrupting it.' }
  if ($LASTEXITCODE -ne 0) { throw 'Cannot confirm that Harness is idle.' }
  if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') {
    throw 'Active GPU work exists; environment deployment deferred without stopping it.'
  }
}
function MergeObject($target, $changes) {
  foreach ($p in $changes.PSObject.Properties) {
    $old = $target.PSObject.Properties[$p.Name]
    if ($old -and $old.Value -is [pscustomobject] -and $p.Value -is [pscustomobject]) { MergeObject $old.Value $p.Value }
    elseif ($old) { $old.Value = $p.Value }
    else { $target | Add-Member -NotePropertyName $p.Name -NotePropertyValue $p.Value }
  }
}
function WaitHealthy([string]$name) {
  for ($i=0; $i -lt 60; $i++) {
    if ((Docker @('inspect','--format','{{.State.Health.Status}}',$name)).Trim() -eq 'healthy') { return }
    Start-Sleep -Seconds 2
  }
  throw "Readiness failed: $name"
}
$overlay = Get-Content -LiteralPath $override -Raw | ConvertFrom-Json
if ($overlay.services.harness.image -ne 'ai-gateway-harness:0.2.1-alpha.2-q6-r1') { throw 'Harness baseline changed.' }
if ((Docker @('image','inspect','--format','{{.Id}}',$image)).Trim() -ne 'sha256:0e0d63ae2a6f7756bd353bda58848fa6b11bd65071f3d9d221e5a1d776fa790f' -or
    (Docker @('image','inspect','--format','{{.Id}}',$proxyImage)).Trim() -ne 'sha256:7c46ba3a13e2ff886985dcf5a104ce0e7e169ca1df875c2f1b5eaa45acf1468c') { throw 'Candidate image changed.' }
$container = (Docker @('inspect','ai-gateway-harness') | ConvertFrom-Json)[0]
$networkNames = @($container.NetworkSettings.Networks.PSObject.Properties.Name)
if ($networkNames.Count -ne 1 -or $networkNames[0] -ne 'ai-access-gateway_harness-private') { throw 'Unexpected Harness network.' }
$network = (Docker @('network','inspect',$networkNames[0]) | ConvertFrom-Json)[0]
if (!$network.Internal -or @($network.IPAM.Config).Count -ne 1) { throw 'Expected one internal private subnet.' }
$subnet = $network.IPAM.Config[0].Subnet
$parsed = & 'C:/Work/Python312/python.exe' (Join-Path $repo 'integrations/harness/tools/parse-compose.py') (Join-Path $repo 'integrations/harness/egress.compose.yml')
if ($LASTEXITCODE -ne 0) { throw 'Cannot parse egress overlay.' }
$changes = $parsed | ConvertFrom-Json
if (@($changes.services.'harness-egress'.tmpfs).Count -ne 1 -or
    $changes.services.'harness-egress'.tmpfs[0] -ne '/tmp:rw,nosuid,nodev,size=32m,mode=1777') { throw 'Invalid proxy tmpfs mount definition.' }
$changes.services.'harness-egress'.environment.HARNESS_EGRESS_CLIENT_SUBNET = $subnet
MergeObject $overlay $changes
$overlay.services.harness.image = $image
AssertIdle
if (Test-Path -LiteralPath $backup) { throw 'Backup already exists.' }
if ((Docker @('ps','-a','--filter','name=^ai-gateway-harness-egress$','--format','{{.Names}}'))) { throw 'Egress container already exists.' }
$gatewayId = (Docker @('inspect','--format','{{.Id}}','ai-access-gateway')).Trim()
$nativeHash = (Get-FileHash 'C:\ProgramData\AI-Inference-Worker\inference-worker.exe').Hash
$configHash = (Get-FileHash 'C:\ProgramData\AI-Inference-Worker\config.json').Hash
$envHash = (Get-FileHash (Join-Path $root '.env')).Hash
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $override -Destination (Join-Path $backup 'docker-compose.override.yml')
Set-Acl -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -AclObject (Get-Acl -LiteralPath $override)
$changed = $false
try {
  AssertIdle
  $null = Docker @('compose','--project-directory',$root,'stop','harness')
  $changed = $true
  [IO.File]::WriteAllText($override,($overlay | ConvertTo-Json -Depth 100),$utf8)
  $null = Docker @('compose','--project-directory',$root,'config','-q')
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness-egress')
  WaitHealthy 'ai-gateway-harness-egress'
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
  WaitHealthy 'ai-gateway-harness'
  $null = Docker @('exec','ai-gateway-harness','python3','-m','pip','--version')
  $status = Docker @('exec','ai-gateway-harness','curl','-fsS','--max-time','20','-o','/dev/null','-w','%{http_code}','https://pypi.org/simple/pyfiglet/')
  if ($status -ne '200') { throw 'Public repository check failed.' }
  $denied = Docker @('exec','ai-gateway-harness','curl','-s','--max-time','10','-o','/dev/null','-w','%{http_code}','http://169.254.169.254/')
  if ($denied -ne '403') { throw 'Private destination check failed.' }
  if ((Docker @('inspect','--format','{{.Id}}','ai-access-gateway')).Trim() -ne $gatewayId -or
      (Get-FileHash 'C:\ProgramData\AI-Inference-Worker\inference-worker.exe').Hash -ne $nativeHash -or
      (Get-FileHash 'C:\ProgramData\AI-Inference-Worker\config.json').Hash -ne $configHash -or
      (Get-FileHash (Join-Path $root '.env')).Hash -ne $envHash) { throw 'Unrelated runtime configuration changed.' }
} catch {
  $failure = $_
  if ($changed) {
    $null = Docker @('compose','--project-directory',$root,'stop','harness','harness-egress')
    $null = Docker @('compose','--project-directory',$root,'rm','-f','harness-egress')
    Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $override -Force
    $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
    WaitHealthy 'ai-gateway-harness'
  }
  throw $failure
}
'Harness environment deployed; Python/pip and public HTTP(S) verified; Gateway/native/mining configuration unchanged.'
