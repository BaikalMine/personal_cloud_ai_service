[CmdletBinding()]
param(
    [switch]$Execute,
    [switch]$PreflightOnly,
    [switch]$GatewayOnly,
    [string]$ReleaseName = 'production-release-20261113-lora-checkpoint-pilot-r1',
    [string]$BaselineImage = 'sha256:fed60852c9d88877cd9db3c7d90df7e5d50fddda64778200226389ca2be7d15c',
    [string]$CandidateTag = 'ai-gateway-ready:20261113-lora-checkpoint-pilot'
)
$ErrorActionPreference = 'Stop'
if (!$Execute -and !$PreflightOnly) { throw 'Use -PreflightOnly or -Execute.' }
$repo = Split-Path $PSScriptRoot -Parent
if ($ReleaseName -notmatch '^production-release-[a-z0-9-]+$' -or $BaselineImage -notmatch '^sha256:[a-f0-9]{64}$') { throw 'Invalid release identity.' }
$release = Join-Path $repo ('artifacts/' + $ReleaseName)
$root = 'C:/ai-access-gateway'
$override = Join-Path $root 'docker-compose.override.yml'
$agentRoot = 'C:/ProgramData/AI-LoRA-Training-Agent'
$agentExe = Join-Path $agentRoot 'lora-training-agent.exe'
$agentConfig = Join-Path $agentRoot 'config.json'
$candidate = Join-Path $release 'image/agent.exe'
$task = 'AI Access Gateway LoRA Training Agent'
$app = 'ai-access-gateway'
$old = $BaselineImage
$tag = $CandidateTag
$protected = @('ai-gateway-postgres','ai-gateway-harness','ai-gateway-harness-users','ai-gateway-harness-ultra','ai-gateway-harness-retention','ai-content-moderator','comfyui-nginx')
function Docker([string[]]$Arguments) {
    $out = & docker.exe @Arguments
    if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($Arguments[0])" }
    return ($out -join "`n")
}
function Agent([string]$Path) {
    return Invoke-RestMethod -Uri ('http://127.0.0.1:8095' + $Path) -Headers @{Authorization=('Bearer '+$agentCfg.token)} -TimeoutSec 5
}
function AssertAgentIdle {
    $activity = Agent '/v1/activity'
    if ($activity.protocol_version -ne 1 -or $activity.state -ne 'idle' -or $activity.active_jobs -ne 0 -or $activity.pending_submissions -ne 0 -or $activity.unconfirmed_jobs -ne 0 -or $activity.storage_cleanup_active) { throw 'Training agent is not confirmed idle.' }
}
function AssertIdle {
    $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'))+(SELECT count(*) FROM lora_training_jobs WHERE state NOT IN ('completed','failed','cancelled'));"
    if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'Active Gateway jobs; deployment deferred.' }
    $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
    $userCheck = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error("idle unavailable");const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
    $null = Docker @('exec','ai-gateway-harness-users','node','-e',$userCheck)
    $imageCheck = "import sqlite3`nprint(sqlite3.connect('file:/data/jobs.sqlite3?mode=ro',uri=True).execute(`"SELECT count(*) FROM jobs WHERE state NOT IN ('completed','failed','cancelled')`").fetchone()[0])"
    if ((Docker @('exec','ai-gateway-harness-ultra','python3','-c',$imageCheck)).Trim() -ne '0') { throw 'Active Harness image jobs.' }
    AssertAgentIdle
}
function WaitAgent([bool]$CheckPilot) {
    for ($i=0; $i -lt 30; $i++) {
        try { AssertAgentIdle; break } catch { if ($i -eq 29) { throw 'Training agent did not return idle.' }; Start-Sleep -Seconds 1 }
    }
    if ($CheckPilot) {
        $profiles = (Agent '/v1/profiles').profiles
        if (!($profiles | Where-Object { $_.family -eq 'krea2' -and $_.ready -and $_.checkpoint_comparison -and $_.checkpoints_protocol -eq 1 })) { throw 'Training agent did not advertise a ready Krea2 comparison profile.' }
    }
}
function StopAgent {
    Stop-ScheduledTask -TaskName $task
    for ($i=0; $i -lt 30 -and (Get-Process -Name 'lora-training-agent' -ErrorAction SilentlyContinue); $i++) { Start-Sleep -Seconds 1 }
    if (Get-Process -Name 'lora-training-agent' -ErrorAction SilentlyContinue) { throw 'Training agent did not stop.' }
}
function WaitGateway([string]$Image) {
    for ($i=0; $i -lt 60; $i++) {
        $state = Docker @('inspect','--format','{{.Image}} {{.State.Health.Status}}',$app)
        if ($state -eq "$Image healthy") { return }
        Start-Sleep -Seconds 2
    }
    throw 'Gateway did not become healthy on the expected image.'
}
$config = Get-Content -LiteralPath $override -Raw | ConvertFrom-Json -AsHashtable
$agentCfg = Get-Content -LiteralPath $agentConfig -Raw | ConvertFrom-Json -AsHashtable
if ($config.services.app.image -ne $old -or (Docker @('inspect','--format','{{.Image}} {{.State.Health.Status}}',$app)) -ne "$old healthy") { throw 'Unexpected Gateway baseline.' }
if ((Get-ScheduledTask -TaskName $task).Actions[0].Execute -ine $agentExe) { throw 'Unexpected agent task executable.' }
if (!$GatewayOnly -and !(Test-Path -LiteralPath $candidate -PathType Leaf)) { throw 'Training agent build missing.' }
$new = Docker @('image','inspect','--format','{{.Id}}',$tag)
if ($new -notmatch '^sha256:[a-f0-9]{64}$' -or $new -eq $old) { throw 'Candidate image missing.' }
$schema = "SELECT max(version) FROM schema_migrations;"
if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$schema)).Trim() -ne '103') { throw 'Unexpected production schema.' }
AssertIdle
if ($PreflightOnly) { Write-Output "Preflight passed; schema 103, queues idle, image $new"; return }
$protectedBefore = Docker (@('inspect','--format','{{.Id}} {{.State.StartedAt}}') + $protected)
$minerBefore = @(Get-Process -Name 'SRBMiner-MULTI' -ErrorAction SilentlyContinue | ForEach-Object { "$($_.Id):$($_.StartTime.ToUniversalTime().Ticks)" })
$backup = Join-Path $root ('backups/lora-checkpoint-pilot-' + [DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss-fff'))
$null = New-Item -ItemType Directory -Path $backup
$acl = [Security.AccessControl.DirectorySecurity]::new()
$acl.SetAccessRuleProtection($true,$false)
foreach ($sid in @([Security.Principal.WindowsIdentity]::GetCurrent().User.Value,'S-1-5-18','S-1-5-32-544')) {
    $rule = [Security.AccessControl.FileSystemAccessRule]::new([Security.Principal.SecurityIdentifier]::new($sid),'FullControl','ContainerInherit,ObjectInherit','None','Allow')
    $acl.AddAccessRule($rule)
}
Set-Acl -LiteralPath $backup -AclObject $acl
$backupFiles = if ($GatewayOnly) { @($override) } else { @($override,$agentConfig,$agentExe) }
Copy-Item -LiteralPath $backupFiles -Destination $backup
foreach ($path in $backupFiles) {
    if ((Get-FileHash -LiteralPath $path).Hash -ne (Get-FileHash -LiteralPath (Join-Path $backup (Split-Path $path -Leaf))).Hash) { throw 'Backup verification failed.' }
}
$gatewayTouched = $false
$agentTouched = $false
try {
    AssertIdle
    $gatewayTouched = $true
    $null = Docker @('compose','--project-directory',$root,'stop','app')
    AssertAgentIdle
    if (!$GatewayOnly) {
        $agentTouched = $true
        StopAgent
        Copy-Item -LiteralPath $candidate -Destination $agentExe -Force
        if ((Get-FileHash -LiteralPath $candidate).Hash -ne (Get-FileHash -LiteralPath $agentExe).Hash) { throw 'Agent binary verification failed.' }
        if ($agentCfg.checkpoint_comparison_enabled -ne $true) {
            $agentCfg.checkpoint_comparison_enabled = $true
            [IO.File]::WriteAllText($agentConfig,($agentCfg | ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
        }
        Start-ScheduledTask -TaskName $task
        WaitAgent $true
        $config.services.app.environment.LORA_CHECKPOINT_COMPARISON_ADMIN_PILOT = '1'
    }
    $config.services.app.image = $new
    [IO.File]::WriteAllText($override,($config | ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
    $null = Docker @('compose','--project-directory',$root,'config','-q')
    $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','--pull','never','app')
    WaitGateway $new
    if ((Docker @('exec',$app,'printenv','LORA_CHECKPOINT_COMPARISON_ADMIN_PILOT')).Trim() -ne '1') { throw 'Gateway pilot flag missing.' }
    if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$schema)).Trim() -ne '103') { throw 'Unexpected schema change.' }
    if ((Docker (@('inspect','--format','{{.Id}} {{.State.StartedAt}}') + $protected)) -cne $protectedBefore) { throw 'An unrelated service changed.' }
    $minerAfter = @(Get-Process -Name 'SRBMiner-MULTI' -ErrorAction SilentlyContinue | ForEach-Object { "$($_.Id):$($_.StartTime.ToUniversalTime().Ticks)" })
    if (($minerBefore -join ',') -ne ($minerAfter -join ',')) { Write-Warning 'Mining process changed independently during rollout.' }
    Write-Output "Gateway healthy; Krea2 checkpoint comparison enabled for administrators. Backup: $backup"
} catch {
    $failure = $_
    if ($gatewayTouched) { $null = Docker @('compose','--project-directory',$root,'stop','app') }
    if ($agentTouched) {
        AssertAgentIdle
        StopAgent
        Copy-Item -LiteralPath (Join-Path $backup 'lora-training-agent.exe') -Destination $agentExe -Force
        Copy-Item -LiteralPath (Join-Path $backup 'config.json') -Destination $agentConfig -Force
        Start-ScheduledTask -TaskName $task
        WaitAgent $false
    }
    if ($gatewayTouched) {
        Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $override -Force
        $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','--pull','never','app')
        WaitGateway $old
    }
    throw $failure
}
