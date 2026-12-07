$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root 'backups/20261104-retention-empty-dirs-r1'
$oldImage = 'ai-gateway-harness-retention:20261029-harness-retention-r1'
$image = 'ai-gateway-harness-retention:20261104-empty-dirs-r1'
function Docker([string[]]$arguments) {
    $result = & docker.exe @arguments
    if ($LASTEXITCODE -ne 0) { throw "Docker failed: $($arguments[0])" }
    return ($result -join "`n")
}
if (Test-Path -LiteralPath $backup) { throw 'Backup already exists' }
$settings = Get-Content -Raw -LiteralPath $file | ConvertFrom-Json -AsHashtable
if ($settings.services.'harness-retention'.image -ne $oldImage -or (Docker @('inspect','--format','{{.Config.Image}}','ai-gateway-harness-retention')) -ne $oldImage) { throw 'Unexpected retention baseline' }
$null = Docker @('build','--pull=false','-f',(Join-Path $repo 'scripts/harness-retention.Dockerfile'),'-t',$image,$repo)
$test = Docker @('run','--rm','--network','none','--entrypoint','/usr/bin/python3','-v',"${repo}/integrations/harness-ultra:/test:ro",'-w','/test',$image,'-m','unittest','-v','test_retention')
$protected = @('ai-access-gateway','ai-gateway-harness','ai-gateway-harness-users','ai-gateway-harness-ultra','ai-gateway-postgres')
$before = Docker (@('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}') + $protected)
$null = New-Item -ItemType Directory -Path $backup
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$settings.services.'harness-retention'.image = $image
try {
    [IO.File]::WriteAllText($file,($settings | ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
    $null = Docker @('compose','--project-directory',$root,'config','-q')
    $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness-retention')
    $deadline = [DateTime]::UtcNow.AddMinutes(3)
    do {
        Start-Sleep -Seconds 3
        $output = Docker @('logs','--tail','1','ai-gateway-harness-retention')
        try { $report = $output | ConvertFrom-Json } catch { $report = $null }
        if ([DateTime]::UtcNow -gt $deadline) { throw 'Retention scan timed out' }
    } while (!$report)
    if ($report.error -or $report.errors -gt 0) { throw 'Retention scan reported errors' }
    if ((Docker (@('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}') + $protected)) -cne $before) { throw 'Protected container changed' }
    $report | ConvertTo-Json -Compress
} catch {
    Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
    try { $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness-retention') } catch { Write-Warning 'Restore of retention container failed' }
    throw
}
