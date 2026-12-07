param(
    [switch]$Masks,
    [switch]$PreserveScene,
    [ValidatePattern('^[a-z]+(?:-[a-z]+)*$')][string[]]$CaseNames=@(),
    [string]$Fixture = 'input-v1',
    [ValidatePattern('^qa-bfs-image-[a-f0-9]{12}$')][string]$Series = ('qa-bfs-image-' + [guid]::NewGuid().ToString('N').Substring(0,12))
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = (Resolve-Path -LiteralPath (Join-Path $repo 'artifacts/qa/private-backup/bfs-h3-image')).Path
if ($Fixture -notmatch '^input-v\d+$' -or !$Masks -and $Fixture -eq 'input-v1') {
    throw 'Use the reviewed SAM fixture to run image generation.'
}
$inputs = Join-Path $root $Fixture
$work = Join-Path $root $Series
$fixtureSpec = Get-Content -LiteralPath (Join-Path $inputs 'fixtures.json') -Raw | ConvertFrom-Json -AsHashtable
$spec = Get-Content -LiteralPath (Join-Path $root 'upstream-receipt.json') -Raw | ConvertFrom-Json -AsHashtable
if ($spec.revision -cne '5a2770de134c2f006790dddcb9ecaad3d88836f2') { throw 'Unexpected BFS upstream revision.' }
if ($fixtureSpec.width -ne 2496 -or $fixtureSpec.height -ne 1664 -or (!$Masks -and !$fixtureSpec.reviewed_masks)) {
    throw 'Expected 4 MP fixture and reviewed masks.'
}
if ($Masks -and ($PreserveScene -or $CaseNames.Count)) { throw 'Select generation cases separately from mask extraction.' }
$cases = @($fixtureSpec.cases | Where-Object { !$CaseNames.Count -or $_.name -cin $CaseNames })
if ($CaseNames.Count -and $cases.Count -ne $CaseNames.Count) { throw 'Use unique case names from the fixture.' }
$comfyRoot = (Resolve-Path -LiteralPath 'C:/Work/ComfyUI').Path
$comfy = 'http://127.0.0.1:8188'
$inputDir = Join-Path $comfyRoot "input/$Series"
$loraDir = Join-Path $comfyRoot "models/loras/$Series"
$imageFiles = if ($Masks) { @('source.png') } else {
    $needed = @('source.png') + @($cases.guide) + @($cases.references | ForEach-Object { $_ })
    if ($PreserveScene) {
        foreach ($item in $cases | Where-Object adapter) {
            if (!$item.scene_alpha) { throw "Scene mask missing for $($item.name)." }
            $needed += $item.scene_alpha
        }
    }
    $needed | Sort-Object -Unique
}
foreach ($name in $imageFiles) {
    if ($name -notmatch '^[a-z-]+\.png$') { throw 'Invalid fixture name.' }
    if ((Get-FileHash -LiteralPath (Join-Path $inputs $name)).Hash -ine $fixtureSpec.sha256[$name]) { throw "Fixture hash mismatch: $name" }
}
function Node([string]$class,[hashtable]$inputs) { @{class_type=$class;inputs=$inputs} }
function ImageLink([string]$name) { Node 'LoadImage' @{image="$Series/$name"} }
function NativeMaskGraph {
    @{
        '1'=(ImageLink 'source.png')
        '2'=(Node 'UNETLoader' @{unet_name='rt_detr_v4-x-hgnet_fp16.safetensors';weight_dtype='default'})
        '3'=(Node 'RTDETR_detect' @{model=@('2',0);image=@('1',0);threshold=.5;class_name='person';max_detections=3})
        '4'=(Node 'CheckpointLoaderSimple' @{ckpt_name='sam3.1_multiplex_fp16.safetensors'})
        '5'=(Node 'SAM3_Detect' @{model=@('4',0);image=@('1',0);bboxes=@('3',0);threshold=.35;refine_iterations=4;individual_masks=$true})
        '6'=(Node 'MaskToImage' @{mask=@('5',0)})
        '7'=(Node 'SaveImage' @{images=@('6',0);filename_prefix="$Series/mask"})
    }
}
function NativeImageGraph($case) {
    $adapter = if ($case.adapter -eq 'main') { $spec.adapters[0] } elseif ($case.adapter -eq 'alternative') { $spec.adapters[1] }
    $g = @{
        '1'=(Node 'UNETLoader' @{unet_name='MiniMax H3 Image\minimax_h3_image_pruned_int8_convrot.safetensors';weight_dtype='default'})
        '2'=(Node 'CLIPLoader' @{clip_name='MiniMax\qwen3vl_32b_minimax_h3_nvfp4_awq.safetensors';type='minimax';device='default'})
        '3'=(Node 'VAELoader' @{vae_name='MiniMax H3 Image\minimax_h3_image_vae_fp16.safetensors'})
        '10'=(ImageLink $case.guide)
        '5'=(Node 'ConditioningZeroOut' @{conditioning=@('4',0)})
        '7'=(Node 'VAEDecode' @{samples=@('6',0);vae=@('3',0)})
        '8'=(Node 'SaveImage' @{images=@('7',0);filename_prefix="$Series/$($case.name)"})
    }
    $conditioning = @{clip=@('2',0);vae=@('3',0);prompt=$case.prompt;width=$fixtureSpec.width;height=$fixtureSpec.height;'images.image_1'=@('10',0)}
    for($i=0;$i -lt @($case.references).Count;$i++){
        $id=[string](11+$i)
        $g[$id]=ImageLink $case.references[$i]
        $conditioning["images.image_$($i+2)"]=@($id,0)
    }
    $g['4'] = Node 'MiniMaxH3ImageConditioning' $conditioning
    if($adapter){
        $g['9'] = Node 'LoraLoaderModelOnly' @{model=@('1',0);lora_name="$Series\$($adapter.name)";strength_model=1.0}
    }
    $g['6'] = Node 'KSampler' @{model=@($(if($adapter){'9'}else{'1'}),0);positive=@('4',0);negative=@('5',0);latent_image=@('4',1);
        seed=$fixtureSpec.seed;steps=6;cfg=1.0;sampler_name=$(if($adapter){'euler_ancestral'}else{'euler'});
        scheduler=$(if($adapter){'ddim_uniform'}else{'simple'});denoise=1.0}
    if ($PreserveScene -and $adapter) {
        $g['14'] = ImageLink 'source.png'
        $g['15'] = ImageLink $case.scene_alpha
        $g['16'] = Node 'ImageToMask' @{image=@('15',0);channel='red'}
        $g['18'] = Node 'ImageCompositeMasked' @{destination=@('14',0);source=@('7',0);mask=@('16',0);x=0;y=0;resize_source=$false}
        $g['19'] = Node 'SaveImage' @{images=@('18',0);filename_prefix="$Series/$($case.name)-locked"}
    }
    return $g
}

. (Join-Path $PSScriptRoot 'bfs-gateway-qa-run.ps1')
. (Import-BFSAdmissionHelpers)
$guard=$null
$ownPrompt=$null
$linked=@()
$results=[ordered]@{}
$restored=$false
$progressHeaders=@{'X-AI-Gateway-Progress-Key'=(Get-Content -LiteralPath (Join-Path $comfyRoot 'custom_nodes/gateway_generation_progress/progress.key') -Raw).Trim()}
function Invoke-ImageQA([string]$name,[hashtable]$graph,[int]$expected) {
    Check-Guard
    if (!(Queue-Clear) -or (State).running) { throw 'GPU ownership changed.' }
    $null = Invoke-RestMethod "$comfy/free" -NoProxy -Method Post -ContentType 'application/json' -Body '{"unload_models":true,"free_memory":true}' -TimeoutSec 10
    Start-Sleep -Seconds 3
    $graph | ConvertTo-Json -Compress -Depth 35 | Set-Content -LiteralPath (Join-Path $work "$name.graph.json") -Encoding utf8NoBOM
    $body = @{client_id=$Series;prompt=$graph;extra_data=@{extra_pnginfo=@{workflow=@{id=$Series;version=.4;nodes=@();links=@()}}}} | ConvertTo-Json -Compress -Depth 35
    $telemetry = Join-Path $work "$name.gpu.csv"
    $monitor = Start-Process -FilePath (Get-Command nvidia-smi.exe -CommandType Application).Source -ArgumentList @('--query-gpu=timestamp,memory.used,memory.total,utilization.gpu','--format=csv,noheader,nounits','--loop-ms=500') -RedirectStandardOutput $telemetry -WindowStyle Hidden -PassThru
    try {
        $time = [Diagnostics.Stopwatch]::StartNew()
        $accepted = Invoke-RestMethod "$comfy/prompt" -NoProxy -Method Post -ContentType 'application/json' -Body $body -TimeoutSec 45
        if($accepted.prompt_id -notmatch '^[a-f0-9-]{36}$'){throw 'No exact ComfyUI prompt receipt.'}
        $script:ownPrompt = $accepted.prompt_id
        Write-Host "$name accepted: $ownPrompt"
        $previous=''
        do {
            Check-Guard
            $history = Json-Get "$comfy/history/$ownPrompt"
            $entry = $history[$ownPrompt]
            if($entry.status.status_str -eq 'error'){
                $err=@($entry.status.messages | Where-Object {$_[0] -eq 'execution_error'} | ForEach-Object {$_[1]})[0]
                throw "$name failed at $($err.node_type): $($err.exception_type) $($err.exception_message)"
            }
            if($entry.status.completed){break}
            try {
                $p=Invoke-RestMethod "$comfy/ai-gateway/generation/progress?prompt_id=$ownPrompt" -NoProxy -Headers $progressHeaders -TimeoutSec 4
                $stage="$($p.node) $($p.step)/$($p.total)"
                if($stage -ne $previous){Write-Host "${name}: $stage";$previous=$stage}
            } catch {}
            Start-Sleep -Seconds 3
        } while($time.Elapsed.TotalMinutes -lt 12)
        if(!$entry.status.completed){throw "$name did not finish."}
        $script:ownPrompt = $null
        $images=if($graph.ContainsKey('19')){
            @($entry.outputs['8'].images) + @($entry.outputs['19'].images)
        }else{@($entry.outputs.Values|ForEach-Object images)}
        $images=@($images)
        if($images.Count -ne $expected){throw "Expected $expected PNGs; found $($images.Count)."}
        if($graph.ContainsKey('19') -and (@($entry.outputs['8'].images).Count -ne 1 -or @($entry.outputs['19'].images).Count -ne 1)) {
            throw 'Expected one raw and one scene-preserving output.'
        }
        for($i=0;$i -lt $images.Count;$i++){
            $item=$images[$i]
            if($item.subfolder -cne $Series -or $item.type -cne 'output' -or $item.filename -notmatch '^[a-z_-]+\d+_?\.png$'){
                throw 'Output is outside the QA namespace.'
            }
            $leaf=if($Masks){"mask-$i.png"}elseif($i -eq 1){"$name-locked.png"}else{"$name.png"}
            $view="/view?filename=$([uri]::EscapeDataString($item.filename))&subfolder=$Series&type=output"
            $null=Invoke-WebRequest "$comfy$view" -NoProxy -OutFile (Join-Path $work $leaf) -TimeoutSec 60
        }
        $vram=@(Get-Content -LiteralPath $telemetry | ForEach-Object { if($_ -match '^.+?,\s*(\d+),\s*\d+,\s*\d+'){[int]$Matches[1]} })
        return @{prompt=$accepted.prompt_id;seconds=[math]::Round($time.Elapsed.TotalSeconds,2);images=$images.Count;peak_vram_mib=($vram|Measure-Object -Maximum).Maximum}
    } finally {
        if(!$monitor.HasExited){Stop-Process -Id $monitor.Id -ErrorAction SilentlyContinue}
        $null=$monitor.WaitForExit(3000)
        $monitor.Dispose()
    }
}

foreach($path in @($work,$inputDir,$loraDir)){if(Test-Path -LiteralPath $path){throw 'Use a fresh series.'}}
$null = New-Item -ItemType Directory -Path $work,$inputDir,$loraDir
try {
    foreach($name in $imageFiles){
        $link=New-Item -ItemType HardLink -Path (Join-Path $inputDir $name) -Target (Join-Path $inputs $name)
        $linked+=$link.FullName
    }
    if(!$Masks){
        foreach($file in $spec.adapters){
            $cached=Join-Path $root "weights/$($file.name)"
            if((Get-Item -LiteralPath $cached).Length -ne $file.bytes -or (Get-FileHash -LiteralPath $cached).Hash -ine $file.sha256){throw 'Adapter integrity failed.'}
            $link=New-Item -ItemType HardLink -Path (Join-Path $loraDir $file.name) -Target $cached
            $linked+=$link.FullName
        }
    }
    $env:ADMIN_PASSWORD = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
    $env:RELAY_SMOKE_PASSWORD = $env:ADMIN_PASSWORD
    $hash=& (Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe') run (Join-Path $repo 'artifacts/quick-krea-no-vosr/smoke-password.go')
    if($LASTEXITCODE -or $hash -notmatch '^\$bcrypt-sha256\$\$2[aby]\$\d\d\$[./a-zA-Z0-9]{53}$'){throw 'Could not create QA mining credentials.'}
    Start-BFSGPUReservation
    if($Masks){
        $results['masks']=Invoke-ImageQA 'masks' (NativeMaskGraph) 3
    } else {
        foreach($case in $cases){
            $graph=NativeImageGraph $case
            $item=Invoke-ImageQA $case.name $graph $(if($graph.ContainsKey('19')){2}else{1})
            $results[$case.name]=$item
            Write-Host "$($case.name) verified: $($item.seconds)s, $($item.peak_vram_mib) MiB."
        }
    }
} finally {
    try {
        if($ownPrompt){try{$null=Invoke-RestMethod "$comfy/api/jobs/$ownPrompt/cancel" -NoProxy -Method Post -TimeoutSec 12}catch{Write-Warning 'Exact test cancellation was not confirmed.'}}
        $restored=Stop-BFSGPUReservation
    } finally {
        Remove-Item Env:/ADMIN_PASSWORD,Env:/RELAY_SMOKE_PASSWORD -ErrorAction SilentlyContinue
        foreach($file in $linked){Remove-Item -LiteralPath $file}
        foreach($dir in @($inputDir,$loraDir)){if(!@(Get-ChildItem -LiteralPath $dir -Force).Count){Remove-Item -LiteralPath $dir}}
        @{cases=$results;miner_restored=[bool]$restored} | ConvertTo-Json -Depth 5 -Compress | Set-Content -LiteralPath (Join-Path $work 'qa-result.json') -Encoding utf8NoBOM
    }
}
"Verified QA artifacts in $Series; miner restored: $restored."
