param([int]$TimeoutMinutes = 15, [switch]$BrowserOnly, [switch]$BoudoirOnly, [switch]$EditOnly, [switch]$EditSmall)
$ErrorActionPreference = 'Stop'
$output = Join-Path (Split-Path $PSScriptRoot -Parent) 'artifacts/production-release-20261113-minimax-h3-image-r1/verification'
$null = New-Item -ItemType Directory -Force -Path $output
function SQL([string]$query) {
    $result = & docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -v ON_ERROR_STOP=1 -At -c $query
    if ($LASTEXITCODE) { throw 'Database read or session operation failed.' }
    return ($result -join "`n").Trim()
}
$adminID = SQL "SELECT id FROM users WHERE role='admin' AND NOT disabled AND pause_mining_for_quick_generation ORDER BY id LIMIT 1;"
if ($adminID -notmatch '^\d+$') { throw 'No administrator with priority generation enabled. No miner setting was changed.' }
$token = [guid]::NewGuid().ToString('N') + [guid]::NewGuid().ToString('N')
$hash = [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($token))).ToLowerInvariant()
$session = [Microsoft.PowerShell.Commands.WebRequestSession]::new()
$session.Cookies.Add([Net.Cookie]::new('gateway_session', $token, '/', '127.0.0.1'))
function Web([string]$path, [string]$method = 'GET', $body = $null, [string]$file = '') {
    if ($path -notmatch '^/generate(?:[/?]|$)') { throw 'Unexpected benchmark path.' }
    $base = 'http://127.0.0.1:8090'
    $params = @{Uri="$base$path"; WebSession=$session; Method=$method; TimeoutSec=35; Headers=@{Origin=$base}; MaximumRedirection=0}
    if ($body -and $path -eq '/generate/upload/image') { $params.Form = $body }
    elseif ($body) { $params.Body = $body }
    if ($file) { $params.OutFile = $file }
    return Invoke-WebRequest @params
}
function ResultJSON($response) {
    $content = if ($response.Content -is [byte[]]) {[Text.Encoding]::UTF8.GetString($response.Content)} else {[string]$response.Content}
    return $content | ConvertFrom-Json -Depth 100
}
function MinerIDs {
    return @(Get-Process -Name SRBMiner-MULTI,onezerominer,rigel -ErrorAction SilentlyContinue | Select-Object -ExpandProperty Id)
}
function AssertIdle {
    $count = SQL "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'));"
    if ($count -ne '0') { throw 'Another Gateway GPU job is active.' }
    $q = Invoke-RestMethod 'http://127.0.0.1:8188/queue' -TimeoutSec 8
    if (@($q.queue_running).Count -or @($q.queue_pending).Count) { throw 'ComfyUI queue is active.' }
}
$cases = @(
    @{name='portrait-fashion'; w=1760; h=2336; aspect='3:4'; mp='4';
        prompt='Photorealistic luxury fashion editorial of a fictional 30-year-old woman wearing a long opaque black satin slip dress, one hand on a dressing-room mirror, confident and subtly sultry expression, warm side lighting, authentic skin texture, no nudity.'},
    @{name='landscape-4k'; w=3840; h=2176; aspect='custom'; mp='7.96875';
        prompt='Wide photorealistic alpine landscape, a small red wooden cabin and a stone bridge next to a calm lake, distant snow-covered ridges, a stand of pines in the foreground, crisp early morning light, highly detailed rock and foliage, no lettering.'}
)
if ($BoudoirOnly) {
    $cases = @(@{name='portrait-boudoir'; w=1760; h=2336; aspect='3:4'; mp='4';
        prompt='An elegant photorealistic boudoir editorial of a fictional 30-year-old adult woman wearing an opaque burgundy satin bra and matching high-waisted briefs with a loose silk robe over her shoulders. She is seated at the edge of a velvet chaise, holding the robe at one shoulder, with a confident gaze and a poised, sensual expression. Soft warm light from the bedside lamp, natural skin texture, rich burgundy and amber tones. Intimate portrait, tasteful, no nudity.'})
}
$preset = if ($EditOnly) {'minimax-h3-image-edit'} else {'minimax-h3-image'}
$template = if ($EditOnly) {'image-to-image'} else {'text-to-image'}
if ($EditOnly) {
    $cases = @(
        @{name='edit-landscape-short'; w=3840; h=2176; aspect='custom'; mp='7.97';
            prompt='Put the woman in the black dress from <Picture 2> on the rocky shore in the lower right of <Picture 1>. Keep the original landscape.'},
        @{name='edit-landscape-detailed'; w=3840; h=2176; aspect='custom'; mp='7.97';
            prompt='A single natural, photorealistic wide photograph that preserves the composition and camera position of <Picture 1>: the red wooden cabin and stone bridge remain on the left of center, the calm lake remains open across the middle, and the pine trees, snow-covered ridges, sky and foreground boulders retain their existing locations, colors and textures. The only new subject is the adult woman from <Picture 2>, retaining her recognizable face, sleek dark hair and long opaque black satin dress. She is standing naturally on the flat rock at the lower right, with her full figure in frame, to the right of the bridge, occupying roughly one third of the frame height. Her feet are planted on the rock; her scale, perspective, daylight and contact shadow match the outdoor scene. Keep the bridge and cabin unobstructed. Do not import the indoor background or mirror from the portrait.'}
    )
    if ($EditSmall) {
        $small = $cases[1].Clone()
        $small.name, $small.w, $small.h, $small.mp = 'edit-landscape-4mp', 2720, 1536, '4'
        $cases = @($small)
    }
}
$null = SQL "INSERT INTO sessions(user_id,token_hash,expires_at,user_agent,ip) VALUES($adminID,'$hash',now()+interval '60 minutes','h3-image-benchmark','127.0.0.1');"
try {
    $html = [string](Web '/generate').Content
    $csrf = [regex]::Match($html,'name="csrf"\s+value="([^"]+)"').Groups[1].Value
    $button = [regex]::Match($html,'<button[^>]*data-preset-id="' + [regex]::Escape($preset) + '"[^>]*>').Value
    $model = [Net.WebUtility]::HtmlDecode([regex]::Match($button,'data-default-model-id="([^"]+)"').Groups[1].Value)
    if (!$csrf -or !$model -or $button -match '\sdisabled(?:\s|>)') { throw 'MiniMax H3 Image not selectable.' }
    if ($BrowserOnly) {
        $env:MINIMAX_IMAGE_TEST_SESSION = $token
        try {
            & node.exe (Join-Path $PSScriptRoot 'verify-minimax-h3-image-ui.cjs') $output $preset
            if ($LASTEXITCODE) { throw 'Browser smoke test failed.' }
        } finally { Remove-Item Env:MINIMAX_IMAGE_TEST_SESSION }
        return
    }
    $pictures = @()
    if ($EditOnly) {
        foreach ($name in 'landscape-4k.png','portrait-fashion.png') {
            $upload = ResultJSON (Web '/generate/upload/image' 'POST' @{csrf=$csrf; type='input'; image=(Get-Item -LiteralPath (Join-Path $output $name))})
            if (!$upload.name -or !$upload.subfolder) { throw 'Gateway image upload did not return an owned reference.' }
            $pictures += "$($upload.subfolder)/$($upload.name)"
        }
    }
    foreach ($case in $cases) {
        AssertIdle
        $minerBefore = @(MinerIDs)
        $requestID = [guid]::NewGuid().ToString('N')
        $body = @{csrf=$csrf; template_id=$template; generation_workflow=$preset; model=$model;
            positive_prompt=$case.prompt; width=$case.w.ToString(); height=$case.h.ToString(); aspect_ratio=$case.aspect;
            output_megapixels=$case.mp; steps='6'; cfg='1'; denoise='1'; sampler='euler'; scheduler='simple'; seed='424242';
            dimension_multiple='32'; max_longest_side='0'; loras_configured='true'; client_request_id=$requestID}
        if ($EditOnly) {
            $body.input_image = $pictures[0]
            $body.input_image_2 = $pictures[1]
        }
        $preflight = ResultJSON (Web '/generate/preflight' 'POST' $body)
        if (!$preflight.ok) { throw "Preflight failed for $($case.name): $($preflight | ConvertTo-Json -Compress -Depth 8)" }
        $timer = [Diagnostics.Stopwatch]::StartNew()
        $accepted = ResultJSON (Web '/generate/run' 'POST' $body)
        $jobID = $accepted.job_id
        if (!$jobID -or !$accepted.request_id) { throw 'Gateway did not return a job ID.' }
        "Accepted $($case.name): $jobID"
        $lastState = ''
        $peak = 0
        $firstRunning = $null
        $nextStatus = 0
        $samples = [Collections.Generic.List[object]]::new()
        do {
            $gpu = & nvidia-smi.exe --query-gpu=memory.used,utilization.gpu --format=csv,noheader,nounits -i 0
            if (($gpu -join '') -match '^(\d+)\s*,\s*(\d+)') {
                $vram = [int]$Matches[1]
                $samples.Add(@{s=[Math]::Round($timer.Elapsed.TotalSeconds,2); vramMiB=$vram; util=[int]$Matches[2]})
                if ($vram -gt $peak) { $peak = $vram }
            }
            if ($timer.Elapsed.TotalSeconds -ge $nextStatus) {
                $status = ResultJSON (Web "/generate/recover?request_id=$($accepted.request_id)")
                $nextStatus = $timer.Elapsed.TotalSeconds + 2
                if ($lastState -ne $status.job_state) {
                    $lastState = $status.job_state
                    "$($case.name): $lastState at $([int]$timer.Elapsed.TotalSeconds)s"
                }
                if ($null -eq $firstRunning -and $lastState -in @('running','submitted')) { $firstRunning = $timer.Elapsed.TotalSeconds }
            }
            if ($lastState -in @('completed','failed','cancelled','expired')) { break }
            Start-Sleep -Milliseconds 750
        } while ($timer.Elapsed.TotalMinutes -lt $TimeoutMinutes)
        $finished = [Math]::Round($timer.Elapsed.TotalSeconds,2)
        ConvertTo-Json -InputObject $samples -Depth 4 | Set-Content -LiteralPath (Join-Path $output "$($case.name)-gpu.json") -Encoding utf8
        if ($lastState -ne 'completed') { throw "Job $jobID ended as $lastState at ${finished}s (peak $peak MiB): $($status.message)" }
        $detail = ResultJSON (Web "/generate/jobs/detail?job_id=$jobID")
        if (@($detail.job.media).Count -ne 1) { throw 'Expected one image.' }
        $url = $detail.job.media[0].url
        if ($url -notmatch '^/generate/(library/\d+|output\?)') { throw 'Unexpected image URL.' }
        $path = Join-Path $output "$($case.name).png"
        $null = Web $url 'GET' $null $path
        $stream = [IO.File]::OpenRead($path)
        try {
            $bytes = [byte[]]::new(24)
            if ($stream.Read($bytes,0,24) -ne 24 -or [Convert]::ToHexString($bytes[0..7]) -ne '89504E470D0A1A0A') { throw 'Output is not a PNG.' }
            $width = [int]$bytes[16]*16777216 + [int]$bytes[17]*65536 + [int]$bytes[18]*256 + [int]$bytes[19]
            $height = [int]$bytes[20]*16777216 + [int]$bytes[21]*65536 + [int]$bytes[22]*256 + [int]$bytes[23]
        } finally { $stream.Dispose() }
        if ($width -ne $case.w -or $height -ne $case.h) { throw "Unexpected PNG: $width x $height" }
        if ($minerBefore.Count -gt 0) {
            for ($i=0; $i -lt 40 -and @(MinerIDs).Count -eq 0; $i++) { Start-Sleep -Seconds 1 }
        }
        $result = @{job=$jobID; width=$width; height=$height; seconds=$finished; peakMiB=$peak; firstRunningSeconds=$firstRunning; png=$path; minerBefore=$minerBefore; minerAfter=@(MinerIDs)}
        $result | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $output "$($case.name).json") -Encoding utf8
        $result | ConvertTo-Json -Compress
    }
} finally {
    $null = SQL "DELETE FROM sessions WHERE token_hash='$hash' AND user_agent='h3-image-benchmark';"
}
