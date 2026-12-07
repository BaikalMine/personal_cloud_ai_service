param(
    [ValidatePattern('^sha256:[a-f0-9]{64}$')][string]$ExpectedImage = 'sha256:45324df7657127e6413ffd72defd5ec20ad95f2c6b82c6ba64d7fc147c8180f0',
    [ValidatePattern('^[a-z0-9-]{5,48}$')][string]$Label = 'h3-motion-before-release'
)
$ErrorActionPreference = 'Stop'
$root = 'C:/ai-access-gateway'
$expected = $ExpectedImage
$stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
$destination = Join-Path $root "backups/$stamp-$Label"
$dump = "/tmp/h3-motion-$stamp.dump"

function Docker([string[]]$arguments) {
    $output = & docker.exe @arguments
    if ($LASTEXITCODE) { throw "Docker $($arguments[0]) failed." }
    return $output
}

$actual = (Docker @('inspect','--format','{{.Image}}','ai-access-gateway')).Trim()
if ($actual -cne $expected) { throw 'The production image changed since release preparation.' }
$parent = Split-Path $destination -Parent
if (!(Test-Path -LiteralPath $parent -PathType Container)) { throw 'Expected production backups directory is missing.' }
$null = New-Item -Path $destination -ItemType Directory -ErrorAction Stop
Set-Acl -LiteralPath $destination -AclObject (Get-Acl -LiteralPath $parent)
$names = @('docker-compose.yml','docker-compose.override.yml','.env')
foreach ($name in $names) { Copy-Item -LiteralPath (Join-Path $root $name) -Destination $destination }
$image = Join-Path $destination 'gateway-image.tar'
$null = Docker @('image','save','-o',$image,$expected)
$null = & tar.exe -tf $image
if ($LASTEXITCODE) { throw 'Gateway image archive is unreadable.' }
try {
    $null = Docker @('exec','ai-gateway-postgres','pg_dump','-U','ai_gateway','-d','ai_gateway','--format=custom','--lock-wait-timeout=5s',"--file=$dump")
    $tables = @(Docker @('exec','ai-gateway-postgres','pg_restore','--list',$dump))
    if (!($tables -match 'TABLE DATA public schema_migrations') -or !($tables -match 'TABLE DATA public generation_jobs')) { throw 'PostgreSQL archive is missing required tables.' }
    $null = Docker @('cp',"ai-gateway-postgres:$dump",(Join-Path $destination 'postgres.dump'))
} finally {
    & docker.exe exec ai-gateway-postgres rm -f -- $dump | Out-Null
}
if ((Docker @('inspect','--format','{{.Image}}','ai-access-gateway')).Trim() -cne $expected) { throw 'The production image changed during the snapshot.' }
$hashes = [ordered]@{}
foreach ($name in ($names + @('postgres.dump','gateway-image.tar'))) {
    $hashes[$name] = (Get-FileHash -LiteralPath (Join-Path $destination $name) -Algorithm SHA256).Hash.ToLowerInvariant()
}
@{image=$expected;utc=[DateTimeOffset]::UtcNow.ToString('o');sha256=$hashes} | ConvertTo-Json -Depth 4 |
    Set-Content -LiteralPath (Join-Path $destination 'snapshot.json') -Encoding UTF8
"Snapshot verified: $destination"
