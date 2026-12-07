$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$configPath = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root 'backups/20261104-unslop-r1'
$build = Get-Content -Raw (Join-Path $repo 'artifacts/production-release-20261104-unslop-r1/build.json') | ConvertFrom-Json -AsHashtable
$oldHarness = 'ai-gateway-harness:rc5-plugin-ru-r1'
$newHarness = 'ai-gateway-harness:unslop-ui-check'
$expectedHarness = 'sha256:d9eb0bf6e6f3150c49527d53f0ab3a9f738c8a1040aa3c21b0381f2665cdaa8d'
function Docker([string[]]$argsList) {
    $result = & docker.exe @argsList
    if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($argsList[0])" }
    return ($result -join "`n")
}
function AssertIdle {
    $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
    if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'Active GPU work; deployment deferred.' }
    $check = Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')
    $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$check)
    $check = @'
import sqlite3
print(sqlite3.connect('file:/data/jobs.sqlite3?mode=ro',uri=True).execute("SELECT count(*) FROM jobs WHERE state NOT IN ('completed','failed','cancelled')").fetchone()[0])
'@
    if ((Docker @('exec','ai-gateway-harness-ultra','python3','-c',$check)).Trim() -ne '0') { throw 'Active Harness image work; deployment deferred.' }
}
function WaitHealthy([string]$name) {
    $deadline = [DateTime]::UtcNow.AddMinutes(2)
    do {
        if ((Docker @('inspect','--format','{{.State.Health.Status}}',$name)).Trim() -eq 'healthy') { return }
        Start-Sleep -Seconds 2
    } while ([DateTime]::UtcNow -lt $deadline)
    throw "$name did not become healthy."
}
if (Test-Path -LiteralPath $backup) { throw 'Backup already exists.' }
$settings = Get-Content -Raw -LiteralPath $configPath | ConvertFrom-Json -AsHashtable
if ($settings.services.app.image -ne "ai-gateway-ready:$($build.baseline)" -or $settings.services.harness.image -ne $oldHarness) { throw 'Production baseline changed.' }
if ((Docker @('inspect','--format','{{.Config.Image}}','ai-access-gateway')).Trim() -ne $settings.services.app.image -or (Docker @('inspect','--format','{{.Config.Image}}','ai-gateway-harness')).Trim() -ne $oldHarness) { throw 'Running images differ from configuration.' }
if ((Docker @('image','inspect','--format','{{.Id}}',$build.image)).Trim() -ne $build.id -or (Docker @('image','inspect','--format','{{.Id}}',$newHarness)).Trim() -ne $expectedHarness) { throw 'Candidate image identity changed.' }
foreach ($entry in $build.sha256.GetEnumerator()) {
    if ((Get-FileHash -LiteralPath (Join-Path (Join-Path $repo 'artifacts/production-release-20261104-unslop-r1/source') $entry.Key) -Algorithm SHA256).Hash.ToLowerInvariant() -ne $entry.Value) { throw 'Release source changed.' }
}
AssertIdle
$identities = @{}
foreach ($container in @('ai-gateway-harness-ultra','ai-gateway-postgres','ai-gateway-harness-users')) { $identities[$container] = (Docker @('inspect','--format','{{.Id}}',$container)).Trim() }
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $configPath -Destination (Join-Path $backup 'docker-compose.override.yml')
$stopped = $false
try {
    AssertIdle
    $null = Docker @('compose','--project-directory',$root,'stop','harness')
    $stopped = $true
    $null = Docker @('run','--rm','--network','none','--user','0:0','--mount','type=volume,source=ai-access-gateway_harness-data,target=/source,readonly','--mount',"type=bind,source=$backup,target=/backup",'--entrypoint','sh',$newHarness,'-c','tar -C /source -czf /backup/admin-data.tar.gz . && tar -tzf /backup/admin-data.tar.gz >/dev/null')
    if ((Get-Item -LiteralPath (Join-Path $backup 'admin-data.tar.gz')).Length -lt 100) { throw 'Harness backup incomplete.' }
    $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
    if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'New GPU work started; deployment deferred.' }
    $settings.services.app.image = $build.image
    $settings.services.harness.image = $newHarness
    $temp = "$configPath.unslop.tmp"
    [IO.File]::WriteAllText($temp, ($settings | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))
    Move-Item -LiteralPath $temp -Destination $configPath -Force
    $null = Docker @('compose','--project-directory',$root,'config','-q')
    $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app','harness')
    WaitHealthy 'ai-access-gateway'
    WaitHealthy 'ai-gateway-harness'
    foreach ($container in $identities.Keys) { if ((Docker @('inspect','--format','{{.Id}}',$container)).Trim() -ne $identities[$container]) { throw "Unrelated container changed: $container" } }
    [pscustomobject]@{app=$build.image;harness=$newHarness;deployedAt=[DateTime]::UtcNow.ToString('o');backup=$backup} | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $backup 'deployment.json') -Encoding utf8
    'Unslop Gateway and Harness deployed; protected containers unchanged.'
} catch {
    $failure = $_
    if ($stopped) {
        try {
            Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $configPath -Force
            $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app','harness')
            WaitHealthy 'ai-access-gateway'
            WaitHealthy 'ai-gateway-harness'
        } catch { Write-Error "Rollback requires attention: $_" -ErrorAction Continue }
    }
    throw $failure
}
