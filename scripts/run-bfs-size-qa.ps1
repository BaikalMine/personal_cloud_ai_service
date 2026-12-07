param(
    [switch]$Run,
    [switch]$ShortReference,
    [ValidatePattern('^qa-bfs-size-[0-9a-f]{12}$')]
    [string]$Series = ('qa-bfs-size-' + [guid]::NewGuid().ToString('N').Substring(0,12))
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/Work/ComfyUI'
$comfy = 'http://127.0.0.1:8188'
$inputRoot = (Resolve-Path -LiteralPath "$root/input").Path.TrimEnd('\') + '\'
$ff = "$root/custom_nodes/ComfyUI-DLSS5-Enhancer/ffmpeg/bin"
$work = Join-Path $repo "artifacts/qa/private-backup/bfs-h3-video/$Series"
$seed = 147790021871191L
$sizes = [ordered]@{ current = @(704,1280); native = @(320,576); planner = @(416,736) }
$bfsID = '937653748b36126eb93634ba'
$refID = 'f22d5a9e6ff8dfe5a9a7c6a6'
$frames = 360
$grid = 362
$seconds = 15
$sourceSize = @(1080,1920)
if ($ShortReference) {
    $bfsID = '26bad181f4b71f5ea4bbae5f'
    $refID = 'bcdf6c5116de9d7f1ab701a2'
    $frames = 154; $grid = 158; $seconds = 6.4
    $sourceSize = @(352,640)
    $sizes = [ordered]@{ current = @(704,1280); lowref = @(704,1280); 'lowref-lms' = @(704,1280) }
}
$script:guard = $null
$script:ownPrompt = $null
. (Join-Path $PSScriptRoot 'bfs-gateway-qa-run.ps1')
. (Import-BFSAdmissionHelpers)

function Get-VerifiedInput([string]$leaf) {
    if (!$leaf -or [IO.Path]::IsPathRooted($leaf)) { throw 'Expected a relative Comfy input.' }
    $path = [IO.Path]::GetFullPath((Join-Path $inputRoot $leaf))
    if (!$path.StartsWith($inputRoot,[StringComparison]::OrdinalIgnoreCase) -or !(Test-Path -LiteralPath $path -PathType Leaf)) {
        throw 'Reference not found in the Comfy input directory.'
    }
    $path
}
function Save-Receipt([string]$name,$value) {
    ConvertTo-Json -InputObject $value -Depth 12 | Set-Content -LiteralPath (Join-Path $work $name) -Encoding utf8NoBOM
}
function Put-Node($graph,[string]$id,[string]$kind,$fields) {
    $graph[$id] = @{class_type=$kind;inputs=$fields}
}
function Get-OwnedGraph($job) {
    $id = $job['prompt']
    if ($id -notmatch '^[0-9a-f-]{36}$' -or [long]$job['seed'] -ne $seed) { throw 'Unexpected reference job.' }
    $h = Json-Get "$comfy/history/$id"
    if ($h[$id]) { return ,$h[$id]['prompt'][2] }
    if ($job['state'] -eq 'running') {
        $q = Json-Get "$comfy/queue"
        foreach ($p in $q['queue_running']) {
            if ($p[1] -ceq $id) { return ,$p[2] }
        }
    }
    throw 'The exact reference workflow is no longer available.'
}

$query = @"
SET default_transaction_read_only=on;
SET statement_timeout='5s';
WITH b AS (SELECT user_id FROM generation_jobs WHERE public_id='$bfsID')
SELECT json_object_agg(j.public_id, json_build_object('prompt',j.prompt_id,'state',j.state,'seed',j.seed::text))
FROM generation_jobs j JOIN b ON j.user_id=b.user_id
WHERE j.template_id='minimax-h3-video' AND j.public_id IN ('$bfsID','$refID');
"@
$pair = (Sql $query) | ConvertFrom-Json -AsHashtable
$bfsJob = $pair[$bfsID]
$refJob = $pair[$refID]
if ($bfsJob['state'] -ne 'completed' -or $refJob['state'] -notin 'running','completed') { throw 'Expected the two owned comparison jobs.' }
$baseline = Get-OwnedGraph $bfsJob
$reference = Get-OwnedGraph $refJob
foreach ($g in @($baseline,$reference)) {
    if ($g['10']['inputs']['noise_seed'] -ne $seed -or $g['42']['inputs']['frame_load_cap'] -ne $frames -or
        $g['42']['inputs']['skip_first_frames'] -ne 0 -or $g['7']['inputs']['length'] -ne $grid -or
        $g['12']['inputs']['steps'] -ne 25 -or $g['17']['inputs']['frame_rate'] -ne 24 -or
        @($g.Values | Where-Object { $_['class_type'] -match 'RTX|VFI|LatentUpscal' }).Count) {
        throw 'The references do not match the approved frame count and 25-step configuration.'
    }
}
if ($baseline.Contains('bfs_dmd') -or $baseline['bfs_task']['inputs']['lora_name'] -notmatch 'motion_transfer_v1\.0_ref2va\.safetensors$' -or
    $baseline['43']['inputs']['images'][0] -ne 'bfs_isolated' -or $baseline['17']['inputs']['crf'] -ne 19) {
    throw 'Expected standard masked BFS Motion Transfer.'
}
$video = Get-VerifiedInput $baseline['42']['inputs']['video']
$photo = Get-VerifiedInput $baseline['30']['inputs']['image']
$refVideo = Get-VerifiedInput $reference['42']['inputs']['video']
$refPhoto = Get-VerifiedInput $reference['30']['inputs']['image']
if ((Get-FileHash -LiteralPath $video).Hash -cne (Get-FileHash -LiteralPath $refVideo).Hash -or
    (Get-FileHash -LiteralPath $photo).Hash -cne (Get-FileHash -LiteralPath $refPhoto).Hash) { throw 'The photo or video differs.' }
$src = (& "$ff/ffprobe.exe" -v error -select_streams v:0 -show_entries stream=width,height,duration -of json -- $video | ConvertFrom-Json).streams[0]
if ($LASTEXITCODE -or $src.width -ne $sourceSize[0] -or $src.height -ne $sourceSize[1] -or [math]::Abs([double]$src.duration - $seconds) -gt 0.1) {
    throw 'Unexpected source dimensions or duration.'
}
$prompt = [string]$baseline['7']['inputs']['prompt']
$referenceText = [string]$reference['7']['inputs']['prompt']
$sameUserPrompt = $referenceText -and $prompt.TrimEnd().EndsWith($referenceText.Trim(),[StringComparison]::Ordinal)
if (!$ShortReference -and !$sameUserPrompt) {
    throw 'The earlier BFS and Ref2VA text differs; refusing to silently substitute a different prompt.'
}
$lmsName = 'minimax_h3_lms_v1.0_r64.safetensors'
$lmsPin = '16f3195bc6bffa431c0598dc2031e520ba058b4fcbc9f104db9e3fdfdeacf60c'
$lmsWeight = Join-Path $repo "artifacts/bfs-lms-ab/weights/$lmsName"
if ($ShortReference -and (Get-FileHash -LiteralPath $lmsWeight).Hash -ine $lmsPin) { throw 'LMS weight hash mismatch' }
$cases = [ordered]@{}
foreach ($name in $sizes.Keys) {
    $g = ConvertTo-Json -InputObject $baseline -Depth 80 -Compress | ConvertFrom-Json -AsHashtable -Depth 100
    $w, $h = $sizes[$name]
    $g['42']['inputs']['custom_width'], $g['42']['inputs']['custom_height'] = $w, $h
    foreach ($id in '7','bfs_gray') { $g[$id]['inputs']['width'], $g[$id]['inputs']['height'] = $w, $h }
    $g['17']['inputs']['filename_prefix'] = "$Series/$name"
    $g['17']['inputs']['save_metadata'] = $false
    if ($ShortReference -and $name -ne 'current') {
        $g['42']['inputs']['custom_width'], $g['42']['inputs']['custom_height'] = 0,0
        $g['bfs_gray']['inputs']['width'], $g['bfs_gray']['inputs']['height'] = $sourceSize
        $g['7']['inputs']['ref_videos.ref_video_0'] = @('43',0)
        $g['13']['inputs']['conditioning'] = @('7',0)
        $null = $g.Remove('bfs_guide')
        if ($name -eq 'lowref-lms') {
            Put-Node $g 'qa_lms_lora' 'LoraLoaderModelOnly' @{model=@('9',0);lora_name="$Series/$lmsName";strength_model=0.7}
            Put-Node $g 'qa_lms_sigmas' 'ManualSigmas' @{sigmas='0.9035, 0.6316, 0.3158, 0.0000'}
            Put-Node $g 'qa_lms_guider' 'BasicGuider' @{model=@('qa_lms_lora',0);conditioning=@('7',0)}
            Put-Node $g 'qa_lms_refine' 'SamplerCustomAdvanced' @{noise=@('10',0);guider=@('qa_lms_guider',0);sampler=@('11',0);sigmas=@('qa_lms_sigmas',0);latent_image=@('14',1)}
            if ($g.Contains('19')) { $g['19']['inputs']['any']=@('qa_lms_refine',0) }
            else {
                $g['15']['inputs']['samples']=@('qa_lms_refine',0)
                $g['16']['inputs']['samples']=@('qa_lms_refine',0)
            }
        }
    }
    $cases[$name] = $g
}
[ordered]@{ ref2va_state=$refJob['state']; seed=$seed; sizes=$sizes; same_inputs=$true; same_prompt_in_all_BFS_cases=$true;
    prompt_matches_Ref2VA=[bool]$sameUserPrompt; frames=$frames; steps=25; lms_optional=[bool]$ShortReference } |
    ConvertTo-Json -Depth 4 -Compress
if (!$Run) { return }
if ($refJob['state'] -ne 'completed' -or !(Test-BFSProductionQueueClear)) {
    throw 'Ref2VA or another workload is active. No job was submitted and mining was not changed.'
}

if (Test-Path -LiteralPath $work) { throw 'Use a new QA series.' }
$null = New-Item -ItemType Directory -Path $work
$key = @{ 'X-AI-Gateway-Progress-Key' = (Get-Content -LiteralPath "$root/custom_nodes/gateway_generation_progress/progress.key" -Raw).Trim() }
$oldPassword = $env:ADMIN_PASSWORD
$oldSmokePassword = $env:RELAY_SMOKE_PASSWORD
$oldGoCache = $env:GOCACHE
$renders = [ordered]@{}
$restored = $false
$lmsDirectory = $null
$lmsLink = $null
try {
    if ($ShortReference) {
        $lmsDirectory = Join-Path $root "models/loras/$Series"
        if (Test-Path -LiteralPath $lmsDirectory) { throw 'Test LMS model directory already exists' }
        $null = New-Item -ItemType Directory -Path $lmsDirectory
        $lmsLink = Join-Path $lmsDirectory $lmsName
        $null = New-Item -ItemType HardLink -Path $lmsLink -Target $lmsWeight
        $required = (Json-Get "$comfy/object_info/LoraLoaderModelOnly")['LoraLoaderModelOnly']['input']['required']['lora_name'][0]
        $installed = @($required | Where-Object {$_ -is [string] -and $_.Replace('\','/') -ceq "$Series/$lmsName" })
        if ($installed.Count -ne 1) { throw 'ComfyUI did not register the isolated LMS alias' }
        $cases['lowref-lms']['qa_lms_lora']['inputs']['lora_name'] = $installed[0]
    }
    $env:ADMIN_PASSWORD = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
    $env:RELAY_SMOKE_PASSWORD = $env:ADMIN_PASSWORD
    $env:GOCACHE = (Resolve-Path -LiteralPath "$repo/artifacts/native-tools/go-build-cache").Path
    Push-Location -LiteralPath $repo
    try {
        $hash = & "$repo/artifacts/native-tools/go1.26.6/go/bin/go.exe" run -buildvcs=false "$repo/artifacts/quick-krea-no-vosr/smoke-password.go"
    } finally { Pop-Location }
    if ($LASTEXITCODE -or $hash -notmatch '^\$bcrypt-sha256\$\$2[aby]\$\d\d\$[./a-zA-Z0-9]{53}$') { throw 'Temporary account hash failed.' }
    Start-BFSGPUReservation -AccountHours 3
    $env:ADMIN_PASSWORD = $oldPassword
    $env:RELAY_SMOKE_PASSWORD = $oldSmokePassword
    foreach ($name in $cases.Keys) {
        Check-Guard
        if (!(Queue-Clear) -or (State).running) { throw 'GPU ownership changed before submission.' }
        $null = Invoke-RestMethod "$comfy/free" -NoProxy -Method Post -ContentType 'application/json' -Body '{"unload_models":true,"free_memory":true}' -TimeoutSec 12
        Start-Sleep -Seconds 4
        Check-Guard
        if (!(Queue-Clear) -or (State).running) { throw 'GPU ownership changed before submission.' }
        $script:ownPrompt = [guid]::NewGuid().ToString()
        $timer = [Diagnostics.Stopwatch]::StartNew()
        $payload = @{ prompt=$cases[$name]; prompt_id=$ownPrompt; client_id=$Series } | ConvertTo-Json -Depth 80 -Compress
        $r = Invoke-WebRequest "$comfy/prompt" -NoProxy -Method Post -ContentType 'application/json' -Body $payload -TimeoutSec 30 -SkipHttpErrorCheck
        if ($r.StatusCode -ne 200 -or ($r.Content | ConvertFrom-Json).prompt_id -cne $ownPrompt) { throw "$name was not accepted by ComfyUI." }
        Write-Host ("Started {0}: {1}." -f $name, ($sizes[$name] -join 'x'))
        $job = $null
        $last = $null
        $samples = [Collections.Generic.List[object]]::new()
        do {
            Check-Guard
            $response = Json-Get "$comfy/history/$ownPrompt"
            $job = $response[$ownPrompt]
            if ($job) { break }
            try {
                $p = Json-Get "$comfy/ai-gateway/generation/progress?prompt_id=$ownPrompt" $key
                $signature = "$($p.node):$($p.step):$($p.total)"
                if ($p.node -and $signature -cne $last) {
                    $samples.Add(@{ seconds=[math]::Round($timer.Elapsed.TotalSeconds,1); node=$p.node; step=$p.step; total=$p.total; milliseconds_per_step=$p.milliseconds_per_step })
                    if ($p.node -eq '14' -and $p.step -in 1,5,10,15,20,25) { Write-Host ("{0}: {1}/{2}" -f $name,$p.step,$p.total) }
                    $last = $signature
                }
            } catch { }
            Start-Sleep -Seconds 6
        } while ($timer.Elapsed.TotalMinutes -lt 78)
        if (!$job) { throw "$name timed out." }
        $script:ownPrompt = $null
        if (!$job['status']['completed'] -or $job['status']['status_str'] -ne 'success') { throw "$name failed in ComfyUI." }
        $item = @($job['outputs']['17']['gifs'])
        if ($item.Count -ne 1 -or $item[0]['subfolder'] -cne $Series -or $item[0]['type'] -cne 'output' -or
            $item[0]['filename'] -notmatch ('^' + [regex]::Escape($name) + '_\d+(?:-audio)?\.mp4$')) { throw 'Unexpected output.' }
        $dest = Join-Path $work "$name.mp4"
        Copy-Item -LiteralPath "$root/output/$Series/$($item[0]['filename'])" -Destination $dest
        $stream = (& "$ff/ffprobe.exe" -v error -select_streams v:0 -show_entries stream=width,height,avg_frame_rate,nb_frames,bit_rate -of json -- $dest | ConvertFrom-Json).streams[0]
        if ($LASTEXITCODE -or $stream.width -ne $sizes[$name][0] -or $stream.height -ne $sizes[$name][1] -or
            $stream.avg_frame_rate -ne '24/1' -or [int]$stream.nb_frames -ne $frames) { throw 'Output size or timing does not match.' }
        $started = @($job['status']['messages'] | Where-Object { $_[0] -eq 'execution_start' })[0][1]['timestamp']
        $ended = @($job['status']['messages'] | Where-Object { $_[0] -eq 'execution_success' })[0][1]['timestamp']
        $renders[$name] = $dest
        Save-Receipt "$name.json" @{ render_seconds=($ended-$started)/1000; stream=$stream; progress=$samples }
        Write-Host ("Finished {0}: {1} seconds." -f $name,(($ended-$started)/1000))
    }
} finally {
    $env:ADMIN_PASSWORD = $oldPassword
    $env:RELAY_SMOKE_PASSWORD = $oldSmokePassword
    $env:GOCACHE = $oldGoCache
    if ($ownPrompt) {
        try { $null = Invoke-RestMethod "$comfy/api/jobs/$ownPrompt/cancel" -NoProxy -Method Post -TimeoutSec 12 } catch { Write-Warning 'Cancellation not confirmed for the owned QA job.' }
    }
    if ($bfsMiningOwner -or $bfsMayHavePaused) { $restored = Stop-BFSGPUReservation }
    if ($lmsLink -and (Test-Path -LiteralPath $lmsLink)) { Remove-Item -LiteralPath $lmsLink }
    if ($lmsDirectory -and (Test-Path -LiteralPath $lmsDirectory) -and !@(Get-ChildItem -LiteralPath $lmsDirectory -Force).Count) {
        Remove-Item -LiteralPath $lmsDirectory
    }
    Save-Receipt 'reservation.json' @{ miner_restored=$restored }
}

$compare = Join-Path $work 'side-by-side.mp4'
$fit = if ($ShortReference) {'setsar=1'} else {'scale=352:640:force_original_aspect_ratio=decrease:flags=lanczos,pad=352:640:(ow-iw)/2:(oh-ih)/2,setsar=1'}
$filter = "[0:v]$fit[a];[1:v]$fit[b];[2:v]$fit[c];[a][b][c]hstack=inputs=3[v]"
$clips = @($renders.Values)
& "$ff/ffmpeg.exe" -nostdin -v error -n -i $clips[0] -i $clips[1] -i $clips[2] -filter_complex_threads 2 -filter_complex $filter -map '[v]' -an -c:v libx264 -threads 2 -crf 14 -pix_fmt yuv420p -movflags +faststart $compare
if ($LASTEXITCODE) { throw 'Side-by-side preview failed.' }
Save-Receipt 'motion-input.json' @{ source=$video; cases=$renders }
$motionArgs = @('--seconds',$seconds.ToString([cultureinfo]::InvariantCulture),'--window-seconds','3','--model',(Join-Path $repo 'artifacts/qa/private-backup/h3-motion-benchmark-20261124/pose_landmarker_full_v1.task'),'--manifest',(Join-Path $work 'motion-input.json'),'--output',(Join-Path $work 'motion-results.json'))
& 'C:/Work/Python312/python.exe' -B (Join-Path $PSScriptRoot 'measure-h3-motion.py') @motionArgs
if ($LASTEXITCODE) { throw 'CPU pose comparison failed after generation.' }
Write-Host "Verified private comparison: $work"
