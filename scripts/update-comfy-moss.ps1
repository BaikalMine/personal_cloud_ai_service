$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$dir = Join-Path $repo 'artifacts/moss-image-20261019/comfy-update'
if ((Test-Path -LiteralPath $dir) -and @(Get-ChildItem -LiteralPath $dir -Force).Count -ne 0) { throw 'Update evidence directory already exists.' }
$null = New-Item -ItemType Directory -Path $dir -Force
$config = Get-Content -LiteralPath 'C:/ProgramData/AI-Update-Agent/config.json' -Raw | ConvertFrom-Json
$root = $config.comfyui.working_directory
if ([IO.Path]::GetFullPath($root).TrimEnd('\') -ne 'C:\Work\ComfyUI') { throw 'Unexpected ComfyUI root.' }
$gitConfig = "safe.directory=$($root.Replace('\','/'))"
function Git([string[]]$arguments) {
    $result = & git.exe -c $gitConfig -C $root @arguments
    if ($LASTEXITCODE -ne 0) { throw "Git operation failed: $($arguments[0])" }
    return $result
}
$old = (Git @('rev-parse','HEAD')).Trim()
$target = (Git @('rev-parse','origin/master')).Trim()
$dirty = @(Git @('status','--porcelain=v1','--untracked-files=no'))
if (@($dirty | Where-Object { $_ -ne ' D output/_output_images_will_be_put_here' }).Count -ne 0) { throw 'Unreviewed local ComfyUI changes.' }
$dirty | Set-Content -LiteralPath (Join-Path $dir 'local-status.txt') -Encoding utf8
$null = Git @('merge-base','--is-ancestor',$old,$target)
$headers = @{Authorization="Bearer $($config.token)"}
$port = [int]($config.listen_address.Split(':')[-1])
$endpoint = "http://127.0.0.1:$port/v1/comfy-runtime"
function Runtime([string]$action) {
    $status = Invoke-RestMethod -Uri $endpoint -Headers $headers -TimeoutSec 12
    if (!$action) { return $status }
    $request = @{id=[guid]::NewGuid().ToString('N'); action=$action; version=$status.version; force=$false; expires_at=[DateTime]::UtcNow.AddSeconds(20).ToString('o')} | ConvertTo-Json -Compress
    $result = Invoke-RestMethod -Uri $endpoint -Method Post -Headers $headers -ContentType 'application/json' -Body $request -TimeoutSec 35
    if (!$result.receipt -or $result.receipt.code -ne 'command_completed') { $result | Select-Object running,ready,state,error,receipt | ConvertTo-Json -Depth 4; throw 'Runtime command not confirmed.' }
    return $result
}
$q = Invoke-RestMethod 'http://127.0.0.1:8188/queue' -TimeoutSec 12
if (@($q.queue_running).Count -or @($q.queue_pending).Count) { throw 'ComfyUI queue is active.' }
$sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
$active = & docker exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c $sql
if ($LASTEXITCODE -ne 0 -or $active.Trim() -ne '0') { throw 'Gateway GPU work is active.' }
$before = Runtime ''
Write-Output 'Queue is empty; recording the current runtime and package versions.'
$before | Select-Object running,ready,pid,version,state | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $dir 'runtime-before.json')
& $config.comfyui.python_executable -m pip list --format=json | Set-Content -LiteralPath (Join-Path $dir 'packages-before.json')
if ($LASTEXITCODE -ne 0) { throw 'Package inventory failed.' }
[pscustomobject]@{before=$old;target=$target;localChangesPreserved=$dirty;minerAction='none'} | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $dir 'revisions.json')
if ($before.state -eq 'foreign_listener') {
    $listeners = @(Get-NetTCPConnection -LocalPort 8188 -State Listen | Select-Object -ExpandProperty OwningProcess -Unique)
    if ($listeners.Count -ne 1) { throw 'Ambiguous ComfyUI listener.' }
    $native = Get-CimInstance Win32_Process -Filter "ProcessId=$($listeners[0])"
    $normalized = $native.CommandLine.Replace('/','\')
    if (![IO.Path]::GetFullPath($native.ExecutablePath).Equals([IO.Path]::GetFullPath($config.comfyui.python_executable),[StringComparison]::OrdinalIgnoreCase) -or $normalized -notmatch '(?i)(?:^|\s)"?C:\\Work\\ComfyUI\\main\.py"?(?=\s|$)') { throw 'Unrecognized listener; not stopping it.' }
    $process = [Diagnostics.Process]::GetProcessById($native.ProcessId)
    try {
        $null = $process.Handle
        if ([math]::Abs($process.StartTime.ToFileTimeUtc() - $native.CreationDate.ToFileTimeUtc()) -ge 10) { throw 'ComfyUI process identity changed.' }
        $process.Kill($true)
        if (!$process.WaitForExit(5000)) { throw 'ComfyUI process did not exit.' }
    } finally { $process.Dispose() }
} else {
    $stopped = Runtime 'stop'
    if ($stopped.running) { throw 'ComfyUI did not stop.' }
}
foreach ($file in @('comfyui.db','comfyui.db-wal','comfyui.db-shm')) {
    $path = Join-Path $root "user/$file"
    if (Test-Path -LiteralPath $path) { Copy-Item -LiteralPath $path -Destination (Join-Path $dir $file) }
}
try {
    Write-Output "Updating ComfyUI from $old to $target."
    $null = Git @('merge','--ff-only',$target)
    & $config.comfyui.python_executable -m pip install -r (Join-Path $root 'requirements.txt') 2>&1 | Tee-Object -FilePath (Join-Path $dir 'requirements-install.txt')
    if ($LASTEXITCODE -ne 0) { throw 'ComfyUI dependency install failed.' }
    $after = Runtime 'start'
    for ($attempt=0; $attempt -lt 60; $attempt++) {
        Start-Sleep -Seconds 2
        $after = Runtime ''
        if ($after.ready) { break }
        if (!$after.running -and $attempt -gt 3) { throw 'Updated ComfyUI exited during startup.' }
    }
    if (!$after.ready) { throw 'Updated ComfyUI is not ready.' }
    $after | Select-Object running,ready,pid,version,state | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $dir 'runtime-after.json')
    $schema = Invoke-RestMethod 'http://127.0.0.1:8188/object_info' -TimeoutSec 25
    $moss = @($schema.PSObject.Properties.Name | Where-Object {$_ -match 'MOSS|Moss'})
    [pscustomobject]@{revision=(Git @('rev-parse','HEAD')).Trim();ready=$after.ready;mossNodes=$moss;localStatus=@(Git @('status','--porcelain=v1','--untracked-files=no'));minerAction='none'} | ConvertTo-Json -Depth 4 | Tee-Object -FilePath (Join-Path $dir 'result.json')
} catch {
    Write-Warning 'Update failed; preserve evidence and inspect before further changes.'
    throw
}
