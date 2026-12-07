$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$bridge = Join-Path $PSScriptRoot 'harness-native-loopback-bridge.mjs'
$runtimeDir = Join-Path $repo 'artifacts/native-loopback-runtime'
$node = Join-Path $runtimeDir 'node.exe'
function Get-BridgeListeners {
  Get-NetTCPConnection -State Listen -ErrorAction SilentlyContinue | Where-Object {
    $_.LocalAddress -eq '127.0.0.1' -and $_.LocalPort -in @(8096,8197)
  }
}

$bridgeFailure = $null
try {
  $listeners = @(Get-BridgeListeners)
  if ($listeners.Count -eq 0) {
    if (!(Test-Path -LiteralPath $node -PathType Leaf)) { throw 'Local bridge runtime is missing.' }
    if (!(Test-Path -LiteralPath $bridge -PathType Leaf)) { throw 'Local bridge script is missing.' }
    $launcher = Start-Process -FilePath $node -ArgumentList ('"' + $bridge + '"') -WorkingDirectory $runtimeDir `
      -RedirectStandardError (Join-Path $runtimeDir 'bridge-error.log') -WindowStyle Hidden -PassThru
    $deadline = [DateTime]::UtcNow.AddSeconds(12)
    do {
      Start-Sleep -Milliseconds 300
      $launcher.Refresh()
      if ($launcher.HasExited) { throw "Local bridge exited with code $($launcher.ExitCode)." }
      $listeners = @(Get-BridgeListeners | Where-Object OwningProcess -eq $launcher.Id)
    } while ($listeners.Count -ne 2 -and [DateTime]::UtcNow -lt $deadline)
    if ($listeners.Count -ne 2) { throw 'Local bridge did not open both loopback ports.' }
  } elseif (@($listeners | Select-Object -ExpandProperty LocalPort -Unique).Count -ne 2) {
    throw 'Only one bridge port is available; refusing to start a duplicate.'
  }
} catch {
  $bridgeFailure = $_
  if (Test-Path -LiteralPath $runtimeDir -PathType Container) {
    Add-Content -LiteralPath (Join-Path $runtimeDir 'startup-error.log') -Encoding UTF8 `
      -Value ('{0:o} {1}' -f [DateTime]::UtcNow, $_.Exception.Message)
  }
}

function Start-ManagedComfyUI {
  $config = Get-Content -LiteralPath 'C:/ProgramData/AI-Update-Agent/config.json' -Raw | ConvertFrom-Json
  if ([IO.Path]::GetFullPath($config.comfyui.working_directory).TrimEnd('\') -ine 'C:\Work\ComfyUI') {
    throw 'The agent is not configured for the production ComfyUI directory.'
  }
  $endpoint = 'http://127.0.0.1:8093/v1/comfy-runtime'
  $headers = @{ Authorization = "Bearer $($config.token)" }
  $deadline = [DateTimeOffset]::UtcNow.AddMinutes(2)
  do {
    try {
      $status = Invoke-RestMethod -Uri $endpoint -Headers $headers -TimeoutSec 8
      break
    } catch {
      Start-Sleep -Seconds 3
    }
  } while ([DateTimeOffset]::UtcNow -lt $deadline)
  if (!$status) { throw 'The Windows update agent did not become reachable.' }
  if ($status.running) { return }
  if ($status.state -ne 'stopped' -or $status.version -ne 'stopped') { throw 'ComfyUI state could not be confirmed stopped.' }
  $request = @{ id = [guid]::NewGuid().ToString('N'); action = 'start'; version = $status.version; force = $false;
    expires_at = [DateTimeOffset]::UtcNow.AddSeconds(20).ToString('o') } | ConvertTo-Json -Compress
  $result = Invoke-RestMethod -Uri $endpoint -Method Post -Headers $headers -ContentType 'application/json' -Body $request -TimeoutSec 35
  if ($result.receipt.code -ne 'command_completed') { throw 'The agent did not confirm ComfyUI startup.' }
}

Start-ManagedComfyUI
if ($bridgeFailure) { throw $bridgeFailure }
