param([ValidateSet('both','sage','turbo','motion-check','rgb-clean','pose-clean','depth-clean','depth-strong','product-check','generate-new','replace-all','replace-only','native-ab','native-sage','native-turbo','complex-screen','complex-turbo','complex-hybrid','complex-source','complex-geometry','complex-turbo-head','complex-sage','complex-sage-hybrid','complex-sage-source','complex-sage-geometry','complex-sage-identity','complex-sage-head')][string]$Case='both',[switch]$Run,[switch]$Recover)

$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$native = $Case.StartsWith('native-')
$complex = $Case.StartsWith('complex-')
$series = if ($native) { 'h3-sage-regression-11s' } else { 'h3-turbo-ab-464b1111' }
$outputFolder = "qa-$series"
$work = Join-Path $repo "artifacts/qa/private-backup/$series"
$base = 'http://127.0.0.1:8090'
$comfy = 'http://127.0.0.1:8188'
$source = Get-Content -LiteralPath (Join-Path $work 'source.json') -Raw | ConvertFrom-Json -AsHashtable
$original = Join-Path $work 'graph.json'
$origin = @{Origin=$base}
$qa = 'qa-h3-turbo-' + [guid]::NewGuid().ToString('N').Substring(0,12)
$guard = $null
$owner = $null
$attemptedPause = $false
$ownPrompt = $null
$outputRoot = (Resolve-Path -LiteralPath 'C:/Work/ComfyUI/output').Path.TrimEnd('\') + '\'
$keyfile = 'C:/Work/ComfyUI/custom_nodes/gateway_generation_progress/progress.key'
$progressHeaders = if (Test-Path -LiteralPath $keyfile) { @{'X-AI-Gateway-Progress-Key'=(Get-Content -LiteralPath $keyfile -Raw).Trim()} }
$productTests = @('generate-new','replace-only','replace-all')
$tests = switch ($Case) {
    'native-ab' { @('native-turbo','native-sage') }
    'complex-screen' { @('complex-turbo','complex-hybrid') }
    'product-check' { $productTests }
    'both' { @('turbo','sage') }
    'motion-check' { @('rgb-clean','pose-clean') }
    default { @($Case) }
}
$motionPrompt = @'
subject_definitions:
<Subject 1> is the adult character from <Picture 1>. The picture supplies identity only.
summary:
reference generation. Recreate the supplied motion sequence at its original timing.
retention_analysis:
Preserve identity from <Picture 1>. Match the movement guide frame by frame, including the visible hand paths, weight shifts and pacing.
detailed_description:
[Shot 1] Follow the reference continuously. Match the opening position, the rise to standing as it happens in the reference, and the later changes in posture in their original order and at their original speed. Do not replace the rise with a cut or jump, add new camera moves or cuts, invent a gesture, or freeze the final pose while the source is still moving. Let the guide determine the movement rather than copying the static pose of the identity photo.
overall_soundscape:
Natural ambience, no dialogue.
non_diegetic_music:
N/A
'@

function Digest([string]$s) { [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($s))).ToLowerInvariant() }
function Save-Json([string]$name,$value) { $value | ConvertTo-Json -Depth 40 -Compress | Set-Content -LiteralPath (Join-Path $work $name) -Encoding utf8NoBOM }
function Sql([string]$query) {
    $value = @($query | docker.exe exec -i ai-gateway-postgres psql -U ai_gateway -d ai_gateway -X -qAt -v ON_ERROR_STOP=1)
    if ($LASTEXITCODE) { throw 'Benchmark database check failed.' }
    return $value -join ''
}
function Json-Get([string]$url,[hashtable]$headers=@{},[int]$timeout=8) {
    (Invoke-WebRequest $url -Headers $headers -TimeoutSec $timeout).Content | ConvertFrom-Json -AsHashtable -Depth 70
}
function State {
    $current = Invoke-RestMethod 'http://127.0.0.1:8092/v1/state?process_name=SRBMiner-MULTI.exe' -Headers $agentHeaders -TimeoutSec 5
    if (!$current.available) { throw 'Managed miner state is unavailable.' }
    return $current
}
function Same-Miner($state) { $state.running -and $state.script_path -and ($state.script_path.Replace('/','\') -ieq $profile.script_path.Replace('/','\')) }
function Set-Mining([string]$action) {
    $result = Invoke-WebRequest "$base/admin/mining" -Method Post -WebSession $web -Headers $origin -Body @{csrf=$csrf;action=$action;id=$profile.id} -TimeoutSec 25 -MaximumRedirection 0 -SkipHttpErrorCheck -ErrorAction SilentlyContinue
    $expected = if ($action -eq 'start') { 'started' } else { 'stopped' }
    if ($result.StatusCode -ne 303 -or ($result.Headers.Location -join '') -notmatch "/admin/mining\?status=$($expected)$") { throw "Gateway did not confirm mining $action." }
}
function Queue-Clear {
    $q = Json-Get "$comfy/queue"
    if ($q.queue_running.Count -or $q.queue_pending.Count) { return $false }
    $busy = Sql "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled')) + (SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired')) + (SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running')) + (SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running')) + (SELECT count(*) FROM lora_training_jobs WHERE state NOT IN ('completed','failed','cancelled')) + (SELECT count(*) FROM quick_generation_mining_leases) + (SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed');"
    return $busy -eq '0'
}
function Check-Guard([string]$query="SELECT EXISTS (SELECT 1 FROM pg_locks WHERE pid=pg_backend_pid() AND locktype='advisory' AND granted);") {
    if (!$guard -or $guard.HasExited) { throw 'Lost the shared GPU admission connection.' }
    $guard.StandardInput.WriteLine($query)
    $guard.StandardInput.Flush()
    $reply = $guard.StandardOutput.ReadLineAsync()
    if (!$reply.Wait(8000) -or $reply.Result -cne 't') { throw 'Could not hold the shared GPU admission guard.' }
}
function Open-Guard {
    $start = [Diagnostics.ProcessStartInfo]::new((Get-Command docker.exe -CommandType Application).Source)
    $start.UseShellExecute = $false
    $start.CreateNoWindow = $true
    $start.RedirectStandardInput = $true
    $start.RedirectStandardOutput = $true
    foreach ($arg in @('exec','-i','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-X','-qAt','-v','ON_ERROR_STOP=1')) { $start.ArgumentList.Add($arg) }
    $script:guard = [Diagnostics.Process]::Start($start)
    Check-Guard "SELECT pg_try_advisory_lock(hashtextextended('gateway_gpu_admission_and_mining_resume',0));"
}
function Close-Guard {
    if (!$guard) { return }
    $guard.StandardInput.Close()
    $null = $guard.WaitForExit(7000)
    if (!$guard.HasExited) { $guard.Kill() }
    $guard.Dispose()
    $script:guard = $null
}
function New-TestGraph([string]$variant) {
    if ($complex) {
        $g = Get-Content -LiteralPath (Join-Path $work "$variant.json") -Raw | ConvertFrom-Json -AsHashtable
        $isTurbo = $variant -notlike 'complex-sage*'
        $isHead = $variant -like '*-head'
        $isGeometry = $variant -like '*-geometry' -or $variant -like '*-identity' -or $isHead
        $refNode = if ($isHead) { '86' } elseif ($isGeometry) { '76' } else { '43' }
        $steps = if ($isTurbo) { 4 } else { 25 }
        if ($g['1'].inputs.unet_name -notmatch 'minimax_h3_ref2va' -or $g['5'].class_type -ne 'MiniMaxH3MemoryEfficientSageAttentionPatch' -or
            $g['12'].inputs.steps -ne $steps -or ($isTurbo -and ($g['11'].class_type -ne 'MiniMaxH3TurboSampler' -or $g['6'].inputs.lora_name -cne $lora)) -or
            (!$isTurbo -and ($g['11'].class_type -ne 'KSamplerSelect' -or $g['6'])) -or $g['42'].inputs.video -cne $source.sources.video.name -or
            $g['30'].inputs.image -cne $source.sources.image.name -or [string]$g['10'].inputs.noise_seed -cne $source.seed -or
            $g['7'].inputs.'ref_videos.ref_video_0'[0] -ne $refNode -or $g['42'].inputs.frame_load_cap -ne 154 -or
            $g['17'].class_type -ne 'VHS_VideoCombine' -or $g['17'].inputs.filename_prefix -cne "$outputFolder/$variant" -or
            $g['17'].inputs.frame_rate -ne 24 -or $g['44'].inputs.length -ne 154 -or $g['17'].inputs.save_metadata -ne $false) {
            throw 'Complex motion graph differs from the approved benchmark.'
        }
        if (($variant -like '*-hybrid' -or $isGeometry) -and ($g['76'].class_type -ne 'LCDepthAnythingV2' -or
            $g['52'].class_type -ne 'MiniMaxH3FunControlNetApply' -or $g['13'].inputs.model[0] -ne '52')) {
            throw 'Complex motion graph lacks the co-conditioned depth branch.'
        }
        if (($variant -like '*-identity' -or $isHead) -and ($g['79'].class_type -ne 'ImageCrop' -or $g['79'].inputs.image[0] -ne '30' -or
            $g['7'].inputs.'ref_images.ref_image_1'[0] -ne '79')) { throw 'The appearance crop must come from the approved photo.' }
        if ($isHead -and ($g['82'].class_type -ne 'SAM3_Detect' -or $g['86'].class_type -ne 'ImageCompositeMasked' -or
            $g['52'].inputs.control_video[0] -ne '86')) { throw 'The head mask must only alter the geometry guide.' }
        if ($variant -like '*-source' -and ($g['74'].class_type -ne 'VAEEncode' -or $g['78'].class_type -ne 'LTXVConcatAVLatent' -or
            $g['14'].inputs.latent_image[0] -ne '78' -or $g['12'].inputs.denoise -ne 0.45)) {
            throw 'Complex motion graph lacks source-latent initialization.'
        }
        return $g
    }
    if ($native) {
        $g = Get-Content -LiteralPath (Join-Path $work "$variant.json") -Raw | ConvertFrom-Json -AsHashtable
        $steps = if ($variant -eq 'native-turbo') { 4 } else { 25 }
        if ($g['1'].class_type -ne 'UNETLoader' -or $g['1'].inputs.unet_name -notmatch 'minimax_h3_ref2va' -or
            $g['5'].class_type -ne 'MiniMaxH3MemoryEfficientSageAttentionPatch' -or $g['12'].inputs.steps -ne $steps -or
            ($variant -eq 'native-turbo' -and ($g['11'].class_type -ne 'MiniMaxH3TurboSampler' -or $g['6'].inputs.lora_name -cne $lora)) -or
            ($variant -eq 'native-sage' -and ($g['11'].class_type -ne 'KSamplerSelect' -or $g['6'])) -or
            (Digest $g['7'].inputs.prompt) -ine $source.prompt_sha256 -or
            [string]$g['10'].inputs.noise_seed -cne $source.seed -or $g['42'].inputs.video -cne $source.sources.video.name -or
            $g['30'].inputs.image -cne $source.sources.image.name -or $g['42'].inputs.frame_load_cap -ne 264 -or
            $g['20'].class_type -ne 'RTXVideoSuperResolution' -or $g['22'].class_type -ne 'RTXVideoFrameGeneration' -or
            $g['17'].class_type -ne 'VHS_VideoCombine' -or $g['17'].inputs.filename_prefix -cne "$outputFolder/$variant" -or
            $g['17'].inputs.frame_rate -ne 48 -or $g['44'].inputs.length -ne 528 -or $g['17'].inputs.save_metadata -ne $false) {
            throw 'Native regression graph differs from the approved test.'
        }
        return $g
    }
    if ($variant -in $productTests) {
        $product = Get-Content -LiteralPath (Join-Path $work "product-$variant.json") -Raw | ConvertFrom-Json -AsHashtable
        if ($product['90'].class_type -ne 'VHS_VideoCombine' -or $product['90'].inputs.filename_prefix -cne "qa-h3-turbo-ab-464b1111/$variant" -or
            $product['90'].inputs.save_metadata -ne $false -or [string]$product['10'].inputs.noise_seed -cne $source.seed) { throw 'Unexpected product export.' }
        if ($variant -eq 'generate-new') {
            if ($product['20'] -or $product['40']) { throw 'Generation control must have no references.' }
        } elseif ($product['20'].inputs.video -cne $source.sources.video.name -or $product['40'].inputs.image -cne $source.sources.image.name) {
            throw 'Product export does not match the approved references.'
        }
        return $product
    }
    $g = Get-Content -LiteralPath $original -Raw | ConvertFrom-Json -AsHashtable
    if ($g['5'].class_type -ne 'ModelAttentionBackend' -or $g['9'].class_type -ne 'MiniMaxH3SigmaShift' -or $g['11'].class_type -ne 'KSamplerSelect' -or
        $g['12'].inputs.steps -ne 25 -or $g['90'].class_type -ne 'GatewayAIHubVideoStream' -or $g['40'].inputs.image -cne $source.sources.image.name -or
        $g['20'].inputs.video -cne $source.sources.video.name -or [string]$g['10'].inputs.noise_seed -cne $source.seed -or
        [string]::IsNullOrWhiteSpace($g['7'].inputs.prompt) -or $g['6'] -or $g['200'].inputs.model[0] -ne '5' -or $g['201'].inputs.model[0] -ne '200') { throw 'Control graph differs from the exact review.' }
    $g['5'] = @{class_type='MiniMaxH3MemoryEfficientSageAttentionPatch';inputs=@{model=@('1',0)}}
    $g['90'].inputs.filename_prefix = "qa-h3-turbo-ab-464b1111/$variant"
    $g['90'].inputs.rtx_enabled = $false
    $g['90'].inputs.fg_multiplier = 1
    if ($variant -ne 'sage') {
        $g['6'] = @{class_type='MiniMaxH3TurboLoRA';inputs=@{model=@('5',0);lora_name=$lora;strength=1;low_vram=$false}}
        $g['200'].inputs.model = @('6',0)
        $g['11'] = @{class_type='MiniMaxH3TurboSampler';inputs=@{}}
        $g['12'].inputs.steps = 4
    }
    if ($variant -in @('rgb-clean','pose-clean','depth-clean','depth-strong')) {
        $g['7'].inputs.prompt = $motionPrompt
    }
    if ($variant -in @('pose-clean','depth-clean','depth-strong')) {
        $g['7'].inputs.Remove('ref_videos.ref_video_0')
        foreach ($id in @('30','31')) { $g.Remove($id) }
        if ($variant -eq 'pose-clean') {
            $g['33'] = @{class_type='ResizeImageMaskNode';inputs=@{input=@('20',0);resize_type='scale longer dimension';'resize_type.longer_size'=768;scale_method='lanczos'}}
            $g['34'] = @{class_type='UNETLoader';inputs=@{unet_name='rt_detr_v4-x-hgnet_fp16.safetensors';weight_dtype='default'}}
            $g['35'] = @{class_type='RTDETR_detect';inputs=@{model=@('34',0);image=@('33',0);threshold=0.5;class_name='person';max_detections=1}}
            $g['36'] = @{class_type='CheckpointLoaderSimple';inputs=@{ckpt_name='sdpose_wholebody_fp16.safetensors'}}
            $g['37'] = @{class_type='SDPoseKeypointExtractor';inputs=@{model=@('36',0);vae=@('36',2);image=@('33',0);bboxes=@('35',0);batch_size=4}}
            $g['38'] = @{class_type='SDPoseDrawKeypoints';inputs=@{keypoints=@('37',0);draw_body=$true;draw_hands=$true;draw_face=$false;draw_feet=$true;draw_head=$true;stick_width=4;face_point_size=2;score_threshold=0.51}}
        } else {
            $g['38'] = @{class_type='LCDepthAnythingV2';inputs=@{image=@('20',0);model='Depth Anything V2 Small (Apache-2.0)';resolution=518;invert=$false}}
        }
        $g['39'] = @{class_type='ModelPatchLoader';inputs=@{name='minimax_h3_fun_controlnet_union_pruned_int8_convrot.safetensors'}}
        $strength = if ($variant -eq 'depth-strong') { 1.5 } else { 1.0 }
        $g['52'] = @{class_type='MiniMaxH3FunControlNetApply';inputs=@{model=@('201',0);model_patch=@('39',0);vae=@('3',0);control_video=@('38',0);strength=$strength;start_percent=0;end_percent=1}}
        $g['9'].inputs.model = @('52',0)
        $prefix = ($variant -replace '-clean$','') + '-guide'
        $g['98'] = @{class_type='VHS_VideoCombine';inputs=@{images=@('38',0);frame_rate=24;loop_count=0;filename_prefix="qa-h3-turbo-ab-464b1111/$prefix";format='video/h264-mp4';pingpong=$false;save_output=$true;save_metadata=$false;pix_fmt='yuv420p';crf=16}}
    }
    return $g
}
function Copy-Result([string]$variant,$job,[double]$seconds,[bool]$miningResumed) {
    $product = $variant -in $productTests
    $vhs = $native -or $complex -or $product
    $videos = if ($native -or $complex) { $job.outputs['17'].gifs } elseif ($product) { $job.outputs['90'].gifs } else { $job.outputs['90'].videos }
    $suffix = if ($vhs) { '\d+(?:-audio|_)?' } else { '[0-9a-f]{32}' }
    $out = @($videos | Where-Object { $_.type -eq 'output' -and $_.subfolder -eq $outputFolder -and $_.filename -match "^$($variant)_$suffix\.mp4$" })
    if ($vhs -and $out.Count -gt 1) { $out = @($out | Where-Object { $_.filename -like '*-audio.mp4' }) }
    if ($out.Count -ne 1) { throw 'Expected exactly one private benchmark MP4.' }
    $path = (Resolve-Path -LiteralPath (Join-Path $outputRoot (Join-Path $out[0].subfolder $out[0].filename))).Path
    if (!$path.StartsWith($outputRoot,[StringComparison]::OrdinalIgnoreCase)) { throw 'Unexpected output path.' }
    $target = Join-Path $work "$variant.mp4"
    Copy-Item -LiteralPath $path -Destination $target
    $receipt = @{prompt_id=$job.prompt[1];seconds=[Math]::Round($seconds,1);seed=$source.seed;
        video_sha256=(Get-FileHash -LiteralPath $target).Hash.ToLowerInvariant();
        prompt_sha256=(Digest $graphs[$variant]['7'].inputs.prompt);steps=$graphs[$variant]['12'].inputs.steps;lora_sha256=$(if (!$product -and $variant -notin @('sage','native-sage') -and $variant -notlike 'complex-sage*') {$loraHash} else {$null});mining_resumed=$miningResumed}
    if ($variant -ne 'generate-new') {
        $receipt.source_job=$source.job_id
        $receipt.reference_sha256=$source.sources.video.sha256
        $receipt.image_sha256=$source.sources.image.sha256
    }
    if ($variant -in @('pose-clean','depth-clean','depth-strong')) {
        $prefix = ($variant -replace '-clean$','') + '-guide'
        $guide = @($job.outputs['98'].gifs | Where-Object { $_.type -eq 'output' -and $_.subfolder -eq 'qa-h3-turbo-ab-464b1111' -and $_.filename -match "^$($prefix)_\d+_?\.mp4$" })
        if ($guide.Count -ne 1) { throw 'Missing the decoded diagnostic guide video.' }
        $guidePath = (Resolve-Path -LiteralPath (Join-Path $outputRoot (Join-Path $guide[0].subfolder $guide[0].filename))).Path
        if (!$guidePath.StartsWith($outputRoot,[StringComparison]::OrdinalIgnoreCase)) { throw 'Unexpected pose guide output path.' }
        $guideTarget = Join-Path $work "$prefix.mp4"
        Copy-Item -LiteralPath $guidePath -Destination $guideTarget
        $receipt.guide_sha256=(Get-FileHash -LiteralPath $guideTarget).Hash.ToLowerInvariant()
        $receipt.control_strength=$graphs[$variant]['52'].inputs.strength
    }
    Save-Json "$variant.result.json" $receipt
    return $receipt
}

$expectedSource = if ($native) { '93f8a9b66ae6cf223f6a554b' } else { '464b1111e087dff81a21ffe6' }
if ($source.job_id -cne $expectedSource -or (Get-FileHash -LiteralPath $original).Hash -ine $source.graph_sha256) { throw 'The exact selected execution changed.' }
foreach ($asset in $source.sources.Values) {
    if ((Get-FileHash -LiteralPath $asset.path).Hash -ine $asset.sha256) { throw 'A reference changed after capture.' }
}
$lora = 'MiniMaxH3\minimax_h3_turbo_4step_ema_ckpt850.safetensors'
$loraHash = (Get-FileHash -LiteralPath (Join-Path 'C:/Work/ComfyUI/models/loras' $lora)).Hash.ToLowerInvariant()
$graphs = @{}
$schema = Json-Get "$comfy/object_info" @{} 25
if ($lora -cnotin $schema.MiniMaxH3TurboLoRA.input.required.lora_name[0]) { throw 'The exact installed Turbo LoRA is not selectable.' }
foreach ($variant in $tests) {
    $graphs[$variant] = New-TestGraph $variant
    foreach ($node in $graphs[$variant].Values) {
        $spec = $schema[$node.class_type]
        if (!$spec) { throw "Unknown live node $($node.class_type)." }
        foreach ($key in $node.inputs.Keys) {
            $dynamic = $key -match '^ref_(images|videos)\.' -or
                ($node.class_type -eq 'ResizeImageMaskNode' -and $key -in @('resize_type.megapixels','resize_type.longer_size')) -or
                ($node.class_type -eq 'RTXVideoSuperResolution' -and $key -eq 'resize_type.scale') -or
                ($node.class_type -eq 'RTXVideoFrameGeneration' -and $key -eq 'generation_type.multiplier') -or
                ($node.class_type -eq 'VHS_VideoCombine' -and $key -in @('save_metadata','pix_fmt','crf','trim_to_audio'))
            if (!($spec.input.required -and $spec.input.required.Contains($key)) -and !($spec.input.optional -and $spec.input.optional.Contains($key)) -and !$dynamic) {
                throw "Unknown live input $($node.class_type).$key."
            }
        }
    }
    if ($Run -and (Test-Path -LiteralPath (Join-Path $work "$variant.attempt.json"))) { throw 'An attempt already exists; reconcile its exact ID before any retry.' }
}
foreach ($test in $tests | Where-Object { $_ -in @('pose-clean','depth-clean','depth-strong') }) {
    if ($graphs[$test]['7'].inputs.Contains('ref_videos.ref_video_0') -or $graphs[$test]['9'].inputs.model[0] -ne '52' -or
        'minimax_h3_fun_controlnet_union_pruned_int8_convrot.safetensors' -notin $schema.ModelPatchLoader.input.required.name[0]) { throw 'Pose control path is incomplete.' }
}
if (($tests | Where-Object { $_ -in @('depth-clean','depth-strong','replace-all') -or $_ -like 'complex*-hybrid' -or $_ -like 'complex*-geometry' -or $_ -like 'complex*-identity' -or $_ -like 'complex*-head' }) -and
    (Get-Item -LiteralPath 'C:/Work/ComfyUI/models/depthanything/depth_anything_v2_vits.pth').Length -ne 99218434) {
    throw 'The exact local Depth Anything weights must already be available.'
}
'Validated live graph schemas, new reference hashes, exact seed, Sage node and installed Turbo LoRA.'
if (!$Run -and !$Recover) { return }

$config = Get-Content -LiteralPath 'C:/ProgramData/AI-Mining-Agent/config.json' -Raw | ConvertFrom-Json
$agentHeaders = @{Authorization="Bearer $($config.token)"}
$profile = Sql "SELECT json_build_object('id',id,'script_path',script_path) FROM miners WHERE enabled AND is_default AND process_name='SRBMiner-MULTI.exe';" | ConvertFrom-Json
if (!$profile.id -or !(Queue-Clear) -or !(Same-Miner (State))) { throw 'Expected an idle GPU queue with the managed miner running.' }
if ($Recover) {
    if ($Run -or $tests.Count -ne 1) { throw 'Select exactly one existing case to recover without submitting.' }
    $journal = Get-Content -LiteralPath (Join-Path $work "$Case.attempt.json") -Raw | ConvertFrom-Json -AsHashtable
    if ($journal.source_job -cne $source.job_id -or $journal.prompt_id -notmatch '^[a-f0-9-]{36}$') { throw 'Wrong benchmark receipt.' }
    $job = (Json-Get "$comfy/history/$($journal.prompt_id)")[$journal.prompt_id]
    if (!$job -or $job.status.status_str -ne 'success' -or !$job.status.completed) { throw 'That exact benchmark did not complete.' }
    $expected = $graphs[$Case]
    $actual = $job.prompt[2]
    if ($actual.Count -ne $expected.Count) { throw 'Benchmark graph shape changed.' }
    foreach ($nodeID in $expected.Keys) {
        $a = $actual[$nodeID]
        $b = $expected[$nodeID]
        if ($a.class_type -cne $b.class_type -or $a.inputs.Count -ne $b.inputs.Count) { throw 'Benchmark graph node changed.' }
        foreach ($field in $b.inputs.Keys) {
            $av, $bv = $a.inputs[$field], $b.inputs[$field]
            $numeric = ($av -is [long] -or $av -is [int] -or $av -is [double]) -and ($bv -is [long] -or $bv -is [int] -or $bv -is [double])
            $same = if ($numeric) { [decimal]$av -eq [decimal]$bv } else { (ConvertTo-Json -InputObject $av -Depth 25 -Compress) -ceq (ConvertTo-Json -InputObject $bv -Depth 25 -Compress) }
            if (!$a.inputs.Contains($field) -or !$same) {
                throw "Benchmark graph field changed: $nodeID.$field"
            }
        }
    }
    $startAt = $null
    $completedAt = $null
    foreach ($event in $job.status.messages) {
        if ($event[0] -eq 'execution_start') { $startAt = $event[1].timestamp }
        if ($event[0] -eq 'execution_success') { $completedAt = $event[1].timestamp }
    }
    if (!$startAt -or $completedAt -le $startAt) { throw 'Benchmark timings are unavailable.' }
    $null = Copy-Result $Case $job (($completedAt-$startAt)/1000.0) $true
    "Recovered exact $Case output; original miner is running."
    return
}
$receipts = [ordered]@{}
try {
    $env:RELAY_SMOKE_PASSWORD = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
    $hash = & (Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe') run (Join-Path $repo 'artifacts/quick-krea-no-vosr/smoke-password.go')
    if ($LASTEXITCODE -or $hash -notmatch '^\$bcrypt-sha256\$\$2[aby]\$\d\d\$[./a-zA-Z0-9]{53}$') { throw 'Could not initialize a short-lived benchmark login.' }
    $owner = Sql "INSERT INTO users(username,password_hash,role,account_expires_at,can_use_quick_generation,can_generate_text_to_image,can_use_advanced_generation_settings,can_use_comfyui,can_use_openwebui,can_use_harness,can_manage_mining,can_train_image_lora,can_generate_image_to_image,can_generate_video,pause_mining_for_quick_generation) VALUES ('$qa','$hash','admin',now()+interval '55 minutes',false,false,false,false,false,false,true,false,false,false,false) RETURNING id;"
    if ($owner -notmatch '^\d+$') { throw 'Missing disposable benchmark account.' }
    $null = Invoke-WebRequest "$base/login" -Method Post -Headers $origin -Body @{login=$qa;password=$env:RELAY_SMOKE_PASSWORD} -SessionVariable web -TimeoutSec 20
    $page = Invoke-WebRequest "$base/admin/mining" -WebSession $web -TimeoutSec 20
    $csrf = [regex]::Match($page.Content,'name="csrf"\s+value="([^"]+)"').Groups[1].Value
    if (!$csrf -or !(Queue-Clear) -or !(Same-Miner (State))) { throw 'GPU state changed before the run.' }
    $attemptedPause = $true
    Set-Mining 'stop'
    Open-Guard
    if (!(Queue-Clear) -or (State).running) { throw 'GPU state changed at admission.' }
    'GPU admitted; managed miner paused.'
    foreach ($variant in $tests) {
        Check-Guard
        if (!(Queue-Clear) -or (State).running) { throw 'GPU ownership changed between runs.' }
        $ownPrompt = [guid]::NewGuid().ToString()
        $body = @{prompt=$graphs[$variant];prompt_id=$ownPrompt;client_id=$qa} | ConvertTo-Json -Depth 40 -Compress
        $start = [DateTimeOffset]::UtcNow
        Save-Json "$variant.attempt.json" @{prompt_id=$ownPrompt;started_utc=$start.ToString('o');request_sha256=(Digest $body);source_job=$source.job_id}
        $result = Invoke-WebRequest "$comfy/prompt" -Method Post -ContentType 'application/json' -Body $body -TimeoutSec 40 -SkipHttpErrorCheck
        if ($result.StatusCode -ne 200) {
            $result.Content | Set-Content -LiteralPath (Join-Path $work "$variant.rejection.json") -Encoding utf8NoBOM
            throw "ComfyUI rejected $variant (HTTP $($result.StatusCode))."
        }
        if (($result.Content | ConvertFrom-Json).prompt_id -cne $ownPrompt) { throw 'ComfyUI acknowledgement identity mismatch.' }
        "$($variant): accepted ($ownPrompt)."
        $end = $start.AddMinutes($(if ($variant -in @('sage','native-sage')) {27} else {20}))
        $progress = ''
        $job = $null
        do {
            Check-Guard
            $job = (Json-Get "$comfy/history/$ownPrompt")[$ownPrompt]
            if ($job) { break }
            if ($progressHeaders) {
                try {
                    $stage = Json-Get "$comfy/ai-gateway/generation/progress?prompt_id=$ownPrompt" $progressHeaders
                    if ($stage.node) {
                        $view = "node $($stage.node): $($stage.step)/$($stage.total)"
                        if ($view -ne $progress) { "$($variant): $view"; $progress = $view }
                    }
                } catch {}
            }
            Start-Sleep -Seconds 4
        } while ([DateTimeOffset]::UtcNow -lt $end)
        if (!$job -or $job.status.status_str -ne 'success' -or !$job.status.completed) {
            if ($job) {
                Save-Json "$variant.failure.json" $job.status
                foreach ($event in $job.status.messages) {
                    if ($event[0] -eq 'execution_error') { "$($variant): node $($event[1].node_type), $($event[1].exception_type)." }
                }
            }
            throw "The $variant run did not complete successfully."
        }
        $startAt = $null
        $completedAt = $null
        foreach ($event in $job.status.messages) {
            if ($event[0] -eq 'execution_start') { $startAt = $event[1].timestamp }
            if ($event[0] -eq 'execution_success') { $completedAt = $event[1].timestamp }
        }
        if (!$startAt -or $completedAt -le $startAt) { throw 'Benchmark timings are unavailable.' }
        $ownPrompt = $null
        $receipts[$variant] = Copy-Result $variant $job (($completedAt-$startAt)/1000.0) $false
        "$($variant): output saved."
    }
} finally {
    Remove-Item Env:RELAY_SMOKE_PASSWORD -ErrorAction SilentlyContinue
    try {
        if ($attemptedPause) {
            if ($ownPrompt) {
                try { $null = Invoke-RestMethod "$comfy/api/jobs/$ownPrompt/cancel" -Method Post -TimeoutSec 12 } catch { Write-Warning 'Could not confirm cancellation of the benchmark ID.' }
            }
            $end = [DateTimeOffset]::UtcNow.AddMinutes(3)
            $restored = $false
            do {
                if (Same-Miner (State)) { $restored = $true; break }
                if (Queue-Clear) {
                    if ($guard -and !$guard.HasExited) {
                        try { $null = Invoke-RestMethod "$comfy/free" -Method Post -ContentType 'application/json' -Body '{"unload_models":true,"free_memory":true}' -TimeoutSec 10 } catch {}
                        Start-Sleep -Seconds 3
                    }
                    Close-Guard
                    if (Queue-Clear) { try { Set-Mining 'start' } catch { Write-Warning 'Gateway has not confirmed resume yet.' } }
                }
                Start-Sleep -Seconds 3
            } while ([DateTimeOffset]::UtcNow -lt $end)
            if (!$restored) { throw 'Could not confirm original managed miner restoration; no other job was cancelled.' }
            foreach ($entry in $receipts.GetEnumerator()) {
                $entry.Value.mining_resumed = $true
                Save-Json "$($entry.Key).result.json" $entry.Value
            }
            'Original managed miner resumed.'
        }
    } finally {
        Close-Guard
        if ($owner -match '^\d+$') { $null = Sql "DELETE FROM users WHERE id=$owner AND username='$qa' RETURNING id;" }
    }
}
