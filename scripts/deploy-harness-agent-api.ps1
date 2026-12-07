$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$name = '20261020-harness-agent-api-r1'
$release = Join-Path $repo "artifacts/production-release-$name"
$keyDirectory = Join-Path $root 'secrets'
$keyFile = Join-Path $keyDirectory 'harness-agent-api.key'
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
function Assert-NoReparse([string]$Path) {
    $entry = Get-Item -LiteralPath $Path -Force
    while ($null -ne $entry) {
        if ($entry.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'Reparse point on production secret path.' }
        if ($entry -is [IO.FileInfo]) { $entry=$entry.Directory } else { $entry=$entry.Parent }
    }
}
function Private-ACL([string]$Path, [bool]$Directory) {
    $entry = if ($Directory) { [IO.DirectoryInfo]::new($Path) } else { [IO.FileInfo]::new($Path) }
    $acl = [IO.FileSystemAclExtensions]::GetAccessControl($entry,[Security.AccessControl.AccessControlSections]::Access)
    $acl.SetAccessRuleProtection($true,$false)
    foreach ($rule in @($acl.Access)) { if ($null -ne $rule) { $null=$acl.RemoveAccessRuleSpecific($rule) } }
    $identities = @([Security.Principal.WindowsIdentity]::GetCurrent().User,[Security.Principal.SecurityIdentifier]::new('S-1-5-18'),[Security.Principal.SecurityIdentifier]::new('S-1-5-32-544'))
    foreach ($identity in $identities) {
        if ($Directory) { $rule=[Security.AccessControl.FileSystemAccessRule]::new($identity,'FullControl','ContainerInherit,ObjectInherit','None','Allow') }
        else { $rule=[Security.AccessControl.FileSystemAccessRule]::new($identity,'FullControl','Allow') }
        $null=$acl.AddAccessRule($rule)
    }
    [IO.FileSystemAclExtensions]::SetAccessControl($entry,$acl)
}
Idle
$settings = Get-Content -LiteralPath $file -Raw | ConvertFrom-Json -AsHashtable
$build = Get-Content -LiteralPath (Join-Path $release 'build.json') -Raw | ConvertFrom-Json
if ($settings.services.app.image -ne "ai-gateway-ready:$($build.baseline)") { throw 'Production baseline changed.' }
if ((Docker -Arguments @('image','inspect','--format','{{.Id}}',$build.image)).Trim() -ne $build.id) { throw 'Candidate image identity changed.' }
$otherNames = @('ai-gateway-harness','ai-gateway-harness-ultra','ai-gateway-harness-egress','ai-gateway-postgres','ai-content-moderator','interminer-fleet','interminer-fleet-postgres','comfyui-nginx')
$otherBefore = Docker -Arguments (@('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}') + $otherNames)
$nativeBefore = @(Get-Process -Name python,SRBMiner-MULTI,onezerominer -ErrorAction SilentlyContinue | ForEach-Object {[pscustomobject]@{id=$_.Id;name=$_.ProcessName;started=$_.StartTime.ToUniversalTime().ToString('o')}})
$environmentHash = (Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash
$miningHash = (Get-FileHash -LiteralPath 'C:/ProgramData/AI-Mining-Agent/config.json').Hash
$backup = Join-Path $root ("backups/$name-" + [DateTime]::UtcNow.ToString('yyyyMMddTHHmmssfff'))
if (Test-Path -LiteralPath $backup) { throw 'Deployment backup already exists.' }
$null = New-Item -ItemType Directory -Path $backup
Private-ACL $backup $true
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
Assert-NoReparse $root
if (!(Test-Path -LiteralPath $keyDirectory)) {
    $null = New-Item -ItemType Directory -Path $keyDirectory
    Private-ACL $keyDirectory $true
}
Assert-NoReparse $keyDirectory
$key = $settings.services.app.environment.HARNESS_AGENT_API_KEY
if (!$key) {
    if (Test-Path -LiteralPath $keyFile) { Assert-NoReparse $keyFile; $key=(Get-Content -LiteralPath $keyFile -Raw).Trim() }
    else { $bytes=[byte[]]::new(48); [Security.Cryptography.RandomNumberGenerator]::Fill($bytes); $key=[Convert]::ToBase64String($bytes).TrimEnd('=').Replace('+','-').Replace('/','_'); [Array]::Clear($bytes,0,$bytes.Length) }
}
if ($key.Length -lt 32 -or $key.Length -gt 256 -or $key -match '[^!-~]') { throw 'Invalid agent API credential.' }
if (Test-Path -LiteralPath $keyFile) {
    Assert-NoReparse $keyFile
    if ((Get-Content -LiteralPath $keyFile -Raw).Trim() -cne $key) { throw 'Local API credential conflicts with deployment settings.' }
} else {
    # The production root and secrets directory are private before publication.
    $stream=[IO.File]::Open($keyFile,[IO.FileMode]::CreateNew,[IO.FileAccess]::Write,[IO.FileShare]::None)
    try { Private-ACL $keyFile $false; $data=[Text.Encoding]::UTF8.GetBytes($key); $stream.Write($data,0,$data.Length); [Array]::Clear($data,0,$data.Length) } finally { $stream.Dispose() }
}
Private-ACL $keyFile $false
$settings.services.app.environment.HARNESS_AGENT_API_KEY = $key
$settings.services.app.image = $build.image
Idle
$changed = $false
try {
    $changed = $true
    [IO.File]::WriteAllText($file,($settings | ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
    $null = Docker -Arguments @('compose','--project-directory',$root,'config','-q')
    $null = Docker -Arguments @('compose','--project-directory',$root,'up','-d','--no-deps','app')
    Healthy
    $headers = @{Authorization="Bearer $key"}
    $local = Invoke-WebRequest 'http://127.0.0.1:8090/api/harness/v1/models' -Headers $headers -TimeoutSec 30 -MaximumRedirection 0
    if ($local.StatusCode -ne 200) { throw 'New agent API is unavailable.' }
    if ((Docker -Arguments (@('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}') + $otherNames)) -cne $otherBefore) { throw 'An unrelated container restarted.' }
    foreach ($old in $nativeBefore) {
        $current=Get-Process -Id $old.id -ErrorAction Stop
        if ($current.ProcessName -ne $old.name -or $current.StartTime.ToUniversalTime().ToString('o') -ne $old.started) { throw 'A native process changed.' }
    }
    if ((Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash -ne $environmentHash -or (Get-FileHash -LiteralPath 'C:/ProgramData/AI-Mining-Agent/config.json').Hash -ne $miningHash) { throw 'Unrelated environment or mining configuration changed.' }
    [pscustomobject]@{image=$build.image;id=$build.id;deployedAt=[DateTime]::UtcNow.ToString('o');api='https://ai.neurodock.ru/api/harness/v1';localCredentialFile=$keyFile;modelsHTTP=$local.StatusCode;otherContainersUnchanged=$true;nativeProcessesUnchanged=$true} |
        ConvertTo-Json | Set-Content -LiteralPath (Join-Path $release 'deployment.json') -Encoding utf8
} catch {
    if ($changed) {
        Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
        $null = Docker -Arguments @('compose','--project-directory',$root,'up','-d','--no-deps','app')
        Healthy
    }
    throw
}
'Harness agent API deployed. Credentials withheld; Harness, mining and ComfyUI were not restarted.'
