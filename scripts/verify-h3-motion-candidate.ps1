param(
    [switch]$SchemaOnly,[switch]$FromProductionBaseline,[switch]$Compatibility,[switch]$VideoRTX,[switch]$PhotoMotion,[switch]$BFS,[switch]$BFSVideoRelease,
    [switch]$BFSPoseComparison,[switch]$RunPoseComparison,[switch]$RunFirstFrameComparison,[switch]$BFSFragmentComparison,[switch]$RunFragmentComparison,
    [ValidateSet('720-character-standard','720-motion-turbo','720-motion-turbo-photo','720-motion-standard-photo','360-rtx-motion',
        '720-rtx-11-motion-turbo-photo','720-rtx-11-motion-standard-photo','720-rtx-11-character-turbo','720-rtx-11-motion-park-turbo',
        '1080-rtx-11-motion-park-standard','1080-rtx-11-motion-park-standard-lowmem','1080-rtx-tail5-motion-park-standard')][string[]]$BFSRun=@(),
    [ValidateRange(1024,65535)][int]$Port=18090
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$qa = Join-Path $repo 'artifacts/qa/private-backup/h3-motion-benchmark-20261124'
$prefix = 'h3-motion-preflight-' + [Guid]::NewGuid().ToString('N').Substring(0,10)
$db = $prefix + '-db'
$gateway = $prefix + '-gateway'
$network = $prefix + '-net'
$base = "http://127.0.0.1:$Port"
$origin = @{Origin=$base}
$uploaded = @{}
$startedDB = $false
$startedGateway = $false
$createdNetwork = $false
$bfsLinks = @()
$bfsModelDir = $null
$bfsResults = @()
$bfsMinerRestored = $false
$bfsActiveJob = $null
$guard = $null
$fragmentsRendered = $false
if ($BFSRun.Count -and !$BFS) { throw 'Use -BFS for the GPU tests.' }
if ($BFSVideoRelease -and (!$BFS -or $BFSRun.Count)) { throw 'Use -BFSVideoRelease with a GPU-free BFS preflight.' }
$preparedComparison = [bool]($BFSPoseComparison -or $BFSFragmentComparison)
if (($preparedComparison -and (!$BFS -or $BFSVideoRelease -or $BFSRun.Count)) -or
    ($BFSPoseComparison -and $BFSFragmentComparison) -or (($RunPoseComparison -or $RunFirstFrameComparison) -and !$BFSPoseComparison) -or
    ($RunPoseComparison -and $RunFirstFrameComparison) -or
    ($RunFragmentComparison -and !$BFSFragmentComparison)) {
    throw 'Select one separate comparison with -BFS; add its matching Run switch only for GPU work.'
}
if ($BFS -and ($SchemaOnly -or $FromProductionBaseline -or $Compatibility -or $VideoRTX -or $PhotoMotion)) { throw 'BFS is a separate candidate test.' }
$runGPU = [bool]($BFSRun.Count -or $RunPoseComparison -or $RunFirstFrameComparison -or $RunFragmentComparison)
$bfsLongRun = $preparedComparison -or @($BFSRun | Where-Object { $_ -like '*-rtx-11-*' }).Count -gt 0
$bfsTailRun = @($BFSRun | Where-Object { $_ -like '*-rtx-tail5-*' }).Count -gt 0
if (($bfsLongRun -and @($BFSRun | Where-Object { $_ -notlike '*-rtx-11-*' }).Count) -or
    ($bfsTailRun -and @($BFSRun | Where-Object { $_ -notlike '*-rtx-tail5-*' }).Count)) {
    throw 'Each BFS GPU test batch must use a single reference clip.'
}
if ($runGPU -or $preparedComparison) {
    . (Join-Path $PSScriptRoot 'bfs-gateway-qa-run.ps1')
    . (Import-BFSAdmissionHelpers)
}

function Docker([string[]]$arguments) {
    $response = & docker.exe @arguments
    if ($LASTEXITCODE) { throw "Candidate Docker step '$($arguments[0])' failed." }
    return $response
}

function CandidateSQL([string]$query) {
    return (Docker @('exec',$db,'psql','-U','postgres','-d','h3_motion_qa','-X','-qAt','-v','ON_ERROR_STOP=1','-c',$query)) -join ''
}

Push-Location $repo
try {
    if ($BFS) {
        $bfsQA = Join-Path $repo 'artifacts/qa/private-backup/bfs-h3-video'
        $recipe = Get-Content -LiteralPath (Join-Path $repo 'artifacts/photo-motion-release-20261126-r1/checks/recipe.json') -Raw | ConvertFrom-Json
        $media = Get-Content -LiteralPath (Join-Path $bfsQA 'media-long.json') -Raw | ConvertFrom-Json
        $approved = @{image_sha256=$media.photo_sha256.ToLowerInvariant();video_sha256=$media.source_sha256.ToLowerInvariant();seed=$media.seed}
        $inputDir = (Resolve-Path -LiteralPath 'C:/Work/ComfyUI/input').Path.TrimEnd('\') + '\'
        $source = @{image=(Get-Item -LiteralPath (Join-Path $inputDir $recipe.InputImage));video=(Get-Item -LiteralPath (Join-Path $inputDir $recipe.InputVideo))}
        foreach ($kind in $source.Keys) {
            if (!$source[$kind].FullName.StartsWith($inputDir,[StringComparison]::OrdinalIgnoreCase) -or
                (Get-FileHash -LiteralPath $source[$kind].FullName).Hash.ToLowerInvariant() -cne $approved."${kind}_sha256") { throw 'BFS source hash mismatch.' }
        }
        if ($BFSRun.Count -or $preparedComparison) {
            $originalVideo = $source.video
            $selected = if ($bfsLongRun) { $media }
                elseif ($bfsTailRun) { Get-Content -LiteralPath (Join-Path $bfsQA 'media-tail-5.json') -Raw | ConvertFrom-Json }
                else { Get-Content -LiteralPath (Join-Path $bfsQA 'media.json') -Raw | ConvertFrom-Json }
            $guide = if ($bfsLongRun) { 'guide-long.mp4' } elseif ($bfsTailRun) { 'guide-tail-5.mp4' } else { 'guide.mp4' }
            $frames = if ($bfsLongRun) { 264 } elseif ($bfsTailRun) { 120 } else { 141 }
            if ($bfsTailRun -and ($selected.start_frame -ne 144 -or $selected.fps -ne 24 -or
                !$selected.decoded_pixels_match -or $selected.parent_normalized_sha256 -cne $media.normalized_sha256)) {
                throw 'BFS tail must match the last five seconds of the approved guide.'
            }
            $reference = Get-Item -LiteralPath (Join-Path $bfsQA $guide)
            if ($selected.source_sha256 -cne $media.source_sha256 -or $selected.photo_sha256 -cne $media.photo_sha256 -or
                $selected.seed -ne $media.seed -or $selected.frames -ne $frames -or
                (Get-FileHash -LiteralPath $reference.FullName).Hash -cne $selected.normalized_sha256) { throw 'BFS reference receipt mismatch.' }
            $source.video = $reference
            $approved.video_sha256 = $selected.normalized_sha256.ToLowerInvariant()
            $bfsResult = (New-Item -ItemType Directory -Path (Join-Path $bfsQA "$prefix-gpu")).FullName
            if ($preparedComparison) { "QA artifacts: $(Split-Path $bfsResult -Leaf)" }
            else { "GPU artifacts: $(Split-Path $bfsResult -Leaf)" }
            if ($BFSPoseComparison) {
                $firstFrame = New-BFSFirstFrameFixture $reference $originalVideo $source.image $bfsResult
                $source.first_frame = $firstFrame.file
                $approved.first_frame_sha256 = (Get-FileHash -LiteralPath $source.first_frame.FullName).Hash.ToLowerInvariant()
            } elseif ($BFSFragmentComparison) {
                $fragmentFixtures = @(New-BFSFragmentFixtures $reference $bfsResult)
                foreach ($fixture in $fragmentFixtures) {
                    $source[$fixture.name] = $fixture.file
                    $approved["$($fixture.name)_sha256"] = $fixture.sha256
                }
            }
        }
        $loraRoot = (Resolve-Path -LiteralPath 'C:/Work/ComfyUI/models/loras').Path
        $linksDir = Join-Path $loraRoot 'BFS'
        if ($preparedComparison) {
            if (!(Test-Path -LiteralPath $linksDir -PathType Container)) { throw 'The deployed BFS weights were not found.' }
        } else {
            if (Test-Path -LiteralPath $linksDir) { throw 'Existing BFS directory was not modified.' }
            $bfsModelDir = (New-Item -ItemType Directory -Path $linksDir).FullName
        }
        $names = @('minimax_h3_character_swap_v1.1_ref2va_fro.safetensors','minimax_h3_motion_transfer_v1.0_ref2va.safetensors','minimax_h3_dmd_ref2va_8step_turbo_pruned.safetensors')
        $pins = Get-Content -LiteralPath (Join-Path $bfsQA 'weights.json') -Raw | ConvertFrom-Json
        foreach ($name in $names) {
            $pin = @($pins | Where-Object name -ceq $name)
            $target = Get-Item -LiteralPath $(if ($preparedComparison) { Join-Path $linksDir $name } else { Join-Path $bfsQA "weights/$name" })
            if ($pin.Count -ne 1 -or $target.Length -ne $pin[0].bytes -or (Get-FileHash -LiteralPath $target.FullName).Hash -ine $pin[0].sha256) { throw "Unverified BFS weight: $name." }
            if (!$preparedComparison) {
                $bfsLinks += (New-Item -ItemType HardLink -Path (Join-Path $bfsModelDir $name) -Target $target.FullName).FullName
            }
        }
    } elseif (!$SchemaOnly) {
        $inputs = Get-Content -LiteralPath (Join-Path $qa 'source.json') -Raw | ConvertFrom-Json
        $approved = Get-Content -LiteralPath (Join-Path $qa 'approved-source-receipt.json') -Raw | ConvertFrom-Json
        $assistant = Get-Content -LiteralPath (Join-Path $qa 'assistant-prompt.json') -Raw | ConvertFrom-Json
        if ($assistant.assistant_model -ne 'huihui_ai/gemma-4-abliterated:31b' -or !$assistant.prompt) { throw 'Saved Gemma prompt missing.' }
        $inputDir = (Resolve-Path -LiteralPath 'C:/Work/ComfyUI/input').Path.TrimEnd('\') + '\'
        $source = @{}
        foreach ($kind in @('image','video')) {
            $file = Get-Item -LiteralPath (Join-Path $inputDir $inputs.$kind)
            if (!$file.FullName.StartsWith($inputDir,[StringComparison]::OrdinalIgnoreCase) -or (Get-FileHash -LiteralPath $file.FullName).Hash.ToLowerInvariant() -ne $approved."${kind}_sha256") { throw 'Approved source hash mismatch.' }
            $source[$kind] = $file
        }
    }
    $image = Docker @('inspect','ai-access-gateway','--format','{{.Image}}')
    if ($image -notmatch '^sha256:[0-9a-f]{64}$') { throw 'Cannot resolve the local Gateway runtime image.' }
    $candidate = if ($VideoRTX) { 'production-release-video-rtx-r2/image/gateway' } elseif ($Compatibility) { 'production-release-compat/image/gateway' } elseif ($FromProductionBaseline) { 'production-release-r3/image/gateway' } else { 'gateway-h3-motion-candidate' }
    $receiptPrefix = if ($VideoRTX) { 'production-release-video-rtx-r2' } elseif ($Compatibility) { 'production-release-compat' } elseif ($FromProductionBaseline) { 'production-release' } else { 'candidate' }
    $photoRelease = Join-Path $repo 'artifacts/photo-motion-release-20261126-r1'
    $bfsRelease = Join-Path $repo 'artifacts/bfs-video-release-20261126-r1'
    $binary = if ($BFSVideoRelease -or $preparedComparison) {
        $checked = (Resolve-Path -LiteralPath (Join-Path $bfsRelease 'image/gateway')).Path
        $releaseReceipt = Get-Content -LiteralPath (Join-Path $bfsRelease 'release.json') -Raw | ConvertFrom-Json
        if ((Get-FileHash -LiteralPath $checked).Hash -ine $releaseReceipt.binary_sha256 -or
            ($preparedComparison -and $image.Trim() -cne $releaseReceipt.id)) { throw 'Unexpected BFS release baseline.' }
        $checked
    }
        elseif ($BFS) { (Resolve-Path -LiteralPath (Join-Path $bfsQA 'gateway-bfs-candidate')).Path }
        elseif ($PhotoMotion) { (Resolve-Path -LiteralPath (Join-Path $photoRelease 'image/gateway')).Path }
        else { (Resolve-Path -LiteralPath (Join-Path $qa $candidate)).Path }
    $token = { [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant() }
    $env:POSTGRES_PASSWORD = &$token
    $env:ADMIN_PASSWORD = &$token
    $env:RELAY_SMOKE_PASSWORD = $env:ADMIN_PASSWORD
    $env:SESSION_SECRET = &$token
    $env:DATABASE_URL = "postgres://postgres:$($env:POSTGRES_PASSWORD)@${db}:5432/h3_motion_qa?sslmode=disable"
    if (!$SchemaOnly) {
        $hash = & ./artifacts/native-tools/go1.26.6/go/bin/go.exe run ./artifacts/quick-krea-no-vosr/smoke-password.go
        if ($LASTEXITCODE -or $hash -notmatch '^\$bcrypt-sha256\$\$2[aby]\$\d\d\$[./a-zA-Z0-9]{53}$') { throw 'Cannot initialize the isolated account.' }
    }

    $null = Docker @('network','create','--label','purpose=h3-motion-preflight',$network)
    $createdNetwork = $true
    $null = Docker @('run','-d','--rm','--pull=never','--name',$db,'--network',$network,'--tmpfs','/var/lib/postgresql/data:rw,size=256m','-e','POSTGRES_PASSWORD','-e','POSTGRES_DB=h3_motion_qa','postgres:16-alpine')
    $startedDB = $true
    $deadline = [DateTimeOffset]::UtcNow.AddSeconds(30)
    do {
        docker.exe exec $db pg_isready -U postgres -d h3_motion_qa -h 127.0.0.1 | Out-Null
        if (!$LASTEXITCODE) { break }
        if ([DateTimeOffset]::UtcNow -gt $deadline) { throw 'Candidate DB did not become ready.' }
        Start-Sleep -Milliseconds 350
    } while ($true)
    $comfy = if ($SchemaOnly) { 'http://127.0.0.1:1' } else { 'http://h3-current-comfy:8188' }
    $ollama = if ($runGPU) { 'http://host.docker.internal:11434' } else { 'http://127.0.0.1:1' }
    if ($runGPU) {
        $env:COMFYUI_GENERATION_PROGRESS_TOKEN = (Get-Content -LiteralPath 'C:/Work/ComfyUI/custom_nodes/gateway_generation_progress/progress.key' -Raw).Trim()
    }
    $null = Docker @('run','-d','--rm','--pull=never','--name',$gateway,'--network',$network,'--add-host','h3-current-comfy:host-gateway',
        '-p',"127.0.0.1:${Port}:8090",'--mount',"type=bind,src=$binary,dst=/candidate,readonly",'--entrypoint','/candidate',
        '-e','DATABASE_URL','-e','SESSION_SECRET','-e','ADMIN_PASSWORD','-e','ADMIN_USERNAME=h3-candidate-bootstrap','-e',"PUBLIC_BASE_URL=$base",
        '-e',"RESTORE_DRILL_MODE=$(!$runGPU)".ToLowerInvariant(),'-e',"COMFYUI_UPSTREAM=$comfy",'-e','MEDIA_SPOOL_DIR=/tmp/h3-candidate',
        '-e',"OLLAMA_UPSTREAM=$ollama",'-e','COMFYUI_GENERATION_PROGRESS_TOKEN','-e','OPENWEBUI_UPSTREAM=http://127.0.0.1:1','-e','INFERENCE_WORKER_URL=http://127.0.0.1:1',$image)
    $startedGateway = $true
    $deadline = [DateTimeOffset]::UtcNow.AddSeconds(45)
    do {
        try { $health = Invoke-WebRequest "$base/healthz" -TimeoutSec 2 -SkipHttpErrorCheck } catch { $health = $null }
        if ($health.StatusCode -eq 200) { break }
        if ([DateTimeOffset]::UtcNow -gt $deadline) { throw 'Candidate Gateway did not become healthy.' }
        Start-Sleep -Milliseconds 400
    } while ($true)
    if ($SchemaOnly) {
        $query = 'SELECT version,name,checksum FROM public.schema_migrations ORDER BY version'
        $candidate = @(Docker @('exec',$db,'psql','-U','postgres','-d','h3_motion_qa','-X','-qAt','-v','ON_ERROR_STOP=1','-c',$query))
        $working = @(Docker @('exec','-e','PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-X','-qAt','-v','ON_ERROR_STOP=1','-c',$query))
        if (!$candidate.Count -or !$working.Count) { throw 'Missing migration catalog.' }
        $difference = @(Compare-Object $working $candidate -CaseSensitive)
        @{candidate_migrations=$candidate.Count;working_migrations=$working.Count;identical=$difference.Count -eq 0;binary_sha256=(Get-FileHash -LiteralPath $binary).Hash.ToLowerInvariant();differences=@($difference | ForEach-Object {@{version=($_.InputObject -split '\|',3)[0];side=$_.SideIndicator}})} | ConvertTo-Json -Depth 5 -Compress | Set-Content -LiteralPath (Join-Path $qa "$receiptPrefix-schema.result.json") -Encoding UTF8
        "Migration catalog: candidate=$($candidate.Count), working=$($working.Count), changed rows=$($difference.Count). Only the isolated database was migrated."
        if ($difference.Count) { throw 'The candidate cannot use the working schema as a migration-free replacement.' }
        return
    }
    $role = if ($runGPU -or $BFSVideoRelease -or $preparedComparison) { 'user' } else { 'admin' }
    $null = CandidateSQL "INSERT INTO users(username,password_hash,role,can_use_quick_generation,can_generate_image_to_image,can_generate_video,can_use_advanced_generation_settings) VALUES('h3-motion-candidate','$hash','$role',true,true,true,true);"
    $null = Invoke-WebRequest "$base/login" -Method Post -Headers $origin -Body @{login='h3-motion-candidate';password=$env:ADMIN_PASSWORD} -SessionVariable web -TimeoutSec 20
    $page = Invoke-WebRequest "$base/generate" -WebSession $web -TimeoutSec 25
    if ($page.Content -notmatch 'data-preset-id="minimax-h3-motion"' -or $page.Content -notmatch 'data-preset-id="aihub-minimax-h3"') { throw 'Separate motion and existing AIHUB modes must both be present.' }
    $csrf = [regex]::Match($page.Content,'name="csrf"\s+value="([^"]+)"')
    if (!$csrf.Success) { throw 'Candidate generation form has no CSRF token.' }
    $uploadKinds = @('image','video')
    if ($BFSPoseComparison) { $uploadKinds += 'first_frame' }
    if ($BFSFragmentComparison) { $uploadKinds += @($fragmentFixtures | ForEach-Object {$_.name}) }
    foreach ($kind in $uploadKinds) {
        $file = $source[$kind]
        $mediaKind = if ($kind -in @('image','first_frame')) { 'image' } else { 'video' }
        $reply = Invoke-RestMethod "$base/generate/upload/$mediaKind" -Method Post -WebSession $web -Headers @{Origin=$base;'X-Upload-File-Size'=[string]$file.Length} -Form @{image=$file;type='input';overwrite='false'} -TimeoutSec 75
        if ($reply.name -notmatch '^[^/\\]+$' -or $reply.subfolder -notmatch '^gateway/gateway-[a-f0-9]{24}$') { throw 'Candidate upload was not assigned its own namespace.' }
        $uploaded[$kind] = $reply.subfolder + '/' + $reply.name
        if ((Get-FileHash -LiteralPath (Join-Path $inputDir $uploaded[$kind])).Hash.ToLowerInvariant() -ne $approved."${kind}_sha256") { throw 'Ordinary ComfyUI stored different input bytes.' }
    }
    if ($BFS) {
        foreach ($option in @('character','motion')) {
            if ($page.Content -notmatch "<option value=`"$option`" data-ready=`"true`"") { throw "BFS $option is not ready in the signed-in page." }
        }
        $button = [regex]::Match($page.Content,'<button[^>]*data-preset-id="minimax-h3-video"[^>]*>').Value
        $modelID = [Net.WebUtility]::HtmlDecode([regex]::Match($button,'data-default-model-id="([^"]+)"').Groups[1].Value)
        if (!$modelID) { throw 'The ordinary MiniMax model is unavailable.' }
        $form = @{
            csrf=$csrf.Groups[1].Value;template_id='minimax-h3-video';generation_workflow='minimax-h3-video';model=$modelID;
            input_image=$uploaded.image;input_video=$uploaded.video;image_role_1='base_scene';
            positive_prompt='Follow the source performance through the ending.';seed=[string]$approved.seed;
            video_mode='references';video_quality='360';video_aspect='9:16';video_use_source_aspect='true';video_aspect_source='video';
            width='352';height='640';video_sage_attention='true';video_steps='25';
        }
        if ($BFSFragmentComparison) {
            $direct = (Get-BFSPoseComparisonCases $form)['720-full-bfs-standard']
            $fragmentCases = [ordered]@{}
            $checks = [ordered]@{}
            foreach ($fixture in $fragmentFixtures) {
                $name = $fixture.name
                $case = $direct.Clone()
                $case.input_video,$case.video_duration_seconds,$case.video_filename = $uploaded[$name],'5',"QA-$name"
                if ($name -ne 'bfs-motion-tail') {
                    $case.positive_prompt = $case.positive_prompt.Replace('including the arm gestures, footwork and final approach.','including only the gestures and footwork shown in this fragment.')
                }
                $check = Invoke-RestMethod "$base/generate/preflight" -NoProxy -Method Post -Body $case -WebSession $web -Headers $origin -TimeoutSec 45
                if (!$check.ok) { throw "BFS fragment ${name}: $(@($check.checks | ForEach-Object {$_.message}) -join '; ')" }
                if (@($check.checks | Where-Object {$_.label -eq 'Каталог нод' -and $_.level -eq 'warning'}).Count) { throw "BFS fragment $name used stale schema." }
                $checks[$name] = @{start_frame=$fixture.start;end_frame_exclusive=$fixture.end;frames=$fixture.frames;
                    sha256=$fixture.sha256;decoded_pixels_match=$true;checks=@($check.checks)}
                $fragmentCases[$name] = $case
                "BFS fragment preflight: $name, $($fixture.frames) frames OK."
            }
            $jobs = CandidateSQL 'SELECT (SELECT count(*) FROM generation_jobs)+(SELECT count(*) FROM gpu_work)+(SELECT count(*) FROM quick_generation_mining_leases);'
            if ($jobs -ne '0') { throw 'Fragment preflight unexpectedly created a job.' }
            @{cases=$checks;gpu_jobs=0;candidate_image=$image;source_frames=264;overlap_frames=22;width=704;height=1280;output_fps=24;
                video_sha256=$approved.video_sha256;photo_sha256=$approved.image_sha256;seed=$approved.seed} |
                ConvertTo-Json -Depth 8 | Set-Content -LiteralPath (Join-Path $bfsResult 'fragment-preflight.json') -Encoding utf8NoBOM
            if ($RunFragmentComparison) {
                Start-BFSGPUReservation -AccountHours 3
                foreach ($name in $fragmentCases.Keys) {
                    $bfsResults += Invoke-BFSGatewayCase $name $fragmentCases[$name]
                }
                $fragmentsRendered = $true
            }
            return
        }
        if ($BFSPoseComparison) {
            $poseCases = Get-BFSPoseComparisonCases $form
            $imagePreset = [regex]::Match($page.Content,'<button[^>]*data-preset-id="minimax-h3-image-edit"[^>]*>').Value
            $imageModel = [Net.WebUtility]::HtmlDecode([regex]::Match($imagePreset,'data-default-model-id="([^"]+)"').Groups[1].Value)
            if (!$imageModel) { throw 'MiniMax H3 Image Edit is not available for the anchor test.' }
            $imageCases = Get-BFSFirstFrameCases $form $imageModel $uploaded.first_frame $firstFrame.output_sizes
            $anchorProbe = $poseCases['720-full-pose-sdpose'].Clone()
            $anchorProbe.input_image_2,$anchorProbe.aihub_motion_anchor = $uploaded.first_frame,'true'
            $preflightCases = [ordered]@{}
            foreach ($group in @($poseCases,$imageCases)) {
                foreach ($name in $group.Keys) { $preflightCases.Add($name,$group[$name]) }
            }
            $preflightCases.Add('pose-anchor-wiring-probe',$anchorProbe)
            $checks = [ordered]@{}
            foreach ($name in $preflightCases.Keys) {
                $check = Invoke-RestMethod "$base/generate/preflight" -NoProxy -Method Post -Body $preflightCases[$name] -WebSession $web -Headers $origin -TimeoutSec 45
                if (!$check.ok) { throw "Pose comparison ${name}: $(@($check.checks | ForEach-Object {$_.message}) -join '; ')" }
                if (@($check.checks | Where-Object {$_.label -eq 'Каталог нод' -and $_.level -eq 'warning'}).Count) { throw "Pose comparison $name used stale schema." }
                $checks[$name] = @{checks=@($check.checks);workflow=$preflightCases[$name].generation_workflow}
                "Pose comparison preflight: $name OK."
            }
            $jobs = CandidateSQL 'SELECT (SELECT count(*) FROM generation_jobs)+(SELECT count(*) FROM gpu_work)+(SELECT count(*) FROM quick_generation_mining_leases);'
            if ($jobs -ne '0') { throw 'Pose comparison preflight unexpectedly created a job.' }
            @{cases=$checks;gpu_jobs=0;candidate_image=$image;input_frames=264;width=704;height=1280;output_fps=24;seed=$approved.seed;
                video_sha256=$approved.video_sha256;photo_sha256=$approved.image_sha256;first_frame_sha256=$approved.first_frame_sha256;
                first_frame_index=0;image_output_sizes=$firstFrame.output_sizes;anchor_probe='wiring only; replace with the generated image before testing anchor quality'} |
                ConvertTo-Json -Depth 8 | Set-Content -LiteralPath (Join-Path $bfsResult 'pose-comparison-preflight.json') -Encoding utf8NoBOM
            if ($RunPoseComparison) {
                Start-BFSGPUReservation -AccountHours 3
                foreach ($name in $poseCases.Keys) {
                    $render = Invoke-BFSGatewayCase $name $poseCases[$name]
                    $bfsResults += $render
                    if ($name -like '720-full-pose-*') {
                        Export-BFSPoseGuide $name $render.prompt_id $uploaded.video
                    }
                }
                Save-BFSPoseComparison $source.video $bfsResults
            }
            if ($RunFirstFrameComparison) {
                Start-BFSGPUReservation
                foreach ($name in $imageCases.Keys) {
                    $case = $imageCases[$name]
                    $bfsResults += Invoke-BFSGatewayCase $name $case ([int]$case.width) ([int]$case.height)
                }
                $anchor = Get-Item -LiteralPath (Join-Path $bfsResult 'first-frame-video-aspect.png')
                $reply = Invoke-RestMethod "$base/generate/upload/image" -NoProxy -Method Post -WebSession $web -Headers @{Origin=$base;'X-Upload-File-Size'=[string]$anchor.Length} -Form @{image=$anchor;type='input';overwrite='false'} -TimeoutSec 60
                if ($reply.name -notmatch '^[^/\\]+$' -or $reply.subfolder -notmatch '^gateway/gateway-[a-f0-9]{24}$') { throw 'Unexpected generated anchor upload namespace.' }
                $uploaded.anchor = $reply.subfolder + '/' + $reply.name
                $approved.anchor_sha256 = (Get-FileHash -LiteralPath $anchor.FullName).Hash.ToLowerInvariant()
                if ((Get-FileHash -LiteralPath (Join-Path $inputDir $uploaded.anchor)).Hash -ine $approved.anchor_sha256) { throw 'Uploaded anchor differs from rendered PNG.' }
                $anchorProbe.input_image_2,$anchorProbe.image_role_2 = $uploaded.anchor,'first_frame'
                $strict = Invoke-RestMethod "$base/generate/preflight" -NoProxy -Method Post -Body $anchorProbe -WebSession $web -Headers $origin -TimeoutSec 45
                if (!$strict.ok) { throw 'Generated first frame did not pass Pose preflight.' }
                $anchored = Invoke-BFSGatewayCase '720-full-pose-anchor' $anchorProbe
                $bfsResults += $anchored
                Confirm-BFSPoseAnchor $anchored.prompt_id $uploaded.anchor
            }
            return
        }
        if ($BFSRun.Count) {
            $readyCases = [ordered]@{}
            foreach ($name in $BFSRun) {
                $case = $form.Clone()
                $fullHD = $name -like '1080-rtx-*'
                $rtx = $name -eq '360-rtx-motion' -or $bfsLongRun -or $bfsTailRun
                $character = $name -like '720-character-*' -or $name -eq '720-rtx-11-character-turbo'
                $case.video_bfs_mode = if ($character) { 'character' } else { 'motion' }
                $case.video_bfs_turbo = ($name -notlike '*-standard*').ToString().ToLowerInvariant()
                $case.video_quality = if ($fullHD) { '1080' }
                    elseif ($name -eq '360-rtx-motion') { '360' }
                    else { '720' }
                $case.video_filename = "QA-BFS-$name"
                if ($name -like '*-photo') {
                    $case.positive_prompt = 'One continuous fixed-camera shot at the outdoor park in <Picture 1>: a paved path, green trees, greenery and natural daylight. Keep the same woman, dark-rooted warm blonde hair in loose waves, black biker jacket over a dark crop top, black choker and pendant, wide black trousers and white shoes. Use the video only for the visible poses, hand and foot movement and exact rhythm. Follow through the final approach and hand gesture. No pool, indoor hallway, neon, invented reversal, cut, zoom or camera change.'
                }
                if ($name -eq '720-rtx-11-character-turbo') {
                    $case.image_role_1 = 'identity'
                    $case.positive_prompt = 'Keep the video location, water, architecture, lights and framing. Replace only the performer with the woman from <Picture 1>, including her face, hair and black outfit. Keep the timing of every step, torso turn, arm gesture and final approach in the guide.'
                }
                if ($name -eq '720-rtx-11-motion-park-turbo' -or $fullHD) { $case.positive_prompt = Get-BFSParkMotionPrompt }
                if ($name -eq '1080-rtx-11-motion-park-standard-lowmem') {
                    $case.video_low_vram_attention,$case.video_low_vram_head_chunks = 'true','8'
                    $case.video_chunk_feed_forward,$case.video_chunk_feed_forward_chunks = 'true','8'
                }
                if ($rtx) {
                    $case.video_rife_enabled,$case.video_interpolation_engine,$case.video_rife_multiplier = 'true','rtx','2'
                    if (!$fullHD) {
                        $case.video_rtx_enabled,$case.video_rtx_scale,$case.video_rtx_quality = 'true','1.5','ULTRA'
                    }
                }
                $check = Invoke-RestMethod "$base/generate/preflight" -Method Post -Body $case -WebSession $web -Headers $origin -TimeoutSec 50
                if (!$check.ok) { throw "BFS ${name}: $(@($check.checks | ForEach-Object {$_.message}) -join '; ')" }
                $readyCases.Add($name,$case)
            }
            $accountHours = if (@($readyCases.Keys | Where-Object { $_ -like '1080-rtx-11-*' }).Count) { 3 } else { 2 }
            Start-BFSGPUReservation -AccountHours $accountHours
            foreach ($name in $readyCases.Keys) {
                $bfsResults += Invoke-BFSGatewayCase $name $readyCases[$name]
            }
            return
        }
        $legacy = Invoke-RestMethod "$base/generate/preflight" -Method Post -Body $form -WebSession $web -Headers $origin -TimeoutSec 50
        if (!$legacy.ok) { throw 'An older MiniMax request without BFS fields must still pass preflight.' }
        $cases = @('legacy-no-bfs-fields')
        foreach ($mode in @('off','character','motion')) {
            foreach ($turbo in @('false','true')) {
                if ($mode -eq 'off' -and $turbo -eq 'true') { continue }
                $form.video_bfs_mode,$form.video_bfs_turbo = $mode,$turbo
                $result = Invoke-RestMethod "$base/generate/preflight" -Method Post -Body $form -WebSession $web -Headers $origin -TimeoutSec 50
                if (!$result.ok) { throw "BFS $mode turbo=${turbo}: $(@($result.checks | ForEach-Object {$_.message}) -join '; ')" }
                $cases += "$mode-$turbo"
                "Isolated Gateway preflight: $mode turbo=$turbo OK."
            }
        }
        $form.draft_revision = '0'
        $null = Invoke-RestMethod "$base/generate/draft" -Method Post -Body $form -WebSession $web -Headers $origin -TimeoutSec 20
        $draft = Invoke-RestMethod "$base/generate/draft" -WebSession $web -TimeoutSec 20
        if ($draft.draft.values.video_bfs_mode -ne 'motion' -or $draft.draft.values.video_bfs_turbo -ne 'true') { throw 'Gateway draft lost the BFS task or profile.' }
        $jobs = CandidateSQL 'SELECT (SELECT count(*) FROM generation_jobs)+(SELECT count(*) FROM gpu_work)+(SELECT count(*) FROM quick_generation_mining_leases);'
        if ($jobs -ne '0') { throw 'BFS preflight unexpectedly created a job.' }
        $preflight = Join-Path $bfsQA 'gateway-preflight.json'
        if ($BFSVideoRelease) {
            foreach ($width in @(390,1440)) {
                $null = CandidateSQL "INSERT INTO users(username,password_hash,role,can_use_quick_generation,can_generate_image_to_image,can_generate_video,can_use_advanced_generation_settings) VALUES('h3-bfs-browser-$width','$hash','user',true,true,true,true);"
            }
            & node.exe (Join-Path $PSScriptRoot 'verify-bfs-video-release-ui.cjs') $base $bfsRelease
            if ($LASTEXITCODE) { throw 'The staged BFS browser checks failed.' }
            $preflight = Join-Path $bfsRelease 'preflight.json'
        }
        @{cases=$cases;draft_preserves_bfs=$true;gpu_jobs=0;owned_uploads=2;real_comfy_schema=$true;ui_verified=[bool]$BFSVideoRelease;binary_sha256=(Get-FileHash -LiteralPath $binary).Hash.ToLowerInvariant()} |
            ConvertTo-Json -Compress | Set-Content -LiteralPath $preflight -Encoding utf8NoBOM
        return
    }
    if ($PhotoMotion) {
        if ($page.Content -notmatch 'name="video_photo_motion_parts"') { throw 'Optional fragments are missing from the signed-in page.' }
        $button = [regex]::Match($page.Content,'<button[^>]*data-preset-id="minimax-h3-video"[^>]*>').Value
        $modelID = [Net.WebUtility]::HtmlDecode([regex]::Match($button,'data-default-model-id="([^"]+)"').Groups[1].Value)
        if (!$modelID) { throw 'The ordinary MiniMax model is unavailable.' }
        $form = @{
            csrf=$csrf.Groups[1].Value; template_id='minimax-h3-video'; generation_workflow='minimax-h3-video'; model=$modelID;
            input_image=$uploaded.image; input_video=$uploaded.video; image_role_1='base_scene';
            positive_prompt='Outdoor scene and person from the photo. Match the video movements. Keep hands empty.';
            video_mode='references'; video_photo_motion='true'; video_quality='720'; video_aspect='9:16';
            width='704'; height='1280'; seed='42'; video_steps='25'; video_sage_attention='true';
            video_rife_enabled='true'; video_interpolation_engine='rtx'; video_rife_multiplier='2'; video_rtx_enabled='false';
        }
        $cases = @()
        foreach ($flag in @('false','true')) {
            $form.video_photo_motion_parts = $flag
            $result = Invoke-RestMethod "$base/generate/preflight" -Method Post -Body $form -WebSession $web -Headers $origin -TimeoutSec 50
            if (!$result.ok) { throw "Photo-motion preflight (parts=$flag): $(@($result.checks | ForEach-Object {$_.message}) -join '; ')" }
            $cases += $flag
            "Ordinary 720p MiniMax preflight: parts=$flag OK."
        }
        $jobs = CandidateSQL 'SELECT (SELECT count(*) FROM generation_jobs)+(SELECT count(*) FROM gpu_work)+(SELECT count(*) FROM quick_generation_mining_leases);'
        if ($jobs -ne '0') { throw 'Preflight unexpectedly created a job.' }
        @{cases=$cases;gpu_jobs=0;binary_sha256=(Get-FileHash -LiteralPath $binary).Hash.ToLowerInvariant()} |
            ConvertTo-Json -Compress | Set-Content -LiteralPath (Join-Path $photoRelease 'checks/preflight.json') -Encoding utf8NoBOM
        return
    }
    $form = @{
        csrf=$csrf.Groups[1].Value; template_id='minimax-h3-video'; generation_workflow='minimax-h3-motion';
        input_image=$uploaded.image; input_video=$uploaded.video; image_role_1='identity'; positive_prompt=$assistant.prompt; seed=[string]$approved.seed;
        video_mode='references'; video_quality='480'; video_aspect='9:16'; width='384'; height='704'; video_duration_seconds='5';
        aihub_mode='video'; aihub_audio_source='native'; aihub_match_duration='true'; video_rtx_enabled='false'; aihub_dlss_enabled='false'; aihub_fg_enabled='false';
    }
    $passed = @()
    foreach ($test in @(@('01-rgb-detailed','motion_transfer','detailed','none','8'),@('02-rgb-compact','motion_transfer','compact','none','8'),@('03-rgb-sapiens','motion_transfer','compact','sapiens','8'),@('04-ref2va-pose','pose_transfer','compact','none','20'))) {
        $graph = Get-Content -LiteralPath (Join-Path $qa ('normal-comfy-graphs/'+$test[0]+'.json')) -Raw | ConvertFrom-Json -AsHashtable
        $weights = $graph['1'].inputs.unet_name
        $form.model = 'minimax_h3:' + [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($weights)).TrimEnd('=').Replace('+','-').Replace('/','_')
        $form.aihub_task,$form.aihub_reference_detail,$form.aihub_mask,$form.aihub_steps = $test[1],$test[2],$test[3],$test[4]
        $result = Invoke-RestMethod "$base/generate/preflight" -Method Post -Body $form -WebSession $web -Headers $origin -TimeoutSec 45
        if (!$result.ok) { throw "Candidate preflight $($test[0]): $(@($result.checks | ForEach-Object {$_.message}) -join '; ')" }
        $passed += $test[0]
        "Ordinary ComfyUI preflight: $($test[0]) OK"
    }
    if ($VideoRTX) {
        if ($page.Content -notmatch 'name="video_aspect_source"' -or $page.Content -notmatch 'name="video_interpolation_engine"' -or $page.Content -notmatch '<option value="360">360p</option>') { throw 'Video controls missing from the signed-in generation page.' }
        $button = [regex]::Match($page.Content,'<button[^>]*data-preset-id="minimax-h3-video"[^>]*>').Value
        $standardModel = [Net.WebUtility]::HtmlDecode([regex]::Match($button,'data-default-model-id="([^"]+)"').Groups[1].Value)
        if (!$standardModel) { throw 'Ordinary MiniMax model is not available.' }
        $standard = @{
            csrf=$form.csrf; template_id='minimax-h3-video'; generation_workflow='minimax-h3-video'; model=$standardModel;
            positive_prompt='A ceramic vase beside a window. Stable camera.'; video_mode='references'; seed='42';
            video_aspect='16:9'; video_use_source_aspect='false'; video_duration_seconds='5'; video_steps='25';
            video_sage_attention='true'; width='1024'; height='1024';
        }
        foreach ($quality in @(360,480,720,1080,1440)) {
            $standard.video_quality = [string]$quality
            $result = Invoke-RestMethod "$base/generate/preflight" -Method Post -Body $standard -WebSession $web -Headers $origin -TimeoutSec 45
            if (!$result.ok) { throw "Standard MiniMax preflight ${quality}p: $(@($result.checks | ForEach-Object {$_.message}) -join '; ')" }
            $passed += "standard-${quality}p"
        }
        $standard.input_image,$standard.input_video = $uploaded.image,$uploaded.video
        $standard.video_quality,$standard.video_duration_seconds,$standard.video_match_reference_duration = '720','11','true'
        $standard.video_use_source_aspect,$standard.video_aspect_source = 'true','video'
        $standard.video_rife_enabled,$standard.video_interpolation_engine,$standard.video_rife_multiplier = 'true','rtx','2'
        $standard.video_rtx_enabled,$standard.video_rtx_scale,$standard.video_rtx_quality = 'true','1.5','ULTRA'
        foreach ($steps in @(20,25)) {
            $standard.video_steps = [string]$steps
            $result = Invoke-RestMethod "$base/generate/preflight" -Method Post -Body $standard -WebSession $web -Headers $origin -TimeoutSec 60
            if (!$result.ok) { throw "Sage RTX preflight $steps steps: $(@($result.checks | ForEach-Object {$_.message}) -join '; ')" }
            $passed += "standard-sage-rtx-$steps"
        }
        "Standard MiniMax preflight: all five presets and both combined RTX graphs OK."
    }
    $form.draft_video_workspaces = [ordered]@{
        'minimax-h3-motion' = @{positive_prompt=$assistant.prompt;aihub_task='pose_transfer';aihub_steps='20'};
        'aihub-minimax-h3' = @{positive_prompt='Fixture for the separate legacy workspace.';aihub_task='reference';aihub_steps='8'};
    } | ConvertTo-Json -Depth 5 -Compress
    $form.draft_revision = '0'
    $null = Invoke-RestMethod "$base/generate/draft" -Method Post -Body $form -WebSession $web -Headers $origin -TimeoutSec 20
    $draft = Invoke-RestMethod "$base/generate/draft" -WebSession $web -TimeoutSec 20
    $workspaces = $draft.draft.values.draft_video_workspaces | ConvertFrom-Json
    if ($workspaces.'minimax-h3-motion'.positive_prompt -ne $assistant.prompt -or $workspaces.'aihub-minimax-h3'.positive_prompt -ne 'Fixture for the separate legacy workspace.' -or $workspaces.'minimax-h3-motion'.aihub_steps -ne '20' -or $workspaces.'aihub-minimax-h3'.aihub_steps -ne '8') { throw 'Candidate settings crossed workspace boundaries.' }
    if ((CandidateSQL 'SELECT (SELECT count(*) FROM generation_jobs)+(SELECT count(*) FROM gpu_work)+(SELECT count(*) FROM quick_generation_mining_leases);') -ne '0') { throw 'Preflight unexpectedly created a job or GPU reservation.' }
    @{cases=$passed;workspaces_isolated=$true;real_comfy_schema=$true;owned_uploads=2;gpu_jobs=0;binary_sha256=(Get-FileHash -LiteralPath $binary).Hash.ToLowerInvariant();verified_utc=[DateTimeOffset]::UtcNow.ToString('o')} | ConvertTo-Json -Compress | Set-Content -LiteralPath (Join-Path $qa "$receiptPrefix-preflight.result.json") -Encoding UTF8
} finally {
    if ($bfsActiveJob -match '^[a-f0-9]{24}$' -and $startedGateway) {
        try {
            $null = Invoke-RestMethod "$base/generate/jobs/cancel" -Method Post -Body @{csrf=$csrf.Groups[1].Value;job_id=$bfsActiveJob} -WebSession $web -Headers $origin -TimeoutSec 18
        } catch { Write-Warning 'Exact test-job cancellation was not confirmed.' }
    }
    if ($startedGateway) { docker.exe stop $gateway | Out-Null }
    if ($runGPU) {
        try {
            $bfsMinerRestored = Stop-BFSGPUReservation
            if ($bfsMinerRestored) { 'Existing managed miner restored.' }
        } catch { Write-Warning $_.Exception.Message }
        if ($bfsResult) {
            @{cases=$bfsResults;miner_restored=$bfsMinerRestored;production_gateway_restarted=$false} | ConvertTo-Json -Depth 6 -Compress |
                Set-Content -LiteralPath (Join-Path $bfsResult 'gateway-gpu-receipt.json') -Encoding utf8NoBOM
        }
    }
    if ($startedDB) { docker.exe stop $db | Out-Null }
    if ($createdNetwork) { docker.exe network rm $network | Out-Null }
    foreach ($kind in $uploaded.Keys) {
        $path = Resolve-Path -LiteralPath (Join-Path $inputDir $uploaded[$kind]) -ErrorAction SilentlyContinue
        if ($path -and $path.Path.StartsWith($inputDir,[StringComparison]::OrdinalIgnoreCase) -and (Get-FileHash -LiteralPath $path.Path).Hash.ToLowerInvariant() -eq $approved."${kind}_sha256") { Remove-Item -LiteralPath $path.Path }
    }
    foreach ($link in $bfsLinks) { Remove-Item -LiteralPath $link }
    if ($bfsModelDir -and !@(Get-ChildItem -LiteralPath $bfsModelDir -Force).Count) { Remove-Item -LiteralPath $bfsModelDir }
    Remove-Item Env:POSTGRES_PASSWORD,Env:ADMIN_PASSWORD,Env:RELAY_SMOKE_PASSWORD,Env:SESSION_SECRET,Env:DATABASE_URL,Env:COMFYUI_GENERATION_PROGRESS_TOKEN -ErrorAction SilentlyContinue
    Pop-Location
    if ($bfsMayHavePaused -and !$bfsMinerRestored) { throw 'Test ended without a confirmed miner restoration.' }
    if ($fragmentsRendered) {
        & (Join-Path $PSScriptRoot 'assemble-bfs-h3-video-qa.ps1') -Directory $bfsResult -Source $source.video.FullName -Width 704 -Height 1280 -SegmentsOnly
    }
}
