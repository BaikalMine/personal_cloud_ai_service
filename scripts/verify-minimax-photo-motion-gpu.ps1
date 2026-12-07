param([Parameter(Mandatory)][string]$ChecksDir)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$checks = (Resolve-Path -LiteralPath $ChecksDir).Path
$base = 'http://127.0.0.1:8090'
$comfy = 'http://127.0.0.1:8188'
$origin = @{ Origin = $base }
$qa = 'qa-photo-motion-' + [guid]::NewGuid().ToString('N').Substring(0, 12)
$outRoot = (Resolve-Path -LiteralPath 'C:/Work/ComfyUI/output').Path.TrimEnd('\') + '\'
$progressHeaders = @{'X-AI-Gateway-Progress-Key'=(Get-Content -LiteralPath 'C:/Work/ComfyUI/custom_nodes/gateway_generation_progress/progress.key' -Raw).Trim()}
$guard = $null; $owner = $null; $attemptedPause = $false; $ownPrompt = $null
$tokens = $null; $parseErrors = $null
$ast = [Management.Automation.Language.Parser]::ParseFile((Join-Path $PSScriptRoot 'run-h3-turbo-ab.ps1'), [ref]$tokens, [ref]$parseErrors)
$helperNames = @('Sql','Json-Get','State','Same-Miner','Set-Mining','Queue-Clear','Check-Guard','Open-Guard','Close-Guard')
$helpers = $ast.FindAll({param($n) $n -is [Management.Automation.Language.FunctionDefinitionAst] -and $n.Name -in $helperNames}, $false)
if ($parseErrors -or $helpers.Count -ne $helperNames.Count) { throw 'GPU admission helpers are unavailable.' }
. ([scriptblock]::Create(($helpers.Extent.Text -join "`n")))
$agentHeaders = @{ Authorization = "Bearer $((Get-Content -LiteralPath 'C:/ProgramData/AI-Mining-Agent/config.json' -Raw | ConvertFrom-Json).token)" }
$profile = Sql "SELECT json_build_object('id',id,'script_path',script_path) FROM miners WHERE enabled AND is_default AND process_name='SRBMiner-MULTI.exe';" | ConvertFrom-Json
if (!$profile.id -or !(Queue-Clear) -or !(Same-Miner (State))) { throw 'GPU is not idle under the configured miner; no work was interrupted.' }
foreach ($mode in @('single','parts')) {
    if (!(Test-Path -LiteralPath (Join-Path $checks "$mode.json")) -or (Test-Path -LiteralPath (Join-Path $checks "$mode.mp4"))) {
        throw 'Expected a fresh pair of verified release graphs.'
    }
}
$ffprobe = 'C:/Work/ComfyUI/custom_nodes/ComfyUI-DLSS5-Enhancer/ffmpeg/bin/ffprobe.exe'
$results = @()
try {
    $env:RELAY_SMOKE_PASSWORD = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
    $hash = & (Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe') run (Join-Path $repo 'artifacts/quick-krea-no-vosr/smoke-password.go')
    if ($LASTEXITCODE -or $hash -notmatch '^\$bcrypt-sha256\$\$2[aby]\$\d\d\$[./a-zA-Z0-9]{53}$') { throw 'Cannot initialize QA login.' }
    $owner = Sql "INSERT INTO users(username,password_hash,role,account_expires_at,can_use_quick_generation,can_use_comfyui,can_use_openwebui,can_use_harness,can_manage_mining,can_train_image_lora,can_generate_video) VALUES('$qa','$hash','admin',now()+interval '1 hour',false,false,false,false,true,false,false) RETURNING id;"
    if ($owner -notmatch '^\d+$') { throw 'Could not create the QA login.' }
    $null = Invoke-WebRequest "$base/login" -NoProxy -Method Post -Headers $origin -Body @{login=$qa;password=$env:RELAY_SMOKE_PASSWORD} -SessionVariable web -TimeoutSec 20
    $page = Invoke-WebRequest "$base/admin/mining" -NoProxy -WebSession $web -TimeoutSec 20
    $csrf = [regex]::Match($page.Content,'name="csrf"\s+value="([^"]+)"').Groups[1].Value
    if (!$csrf -or !(Queue-Clear) -or !(Same-Miner (State))) { throw 'GPU changed before admission.' }
    $attemptedPause = $true
    Set-Mining 'stop'
    Open-Guard
    foreach ($mode in @('parts','single')) {
        Check-Guard
        if (!(Queue-Clear) -or (State).running) { throw 'GPU ownership changed.' }
        $graph = Get-Content -LiteralPath (Join-Path $checks "$mode.json") -Raw | ConvertFrom-Json -AsHashtable -Depth 60
        $export = if ($mode -eq 'parts') { 'photo_motion_export' } else { '17' }
        if ($graph[$export].class_type -cne 'VHS_VideoCombine' -or $graph[$export].inputs.frame_rate -ne 48 -or $graph.'42'.inputs.frame_load_cap -ne 144) { throw 'Invalid QA graph duration or export.' }
        $graph[$export].inputs.filename_prefix = "$qa/$mode"
        if ($mode -eq 'parts') {
            $graph.photo_motion_loop.inputs.chain_id = "$qa-parts"
            $graph.photo_motion_loop.inputs.filename_prefix = 'qa-intermediate'
        }
        $ownPrompt = [guid]::NewGuid().ToString()
        $start = [DateTimeOffset]::UtcNow
        @{mode=$mode;prompt_id=$ownPrompt;start=$start.ToString('o')} | ConvertTo-Json -Compress | Set-Content -LiteralPath (Join-Path $checks "$mode-attempt.json") -Encoding utf8NoBOM
        $doc = @{prompt=$graph;prompt_id=$ownPrompt;client_id=$qa} | ConvertTo-Json -Depth 60 -Compress
        $response = Invoke-WebRequest "$comfy/prompt" -NoProxy -Method Post -ContentType 'application/json' -Body $doc -TimeoutSec 30 -SkipHttpErrorCheck
        $ack = $response.Content | ConvertFrom-Json -AsHashtable
        if ($response.StatusCode -ne 200 -or $ack.prompt_id -cne $ownPrompt) {
            $nodes = @($ack.node_errors.Keys) -join ','
            throw "Graph rejected: HTTP $($response.StatusCode); $($ack.error.type); nodes $nodes."
        }
        Write-Host "$mode accepted."
        $last = ''
        do {
            Check-Guard
            $job = (Json-Get "$comfy/history/$ownPrompt")[$ownPrompt]
            if ($job) { break }
            try {
                $p = Json-Get "$comfy/ai-gateway/generation/progress?prompt_id=$ownPrompt" $progressHeaders
                $line = "$($p.node) $($p.step)/$($p.total)"
                if ($p.node -and $line -cne $last) { Write-Host "${mode}: $line"; $last = $line }
            } catch {}
            Start-Sleep -Seconds 5
        } while ([DateTimeOffset]::UtcNow -lt $start.AddMinutes(30))
        if (!$job.status.completed -or $job.status.status_str -ne 'success') {
            foreach ($entry in @($job.status.messages | Where-Object {$_[0] -eq 'execution_error'})) {
                Write-Warning "$($entry[1].node_type): $($entry[1].exception_type) $([string]$entry[1].exception_message -replace '[\r\n]+',' ')"
            }
            throw "$mode did not complete."
        }
        $ownPrompt = $null
        $media = @($job.outputs[$export].gifs | Where-Object { $_.type -eq 'output' -and $_.subfolder -ceq $qa -and $_.filename -match "^$mode\d*[_-][A-Za-z0-9_-]+\.mp4$" })
        if ($media.Count -ne 1) { throw 'Exactly one final MP4 was expected.' }
        $path = (Resolve-Path -LiteralPath (Join-Path $outRoot (Join-Path $qa $media[0].filename))).Path
        if (!$path.StartsWith($outRoot,[StringComparison]::OrdinalIgnoreCase)) { throw 'Unexpected output path.' }
        $probe = & $ffprobe -v error -show_entries 'stream=codec_type,width,height,avg_frame_rate,nb_frames,duration' -of json $path | ConvertFrom-Json
        $video = $probe.streams | Where-Object codec_type -eq 'video'
        if ($LASTEXITCODE -or $video.width -ne 352 -or $video.height -ne 640 -or $video.avg_frame_rate -ne '48/1' -or $video.nb_frames -ne '288' -or
            !($probe.streams | Where-Object codec_type -eq 'audio')) { throw 'Unexpected video or audio output.' }
        Copy-Item -LiteralPath $path -Destination (Join-Path $checks "$mode.mp4")
        $results += @{mode=$mode;frames=288;seconds=[math]::Round(([DateTimeOffset]::UtcNow-$start).TotalSeconds,1);prompt_id=$job.prompt[1]}
        Write-Host "$mode verified: 352 x 640, 288 frames with audio."
    }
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
            if (!$restored) { throw 'Could not confirm restoration of the original miner.' }
            Write-Host 'Original miner restored.'
        }
    } finally {
        Close-Guard
        if ($owner -match '^\d+$') { $null = Sql "DELETE FROM users WHERE id=$owner AND username='$qa' RETURNING id;" }
    }
}
if ($results.Count -ne 2) { throw 'Both generation routes must finish before release.' }
@{cases=$results;miner_restored=$true} | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath (Join-Path $checks 'gpu-result.json') -Encoding utf8NoBOM
