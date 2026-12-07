$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$artifact = Join-Path $root 'artifacts/aihub-v2-20261001'
$comfy = 'C:/Work/ComfyUI'
$python = 'C:/Work/Python312/python.exe'
$queue = Invoke-RestMethod 'http://127.0.0.1:8188/queue' -TimeoutSec 10
if ($queue.queue_running.Count -or $queue.queue_pending.Count) { throw 'ComfyUI queue is active; installation stopped.' }
$counts = @(docker exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -Atc "SELECT count(*) FROM gpu_work WHERE state IN ('held','uncertain'); SELECT count(*) FROM generation_jobs WHERE state IN ('queued','running','dispatching'); SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running');")
if ($LASTEXITCODE -ne 0 -or $counts.Count -ne 3 -or @($counts | Where-Object { $_ -ne '0' }).Count) { throw 'Gateway GPU work is active; installation stopped.' }
$processes = @(Get-CimInstance Win32_Process -Filter "name='python.exe'" | Where-Object { $_.ExecutablePath -eq $python.Replace('/','\') -and $_.CommandLine -match 'C:\\Work\\ComfyUI\\main.py' })
if ($processes.Count -ne 1) { throw 'Expected exactly one ComfyUI process; no restart performed.' }
$package = Join-Path $comfy 'custom_nodes/comfyui_aihub_grain'
if (Test-Path -LiteralPath $package) { throw 'Grain package already exists; inspect before replacement.' }
New-Item -ItemType Directory -Path $package | Out-Null
Get-ChildItem -LiteralPath (Join-Path $root 'integrations/comfyui_aihub_grain') -File | Copy-Item -Destination $package
$workflows = Join-Path $comfy 'user/default/workflows'
Copy-Item -LiteralPath (Join-Path $artifact 'source.json') -Destination (Join-Path $workflows 'AIHUB-MiniMaxH3-PhotoCarousel-V2-original.json')
Copy-Item -LiteralPath (Join-Path $artifact 'AIHUB-MiniMaxH3-PhotoCarousel-V2-local.json') -Destination (Join-Path $workflows 'AIHUB-MiniMaxH3-PhotoCarousel-V2-local.json')
$queue = Invoke-RestMethod 'http://127.0.0.1:8188/queue' -TimeoutSec 10
if ($queue.queue_running.Count -or $queue.queue_pending.Count) { throw 'A job appeared; package installed, restart postponed.' }
Stop-Process -Id $processes[0].ProcessId
Start-Process -FilePath $python -ArgumentList @('C:/Work/ComfyUI/main.py','--enable-manager','--listen','0.0.0.0') -WorkingDirectory $comfy -WindowStyle Hidden -RedirectStandardOutput (Join-Path $artifact 'comfy-v2.stdout.log') -RedirectStandardError (Join-Path $artifact 'comfy-v2.stderr.log')
for ($i=0;$i -lt 120;$i++) {
  Start-Sleep -Seconds 2
  try {
    $info = (Invoke-WebRequest 'http://127.0.0.1:8188/object_info/FastFilmGrain' -UseBasicParsing -TimeoutSec 5).Content
    if ($info -match '"FastFilmGrain"\s*:') { Write-Output 'ComfyUI ready; V2 workflows and FastFilmGrain installed.'; exit 0 }
  } catch {}
}
throw 'ComfyUI readiness was not confirmed; inspect captured logs.'
