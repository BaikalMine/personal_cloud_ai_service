function Import-BFSAdmissionHelpers {
    $tokens = $null; $parseErrors = $null
    $ast = [Management.Automation.Language.Parser]::ParseFile((Join-Path $PSScriptRoot 'run-h3-turbo-ab.ps1'),[ref]$tokens,[ref]$parseErrors)
    $names = @('Sql','Json-Get','State','Same-Miner','Set-Mining','Queue-Clear','Check-Guard','Open-Guard','Close-Guard')
    $definitions = @($ast.FindAll({param($n) $n -is [Management.Automation.Language.FunctionDefinitionAst] -and $n.Name -in $names},$false))
    if ($parseErrors -or $definitions.Count -ne $names.Count) { throw 'Existing GPU admission helpers could not be loaded.' }
    [scriptblock]::Create(($definitions.Extent.Text -join "`n"))
}

function Use-BFSProdMiningCommand([string]$action) {
    $base = 'http://127.0.0.1:8090'
    $origin = @{Origin=$base}
    $web = $script:bfsMiningSession
    $csrf = $script:bfsMiningCSRF
    Set-Mining $action
}

function Test-BFSProductionQueueClear {
    $comfy = 'http://127.0.0.1:8188'
    Queue-Clear
}

function Start-BFSGPUReservation([ValidateRange(2,3)][int]$AccountHours=2) {
    $script:qaMiningUser = 'bfs-reservation-' + [guid]::NewGuid().ToString('N').Substring(0,12)
    $script:agentHeaders = @{Authorization="Bearer $((Get-Content -LiteralPath 'C:/ProgramData/AI-Mining-Agent/config.json' -Raw|ConvertFrom-Json).token)"}
    $script:profile = Sql "SELECT json_build_object('id',id,'script_path',script_path) FROM miners WHERE enabled AND is_default AND process_name='SRBMiner-MULTI.exe';" | ConvertFrom-Json
    if (!$profile.id -or !(Test-BFSProductionQueueClear) -or !(Same-Miner (State))) {
        throw 'GPU is not idle with its managed miner running; no GPU change made.'
    }
    $miningBase = 'http://127.0.0.1:8090'
    $miningOrigin = @{Origin=$miningBase}
    $script:bfsMiningOwner = Sql "INSERT INTO users(username,password_hash,role,account_expires_at,can_use_quick_generation,can_use_comfyui,can_use_openwebui,can_use_harness,can_manage_mining,can_train_image_lora,can_generate_video) VALUES('$qaMiningUser','$hash','admin',now()+make_interval(hours => $AccountHours),false,false,false,false,true,false,false) RETURNING id;"
    if ($bfsMiningOwner -notmatch '^\d+$') { throw 'Could not create the temporary mining control account.' }
    $null = Invoke-WebRequest "$miningBase/login" -NoProxy -Method Post -Headers $miningOrigin -Body @{login=$qaMiningUser;password=$env:ADMIN_PASSWORD} -SessionVariable miningSession -TimeoutSec 20
    $script:bfsMiningSession = $miningSession
    $miningPage = Invoke-WebRequest "$miningBase/admin/mining" -NoProxy -WebSession $bfsMiningSession -TimeoutSec 20
    $script:bfsMiningCSRF = [regex]::Match($miningPage.Content,'name="csrf"\s+value="([^"]+)"').Groups[1].Value
    if (!$bfsMiningCSRF -or !(Test-BFSProductionQueueClear) -or !(Same-Miner (State))) { throw 'GPU changed state before the reservation.' }
    $script:bfsMayHavePaused = $true
    Use-BFSProdMiningCommand 'stop'
    Open-Guard
    if (!(Test-BFSProductionQueueClear) -or (State).running) { throw 'GPU ownership changed at admission.' }
    'Reserved the shared GPU; managed miner paused.'
}

function Stop-BFSGPUReservation {
    try {
        if ($bfsMayHavePaused) {
            $deadline = [DateTimeOffset]::UtcNow.AddMinutes(3)
            do {
                if (Same-Miner (State)) { return $true }
                if (Test-BFSProductionQueueClear) {
                    if ($guard -and !$guard.HasExited) {
                        try { $null = Invoke-RestMethod 'http://127.0.0.1:8188/free' -NoProxy -Method Post -ContentType 'application/json' -Body '{"unload_models":true,"free_memory":true}' -TimeoutSec 10 } catch {}
                        Start-Sleep -Seconds 3
                    }
                    Close-Guard
                    if (Test-BFSProductionQueueClear) {
                        try { Use-BFSProdMiningCommand 'start' } catch { Write-Warning 'The existing Gateway has not yet confirmed miner resume.' }
                    }
                } else {
                    Close-Guard
                }
                Start-Sleep -Seconds 3
            } while ([DateTimeOffset]::UtcNow -lt $deadline)
            throw 'Original miner restoration was not confirmed. No external work was cancelled.'
        }
        return $false
    } finally {
        Close-Guard
        if ($bfsMiningOwner -match '^\d+$' -and $qaMiningUser -match '^bfs-reservation-[a-f0-9]{12}$') {
            $null = Sql "DELETE FROM users WHERE id=$bfsMiningOwner AND username='$qaMiningUser' RETURNING id;"
        }
    }
}

function Get-BFSParkMotionPrompt {
    'Every frame takes place outdoors on the same park path shown in <Picture 1>, with open sky through leafy trees, green shrubs, pale paving and warm daylight. The opening frame already shows that same park. The camera stays fixed. The woman from the photo wears the same black biker jacket, black top, choker, loose black trousers and white shoes. Match the motion guide at each timestamp, including the arm gestures, footwork and final approach. Her hands are empty. The park stays unchanged behind her from the beginning to the final frame.'
}

function Get-BFSPoseComparisonCases([hashtable]$form) {
    $baseForm = $form.Clone()
    $weights = 'MiniMax\MiniMax_H3_Ref2VA_pruned_int8_convrot.safetensors'
    $poseModel = 'minimax_h3:' + [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($weights)).TrimEnd('=').Replace('+','-').Replace('/','_')
    $baseForm.positive_prompt = Get-BFSParkMotionPrompt
    $baseForm.video_quality,$baseForm.video_aspect,$baseForm.video_use_source_aspect = '720','9:16','false'
    $baseForm.width,$baseForm.height,$baseForm.video_duration_seconds = '704','1280','11'
    $baseForm.video_rtx_enabled,$baseForm.video_rife_enabled,$baseForm.video_output_crf = 'false','false','19'
    $bfs = $baseForm.Clone()
    $bfs.video_bfs_mode,$bfs.video_bfs_turbo,$bfs.video_steps,$bfs.video_filename = 'motion','false','25','QA-BFS-pose-compare'
    $pose = $baseForm.Clone()
    $pose.model = $poseModel
    $pose.image_role_1 = 'identity'
    $pose.generation_workflow,$pose.aihub_mode,$pose.aihub_task = 'minimax-h3-motion','video','pose_transfer'
    $pose.aihub_match_duration,$pose.aihub_motion_canvas = 'true','portrait_720'
    $pose.aihub_steps,$pose.aihub_mask,$pose.aihub_audio_source = '25','none','native'
    $pose.aihub_motion_guide,$pose.aihub_dlss_enabled,$pose.aihub_fg_enabled = 'false','false','false'
    return [ordered]@{'720-full-bfs-standard'=$bfs;'720-full-pose-sdpose'=$pose}
}

function New-BFSFragmentFixtures([System.IO.FileInfo]$source,[string]$directory) {
    $bin = 'C:/Work/ComfyUI/custom_nodes/ComfyUI-DLSS5-Enhancer/ffmpeg/bin'
    $ffmpeg = Join-Path $bin 'ffmpeg.exe'
    $ffprobe = Join-Path $bin 'ffprobe.exe'
    $windows = @(
        @{name='bfs-motion-first';start=0;end=124},
        @{name='bfs-motion-middle';start=102;end=226},
        @{name='bfs-motion-tail';start=204;end=264}
    )
    foreach ($window in $windows) {
        $file = Join-Path $directory "$($window.name)-reference.mp4"
        $trim = "trim=start_frame=$($window.start):end_frame=$($window.end),setpts=PTS-STARTPTS"
        & $ffmpeg -v error -nostdin -n -threads 2 -i $source.FullName -an -vf $trim -c:v libx264 -crf 0 -pix_fmt yuv420p -threads 2 $file
        if ($LASTEXITCODE) { throw 'Could not extract the approved fragment.' }
        $v = (& $ffprobe -v error -select_streams v:0 -show_entries stream=width,height,nb_frames,avg_frame_rate -of json $file | ConvertFrom-Json).streams[0]
        $count = $window.end - $window.start
        if ($LASTEXITCODE -or $v.nb_frames -ne [string]$count -or $v.avg_frame_rate -ne '24/1' -or $v.width -ne 352 -or $v.height -ne 640) {
            throw 'Fragment does not match the approved 24 FPS grid.'
        }
        $srcHash = & $ffmpeg -v error -nostdin -threads 2 -i $source.FullName -an -vf $trim -f hash -hash sha256 -
        if ($LASTEXITCODE) { throw 'Could not hash source fragment pixels.' }
        $actualHash = & $ffmpeg -v error -nostdin -threads 2 -i $file -an -f hash -hash sha256 -
        if ($LASTEXITCODE -or $srcHash -cne $actualHash) { throw 'Fragment pixels differ from the original timeline.' }
        [ordered]@{name=$window.name;start=$window.start;end=$window.end;frames=$count;file=(Get-Item -LiteralPath $file);
            sha256=(Get-FileHash -LiteralPath $file).Hash.ToLowerInvariant()}
    }
}

function New-BFSFirstFrameFixture($clip,$video,$photo,[string]$directory) {
    $bin = 'C:/Work/ComfyUI/custom_nodes/ComfyUI-DLSS5-Enhancer/ffmpeg/bin'
    $frame = Join-Path $directory 'fragment-first-frame.png'
    & (Join-Path $bin 'ffmpeg.exe') -v error -nostdin -n -threads 2 -i $clip.FullName -map '0:v:0' -frames:v 1 -update 1 $frame
    if ($LASTEXITCODE) { throw 'Could not extract the first frame of the approved clip.' }
    $sizes = [ordered]@{}
    foreach ($file in @($video,$photo)) {
        $s = (& (Join-Path $bin 'ffprobe.exe') -v error -select_streams v:0 -show_entries 'stream=width,height:stream_side_data=rotation' -of json $file.FullName | ConvertFrom-Json).streams[0]
        if ($LASTEXITCODE -or !$s.width -or !$s.height) { throw 'Unable to read an aspect reference.' }
        $w,$h = [int]$s.width,[int]$s.height
        if (@($s.side_data_list | Where-Object { [int]$_.rotation % 180 -ne 0 }).Count) { $w,$h = $h,$w }
        $ratio = $w / $h
        $best = $null
        foreach ($candidateW in 8..128) {
            $outW = 32 * $candidateW
            $outH = 32 * [int][Math]::Round($outW / $ratio / 32)
            $area = $outW * $outH
            if ($area -lt 3500000 -or $area -gt 4700000 -or $outH -gt 4096) { continue }
            $error = [Math]::Abs(($outW / $outH) / $ratio - 1)
            $score = 10 * $error + [Math]::Abs($area - 4000000) / 4000000
            if ($null -eq $best -or $score -lt $best.score) {
                $best = @{source_width=$w;source_height=$h;width=$outW;height=$outH;aspect_error_pct=[Math]::Round(100*$error,3);score=$score}
            }
        }
        if (!$best -or $best.aspect_error_pct -gt 1) { throw 'Cannot preserve the requested aspect within the 4 MP image budget.' }
        $best.Remove('score')
        $role = if (!$sizes.Count) { 'video' } else { 'photo' }
        $sizes[$role] = $best
    }
    return @{file=(Get-Item -LiteralPath $frame);output_sizes=$sizes;fragment_frame_index=0}
}

function Get-BFSFirstFrameCases([hashtable]$form,[string]$model,[string]$firstFrame,[System.Collections.IDictionary]$sizes) {
    $cases = [ordered]@{}
    foreach ($entry in $sizes.GetEnumerator()) {
        $g = $entry.Value
        $mp = ($g.width * $g.height / 1000000).ToString('0.######',[CultureInfo]::InvariantCulture)
        $cases["first-frame-$($entry.Key)-aspect"] = @{
            csrf=$form.csrf;template_id='image-to-image';generation_workflow='minimax-h3-image-edit';model=$model;
            input_image=$form.input_image;input_image_2=$firstFrame;image_role_1='base_scene';image_role_2='pose_composition';
            width=[string]$g.width;height=[string]$g.height;aspect_ratio='custom';dimension_multiple='32';max_longest_side='0';output_megapixels=$mp;
            steps='6';cfg='1';denoise='1';sampler='euler';scheduler='simple';seed=$form.seed;loras_configured='true';
            positive_prompt='Edit <Picture 1>. Preserve its park path, paving layout, trees, camera, colors and daylight. Keep the same woman, face, hair and black outfit from Picture 1. Change only her pose and gesture to match the performer at this instant in <Picture 2>, including the position of both hands and the tilt of her head. Picture 2 is only a pose reference. The whole scene remains the park in Picture 1.'
        }
    }
    return $cases
}

function Get-BFSPoseGuideGraph([System.Collections.IDictionary]$graph,[string]$source,[string]$folder,[ValidateRange(120,264)][int]$frameCount=264) {
    $control = @($graph.GetEnumerator() | Where-Object {$_.Value.class_type -eq 'MiniMaxH3FunControlNetApply'})
    if ($control.Count -ne 1 -or $folder -notmatch '^h3-motion-preflight-[a-f0-9]{10}$') { throw 'Unexpected pose preview source graph.' }
    $draw = $control[0].Value.inputs.control_video[0]
    if ($graph[$draw].class_type -ne 'SDPoseDrawKeypoints') { throw 'ControlNet input is not a drawn skeleton.' }
    $seen = @{}
    $nodes = @('VHS_LoadVideo','ResizeImageMaskNode','UNETLoader','RTDETR_detect','CheckpointLoaderSimple','SDPoseKeypointExtractor','SDPoseDrawKeypoints')
    function Visit-GuideNode([string]$id) {
        if ($seen.ContainsKey($id)) { return }
        $node = $graph[$id]
        if (!$node -or $node.class_type -cnotin $nodes) { throw "Unexpected pose preview dependency: $id." }
        if ($node.class_type -eq 'VHS_LoadVideo' -and $node.inputs.video -cne $source) { throw 'Would preview a different video reference.' }
        $seen[$id] = $node
        foreach ($value in $node.inputs.Values) {
            if ($value -is [array] -and $value.Count -eq 2 -and $value[0] -is [string]) { Visit-GuideNode $value[0] }
        }
    }
    Visit-GuideNode $draw
    if (@($seen.Values | Where-Object class_type -ceq 'VHS_LoadVideo').Count -ne 1) { throw 'Pose guide must read only the approved clip.' }
    $seen.qa_pose_trim = @{class_type='ImageFromBatch';inputs=@{image=@($draw,0);batch_index=0;length=$frameCount}}
    $seen.qa_pose_export = @{class_type='VHS_VideoCombine';inputs=@{
        images=@('qa_pose_trim',0);frame_rate=24;loop_count=0;filename_prefix="$folder/pose-guide";format='video/h264-mp4';
        pix_fmt='yuv420p';crf=16;save_metadata=$false;trim_to_audio=$false;pingpong=$false;save_output=$true
    }}
    return $seen
}

function Export-BFSPoseGuide([string]$name,[string]$ownedPrompt,[string]$source) {
    Check-Guard
    if (!(Test-BFSProductionQueueClear) -or (State).running -or $ownedPrompt -notmatch '^[a-f0-9-]{36}$') { throw 'No exclusive access for the pose preview.' }
    $comfy = 'http://127.0.0.1:8188'
    $past = Json-Get "$comfy/history/$ownedPrompt"
    if (!$past[$ownedPrompt].status.completed) { throw 'No completed owned pose render.' }
    $preview = Get-BFSPoseGuideGraph $past[$ownedPrompt].prompt[2] $source $prefix
    $body = @{client_id=$prefix;prompt=$preview} | ConvertTo-Json -Depth 50 -Compress
    $submitted = Invoke-RestMethod "$comfy/prompt" -NoProxy -Method Post -ContentType 'application/json' -Body $body -TimeoutSec 15
    $previewID = $submitted.prompt_id
    if ($previewID -notmatch '^[a-f0-9-]{36}$') { throw 'No owned diagnostic preview ID.' }
    try {
        $limit = [DateTimeOffset]::UtcNow.AddMinutes(6)
        do {
            Check-Guard
            $history = Json-Get "$comfy/history/$previewID"
            $result = $history[$previewID]
            if ($result.status.status_str -eq 'error') { throw 'Pose guide diagnostic failed in ComfyUI.' }
            if ($result.status.completed) { break }
            Start-Sleep -Seconds 3
        } while ([DateTimeOffset]::UtcNow -lt $limit)
        if (!$result.status.completed) { throw 'Pose guide diagnostic did not complete.' }
        $media = @($result.outputs.qa_pose_export.gifs)
        if ($media.Count -ne 1 -or $media[0].subfolder -cne $prefix -or $media[0].type -cne 'output' -or
            $media[0].filename -notmatch '^pose-guide_[0-9]+_?\.mp4$') { throw 'Unexpected pose guide output.' }
        $file = Join-Path $bfsResult "$name-guide.mp4"
        $null = Invoke-WebRequest "$comfy/view?filename=$([uri]::EscapeDataString($media[0].filename))&subfolder=$prefix&type=output" -NoProxy -OutFile $file -TimeoutSec 30
        $probe = 'C:/Work/ComfyUI/custom_nodes/ComfyUI-DLSS5-Enhancer/ffmpeg/bin/ffprobe.exe'
        $stream = (& $probe -v error -select_streams v:0 -show_entries stream=nb_frames,avg_frame_rate -of json $file | ConvertFrom-Json).streams[0]
        if ($LASTEXITCODE -or $stream.nb_frames -ne '264' -or $stream.avg_frame_rate -ne '24/1') { throw 'Pose preview does not match the complete source timeline.' }
        Write-Host "Exported the exact $name control signal: 264 frames at 24 FPS."
    } finally {
        if (!$result.status.completed) {
            try { $null = Invoke-RestMethod "$comfy/api/jobs/$previewID/cancel" -NoProxy -Method Post -TimeoutSec 12 }
            catch { Write-Warning 'Exact pose diagnostic cancellation was not confirmed.' }
        }
    }
}

function Save-BFSPoseComparison([System.IO.FileInfo]$source,[array]$results) {
    $byName = @{}
    foreach ($receipt in $results) {
        if ($receipt.prompt_id -notmatch '^[a-f0-9-]{36}$') { throw 'Expected an owned prompt ID.' }
        $id = $receipt.prompt_id
        $history = Json-Get "http://127.0.0.1:8188/history/$id"
        if (!$history[$id].status.completed) { throw 'Missing completed workflow in pose comparison.' }
        $byName[$receipt.case] = $history[$id].prompt[2]
    }
    $bfs = $byName['720-full-bfs-standard']
    $pose = $byName['720-full-pose-sdpose']
    $proof = [ordered]@{
        same_diffusion_model=($bfs['1'].inputs.unet_name -ceq $pose['1'].inputs.unet_name)
        same_seed=($bfs['10'].inputs.noise_seed -eq $pose['10'].inputs.noise_seed)
        bfs_steps=$bfs['12'].inputs.steps
        pose_steps=$pose['12'].inputs.steps
        bfs_scheduler=$bfs['12'].inputs.scheduler
        pose_scheduler=$pose['12'].inputs.scheduler
        same_canvas=($bfs['7'].inputs.width -eq $pose['7'].inputs.width -and $bfs['7'].inputs.height -eq $pose['7'].inputs.height)
    }
    $proof | ConvertTo-Json -Compress | Set-Content -LiteralPath (Join-Path $bfsResult 'pose-graph-proof.json') -Encoding utf8NoBOM
    if (!$proof.same_diffusion_model -or !$proof.same_seed -or !$proof.same_canvas -or $proof.bfs_steps -ne 25 -or $proof.pose_steps -ne 25) {
        throw 'The completed graphs are not a matched comparison.'
    }
    [ordered]@{source=$source.FullName;cases=[ordered]@{
        'SDPose guide'=(Join-Path $bfsResult '720-full-pose-sdpose-guide.mp4');
        'BFS Motion Transfer'=(Join-Path $bfsResult '720-full-bfs-standard.mp4');
        'H3 Pose ControlNet'=(Join-Path $bfsResult '720-full-pose-sdpose.mp4')
    }} | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath (Join-Path $bfsResult 'comparison.json') -Encoding utf8NoBOM
}

function Confirm-BFSPoseAnchor([string]$promptID,[string]$image) {
    if ($promptID -notmatch '^[a-f0-9-]{36}$') { throw 'Invalid anchored prompt ID.' }
    $history = Json-Get "http://127.0.0.1:8188/history/$promptID"
    $g = $history[$promptID].prompt[2]
    $link = $g['78'].inputs.image[0]
    if (!$history[$promptID].status.completed -or $g['78'].class_type -cne 'MiniMaxH3AddGuide' -or $g['78'].inputs.frame_idx -ne 0 -or
        $g[$link].class_type -cne 'LoadImage' -or $g[$link].inputs.image -cne $image -or $g['13'].inputs.conditioning[0] -cne '78' -or
        $g['52'].class_type -cne 'MiniMaxH3FunControlNetApply') {
        throw 'The verified generated image did not reach the frame-zero pin of the Pose graph.'
    }
    @{pose_control=$true;frame_idx=0;verified_generated_image=$true;steps=$g['12'].inputs.steps} |
        ConvertTo-Json -Compress | Set-Content -LiteralPath (Join-Path $bfsResult 'pose-anchor-graph-proof.json') -Encoding utf8NoBOM
}

function Invoke-BFSGatewayCase([string]$name,[hashtable]$fields,[int]$imageWidth=0,[int]$imageHeight=0) {
    Check-Guard
    if (!(Test-BFSProductionQueueClear) -or (State).running) { throw 'GPU ownership changed between test cases.' }
    $null = Invoke-RestMethod 'http://127.0.0.1:8188/free' -NoProxy -Method Post -ContentType 'application/json' -Body '{"unload_models":true,"free_memory":true}' -TimeoutSec 10
    Start-Sleep -Seconds 3
    $fields.client_request_id = [guid]::NewGuid().ToString('N')
    $smi = (Get-Command nvidia-smi.exe -CommandType Application).Source
    $monitorPath = Join-Path $bfsResult "$name.gpu.csv"
    $monitor = Start-Process -FilePath $smi -ArgumentList @('--query-gpu=timestamp,memory.used,memory.total,utilization.gpu','--format=csv,noheader,nounits','--loop-ms=500') -RedirectStandardOutput $monitorPath -WindowStyle Hidden -PassThru
    $script:bfsActiveJob = $null
    $isImage = $imageWidth -gt 0 -and $imageHeight -gt 0
    $kind = if ($isImage) { 'image' } else { 'video' }
    $suffix = if ($isImage) { 'png' } else { 'mp4' }
    try {
        $timer = [Diagnostics.Stopwatch]::StartNew()
        $accepted = Invoke-RestMethod "$base/generate/run" -NoProxy -Method Post -Body $fields -WebSession $web -Headers $origin -TimeoutSec 50
        if ($accepted.job_id -match '^[a-f0-9]{24}$') { $script:bfsActiveJob = $accepted.job_id }
        if (!$bfsActiveJob -or $accepted.request_id -cne $fields.client_request_id) { throw 'Candidate did not return the tracked job.' }
        Write-Host "$name accepted by Gateway."
        $seen = ''
        $promptID = $null
        $timeoutMinutes = if ($name -like '1080-rtx-11-*') { 150 }
            elseif ($name -like '1080-rtx-tail5-*') { 75 }
            elseif ($name -like '720-rtx-11-*') { 60 }
            elseif ($name -like '720-full-*') { 75 }
            elseif ($name -like 'bfs-motion-*') { 35 }
            else { 25 }
        do {
            Check-Guard
            if (!$promptID) {
                $snapshot = Invoke-RestMethod "$base/generate/recover?request_id=$($fields.client_request_id)" -NoProxy -WebSession $web -TimeoutSec 15
                if ($snapshot.prompt_id -match '^[a-f0-9-]{36}$') { $promptID = $snapshot.prompt_id }
            } else {
                $snapshot = Invoke-RestMethod "$base/generate/status?prompt_id=$promptID" -NoProxy -WebSession $web -TimeoutSec 15
            }
            $stage = "$($snapshot.job_state): $($snapshot.message)"
            if ($snapshot.stage_progress) {
                $progress = $snapshot.stage_progress
                $stage += " [$($progress.node) $($progress.step)/$($progress.total)]"
            }
            if ($stage -ne $seen) { Write-Host "${name}: $stage"; $seen = $stage }
            if ($snapshot.job_state -eq 'completed') { break }
            if ($snapshot.job_state -in @('failed','cancelled','expired')) { throw "$name ended $stage ($($snapshot.error_code))." }
            if (!$promptID -and $timer.Elapsed.TotalSeconds -gt 90) { throw "$name did not get GPU admission: $stage." }
            Start-Sleep -Seconds 5
        } while ($timer.Elapsed.TotalMinutes -lt $timeoutMinutes)
        if (!$promptID -or $snapshot.job_state -ne 'completed') { throw "$name did not reach a confirmed terminal state." }
        $script:bfsActiveJob = $null
        $detail = Invoke-RestMethod "$base/generate/jobs/detail?job_id=$($accepted.job_id)" -NoProxy -WebSession $web -TimeoutSec 15
        $transitions = @($detail.transitions | ForEach-Object state)
        $expectedInputs = @(@($fields.input_image,$fields.input_image_2,$fields.input_video) | Where-Object { $_ }).Count
        if ($detail.job.input_count -ne $expectedInputs -or $detail.job.prompt_id -cne $promptID -or [string]$detail.job.seed -cne $fields.seed -or
            $transitions -notcontains 'queued' -or $transitions -notcontains 'completed') {
            throw 'Candidate did not record the completed job with matching references and seed.'
        }
        $media = @($detail.job.media | Where-Object { $_.media_type -eq $kind -and $_.url -match '^/generate/(output\?|library/)' })
        if ($media.Count -ne 1) { throw "Candidate result does not expose exactly one owned $kind." }
        $file = Join-Path $bfsResult "$name.$suffix"
        $null = Invoke-WebRequest "$base$($media[0].url)" -NoProxy -WebSession $web -OutFile $file -TimeoutSec 90
        $probe = 'C:/Work/ComfyUI/custom_nodes/ComfyUI-DLSS5-Enhancer/ffmpeg/bin/ffprobe.exe'
        $v = (& $probe -v error -select_streams v:0 -show_entries stream=codec_name,width,height,nb_frames,avg_frame_rate -of json $file | ConvertFrom-Json).streams[0]
        if ($LASTEXITCODE -or $v.codec_name -cne $(if ($isImage) { 'png' } else { 'h264' })) { throw "Gateway result is not a readable $kind." }
        $expect = if ($name -like '1080-rtx-11-*') { @(1056,1952,528,'48/1') }
            elseif ($name -like '1080-rtx-tail5-*') { @(1056,1952,240,'48/1') }
            elseif ($name -like '720-rtx-11-*') { @(1056,1968,528,'48/1') }
            elseif ($name -like '720-full-*') { @(704,1280,264,'24/1') }
            elseif ($name -in @('bfs-motion-first','bfs-motion-middle')) { @(704,1280,124,'24/1') }
            elseif ($name -eq 'bfs-motion-tail') { @(704,1280,60,'24/1') }
            elseif ($name -eq '360-rtx-motion') { @(528,960,282,'48/1') }
            else { @(704,1312,141,'24/1') }
        if ($isImage) {
            if ($v.width -ne $imageWidth -or $v.height -ne $imageHeight) { throw "Unexpected image grid: $($v.width)x$($v.height)." }
        } elseif ($v.width -ne $expect[0] -or $v.height -ne $expect[1] -or $v.nb_frames -ne [string]$expect[2] -or $v.avg_frame_rate -ne $expect[3]) {
            throw "Unexpected Gateway output grid: $($v.width)x$($v.height), $($v.nb_frames) frames at $($v.avg_frame_rate)."
        }
        $usage = @(Get-Content -LiteralPath $monitorPath | ForEach-Object { if ($_ -match '^.+?,\s*(\d+),\s*\d+,\s*\d+') {[int]$Matches[1]} })
        if (!$usage.Count) { throw 'No GPU telemetry samples.' }
        $report = [ordered]@{
            case=$name; state='completed'; job_id=$accepted.job_id; prompt_id=$promptID; transitions=$transitions;
            elapsed_milliseconds=$detail.job.elapsed.milliseconds; peak_vram_mib=($usage | Measure-Object -Maximum).Maximum;
            width=$v.width; height=$v.height; frames=$(if ($isImage) { 1 } else { [int]$v.nb_frames }); frame_rate=$v.avg_frame_rate;
            owned_video_download=(!$isImage);owned_image_download=$isImage;
        }
        $report | ConvertTo-Json -Depth 4 -Compress | Set-Content -LiteralPath (Join-Path $bfsResult "$name.json") -Encoding utf8NoBOM
        Write-Host "$name verified: $($v.width)x$($v.height), $($v.nb_frames) frames."
        return $report
    } finally {
        if (!$monitor.HasExited) { Stop-Process -Id $monitor.Id -ErrorAction SilentlyContinue }
        $null = $monitor.WaitForExit(3000)
        $monitor.Dispose()
    }
}
