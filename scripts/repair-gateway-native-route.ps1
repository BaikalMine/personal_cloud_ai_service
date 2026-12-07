$ErrorActionPreference = 'Stop'
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root ('backups/native-route-' + [DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss'))
$repo = Split-Path $PSScriptRoot -Parent
function Docker([string[]]$arguments) {
  $out = & docker.exe @arguments
  if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($arguments[0])" }
  return ($out -join "`n")
}
function AssertIdle {
  $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
  $sql = "SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed';"
  if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'An active GPU permit prevents gateway restart.' }
}
function Healthy {
  $deadline = [DateTime]::UtcNow.AddMinutes(3)
  do {
    if ((Docker @('inspect','--format','{{.State.Health.Status}}','ai-access-gateway')).Trim() -eq 'healthy') { return }
    Start-Sleep -Seconds 3
  } while ([DateTime]::UtcNow -lt $deadline)
  throw 'Gateway did not become healthy.'
}
if (!(Get-Process -Id 25752 -ErrorAction SilentlyContinue)) { throw 'The verified loopback bridge is not running.' }
if ((Docker @('exec','ai-access-gateway','sh','-c','wget -q -T 5 -O /dev/null http://host.docker.internal:8096/healthz; printf "%s" "$?"')).Trim() -ne '0') { throw 'The verified loopback bridge is unavailable.' }
AssertIdle
$config = Get-Content -Raw -LiteralPath $file | ConvertFrom-Json -AsHashtable
if ($config.services.app.image -ne 'ai-gateway-ready:20261104-model-maintenance-r1') { throw 'Unexpected gateway image.' }
if ($config.services.app.environment.ContainsKey('INFERENCE_WORKER_URL') -or $config.services.app.environment.ContainsKey('HARNESS_NATIVE_API_URL')) { throw 'Existing route override requires review.' }
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
try {
  AssertIdle
  $config.services.app.environment.INFERENCE_WORKER_URL = 'http://host.docker.internal:8096'
  $config.services.app.environment.HARNESS_NATIVE_API_URL = 'http://host.docker.internal:8197'
  [IO.File]::WriteAllText($file, ($config | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))
  $null = Docker @('compose','--project-directory',$root,'config','-q')
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
  Healthy
  'Gateway native executor route updated and gateway healthy.'
} catch {
  $failure = $_
  Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
  Healthy
  throw $failure
}
