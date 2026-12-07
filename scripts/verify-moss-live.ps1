param([switch]$Generate, [switch]$SeedVR2, [ValidateRange(2,30)][int]$TimeoutMinutes = 15)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$report = Join-Path $repo 'artifacts/production-release-20261019-moss-r2/verification'
$settings = @{}
Get-Content -LiteralPath 'C:/ai-access-gateway/.env' | ForEach-Object {
    if ($_ -match '^([A-Z_]+)=(.*)$') { $settings[$Matches[1]] = $Matches[2].Trim('"').Trim("'") }
}
function SQL([string]$query) {
    $result = & docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -v ON_ERROR_STOP=1 -At -c $query
    if ($LASTEXITCODE -ne 0) { throw 'Database operation failed.' }
    return ($result -join "`n").Trim()
}
function MiningSnapshot {
    $config = Get-Content -LiteralPath 'C:/ProgramData/AI-Mining-Agent/config.json' -Raw | ConvertFrom-Json
    $port = [int]$config.listen_address.Split(':')[-1]
    $inventory = Invoke-RestMethod "http://127.0.0.1:$port/v1/inventory" -Headers @{Authorization="Bearer $($config.token)"} -TimeoutSec 12
    if (!$inventory.collected_at -or [Math]::Abs(([DateTime]::UtcNow - [DateTime]$inventory.collected_at).TotalSeconds) -gt 45 -or $null -eq $inventory.states) { throw 'Mining state is not confirmed; no GPU job will be submitted.' }
    return [pscustomobject]@{collectedAt=$inventory.collected_at; running=@($inventory.states | Where-Object running).Count; processes=@($inventory.states | ForEach-Object pids).Count}
}
function AssertIdle {
    $miner = MiningSnapshot
    if ($miner.running -ne 0 -or $miner.processes -ne 0) { throw 'Mining is running; test deferred without stopping it.' }
    $active = SQL "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
    if ($active -ne '0') { throw 'Gateway GPU work is active; no validation job submitted.' }
    $q = Invoke-RestMethod 'http://127.0.0.1:8188/queue' -TimeoutSec 12
    if (@($q.queue_running).Count -or @($q.queue_pending).Count) { throw 'ComfyUI queue is active.' }
    return $miner
}
$username = $settings.ADMIN_USERNAME.Replace("'", "''")
$adminID = SQL "SELECT id FROM users WHERE username='$username' AND role='admin' AND disabled=false;"
if ($adminID -notmatch '^\d+$') { throw 'Configured administrator unavailable.' }
$token = [guid]::NewGuid().ToString('N') + [guid]::NewGuid().ToString('N')
$hash = [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($token))).ToLowerInvariant()
$session = [Microsoft.PowerShell.Commands.WebRequestSession]::new()
$session.Cookies.Add([Net.Cookie]::new('gateway_session', $token, '/', '127.0.0.1'))
$null = SQL "INSERT INTO sessions(user_id,token_hash,expires_at,user_agent,ip) VALUES($adminID,'$hash',now()+interval '45 minutes','moss-neutral-validation','127.0.0.1');"
function Web([string]$path, [string]$method = 'GET', $body = $null, [string]$outFile = '') {
    if ($path -notmatch '^/generate(?:[/?]|$)') { throw 'Unexpected validation endpoint.' }
    $base = 'http://127.0.0.1:8090'
    $params = @{Uri="$base$path"; WebSession=$session; Method=$method; TimeoutSec=120; Headers=@{Origin=$base}; MaximumRedirection=0}
    if ($null -ne $body) { $params.Body = $body }
    if ($outFile) { $params.OutFile = $outFile }
    return Invoke-WebRequest @params
}
function JSON($response) {
    $content = if ($response.Content -is [byte[]]) { [Text.Encoding]::UTF8.GetString($response.Content) } else { [string]$response.Content }
    return $content | ConvertFrom-Json -Depth 100
}
try {
    $page = Web '/generate'
    $html = [string]$page.Content
    $csrf = [regex]::Match($html, 'name="csrf"\s+value="([^"]+)"').Groups[1].Value
    $button = [regex]::Match($html, '<button[^>]*data-preset-id="moss-image"[^>]*>').Value
    $model = [Net.WebUtility]::HtmlDecode([regex]::Match($button, 'data-default-model-id="([^"]+)"').Groups[1].Value)
    if (!$csrf -or !$model -or $button -match '\sdisabled(?:\s|>)') { throw 'Production MOSS preset is unavailable.' }
    $requestID = [guid]::NewGuid().ToString('N')
    $body = @{csrf=$csrf; template_id='text-to-image'; generation_workflow='moss-image'; model=$model;
        positive_prompt='A blue glazed ceramic teapot on a wooden table beside a window, natural daylight, realistic ceramic glaze, no people, no text.';
        negative_prompt='watermark, blurry, cartoon'; width='1024'; height='1024'; aspect_ratio='1:1'; output_megapixels='1';
        steps='30'; cfg='3'; denoise='1'; sampler='euler'; scheduler='simple'; seed='424242'; dimension_multiple='16'; max_longest_side='0';
        loras_configured='true'; moss_seedvr2=$SeedVR2.IsPresent.ToString().ToLowerInvariant(); moss_upscale_resolution='1536'; client_request_id=$requestID}
    $preflight = JSON (Web '/generate/preflight' 'POST' $body)
    if (!$preflight.ok) { throw ('MOSS preflight failed: ' + ($preflight | ConvertTo-Json -Compress -Depth 8)) }
    if (!$Generate) {
        $result = [pscustomobject]@{preset='moss-image'; preflight=$true; seedvr2=$SeedVR2.IsPresent; gpuJobsSubmitted=0}
        $suffix = if ($SeedVR2) {'seedvr2'} else {'base'}
        $result | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $report "preflight-$suffix.json") -Encoding utf8
        $result | ConvertTo-Json -Compress
        return
    }
    $minerBefore = AssertIdle
    $timer = [Diagnostics.Stopwatch]::StartNew()
    $accepted = JSON (Web '/generate/run' 'POST' $body)
    if (!$accepted.job_id -or !$accepted.request_id) { throw 'Gateway did not return a validation job identifier.' }
    $jobID = $accepted.job_id
    $requestID = $accepted.request_id
    [pscustomobject]@{accepted=$true; job_id=$jobID; seedvr2=$SeedVR2.IsPresent} | ConvertTo-Json -Compress
    $deadline = [DateTime]::UtcNow.AddMinutes($TimeoutMinutes)
    $lastState = ''
    do {
        Start-Sleep -Seconds 4
        $status = JSON (Web "/generate/recover?request_id=$requestID")
        if ($status.job_state -ne $lastState) {
            $lastState = $status.job_state
            [pscustomobject]@{job_id=$jobID; state=$lastState; seconds=[int]$timer.Elapsed.TotalSeconds} | ConvertTo-Json -Compress
        }
    } while ($status.job_state -notin @('completed','failed','cancelled','expired') -and [DateTime]::UtcNow -lt $deadline)
    if ($status.job_state -ne 'completed') { throw "MOSS job $jobID did not complete: $($status.job_state) / $($status.message). No global interruption performed." }
    $detail = $null
    for ($retry=0; $retry -lt 12; $retry++) {
        $detail = JSON (Web "/generate/jobs/detail?job_id=$jobID")
        if (@($detail.job.media).Count -gt 0) { break }
        Start-Sleep -Seconds 2
    }
    if (@($detail.job.media).Count -ne 1) { throw 'Expected one MOSS output.' }
    $media = $detail.job.media[0]
    if ($media.url -notmatch '^/generate/(library/\d+|output\?)') { throw 'Unexpected result download location.' }
    $output = Join-Path $report "moss-$jobID.png"
    $null = Web $media.url 'GET' $null $output
    $stream = [IO.File]::OpenRead($output)
    try {
        $bytes = [byte[]]::new(24)
        if ($stream.Read($bytes,0,24) -ne 24 -or [Convert]::ToHexString($bytes[0..7]) -ne '89504E470D0A1A0A') { throw 'MOSS output is not a PNG.' }
        $width = [int]$bytes[16]*16777216 + [int]$bytes[17]*65536 + [int]$bytes[18]*256 + [int]$bytes[19]
        $height = [int]$bytes[20]*16777216 + [int]$bytes[21]*65536 + [int]$bytes[22]*256 + [int]$bytes[23]
    } finally { $stream.Dispose() }
    $expected = if ($SeedVR2) {1536} else {1024}
    if ($width -ne $expected -or $height -ne $expected) { throw "Unexpected MOSS output dimensions: $width x $height" }
    $minerAfter = MiningSnapshot
    $result = [pscustomobject]@{jobID=$jobID; state=$status.job_state; seedvr2=$SeedVR2.IsPresent; width=$width; height=$height;
        seconds=[int]$timer.Elapsed.TotalSeconds; output=$output; sha256=(Get-FileHash -LiteralPath $output).Hash.ToLowerInvariant();
        minerBefore=$minerBefore; minerAfter=$minerAfter; minerCommandsSent=0}
    $result | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath (Join-Path $report "live-$requestID.json") -Encoding utf8
    $result | Select-Object jobID,state,seedvr2,width,height,seconds,minerCommandsSent | ConvertTo-Json -Compress
} finally {
    $null = SQL "DELETE FROM sessions WHERE token_hash='$hash' AND user_agent='moss-neutral-validation';"
}
