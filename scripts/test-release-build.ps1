param(
    [Parameter(Mandatory = $true)][string]$Destination
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$project = Split-Path -Parent $PSScriptRoot
$temporaryRoot = [IO.Path]::GetFullPath([IO.Path]::GetTempPath())
$fixture = Join-Path $temporaryRoot ('gateway-release-fixture-' + [guid]::NewGuid().ToString('N'))
if (Test-Path -LiteralPath $Destination) { throw 'Test destination already exists.' }
New-Item -ItemType Directory -Path $fixture | Out-Null
function Assert-Command([string]$Message) { if ($LASTEXITCODE -ne 0) { throw $Message } }
try {
    foreach ($name in @('cmd', 'internal', 'integrations', 'Dockerfile', '.dockerignore', 'go.mod', 'go.sum')) {
        Copy-Item -LiteralPath (Join-Path $project $name) -Destination $fixture -Recurse
    }
    [IO.File]::WriteAllText((Join-Path $fixture 'test-source.txt'), 'committed-source')
    & git -C $fixture init --quiet
    Assert-Command 'Cannot initialize the synthetic repository.'
    & git -C $fixture -c core.autocrlf=false add --all
    Assert-Command 'Cannot stage the synthetic source fixture.'
    & git -C $fixture -c user.name=ReleaseFixture -c user.email=fixture@example.invalid -c core.autocrlf=false commit --quiet -m 'Synthetic release fixture, not production'
    Assert-Command 'Cannot create the synthetic test commit.'
    $commit = (& git -C $fixture rev-parse HEAD).Trim()
    Assert-Command 'Cannot identify the test commit.'
    [IO.File]::WriteAllText((Join-Path $fixture 'test-source.txt'), 'dirty-worktree-must-not-be-packed')
    [IO.File]::WriteAllText((Join-Path $fixture 'UNTRACKED-SECRET.txt'), 'synthetic-never-publish')
    & (Join-Path $PSScriptRoot 'build-release.ps1') -Version fixture-release-2026.09.10 -Revision $commit -Destination $Destination -SourceDirectory $fixture -BuiltAt '2026-09-10T00:00:00Z'
    $manifest = Get-Content -LiteralPath (Join-Path $Destination 'manifest.json') -Raw | ConvertFrom-Json
    if ($manifest.build.revision -cne $commit -or $manifest.build.modified -cne 'false' -or @($manifest.artifacts).Count -ne 10) { throw 'Release identity or artifact count is incorrect.' }
    $names = @(& tar -tf (Join-Path $Destination 'source.tar'))
    Assert-Command 'Cannot inspect the exported source.'
    if ($names -contains 'UNTRACKED-SECRET.txt' -or @($names | Where-Object { $_ -like '*.image-id' }).Count -ne 0) { throw 'Uncommitted data entered the release archive.' }
    $content = @(& tar -xOf (Join-Path $Destination 'source.tar') test-source.txt)
    Assert-Command 'Cannot verify the committed source.'
    if (($content -join '') -cne 'committed-source') { throw 'Release was built from the dirty working copy.' }
    $before = (Get-FileHash -LiteralPath (Join-Path $Destination 'manifest.json') -Algorithm SHA256).Hash
    $rejected = $false
    try {
        & (Join-Path $PSScriptRoot 'build-release.ps1') -Version fixture-release-2026.09.10 -Revision $commit -Destination $Destination -SourceDirectory $fixture
    } catch { $rejected = $true }
    if (-not $rejected -or (Get-FileHash -LiteralPath (Join-Path $Destination 'manifest.json') -Algorithm SHA256).Hash -cne $before) { throw 'Existing release package was overwritten.' }
    Write-Output 'Synthetic release build, exact-commit isolation and overwrite refusal passed.'
} finally {
    $resolved = [IO.Path]::GetFullPath($fixture)
    if (-not $resolved.StartsWith($temporaryRoot, [StringComparison]::OrdinalIgnoreCase) -or
        [IO.Path]::GetFileName($resolved) -notlike 'gateway-release-fixture-*') { throw 'Unsafe fixture cleanup path.' }
    Remove-Item -LiteralPath $resolved -Recurse -Force
}
