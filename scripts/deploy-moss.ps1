$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$name = '20261019-moss-r2'
$release = Join-Path $repo "artifacts/production-release-$name"
$file = Join-Path $root 'docker-compose.override.yml'
function Docker([string[]]$arguments) {
    $result = & docker.exe @arguments
    if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($arguments[0])" }
    return $result
}
function AssertIdle {
    $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
    if ((Docker @('exec', 'ai-gateway-postgres', 'psql', '-U', 'ai_gateway', '-d', 'ai_gateway', '-At', '-c', $sql)).Trim() -ne '0') { throw 'Active GPU/generation work; update deferred.' }
    $check = Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
    $null = Docker @('exec', 'ai-gateway-harness', 'node', '--input-type=module', '-e', $check)
    $check = @'
import sqlite3
print(sqlite3.connect('file:/data/jobs.sqlite3?mode=ro',uri=True).execute("SELECT count(*) FROM jobs WHERE state NOT IN ('completed','failed','cancelled')").fetchone()[0])
'@
    if ((Docker @('exec', 'ai-gateway-harness-ultra', '/usr/bin/python3', '-c', $check)).Trim() -ne '0') { throw 'Active Ultra job; update deferred.' }
}
function WaitHealthy {
    for ($attempt = 0; $attempt -lt 60; $attempt++) {
        if ((Docker @('inspect', '--format', '{{.State.Health.Status}}', 'ai-access-gateway')).Trim() -eq 'healthy') { return }
        Start-Sleep -Seconds 2
    }
    throw 'Gateway did not become healthy.'
}
$build = Get-Content -LiteralPath (Join-Path $release 'build.json') -Raw | ConvertFrom-Json -AsHashtable
$settings = Get-Content -LiteralPath $file -Raw | ConvertFrom-Json -AsHashtable
if ($settings.services.app.image -ne "ai-gateway-ready:$($build.baseline)") { throw 'Production baseline changed.' }
if ((Docker @('inspect', '--format', '{{.Config.Image}}', 'ai-access-gateway')).Trim() -ne $settings.services.app.image) { throw 'Running image differs from production configuration.' }
if ((Docker @('image', 'inspect', '--format', '{{.Id}}', $build.image)).Trim() -ne $build.id) { throw 'Candidate identity changed.' }
foreach ($entry in $build.sha256.GetEnumerator()) {
    if ((Get-FileHash -LiteralPath (Join-Path (Join-Path $release 'source') $entry.Key) -Algorithm SHA256).Hash.ToLowerInvariant() -ne $entry.Value) { throw 'Pinned source changed.' }
}
AssertIdle
$identities = @{}
foreach ($container in @('ai-gateway-harness', 'ai-gateway-harness-ultra', 'ai-gateway-postgres')) {
    $identities[$container] = (Docker @('inspect', '--format', '{{.Id}}', $container)).Trim()
}
$envHash = (Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash
$nativeHash = (Get-FileHash -LiteralPath 'C:/ProgramData/AI-Inference-Worker/inference-worker.exe').Hash
$backup = Join-Path $root "backups/$name"
if (Test-Path -LiteralPath $backup) { throw 'Backup already exists.' }
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$settings.services.app.image = $build.image
AssertIdle
try {
    [IO.File]::WriteAllText($file, ($settings | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))
    $null = Docker @('compose', '--project-directory', $root, 'config', '-q')
    $null = Docker @('compose', '--project-directory', $root, 'up', '-d', '--no-deps', 'app')
    WaitHealthy
    foreach ($container in $identities.Keys) {
        if ((Docker @('inspect', '--format', '{{.Id}}', $container)).Trim() -ne $identities[$container]) { throw 'Unrelated container changed.' }
    }
    if ((Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash -ne $envHash -or (Get-FileHash -LiteralPath 'C:/ProgramData/AI-Inference-Worker/inference-worker.exe').Hash -ne $nativeHash) { throw 'Unrelated configuration changed.' }
    [pscustomobject]@{ image = $build.image; id = $build.id; status = 'healthy'; unrelatedContainersUnchanged = $true; gpuJobsSubmitted = 0; deployedAt = [DateTime]::UtcNow.ToString('o') } |
        ConvertTo-Json | Set-Content -LiteralPath (Join-Path $release 'verification/deployment.json') -Encoding utf8
} catch {
    $failure = $_
    Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
    $null = Docker @('compose', '--project-directory', $root, 'up', '-d', '--no-deps', 'app')
    WaitHealthy
    throw $failure
}
'MOSS deployed. Only Gateway was replaced; mining, Harness, ComfyUI and native workers were not restarted during this deployment.'
