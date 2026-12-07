param([string]$ComfyRoot = 'C:/Work/ComfyUI', [switch]$StartOnly)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$source = Join-Path $repo 'integrations/comfyui/gateway_minimax_long'
$root = (Resolve-Path -LiteralPath $ComfyRoot).Path
$target = [IO.Path]::GetFullPath((Join-Path $root 'custom_nodes/gateway_minimax_long'))
if ($target -ne [IO.Path]::GetFullPath('C:/Work/ComfyUI/custom_nodes/gateway_minimax_long')) { throw 'Unexpected installation path.' }
function AssertIdle {
    if ($StartOnly) { return }
    $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
    $count = & docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c $sql
    if ($LASTEXITCODE -ne 0 -or "$count".Trim() -ne '0') { throw 'Gateway GPU work is active; installation deferred.' }
    $check = Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
    & docker.exe exec ai-gateway-harness node --input-type=module -e $check
    if ($LASTEXITCODE -ne 0) { throw 'Harness is not idle.' }
    if (!$StartOnly) {
        $queue = Invoke-RestMethod http://127.0.0.1:8188/queue -TimeoutSec 10
        if ($queue.queue_running.Count -or $queue.queue_pending.Count) { throw 'ComfyUI queue is not empty.' }
    }
}
AssertIdle
$listener = Get-NetTCPConnection -LocalPort 8188 -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1
if ($StartOnly) {
    if ($listener) { throw 'ComfyUI is already listening; start-only refused.' }
} else {
    $process = Get-CimInstance Win32_Process -Filter "ProcessId=$($listener.OwningProcess)"
    if ($process.ExecutablePath -ne 'C:\Work\Python312\python.exe' -or $process.CommandLine -notmatch 'C[:/\\]+Work[/\\]ComfyUI[/\\]main\.py') { throw 'Unexpected ComfyUI process.' }
}
if (Test-Path -LiteralPath $target) {
    foreach ($file in Get-ChildItem -LiteralPath $source -File -Recurse | Where-Object { $_.Extension -eq '.py' -or $_.Name -in @('LICENSE','UPSTREAM.md') }) {
        $relative = $file.FullName.Substring($source.Length).TrimStart('\','/')
        $installed = Join-Path $target $relative
        if (!(Test-Path -LiteralPath $installed) -or (Get-FileHash -LiteralPath $file.FullName).Hash -ne (Get-FileHash -LiteralPath $installed).Hash) { throw 'Installed node differs; replacement requires a backup.' }
    }
} else {
    Copy-Item -LiteralPath $source -Destination $target -Recurse
}
$logs = Join-Path $root 'gateway-backups/minimax-long-20261016-r1'
New-Item -ItemType Directory -Path $logs -Force | Out-Null
AssertIdle
if (!$StartOnly) { Stop-Process -Id $process.ProcessId }
Start-Sleep -Seconds 2
$stdout = Join-Path $logs 'comfy.stdout.log'
$stderr = Join-Path $logs 'comfy.stderr.log'
$code = "Start-Process -FilePath 'C:/Work/Python312/python.exe' -ArgumentList @('-X','utf8','-X','faulthandler','C:/Work/ComfyUI/main.py','--enable-manager','--listen','0.0.0.0') -WorkingDirectory '$root' -WindowStyle Hidden -RedirectStandardOutput '$stdout' -RedirectStandardError '$stderr'"
$encoded = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($code))
$startup = ([wmiclass]'Win32_ProcessStartup').CreateInstance()
$startup.ShowWindow = 0
$created = ([wmiclass]'Win32_Process').Create("powershell.exe -NoProfile -WindowStyle Hidden -EncodedCommand $encoded", $root, $startup)
if ($created.ReturnValue -ne 0) { throw "ComfyUI launcher failed: $($created.ReturnValue)" }
$ready = $false
for ($i = 0; $i -lt 90; $i++) {
    Start-Sleep -Seconds 3
    try {
        $info = Invoke-RestMethod 'http://127.0.0.1:8188/object_info/MiniMaxH3LongReferenceSampler' -TimeoutSec 5
        if ($info.MiniMaxH3LongReferenceSampler.output_node) { $ready = $true; break }
    } catch { }
}
if (!$ready) { throw "ComfyUI continuation node did not become ready. See $stderr" }
"MiniMax long-video node installed; ComfyUI ready. Mining configuration and processes unchanged."
