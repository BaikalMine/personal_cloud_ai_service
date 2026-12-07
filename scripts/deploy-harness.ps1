param([string]$ProductionDirectory = 'C:/ai-access-gateway')
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$root = Split-Path $PSScriptRoot -Parent
$release = Join-Path $root 'artifacts/production-release-20261009-harness-r1'
$workerDirectory = 'C:/ProgramData/AI-Inference-Worker'
$workerConfigPath = Join-Path $workerDirectory 'config.json'
$workerExecutable = Join-Path $workerDirectory 'inference-worker.exe'
$taskName = 'AI Access Gateway Inference Worker'
$backup = Join-Path $ProductionDirectory 'backups/harness-20261009-r2'
$workerBackup = Join-Path $workerDirectory 'backups/harness-20261009-r2'
$utf8 = [Text.UTF8Encoding]::new($false)
function Assert-Idle {
    $sql = @'
SELECT
 (SELECT count(*) FROM generation_jobs WHERE state NOT IN ('succeeded','completed','failed','cancelled','expired')) +
 (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled')) +
 (SELECT count(*) FROM prompt_assistant_jobs WHERE state NOT IN ('succeeded','completed','failed','cancelled','expired','applied')) +
 (SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running')) +
 (SELECT count(*) FROM gpu_executor_permits WHERE state NOT IN ('quiesced','not_dispatched','fenced')) +
 (SELECT count(*) FROM lora_training_jobs WHERE state NOT IN ('succeeded','completed','failed','cancelled','expired')) +
 (SELECT count(*) FROM model_install_jobs WHERE state NOT IN ('completed','failed','cancelled')) +
 (SELECT count(*) FROM quick_generation_mining_leases);
'@
    $count = @(& docker exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c $sql)
    if ($LASTEXITCODE -ne 0 -or $count.Count -ne 1 -or $count[0] -ne '0') { throw 'Active or unconfirmed tasks exist; deployment deferred.' }
    $ready = Invoke-RestMethod -Uri http://192.168.1.86:8096/healthz -TimeoutSec 5
    if (!$ready.ready) { throw 'Existing text executor is not ready.' }
}
function Merge-Object($target, $changes) {
    foreach ($p in $changes.PSObject.Properties) {
        $old = $target.PSObject.Properties[$p.Name]
        if ($old -and $old.Value -is [pscustomobject] -and $p.Value -is [pscustomobject]) { Merge-Object $old.Value $p.Value }
        elseif ($old) { $old.Value = $p.Value }
        else { $target | Add-Member -NotePropertyName $p.Name -NotePropertyValue $p.Value }
    }
}
function New-Key {
    $bytes = New-Object byte[] 32
    $rng = [Security.Cryptography.RandomNumberGenerator]::Create()
    try { $rng.GetBytes($bytes); return ([BitConverter]::ToString($bytes)).Replace('-','').ToLowerInvariant() }
    finally { $rng.Dispose(); [Array]::Clear($bytes,0,$bytes.Length) }
}
function Wait-Worker($expectedGuard) {
    for ($attempt=0; $attempt -lt 40; $attempt++) {
        try {
            $ready = Invoke-RestMethod -Uri http://192.168.1.86:8096/healthz -TimeoutSec 2
            if ($ready.ready -and (!$expectedGuard -or ($ready.owned -and $ready.ollama_admission))) { return }
        } catch {}
        Start-Sleep -Milliseconds 500
    }
    throw 'Text executor did not become ready.'
}
function Restart-Worker {
    Stop-ScheduledTask -TaskName $taskName
    for ($attempt=0; $attempt -lt 40; $attempt++) {
        $processes = @(Get-CimInstance Win32_Process | Where-Object { $_.ExecutablePath -eq $workerExecutable.Replace('/','\') })
        if (!$processes.Count) { break }
        Start-Sleep -Milliseconds 500
    }
    if ($processes.Count) { throw 'Existing worker did not stop; no process was force-killed.' }
}
if ((Get-FileHash -LiteralPath (Join-Path $ProductionDirectory '.env')).Hash -ne '686BC7062B1E01FC7CD4CDE07EDA5D78148FA06B3A6A732F353452B6CB775FE4') { throw 'Production environment changed; inspect before deployment.' }
if ((Get-Content -LiteralPath (Join-Path $ProductionDirectory 'docker-compose.override.yml') -Raw).Replace("`r`n","`n").Trim() -ne "services:`n  app:`n    image: ai-gateway-ready:20261009-comfy-runtime-r2`n  inference-worker:`n    image: ai-gateway-inference-worker:20261009-mining-control-r2") { throw 'Compose override changed; inspect before deployment.' }
if ((& docker ps -a --filter name=^ai-gateway-harness$ --format '{{.Names}}')) { throw 'Harness container already exists.' }
$build = & (Join-Path $release 'inference-worker.exe') --version-json | ConvertFrom-Json
if ($LASTEXITCODE -ne 0 -or $build.build.version -ne '20261009-harness-r1') { throw 'Unexpected worker build.' }
Assert-Idle
$probe = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Parse('192.168.1.86'),8197)
try { $probe.Start() } finally { $probe.Stop() }
$protected = @(Get-CimInstance Win32_Process | Where-Object { $_.Name -match '^(onezerominer|lolMiner|bzminer|rigel|t-rex|xmrig|gminer|python|ollama)\.exe$' } | Select-Object Name,ProcessId,CreationDate)
if (Test-Path -LiteralPath $backup) { throw 'Production backup already exists.' }
if (Test-Path -LiteralPath $workerBackup) { throw 'Worker backup already exists.' }
New-Item -ItemType Directory -Path $backup,$workerBackup | Out-Null
foreach ($name in @('.env','docker-compose.override.yml')) {
    $path = Join-Path $ProductionDirectory $name
    Copy-Item -LiteralPath $path -Destination (Join-Path $backup $name)
    Set-Acl -LiteralPath (Join-Path $backup $name) -AclObject (Get-Acl -LiteralPath $path)
}
Copy-Item -LiteralPath $workerConfigPath -Destination (Join-Path $workerBackup 'config.json')
Set-Acl -LiteralPath (Join-Path $workerBackup 'config.json') -AclObject (Get-Acl -LiteralPath $workerConfigPath)
Copy-Item -LiteralPath $workerExecutable -Destination (Join-Path $workerBackup 'inference-worker.exe')
$keys = @{}
foreach ($name in @('BOOTSTRAP','MODEL','CLIENT','ADMISSION')) { $keys[$name] = New-Key }
$models = @(
 @{id='huihui_ai/gemma-4-abliterated:31b';name='Gemma 31B'},
 @{id='huihui_ai/Qwen3.8-abliterated:27b-q6_K';name='Qwen 27B Q6'},
 @{id='huihui_ai/gemma-4-abliterated:e4b';name='Gemma E4B'}
) | ConvertTo-Json -Compress
$environment = Get-Content -LiteralPath (Join-Path $ProductionDirectory '.env') -Raw
foreach ($name in $keys.Keys) { $environment += "`r`nHARNESS_$($name)_KEY=$($keys[$name])" }
$environment += "`r`nHARNESS_NATIVE_API_URL=http://192.168.1.86:8197`r`nHARNESS_TRUSTED_HOSTS=ai.neurodock.ru`r`nHARNESS_MODELS='$models'`r`n"
$overlayJSON = & 'C:/Work/Python312/python.exe' -c 'import json,yaml,sys; print(json.dumps(yaml.safe_load(open(sys.argv[1],encoding="utf-8"))))' (Join-Path $root 'integrations/harness/compose.yml')
if ($LASTEXITCODE -ne 0) { throw 'Cannot parse Harness Compose overlay.' }
$overlay = $overlayJSON | ConvertFrom-Json
$overlay.services.app | Add-Member -NotePropertyName image -NotePropertyValue 'ai-gateway-ready:20261009-harness-r1'
$overlay.services | Add-Member -NotePropertyName 'inference-worker' -NotePropertyValue ([pscustomobject]@{image='ai-gateway-inference-worker:20261009-mining-control-r2'})
$workerConfig = Get-Content -LiteralPath $workerConfigPath -Raw | ConvertFrom-Json
Merge-Object $workerConfig ([pscustomobject]@{
 INFERENCE_OLLAMA_ADDR='192.168.1.86:8197'
 INFERENCE_OLLAMA_CLIENT_KEY=$keys.CLIENT
 INFERENCE_OLLAMA_ADMISSION_URL='http://192.168.1.86:8091/internal/gpu/harness/permit'
 INFERENCE_OLLAMA_ADMISSION_KEY=$keys.ADMISSION
})
$changed = $false
try {
    Assert-Idle
    [IO.File]::WriteAllText((Join-Path $ProductionDirectory '.env'), $environment, $utf8)
    [IO.File]::WriteAllText((Join-Path $ProductionDirectory 'docker-compose.override.yml'), ($overlay | ConvertTo-Json -Depth 30), $utf8)
    $changed = $true
    & docker compose --project-directory $ProductionDirectory config -q
    if ($LASTEXITCODE -ne 0) { throw 'Compose configuration invalid.' }
    Restart-Worker
    [IO.File]::WriteAllText($workerConfigPath, ($workerConfig | ConvertTo-Json -Depth 10), $utf8)
    Copy-Item -LiteralPath (Join-Path $release 'inference-worker.exe') -Destination $workerExecutable -Force
    Start-ScheduledTask -TaskName $taskName
    Wait-Worker $true
    & docker compose --project-directory $ProductionDirectory up -d --no-deps app harness
    if ($LASTEXITCODE -ne 0) { throw 'Gateway/Harness container update failed.' }
    for ($attempt=0; $attempt -lt 40; $attempt++) {
        $states = @(& docker inspect --format '{{.State.Health.Status}}' ai-access-gateway ai-gateway-harness)
        if ($states.Count -eq 2 -and $states[0] -eq 'healthy' -and $states[1] -eq 'healthy') { break }
        Start-Sleep -Seconds 2
    }
    if ($states.Count -ne 2 -or $states[0] -ne 'healthy' -or $states[1] -ne 'healthy') { throw 'New containers did not become healthy.' }
    foreach ($p in $protected) {
        $now = Get-CimInstance Win32_Process -Filter "ProcessId=$($p.ProcessId)"
        if (!$now -or $now.CreationDate -ne $p.CreationDate) { throw "Protected process identity changed: $($p.Name)" }
    }
    Write-Output 'Harness deployed; Gateway and text executor healthy; miner/ComfyUI/Ollama identities preserved.'
} catch {
    if ($changed) {
        Write-Warning 'Deployment failed; restoring Gateway and text executor configuration.'
        foreach ($name in @('.env','docker-compose.override.yml')) { Copy-Item -LiteralPath (Join-Path $backup $name) -Destination (Join-Path $ProductionDirectory $name) -Force }
        Stop-ScheduledTask -TaskName $taskName
        Start-Sleep -Seconds 2
        Copy-Item -LiteralPath (Join-Path $workerBackup 'config.json') -Destination $workerConfigPath -Force
        Copy-Item -LiteralPath (Join-Path $workerBackup 'inference-worker.exe') -Destination $workerExecutable -Force
        Start-ScheduledTask -TaskName $taskName
        & docker compose --project-directory $ProductionDirectory up -d --no-deps app
        & docker stop ai-gateway-harness 2>$null
    }
    throw
}
