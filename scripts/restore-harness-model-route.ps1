$ErrorActionPreference = 'Stop'
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$destination = 'http://host.docker.internal:8197'
$old = 'http://192.168.1.86:8197'
$format = [Text.UTF8Encoding]::new($false)

function Docker([string[]]$arguments) {
    $out = & docker.exe @arguments
    if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($arguments[0])" }
    return ($out -join "`n")
}
function Config {
    (Docker @('compose','--project-directory',$root,'config','--format','json')) | ConvertFrom-Json -Depth 100
}
function AssertIdle {
    $sql = "SELECT (SELECT count(*) FROM gpu_executor_permits WHERE state IN ('reserved','running')) + (SELECT count(*) FROM gpu_work WHERE state IN ('held','uncertain'));"
    if ((Docker @('exec','ai-gateway-postgres','sh','-c',('psql -X -U "$POSTGRES_USER" -d "$POSTGRES_DB" -At -c "' + $sql + '"'))).Trim() -ne '0') {
        throw 'Active GPU operations prevent restarting Gateway.'
    }
}
function ProbeRoute([string]$hostUrl) {
    $probe = 'wget -q -T 6 -O /dev/null --header="Authorization: Bearer $HARNESS_CLIENT_KEY" ' + $hostUrl + '/v1/models'
    $null = Docker @('exec','ai-access-gateway','sh','-c',$probe)
}
function Apply {
    $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','--no-build','--pull','never','app')
}
function Healthy {
    $deadline = (Get-Date).AddSeconds(75)
    do {
        if ((Docker @('inspect','ai-access-gateway','--format','{{.State.Health.Status}}')).Trim() -eq 'healthy') { return }
        Start-Sleep -Seconds 2
    } while ((Get-Date) -lt $deadline)
    throw 'Gateway health did not recover.'
}

$before = Config
$running = (Docker @('inspect','ai-access-gateway','--format','{{.Image}}')).Trim()
if ((Docker @('image','inspect',$before.services.app.image,'--format','{{.Id}}')).Trim() -ne $running) {
    throw 'Resolved Compose image differs from running Gateway.'
}
if ($before.services.app.environment.HARNESS_MODEL_UPSTREAM -ne $old) { throw 'Unexpected current upstream.' }
ProbeRoute $destination
AssertIdle
$source = [IO.File]::ReadAllText($file)
$matcher = [regex]'("HARNESS_MODEL_UPSTREAM"\s*:\s*)"\$\{HARNESS_NATIVE_API_URL:\?required\}"'
if ($matcher.Matches($source).Count -ne 1) { throw 'Expected one explicit Compose interpolation in the override.' }
$updated = $matcher.Replace($source,('${1}"' + $destination + '"'))
$override = $updated | ConvertFrom-Json -Depth 100
if ($override.services.app.environment.HARNESS_MODEL_UPSTREAM -ne $destination) { throw 'Override validation failed.' }
$backup = Join-Path $root ('backups/harness-route-' + [DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss'))
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
$saved = Join-Path $backup 'docker-compose.override.yml'
Copy-Item -LiteralPath $file -Destination $saved
$applied = $false
try {
    [IO.File]::WriteAllText($file,$updated,$format)
    if ((Config).services.app.environment.HARNESS_MODEL_UPSTREAM -ne $destination) { throw 'Final Compose configuration did not resolve to the verified route.' }
    AssertIdle
    $applied = $true
    Apply
    Healthy
    if ((Docker @('inspect','ai-access-gateway','--format','{{.Image}}')).Trim() -ne $running) { throw 'Gateway image changed.' }
    $null = Docker @('exec','ai-access-gateway','sh','-c','test "$HARNESS_MODEL_UPSTREAM" = "http://host.docker.internal:8197"')
    ProbeRoute $destination
    "Harness upstream restored; Gateway image unchanged. Backup: $saved"
} catch {
    Copy-Item -LiteralPath $saved -Destination $file -Force
    if ($applied) { Apply; Healthy }
    throw
}
