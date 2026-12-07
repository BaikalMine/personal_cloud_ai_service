param(
    [switch]$Run,
    [ValidateSet('legacy','01-rgb-detailed','02-rgb-compact','03-rgb-sapiens','04-ref2va-pose')][string]$Variant='legacy',
    [switch]$IdentityPrompt,[switch]$ReuseIdentityPrompt,[switch]$FullBodyPrompt
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$base = 'http://127.0.0.1:8090'
$origin = @{Origin=$base}
$name = 'qa-h3-benchmark-' + [Guid]::NewGuid().ToString('N').Substring(0,12)
$id = $null
$jobID = $null
$request = [Guid]::NewGuid().ToString('N')
$work = Join-Path $repo 'artifacts/qa/private-backup/h3-motion-benchmark-20261124'
$label = if ($Variant -eq 'legacy') { 'legacy-baseline' } else { "production-$Variant" }
if ($IdentityPrompt) {
    if (!$Run -or $Variant -ne '02-rgb-compact' -or $ReuseIdentityPrompt -or $FullBodyPrompt) { throw 'The first identity control requires a compact 10Eros run.' }
    $label += '-identity'
} elseif ($ReuseIdentityPrompt) {
    if (!$Run -or $Variant -ne '03-rgb-sapiens' -or $FullBodyPrompt) { throw 'The second identity control requires 10Eros with Sapiens.' }
    $label += '-identity'
} elseif ($FullBodyPrompt) {
    if (!$Run -or $Variant -ne '03-rgb-sapiens') { throw 'The full-body identity control requires 10Eros with Sapiens.' }
    $label += '-full-body'
}
$attempt = Join-Path $work "$label.attempt.json"
$uploaded = @{}

function Sql([string]$query) {
    $value = $query | docker.exe exec -i ai-gateway-postgres psql -U ai_gateway -d ai_gateway -X -qAt -v ON_ERROR_STOP=1
    if ($LASTEXITCODE) { throw 'QA database query failed.' }
    return ($value -join '').Trim()
}

function MinerState {
    return Invoke-RestMethod 'http://127.0.0.1:8092/v1/state?process_name=SRBMiner-MULTI.exe' -Headers $agentHeaders -TimeoutSec 5
}

function Assert-Idle {
    $busy = Sql "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled')) + (SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired')) + (SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running')) + (SELECT count(*) FROM quick_generation_mining_leases);"
    $queue = Invoke-RestMethod 'http://127.0.0.1:8188/queue' -TimeoutSec 5
    if ($busy -ne '0' -or $queue.queue_running.Count -or $queue.queue_pending.Count) { throw 'GPU queue is not idle.' }
}

function Set-InspectedIdentityPrompt([hashtable]$form) {
    $id = [Guid]::NewGuid().ToString('N')
    $endpoint = "$base/generate/prompt-assistant/jobs"
    $params = $form.Clone()
    $params.request_id = $id
    $params.assistant_model = 'gemma-31b'
    $params.assistant_template = 'minimax-h3-ref2va'
    $params.assistant_think = 'false'
    $params.Remove('positive_prompt')
    $params.prompt = 'Animate the adult character in <Picture 1> for the full motion-reference duration. Preserve the exact same face, hairstyle, clothes and visible environment from <Picture 1>. Mention these only by reference; do not invent or substitute any look, outfit, lighting, scene or studio. <Video 1> supplies only gestures, steps, direction, sequence, speed and timing; never borrow its performer or setting. Use a steady vertical framing that keeps the moving body visible. No speech or music. Preserve the declared source roles consistently in all sections.'
    if ($FullBodyPrompt) {
        $params.prompt = 'Animate the adult character from <Picture 1>. Keep the person recognizable as the same character and keep the setting from the photo, but discard the photo crop and do not use its static pose. Every frame must be a wide FULL-BODY view from the top of the head to the feet. Keep both feet, both hands and the whole body inside the frame throughout, even when the performer moves closer. No torso-only, waist-up, hip-up, close-up or zoom. <Video 1> supplies the exact movement sequence, speeds, timing, pauses and direction. Follow it as the sole choreography source. Do not replace its choreography with a written approximation, embellishments or added gestures. Keep the frame steady, with no cuts, speech or music. Do not invent outfit, lighting, character or background details. State the full-body camera constraint affirmatively in the final prompt.'
    }
    $job = $null
    try {
        Assert-Idle
        $null = Invoke-RestMethod $endpoint -Method Post -WebSession $web -Headers $origin -Body $params -TimeoutSec 110
        $deadline = [DateTimeOffset]::UtcNow.AddMinutes(9)
        $previousState = ''
        do {
            $job = Invoke-RestMethod "${endpoint}?id=$id" -WebSession $web -TimeoutSec 20
            if ($job.state -ne $previousState) { $previousState = $job.state; "Identity prompt (Gemma): $previousState" | Write-Host }
            if ($job.state -in @('completed','failed','cancelled')) { break }
            Start-Sleep -Seconds 3
        } while ([DateTimeOffset]::UtcNow -lt $deadline)
        if ($job.id -ne $id -or $job.state -ne 'completed' -or $job.result.model -ne 'huihui_ai/gemma-4-abliterated:31b') { throw 'Identity prompt did not complete with the expected model.' }
        $inspected = @($job.result.references | Where-Object inspected | ForEach-Object id)
        $prompt = [string]$job.result.prompt
        if ($inspected.Count -lt 2 -or $prompt -notmatch '<Picture 1>' -or $prompt -notmatch '<Video 1>' -or $prompt -match '(?i)charcoal rehearsal|seamless light.grey|neutral studio|retention_analysis:\s*N/A') { throw 'Identity prompt did not confirm both sources and the requested role separation.' }
        if ($FullBodyPrompt -and ($prompt -notmatch '(?i)full[- ]body' -or $prompt -notmatch '(?i)\bfeet\b' -or $prompt -match '(?i)(framing|keep.{0,30}visible).{0,40}\btorso and hips\b')) { throw 'The assistant did not retain the required full-body framing; rendering not started.' }
        @{assistant_job_id=$id;assistant_model=$job.result.model;prompt=$prompt;inspected=$inspected} | ConvertTo-Json -Depth 4 -Compress | Set-Content -LiteralPath (Join-Path $work "$label.prompt.json") -Encoding UTF8
        $readyAt = [DateTimeOffset]::UtcNow.AddSeconds(90)
        do {
            $state = MinerState
            if ($state.available -and $state.running) {
                Assert-Idle
                return $prompt
            }
            Start-Sleep -Seconds 2
        } while ([DateTimeOffset]::UtcNow -lt $readyAt)
        throw 'The miner did not return after the prompt assistant; did not submit generation.'
    } finally {
        if ($job.state -notin @('completed','failed','cancelled')) {
            $null = Invoke-WebRequest "$endpoint/cancel" -Method Post -WebSession $web -Headers $origin -Body @{csrf=$form.csrf;id=$id} -SkipHttpErrorCheck -TimeoutSec 15
        }
    }
}

Push-Location $repo
try {
    if ($Run -and (Test-Path -LiteralPath $attempt)) { throw 'A run was already attempted. Reconcile that exact request before retrying.' }
    $agent = Get-Content -LiteralPath 'C:/ProgramData/AI-Mining-Agent/config.json' -Raw | ConvertFrom-Json
    $agentHeaders = @{Authorization="Bearer $($agent.token)"}
    Assert-Idle
    $before = MinerState
    if (!$before.available -or !$before.running) { throw 'The managed miner must be running before the test.' }
    $approved = Get-Content -LiteralPath (Join-Path $work 'approved-source-receipt.json') -Raw | ConvertFrom-Json
    $input = Get-Content -LiteralPath (Join-Path $work 'source.json') -Raw | ConvertFrom-Json
    $assistant = Get-Content -LiteralPath (Join-Path $work 'assistant-prompt.json') -Raw | ConvertFrom-Json
    if ($assistant.assistant_model -ne 'huihui_ai/gemma-4-abliterated:31b' -or !$assistant.prompt -or $assistant.assistant_job_id -notmatch '^[0-9a-f]{32}$') { throw 'Fresh Gemma receipt missing.' }
    $root = (Resolve-Path -LiteralPath 'C:/Work/ComfyUI/input').Path.TrimEnd('\') + '\'
    $files = @{}
    foreach ($kind in @('image','video')) {
        $file = Get-Item -LiteralPath (Join-Path $root $input.$kind)
        if (!$file.FullName.StartsWith($root,[StringComparison]::OrdinalIgnoreCase) -or (Get-FileHash -LiteralPath $file.FullName).Hash.ToLowerInvariant() -ne $approved."${kind}_sha256") { throw 'Original media no longer matches the approved pair.' }
        $files[$kind] = $file
    }
    $env:RELAY_SMOKE_PASSWORD = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
    $hash = & ./artifacts/native-tools/go1.26.6/go/bin/go.exe run ./artifacts/quick-krea-no-vosr/smoke-password.go
    if ($LASTEXITCODE -or $hash -notmatch '^\$bcrypt-sha256\$\$2[aby]\$\d\d\$[./a-zA-Z0-9]{53}$') { throw 'Could not initialize QA credentials.' }
    $id = Sql "INSERT INTO users(username,password_hash,role,account_expires_at,can_use_quick_generation,can_generate_text_to_image,can_use_advanced_generation_settings,can_use_comfyui,can_use_openwebui,can_use_harness,can_manage_mining,can_train_image_lora,can_generate_image_to_image,can_generate_video,pause_mining_for_quick_generation) VALUES ('$name','$hash','admin',now()+interval '45 minutes',true,false,true,false,false,false,false,false,true,true,true) RETURNING id;"
    if ($id -notmatch '^\d+$') { throw 'Missing disposable QA account ID.' }
    $null = Invoke-WebRequest "$base/login" -Method Post -Headers $origin -Body @{login=$name;password=$env:RELAY_SMOKE_PASSWORD} -SessionVariable web -TimeoutSec 20
    $page = Invoke-WebRequest "$base/generate" -WebSession $web -TimeoutSec 25
    $csrf = [regex]::Match($page.Content,'name="csrf"\s+value="([^"]+)"')
    if (!$csrf.Success) { throw 'Unable to read the generation form token.' }
    $graphID = if ($Variant -eq 'legacy') { '01-rgb-detailed' } else { $Variant }
    $pilot = Get-Content -LiteralPath (Join-Path $work "normal-comfy-graphs/$graphID.json") -Raw | ConvertFrom-Json -AsHashtable
    $weights = [string]$pilot['1'].inputs.unet_name
    $expectedWeights = if ($Variant -eq '04-ref2va-pose') { 'MiniMax_H3_Ref2VA_pruned_int8_convrot.safetensors' } else { '10Eros_Max_8stepTurbo_v1.0_hybrid-int8_HQ.safetensors' }
    if (($weights -split '[\\/]')[-1] -cne $expectedWeights) { throw 'Unexpected pilot weights.' }
    $modelID = 'minimax_h3:' + [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($weights)).TrimEnd('=').Replace('+','-').Replace('/','_')
    $modelOption = [regex]::Match($page.Content, '<option\s+value="'+[regex]::Escape($modelID)+'"[^>]*>')
    if (!$modelOption.Success -or $modelOption.Value -notmatch 'data-available="true"') { throw 'Exact pilot weights are not available through Gateway.' }

    foreach ($kind in @('image','video')) {
        $file = $files[$kind]
        $reply = Invoke-RestMethod "$base/generate/upload/$kind" -Method Post -WebSession $web -Headers @{Origin=$base;'X-Upload-File-Size'=[string]$file.Length} -Form @{image=$file;type='input';overwrite='false'} -TimeoutSec 65
        if ($reply.name -notmatch '^[^/\\]+$' -or $reply.subfolder -notmatch '^gateway/gateway-[a-f0-9]{24}$') { throw 'Upload did not return an owned file.' }
        $path = $reply.subfolder+'/'+$reply.name
        if ((Get-FileHash -LiteralPath (Join-Path $root $path)).Hash.ToLowerInvariant() -ne $approved."${kind}_sha256") { throw 'Uploaded bytes differ from the approved input.' }
        $uploaded[$kind] = $path
    }
    $form = @{
        csrf=$csrf.Groups[1].Value; client_request_id=$request; correlation_id=$request;
        template_id='minimax-h3-video'; generation_workflow='aihub-minimax-h3'; model=$modelID;
        positive_prompt=$assistant.prompt; seed=[string]$approved.seed; input_image=$uploaded.image; input_video=$uploaded.video;
        image_role_1='identity'; video_mode='references'; video_quality='480'; video_aspect='9:16'; width='384'; height='704';
        video_duration_seconds='5'; video_reference_start='0'; aihub_mode='video'; aihub_task='reference'; aihub_steps='8';
        aihub_mask='none'; aihub_audio_source='native'; video_rtx_enabled='false'; aihub_dlss_enabled='false'; aihub_fg_enabled='false';
    }
    if ($Variant -ne 'legacy') {
        $form.generation_workflow = 'minimax-h3-motion'
        $form.aihub_task = if ($Variant -eq '04-ref2va-pose') { 'pose_transfer' } else { 'motion_transfer' }
        $form.aihub_reference_detail = if ($Variant -eq '01-rgb-detailed') { 'detailed' } else { 'compact' }
        $form.aihub_mask = if ($Variant -eq '03-rgb-sapiens') { 'sapiens' } else { 'none' }
        $form.aihub_steps = if ($Variant -eq '04-ref2va-pose') { '20' } else { '8' }
        $form.aihub_match_duration = 'true'
    }
    if ($IdentityPrompt -or $FullBodyPrompt) { $form.positive_prompt = Set-InspectedIdentityPrompt $form }
    if ($ReuseIdentityPrompt) {
        $control = Get-Content -Raw -LiteralPath (Join-Path $work 'production-02-rgb-compact-identity.prompt.json') | ConvertFrom-Json
        if ($control.assistant_model -ne $assistant.assistant_model -or $control.assistant_job_id -notmatch '^[a-f0-9]{32}$' -or 'Picture 1' -notin $control.inspected -or 'Video 1' -notin $control.inspected -or !$control.prompt) {
            throw 'No verified visual identity prompt from the first control.'
        }
        $form.positive_prompt = $control.prompt
    }
    $ready = Invoke-RestMethod "$base/generate/preflight" -Method Post -Body $form -WebSession $web -Headers $origin -TimeoutSec 50
    if (!$ready.ok) { throw ('Gateway preflight rejected the baseline: '+(@($ready.checks | ForEach-Object {$_.label + ': ' + $_.message}) -join ' | ')) }
    "Gateway accepted $label at preflight."
    if (!$Run) { return }
    Assert-Idle
    $started = [DateTimeOffset]::UtcNow
    $journal = [IO.File]::Open($attempt,[IO.FileMode]::CreateNew,[IO.FileAccess]::Write)
    try {
        $data = [Text.Encoding]::UTF8.GetBytes((@{request=$request;owner=$id;started_utc=$started.ToString('o')} | ConvertTo-Json -Compress))
        $journal.Write($data,0,$data.Length)
        $journal.Flush($true)
    } finally { $journal.Dispose() }
    $submit = Invoke-RestMethod "$base/generate/run" -Method Post -Body $form -WebSession $web -Headers $origin -TimeoutSec 90
    $jobID = [string]$submit.job_id
    if ($jobID -notmatch '^[0-9a-f]{24}$') { throw 'No unambiguous Gateway job acknowledgement; do not resubmit.' }
    $previous = ''
    $deadline = [DateTimeOffset]::UtcNow.AddMinutes(20)
    $minerStopped = $false
    $peakVRAM = 0
    do {
        $detail = Invoke-RestMethod "$base/generate/jobs/detail?job_id=$jobID" -WebSession $web -TimeoutSec 20
        $job = $detail.job
        if ($job.job_state -ne $previous) { $previous = $job.job_state; "${label}: $previous ($jobID)" }
        if (!$minerStopped) {
            $state = MinerState
            $minerStopped = $state.available -and !$state.running
            if ($minerStopped) { "${label}: Windows agent confirms the miner stopped." }
        }
        if ($job.job_state -in @('completed','failed','cancelled','expired')) { break }
        if ($minerStopped -and (Get-Command nvidia-smi.exe -ErrorAction SilentlyContinue)) {
            $sample = & nvidia-smi.exe --query-gpu=memory.used --format=csv,noheader,nounits 2>$null | Select-Object -First 1
            if (!$LASTEXITCODE -and $sample -match '^\s*\d+\s*$') { $peakVRAM = [Math]::Max($peakVRAM,[int]$sample) }
        }
        Start-Sleep -Seconds 3
    } while ([DateTimeOffset]::UtcNow -lt $deadline)
    if ($job.job_state -notin @('completed','failed','cancelled','expired')) {
        $null = Invoke-WebRequest "$base/generate/jobs/cancel" -Method Post -Headers $origin -WebSession $web -Body @{csrf=$form.csrf;job_id=$jobID} -TimeoutSec 30 -SkipHttpErrorCheck
        throw 'Gateway was asked to cancel only the selected QA job after timeout.'
    }
    $auditSince = $started.ToUniversalTime().ToString('o')
    $resumeDeadline = [DateTimeOffset]::UtcNow.AddSeconds(75)
    do {
        $state = MinerState
        $cycle = Sql "SELECT string_agg(action,',' ORDER BY created_at) FROM audit_log WHERE actor_user_id=$id AND created_at >= '$auditSince'::timestamptz AND action IN ('mining_paused_for_quick_generation','mining_resumed_after_quick_generation');"
        if ($state.available -and $state.running -and $cycle -eq 'mining_paused_for_quick_generation,mining_resumed_after_quick_generation') { break }
        Start-Sleep -Seconds 2
    } while ([DateTimeOffset]::UtcNow -lt $resumeDeadline)
    if ($cycle -ne 'mining_paused_for_quick_generation,mining_resumed_after_quick_generation' -or !$state.running) { throw 'Automatic stop/resume was not confirmed; preserved recovery records.' }
    'Gateway audit and Windows agent confirmed automatic stop and return.'
    if ($job.job_state -ne 'completed') { throw "${label} failed: $($job.error_code)" }
    $media = @($job.media | Where-Object {$_.url -match '^/generate/library/\d+$' -and ($_.media_type -eq 'video' -or $_.mime_type -eq 'video/mp4')})
    if ($media.Count -ne 1) { throw 'Expected one owned MP4 in the baseline result.' }
    $output = Join-Path $work "$label.mp4"
    Invoke-WebRequest ($base+$media[0].url) -WebSession $web -OutFile $output -TimeoutSec 75
    @{job_id=$jobID;prompt_id=$job.prompt_id;duration_seconds=$job.duration_seconds;peak_vram_mib=$peakVRAM;model=$job.model_name;workflow=$job.workflow_id;mining_cycled=$true;miner_stop_observed=$minerStopped;seed=$job.seed;bytes=(Get-Item -LiteralPath $output).Length} | ConvertTo-Json -Compress | Set-Content -LiteralPath (Join-Path $work "$label.result.json") -Encoding UTF8
    "${label}: MP4 saved in the private local artifact directory."
} finally {
    Remove-Item Env:RELAY_SMOKE_PASSWORD -ErrorAction SilentlyContinue
    try {
        if ($id -match '^\d+$') {
            if ((Sql "DELETE FROM users WHERE id=$id AND username='$name' AND NOT EXISTS (SELECT 1 FROM generation_jobs WHERE user_id=$id AND state NOT IN ('completed','failed','cancelled','expired')) AND NOT EXISTS (SELECT 1 FROM prompt_assistant_jobs WHERE user_id=$id AND state IN ('queued','running')) AND NOT EXISTS (SELECT 1 FROM quick_generation_mining_leases WHERE user_id=$id) AND NOT EXISTS (SELECT 1 FROM gpu_work WHERE user_id=$id AND state NOT IN ('released','cancelled')) RETURNING id;") -ne $id) {
                Write-Warning 'Disposable QA account and inputs retained until its work and mining lease settle.'
            } else {
                foreach ($kind in $uploaded.Keys) {
                    $path = Resolve-Path -LiteralPath (Join-Path $root $uploaded[$kind]) -ErrorAction SilentlyContinue
                    if ($path -and $path.Path.StartsWith($root,[StringComparison]::OrdinalIgnoreCase) -and (Get-FileHash -LiteralPath $path.Path).Hash.ToLowerInvariant() -eq $approved."${kind}_sha256") { Remove-Item -LiteralPath $path.Path }
                }
            }
        }
    } finally { Pop-Location }
}
