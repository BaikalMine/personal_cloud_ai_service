param(
    [switch]$Prepare,
    [switch]$GraphsOnly,
    [switch]$Continuity,
    [switch]$NeutralGuide,
    [switch]$Standard,
    [switch]$CurrentBaseline,
    [ValidatePattern('^qa-bfs-[a-f0-9]{12}$')][string]$StandardCharacterSeries,
    [ValidatePattern('^qa-bfs-[a-f0-9]{12}$')][string]$Series = ('qa-bfs-' + [guid]::NewGuid().ToString('N').Substring(0, 12))
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = (Resolve-Path -LiteralPath (Join-Path $repo 'artifacts/qa/private-backup/bfs-h3-video')).Path
$work = Join-Path $root $Series
$comfyRoot = (Resolve-Path -LiteralPath 'C:/Work/ComfyUI').Path
$inputRoot = (Resolve-Path -LiteralPath (Join-Path $comfyRoot 'input')).Path.TrimEnd('\') + '\'
$outRoot = (Resolve-Path -LiteralPath (Join-Path $comfyRoot 'output')).Path.TrimEnd('\') + '\'
$loraRoot = (Resolve-Path -LiteralPath (Join-Path $comfyRoot 'models/loras')).Path.TrimEnd('\') + '\'
$ffbin = Join-Path $comfyRoot 'custom_nodes/ComfyUI-DLSS5-Enhancer/ffmpeg/bin'
$ffmpeg = Join-Path $ffbin 'ffmpeg.exe'
$ffprobe = Join-Path $ffbin 'ffprobe.exe'
$renderWidth = 352
$renderHeight = 640
$modes = @('bfs-character','bfs-motion','current-photo','current-character')
$frames = 141
$startFrame = 122
$duration = $frames / 24.0
$receiptPath = Join-Path $root 'media.json'
$normalized = Join-Path $root 'guide.mp4'
$shortGuide = $normalized
$padded = $null
$shortCharacter = Join-Path $root 'qa-bfs-e1f713c3bdea/bfs-character.mp4'
$windows = [ordered]@{}
if ($NeutralGuide -and !$Continuity) { throw 'Neutral guide compares against the full continuity run.' }
if ($CurrentBaseline -and (!$Continuity -or $NeutralGuide -or $Standard)) { throw 'Use the current baseline with the full continuity run only.' }
if ($StandardCharacterSeries -and !$CurrentBaseline) { throw 'Use the standard character matte with the current baseline run.' }
if ($Continuity) {
    $frames = 264
    $startFrame = 0
    $duration = $frames / 24.0
    $receiptPath = Join-Path $root 'media-long.json'
    $normalized = Join-Path $root 'guide-long.mp4'
    $padded = Join-Path $root 'guide-long-padded.mp4'
    if ($CurrentBaseline) {
        if ($StandardCharacterSeries) {
            $shortCharacter = Join-Path $root "$StandardCharacterSeries/bfs-character-standard.mp4"
            $windows['bfs-character-masked-standard'] = @(0,141,141)
        }
        $windows['current-photo'] = @(0,277,264)
    } elseif ($NeutralGuide) {
        if ($Standard) {
            $windows['bfs-character-standard'] = @(0,141,141)
            $windows['bfs-motion-neutral-standard'] = @(0,277,264)
        } else {
            $windows['bfs-motion-neutral'] = @(0,277,264)
        }
    } else {
        $windows['bfs-character-masked'] = @(0,141,141)
        $windows['bfs-motion-whole'] = @(0,277,264)
        $windows['bfs-motion-first'] = @(0,124,124)
        $windows['bfs-motion-middle'] = @(102,124,124)
        $windows['bfs-motion-tail'] = @(204,73,60)
    }
    $modes = @($windows.Keys)
} else {
    if ($Standard) { $modes = @('bfs-character-standard','bfs-motion-standard') }
    foreach ($mode in $modes) { $windows[$mode] = @(0,$frames,$frames) }
}
$photoRelease = Join-Path $repo 'artifacts/photo-motion-release-20261126-r1/checks'
$legacy = Join-Path $repo 'artifacts/qa/private-backup/h3-turbo-ab-464b1111/product-replace-only.json'
$config = Get-Content -LiteralPath (Join-Path $photoRelease 'recipe.json') -Raw | ConvertFrom-Json
$source = (Resolve-Path -LiteralPath (Join-Path $inputRoot $config.InputVideo)).Path
$photo = (Resolve-Path -LiteralPath (Join-Path $inputRoot $config.InputImage)).Path
foreach ($path in @($source,$photo)) {
    if (!$path.StartsWith($inputRoot,[StringComparison]::OrdinalIgnoreCase)) { throw 'Source media escaped the approved input root.' }
}

function Read-Graph([string]$file) { Get-Content -LiteralPath $file -Raw | ConvertFrom-Json -AsHashtable -Depth 70 }
function Node([string]$class,$fields) { @{class_type=$class; inputs=$fields} }
function Link([string]$id,[int]$slot=0) { ,@($id,$slot) }
function Checked-Graph([string]$mode) {
    $win = $windows[$mode]
    $take = $win[2]; $loadFrames = $win[1]
    $clipTime = $take / 24.0
    if ($mode -like 'bfs-character-masked*') {
        $g = Read-Graph $legacy
        if ($g.'19'.class_type -cne 'ImageCompositeMasked' -or $g.'148'.class_type -cne 'GrowMaskWithBlur') { throw 'The existing character matte changed.' }
        $g.'20'.inputs.video = "$Series/guide-short.mp4"
        $g.'20'.inputs.frame_load_cap = $take
        $g.'20'.inputs.skip_first_frames = 0
        $g.'20'.inputs.custom_width = $renderWidth; $g.'20'.inputs.custom_height = $renderHeight
        $g['bfs_frames'] = Node 'VHS_LoadVideo' @{video="$Series/character-render.mp4";force_rate=24;custom_width=0;custom_height=0;frame_load_cap=$take;skip_first_frames=0;select_every_nth=1;format='None'}
        $g.'19'.inputs.source = Link 'bfs_frames'
        $g.'90'.inputs.audio = Link 'bfs_frames' 2
        $g.'90'.inputs.filename_prefix = "$Series/$mode"
        $g.'90'.inputs.save_metadata = $false
        $out = @{}
        foreach ($id in @('20','30','140','142','143','144','145','146','147','148','bfs_frames','19','90')) { $out[$id] = $g[$id] }
        return $out
    }
    $character = $mode -eq 'current-character' -or $mode.StartsWith('bfs-character')
    $bfs = $mode.StartsWith('bfs-')
    $w = $renderWidth; $h = $renderHeight
    $appearance = 'adult woman with light skin, long dark-rooted blonde hair in loose waves, black leather biker jacket over a black crop top, black choker and silver pendant, loose black jeans, white sneakers'
    $change = 'Maintain the pose, timing and hand shapes of the motion. No bottle or other objects in her hands, no invented reversal, no changes to the camera.'
    if ($mode -eq 'current-character') {
        $g = Read-Graph $legacy
        if ($g.'19'.class_type -cne 'ImageCompositeMasked') { throw 'Expected the existing character-only composite.' }
        $g.'40'.inputs.image = $config.InputImage
        $g.'20'.inputs.video = "$Series/guide.mp4"
        $g.'20'.inputs.frame_load_cap = $frames
        $g.'20'.inputs.skip_first_frames = 0
        $g.'20'.inputs.custom_width = $w
        $g.'20'.inputs.custom_height = $h
        $g.'7'.inputs.width = $w; $g.'7'.inputs.height = $h; $g.'7'.inputs.length = $frames
        $g.'7'.inputs.prompt = "Use <Picture 1> for the performer only: $appearance. Replace the performer in <Video 1> while keeping the pool, architecture, light and camera of the video. $change"
        $g.'18'.inputs.duration = $duration
    } else {
        $g = Read-Graph (Join-Path $photoRelease 'single.json')
        if ($g.'43'.inputs.images[0] -cne 'photo_motion_isolated') { throw 'Expected the current photo-scene graph.' }
        $g.'42'.inputs.video = if ($Continuity -and $character) {"$Series/guide-short.mp4"} else {"$Series/guide.mp4"}
        $g.'42'.inputs.frame_load_cap = $loadFrames
        $g.'42'.inputs.skip_first_frames = $win[0]
        $g.'42'.inputs.custom_width = $w
        $g.'42'.inputs.custom_height = $h
        $g.'7'.inputs.width = $w; $g.'7'.inputs.height = $h; $g.'7'.inputs.length = $loadFrames
        $g.'7'.inputs.prompt = "Use <Picture 1> for the full scene: the same woman ($appearance), the paved park path, greenery and daylight. Use <Video 1> only for body, hand and foot movements. $change Never include the pool or its lighting."
        $g.'44'.inputs.image = Link '15'
        $g.'44'.inputs.length = $take
        $g.'45'.inputs.duration = $clipTime
        $g['90'] = $g['17']
        foreach($id in @('17','22','46')) { $null = $g.Remove($id) }
        $g.'90'.inputs.frame_rate = 24
        if ($bfs) {
            $guideInput = if ($NeutralGuide -and !$character) { 'photo_motion_isolated' } else { '42' }
            foreach ($id in @($g.Keys | Where-Object {$_ -eq '43' -or ($guideInput -eq '42' -and $_ -like 'photo_motion_*')})) { $null = $g.Remove($id) }
            $null = $g.'7'.inputs.Remove('ref_videos.ref_video_0')
            $g.'7'.inputs.ref_image_size = if ($character) {'match'} else {'max'}
            $lora = if ($character) {'minimax_h3_character_swap_v1.1_ref2va_fro.safetensors'} else {'minimax_h3_motion_transfer_v1.0_ref2va.safetensors'}
            $model = '5'
            if (!$Standard) {
                $g['bfs_dmd'] = Node 'LoraLoaderModelOnly' @{model=(Link $model);lora_name="$Series\minimax_h3_dmd_ref2va_8step_turbo_pruned.safetensors";strength_model=1.0}
                $model = 'bfs_dmd'
            }
            $g['bfs_task'] = Node 'LoraLoaderModelOnly' @{model=(Link $model);lora_name="$Series\$lora";strength_model=1.0}
            $g['bfs_guide'] = Node 'MiniMaxH3AddGuide' @{positive=(Link '7');latent=(Link '7' 1);vae=(Link '3');image=(Link $guideInput);frame_idx=0}
            $model = 'bfs_task'
            if ($Standard) {
                $g.'9'.inputs.model = Link $model
                $model = '9'
            } else {
                $null = $g.Remove('9')
            }
            $g.'12'.inputs.model = Link $model
            $g.'12'.inputs.steps = if ($Standard) { 25 } else { 8 }
            $g.'12'.inputs.scheduler = 'simple'
            $g.'11'.inputs.sampler_name = 'euler'
            $g.'13'.inputs.model = Link $model
            $g.'13'.inputs.conditioning = Link 'bfs_guide'
            if ($character) {
                $g.'7'.inputs.prompt = "body_swap: subject_definitions: <Subject 1> is the $appearance from <Picture 1>. The motion guide governs the original set, framing, light and performance.  summary: Replace only the guide performer with <Subject 1>.  detailed_description: [Shot 1] Follow her exact visible poses, timing and expressions; maintain the original pool, lighting, background and camera. $change"
            } else {
                $g.'7'.inputs.prompt = "motion_transfer: subject_definitions: <Subject 1> is the $appearance from <Picture 1>. summary: Transfer the guide's performance to the full scene of <Picture 1>. retention_analysis: The picture supplies identity, outfit, paved park path, trees and daylight. The guide supplies only choreography and timing; no pool, logos or other guide scenery. detailed_description: [Shot 1] One continuous fixed-camera shot in the pictured park. $change overall_soundscape: Natural ambience. non_diegetic_music: N/A."
            }
        }
    }
    $g.'10'.inputs.noise_seed = [long]$config.Seed
    $g.'90'.inputs.filename_prefix = "$Series/$mode"
    $g.'90'.inputs.save_metadata = $false
    return $g
}

if ($Prepare) {
    & $ffmpeg -nostdin -v error -y -threads 2 -i $source -an -filter_threads 2 -vf "fps=24,trim=start_frame=$startFrame`:end_frame=$($startFrame+$frames),setpts=PTS-STARTPTS,scale=${renderWidth}:${renderHeight}" -c:v libx264 -crf 14 -pix_fmt yuv420p -threads 2 -movflags +faststart $normalized
    if ($LASTEXITCODE) { throw 'Could not prepare the approved source interval.' }
    $stats = & $ffprobe -v error -select_streams v:0 -show_entries stream=width,height,nb_frames,avg_frame_rate -of json $normalized | ConvertFrom-Json
    $v = $stats.streams[0]
    if ($LASTEXITCODE -or $v.width -ne $renderWidth -or $v.height -ne $renderHeight -or $v.nb_frames -ne [string]$frames -or $v.avg_frame_rate -ne '24/1') { throw 'Unexpected reference frame grid.' }
    $paddedHash = $null
    if ($padded) {
        & $ffmpeg -nostdin -v error -y -threads 2 -i $normalized -filter_threads 2 -vf 'tpad=stop_mode=clone:stop=13' -c:v libx264 -crf 0 -pix_fmt yuv420p -threads 2 -movflags +faststart $padded
        if ($LASTEXITCODE) { throw 'Could not align the full guide to the H3 frame grid.' }
        $padCount = & $ffprobe -v error -select_streams v:0 -show_entries stream=nb_frames -of csv=p=0 $padded
        if ($LASTEXITCODE -or $padCount -ne '277') { throw 'Padded guide must have 277 frames.' }
        $paddedHash = (Get-FileHash -LiteralPath $padded).Hash
    }
    @{source_sha256=(Get-FileHash -LiteralPath $source).Hash;photo_sha256=(Get-FileHash -LiteralPath $photo).Hash;normalized_sha256=(Get-FileHash -LiteralPath $normalized).Hash;padded_sha256=$paddedHash;start_frame=$startFrame;frames=$frames;fps=24;width=$renderWidth;height=$renderHeight;seed=[long]$config.Seed} |
        ConvertTo-Json -Compress | Set-Content -LiteralPath $receiptPath -Encoding utf8NoBOM
    "Prepared $frames frames ($duration s) from the approved reference."
    return
}

if ($GraphsOnly) {
    if (Test-Path -LiteralPath $work) { throw 'Use a fresh graph directory.' }
    $null = New-Item -ItemType Directory -Path $work
    foreach ($mode in $modes) {
        $graph = Checked-Graph $mode
        foreach ($node in $graph.Values) {
            foreach ($value in $node.inputs.Values) {
                if ($value -is [array] -and $value.Count -eq 2 -and $value[0] -is [string] -and !$graph.Contains($value[0])) {
                    throw "Broken edge in $mode / $($node.class_type)."
                }
            }
        }
        $graph | ConvertTo-Json -Depth 50 -Compress | Set-Content -LiteralPath (Join-Path $work "$mode.graph.json") -Encoding utf8NoBOM
        "${mode}: $($graph.Count) nodes."
    }
    return
}

$receipt = Read-Graph $receiptPath
if ($receipt.frames -ne $frames -or $receipt.seed -ne $config.Seed -or
    (Get-FileHash -LiteralPath $source).Hash -cne $receipt.source_sha256 -or (Get-FileHash -LiteralPath $photo).Hash -cne $receipt.photo_sha256 -or
    (Get-FileHash -LiteralPath $normalized).Hash -cne $receipt.normalized_sha256) { throw 'Source receipt mismatch.' }
if ($Continuity) {
    $shortReceipt = Read-Graph (Join-Path $root 'media.json')
    if ($shortReceipt.normalized_sha256 -cne (Get-FileHash -LiteralPath $shortGuide).Hash -or
        $shortReceipt.source_sha256 -cne $receipt.source_sha256 -or $shortReceipt.photo_sha256 -cne $receipt.photo_sha256 -or
        $receipt.padded_sha256 -cne (Get-FileHash -LiteralPath $padded).Hash -or
        (Read-Graph ([IO.Path]::ChangeExtension($shortCharacter, '.result.json'))).frames -ne 141) {
        throw 'Continuity source or the short benchmark differs from the verified render.'
    }
}
$weights = Get-Content -LiteralPath (Join-Path $root 'weights.json') -Raw | ConvertFrom-Json
$required = @()
if (@($modes | Where-Object { $_ -like 'bfs-character*' -and $_ -notlike 'bfs-character-masked*' }).Count) {
    $required += 'minimax_h3_character_swap_v1.1_ref2va_fro.safetensors'
}
if (@($modes | Where-Object { $_ -like 'bfs-motion*' }).Count) {
    $required += 'minimax_h3_motion_transfer_v1.0_ref2va.safetensors'
}
if (!$Standard -and $required.Count) { $required += 'minimax_h3_dmd_ref2va_8step_turbo_pruned.safetensors' }
foreach ($file in $required) {
    $cached = Join-Path $root "weights/$file"
    $pin = @($weights | Where-Object name -ceq $file)
    if ($pin.Count -ne 1 -or (Get-Item -LiteralPath $cached).Length -ne $pin[0].bytes -or (Get-FileHash -LiteralPath $cached).Hash -ine $pin[0].sha256) { throw "Invalid pinned weight: $file." }
}
$base = 'http://127.0.0.1:8090'
$comfy = 'http://127.0.0.1:8188'
$qa = $Series
$origin = @{Origin=$base}
$guard = $null; $owner = $null; $attemptedPause = $false; $ownPrompt = $null
$progressHeaders = @{'X-AI-Gateway-Progress-Key'=(Get-Content -LiteralPath (Join-Path $comfyRoot 'custom_nodes/gateway_generation_progress/progress.key') -Raw).Trim()}
$agentHeaders = @{Authorization="Bearer $((Get-Content -LiteralPath 'C:/ProgramData/AI-Mining-Agent/config.json' -Raw | ConvertFrom-Json).token)"}
function Import-Functions($file,$requiredNames) {
    $tokens = $null; $errors = $null
    $ast = [Management.Automation.Language.Parser]::ParseFile($file,[ref]$tokens,[ref]$errors)
    $result = @($ast.FindAll({param($n) $n -is [Management.Automation.Language.FunctionDefinitionAst] -and $n.Name -in $requiredNames},$false))
    if ($errors -or $result.Count -ne $requiredNames.Count) { throw 'QA helpers failed to load.' }
    [scriptblock]::Create(($result.Extent.Text -join "`n"))
}
. (Import-Functions (Join-Path $PSScriptRoot 'run-h3-turbo-ab.ps1') @('Sql','Json-Get','State','Same-Miner','Set-Mining','Queue-Clear','Check-Guard','Open-Guard','Close-Guard'))
. (Import-Functions (Join-Path $repo 'artifacts/qa/run-h3-full-replacement.ps1') @('Save-Receipt','Probe','Get-ClipPath','Invoke-Clip'))
$profile = Sql "SELECT json_build_object('id',id,'script_path',script_path) FROM miners WHERE enabled AND is_default AND process_name='SRBMiner-MULTI.exe';" | ConvertFrom-Json
if (!$profile.id -or !(Queue-Clear) -or !(Same-Miner (State))) { throw 'GPU is busy; no change was made.' }
$inputDir = Join-Path $inputRoot $Series
$loraDir = Join-Path $loraRoot $Series
foreach ($dir in @($work,$inputDir,$loraDir)) { if (Test-Path -LiteralPath $dir) { throw 'Use a fresh benchmark series.' } }
$null = New-Item -ItemType Directory -Path $work
$linked = @()
try {
    $env:RELAY_SMOKE_PASSWORD = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
    $hash = & (Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe') run (Join-Path $repo 'artifacts/quick-krea-no-vosr/smoke-password.go')
    if ($LASTEXITCODE -or $hash -notmatch '^\$bcrypt-sha256\$\$2[aby]\$\d\d\$[./a-zA-Z0-9]{53}$') { throw 'Could not initialize the offline QA account.' }
    $owner = Sql "INSERT INTO users(username,password_hash,role,account_expires_at,can_use_quick_generation,can_use_comfyui,can_use_openwebui,can_use_harness,can_manage_mining,can_train_image_lora,can_generate_video) VALUES('$qa','$hash','admin',now()+interval '2 hours',false,false,false,false,true,false,false) RETURNING id;"
    if ($owner -notmatch '^\d+$') { throw 'Could not create the QA account.' }
    $null = Invoke-WebRequest "$base/login" -NoProxy -Method Post -Headers $origin -Body @{login=$qa;password=$env:RELAY_SMOKE_PASSWORD} -SessionVariable web -TimeoutSec 20
    $page = Invoke-WebRequest "$base/admin/mining" -NoProxy -WebSession $web -TimeoutSec 20
    $csrf = [regex]::Match($page.Content,'name="csrf"\s+value="([^"]+)"').Groups[1].Value
    if (!$csrf -or !(Queue-Clear) -or !(Same-Miner (State))) { throw 'GPU ownership changed before the test.' }
    $attemptedPause = $true
    Set-Mining 'stop'
    Open-Guard
    $null = New-Item -ItemType Directory -Path $inputDir,$loraDir
    $clips = if ($Continuity) { @{ 'guide.mp4'=$padded; 'guide-short.mp4'=$shortGuide; 'character-render.mp4'=$shortCharacter } }
        else { @{ 'guide.mp4'=$normalized } }
    foreach ($name in $clips.Keys) {
        $clipAlias = Join-Path $inputDir $name
        $null = New-Item -ItemType HardLink -Path $clipAlias -Target $clips[$name]
        $linked += $clipAlias
    }
    foreach ($file in $required) {
        $alias = Join-Path $loraDir $file
        $null = New-Item -ItemType HardLink -Path $alias -Target (Join-Path $root "weights/$file")
        $linked += $alias
    }
    $results = [ordered]@{}
    foreach($mode in $modes){
        Check-Guard
        if (!(Queue-Clear)) { throw 'Queue changed before model cleanup.' }
        $null = Invoke-RestMethod "$comfy/free" -NoProxy -Method Post -ContentType 'application/json' -Body '{"unload_models":true,"free_memory":true}' -TimeoutSec 10
        Start-Sleep -Seconds 3
        $graph = Checked-Graph $mode
        Save-Receipt "$mode.graph.json" $graph
        $smi = (Get-Command nvidia-smi.exe -CommandType Application).Source
        $samples = Join-Path $work "$mode.gpu.csv"
        $monitor = Start-Process -FilePath $smi -ArgumentList @('--query-gpu=timestamp,memory.used,memory.total,utilization.gpu','--format=csv,noheader,nounits','--loop-ms=500') -RedirectStandardOutput $samples -WindowStyle Hidden -PassThru
        try {
            $window = $windows[$mode]
            $offset = if ($Continuity -and $mode.StartsWith('bfs-character')) { $shortReceipt.start_frame } else { $startFrame }
            $item = Invoke-Clip $mode $graph @(($offset+$window[0]),$window[1],$window[2]) 20
            $null = Probe (Join-Path $work "$mode.mp4") $window[2]
            $item.frames = $window[2]
        } finally {
            if (!$monitor.HasExited) { Stop-Process -Id $monitor.Id -ErrorAction SilentlyContinue }
            $null = $monitor.WaitForExit(3000)
            $monitor.Dispose()
        }
        $vram = @(Get-Content -LiteralPath $samples | ForEach-Object { if ($_ -match '^.+?,\s*(\d+),\s*\d+,\s*\d+') {[int]$Matches[1]} })
        if (!$vram.Count) { throw 'GPU telemetry did not collect any samples.' }
        $item.peak_vram_mib = ($vram | Measure-Object -Maximum).Maximum
        $item.gpu_samples = $vram.Count
        Save-Receipt "$mode.result.json" $item
        $results[$mode] = $item
        "$mode verified: $($item.frames) frames; $($item.seconds)s; peak $($item.peak_vram_mib) MiB."
    }
    if (!$Continuity -and !$Standard) { Save-Receipt 'motion-metrics-manifest.json' @{source=$normalized;cases=[ordered]@{
        'bfs-character'=(Join-Path $work 'bfs-character.mp4');'bfs-motion'=(Join-Path $work 'bfs-motion.mp4');
        'current-photo'=(Join-Path $work 'current-photo.mp4');'current-character'=(Join-Path $work 'current-character.mp4')
    }} }
} finally {
    Remove-Item Env:/RELAY_SMOKE_PASSWORD -ErrorAction SilentlyContinue
    try {
        if ($ownPrompt) { try { $null = Invoke-RestMethod "$comfy/api/jobs/$ownPrompt/cancel" -NoProxy -Method Post -TimeoutSec 12 } catch { Write-Warning 'Exact QA cancellation not confirmed.' } }
        if ($attemptedPause) {
            $until = [DateTimeOffset]::UtcNow.AddMinutes(3); $restored = $false
            do {
                if (Same-Miner (State)) { $restored = $true; break }
                if (Queue-Clear) {
                    if ($guard -and !$guard.HasExited) { try { $null = Invoke-RestMethod "$comfy/free" -NoProxy -Method Post -ContentType 'application/json' -Body '{"unload_models":true,"free_memory":true}' -TimeoutSec 10 } catch {}; Start-Sleep 3 }
                    Close-Guard
                    if (Queue-Clear) { try { Set-Mining 'start' } catch { Write-Warning 'Gateway has not confirmed resume.' } }
                }
                Start-Sleep 3
            } while ([DateTimeOffset]::UtcNow -lt $until)
            if (!$restored) { throw 'Could not confirm the original miner restoration.' }
        }
    } finally {
        Close-Guard
        foreach ($file in $linked) { Remove-Item -LiteralPath $file }
        foreach ($dir in @($inputDir,$loraDir)) {
            if ((Test-Path -LiteralPath $dir) -and !@(Get-ChildItem -LiteralPath $dir -Force).Count) { Remove-Item -LiteralPath $dir }
        }
        if ($owner -match '^\d+$') { $null = Sql "DELETE FROM users WHERE id=$owner AND username='$qa' RETURNING id;" }
    }
}
Save-Receipt 'bfs-h3-video-gpu-result.json' @{cases=$results;miner_restored=$true}
'Original managed miner restored; temporary model file links removed.'
