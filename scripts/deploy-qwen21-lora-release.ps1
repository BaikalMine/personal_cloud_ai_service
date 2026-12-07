$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$name = '20261024-qwen21-loras-r1'
$release = Join-Path $repo "artifacts/production-release-$name"
function Docker([string[]]$Arguments) {
    $output = & docker.exe @Arguments
    if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($Arguments[0])" }
    return ($output -join "`n")
}
function Idle {
    $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'))+(SELECT count(*) FROM model_install_jobs WHERE state IN ('queued','running','reconciling'));"
    if ((Docker -Arguments @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'Active Gateway work; deployment deferred.' }
    $check = Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
    $null = Docker -Arguments @('exec','ai-gateway-harness','node','--input-type=module','-e',$check)
    $check = 'import sqlite3; print(sqlite3.connect("file:/data/jobs.sqlite3?mode=ro",uri=True).execute("SELECT count(*) FROM jobs WHERE state NOT IN (''completed'',''failed'',''cancelled'')").fetchone()[0])'
    if ((Docker -Arguments @('exec','ai-gateway-harness-ultra','/usr/bin/python3','-c',$check)).Trim() -ne '0') { throw 'Active Harness image task; deployment deferred.' }
    $queue = Invoke-RestMethod http://127.0.0.1:8188/queue -TimeoutSec 10
    if (@($queue.queue_running).Count -or @($queue.queue_pending).Count) { throw 'ComfyUI has active work.' }
}
function Healthy {
    $deadline = [DateTime]::UtcNow.AddMinutes(2)
    do {
        if ((Docker -Arguments @('inspect','--format','{{.State.Health.Status}}','ai-access-gateway')).Trim() -eq 'healthy') { return }
        if ([DateTime]::UtcNow -ge $deadline) { throw 'Gateway readiness timed out.' }
        Start-Sleep -Seconds 2
    } while ($true)
}
if (Test-Path (Join-Path $release 'deployment.json')) { throw 'Release already deployed.' }
$settings = Get-Content -LiteralPath $file -Raw | ConvertFrom-Json -AsHashtable
$build = Get-Content -LiteralPath (Join-Path $release 'build.json') -Raw | ConvertFrom-Json
if ($settings.services.app.image -ne "ai-gateway-ready:$($build.baseline)") { throw 'Production baseline changed.' }
if ((Docker -Arguments @('inspect','--format','{{.Config.Image}}','ai-access-gateway')).Trim() -ne $settings.services.app.image) { throw 'Running app does not match Compose.' }
if ((Docker -Arguments @('image','inspect','--format','{{.Id}}',$build.image)).Trim() -ne $build.id) { throw 'Candidate image changed.' }
Idle
$otherNames = @('ai-gateway-harness','ai-gateway-harness-ultra','ai-gateway-harness-egress','ai-gateway-postgres','ai-content-moderator','interminer-fleet','interminer-fleet-postgres','comfyui-nginx')
$otherBefore = Docker -Arguments (@('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}') + $otherNames)
$nativeBefore = @(Get-CimInstance Win32_Process | Where-Object { $_.Name -match '^(SRBMiner-MULTI|onezerominer|lolMiner|t-rex)\.exe$' -or ($_.Name -eq 'python.exe' -and $_.CommandLine -match 'ComfyUI') } | Select-Object ProcessId,Name,CreationDate)
$environmentHash = (Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash
$miningHash = (Get-FileHash -LiteralPath 'C:/ProgramData/AI-Mining-Agent/config.json').Hash
$backup = Join-Path $root "backups/$name"
if (Test-Path -LiteralPath $backup) { throw 'Backup already exists.' }
$null = New-Item -ItemType Directory -Path $backup
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$settings.services.app.image = $build.image
Idle
$changed = $false
try {
    $changed = $true
    [IO.File]::WriteAllText($file,($settings | ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
    $null = Docker -Arguments @('compose','--project-directory',$root,'config','-q')
    $null = Docker -Arguments @('compose','--project-directory',$root,'up','-d','--no-deps','app')
    Healthy
    $status = (Invoke-WebRequest 'https://ai.neurodock.ru/readyz' -TimeoutSec 30).StatusCode
    if ($status -ne 200) { throw 'Public readiness failed.' }
    if ((Docker -Arguments (@('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}') + $otherNames)) -cne $otherBefore) { throw 'An unrelated service restarted.' }
    foreach ($old in $nativeBefore) {
        $current = Get-CimInstance Win32_Process -Filter "ProcessId=$($old.ProcessId)"
        if (!$current -or $current.Name -ne $old.Name -or $current.CreationDate -ne $old.CreationDate) { throw 'A native process changed.' }
    }
    if ((Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash -ne $environmentHash -or (Get-FileHash -LiteralPath 'C:/ProgramData/AI-Mining-Agent/config.json').Hash -ne $miningHash) { throw 'Unrelated configuration changed.' }
    [pscustomobject]@{image=$build.image;id=$build.id;deployedAt=[DateTime]::UtcNow.ToString('o');readinessHTTP=$status;otherServicesUnchanged=$true;nativeProcessesUnchanged=$true;modelFilesMoved=0} |
        ConvertTo-Json | Set-Content -LiteralPath (Join-Path $release 'deployment.json') -Encoding utf8
} catch {
    if ($changed) {
        Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
        $null = Docker -Arguments @('compose','--project-directory',$root,'up','-d','--no-deps','app')
        Healthy
    }
    throw
}
'Qwen Image 2.1 LoRA release deployed; native processes and model files unchanged.'
