param(
    [Parameter(Mandatory = $true)]
    [ValidatePattern('^[A-Za-z0-9][A-Za-z0-9._+-]{0,79}$')][string]$Version,
    [Parameter(Mandatory = $true)][string]$Revision,
    [Parameter(Mandatory = $true)][string]$Destination,
    [string]$SourceDirectory = (Split-Path -Parent $PSScriptRoot),
    [string]$BuiltAt
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if ($env:OS -ne 'Windows_NT') { throw 'Managed release packaging requires Windows to verify the native agent binaries.' }
if ($Version -ceq 'dev') { throw 'A release requires a non-development version.' }
if ($Revision.StartsWith('-') -or $Revision -match '[\r\n\x00]') { throw 'Invalid revision.' }
$source = (Resolve-Path -LiteralPath $SourceDirectory).Path
$gitRoot = @(& git -C $source rev-parse --show-toplevel)
if ($LASTEXITCODE -ne 0 -or $gitRoot.Count -ne 1 -or [IO.Path]::GetFullPath($gitRoot[0]) -ne [IO.Path]::GetFullPath($source)) { throw 'SourceDirectory must be a Git repository root.' }
$commit = @(& git -C $source rev-parse --verify ($Revision + '^{commit}'))
if ($LASTEXITCODE -ne 0 -or $commit.Count -ne 1 -or $commit[0] -cnotmatch '^([a-f0-9]{40}|[a-f0-9]{64})$') { throw 'Cannot resolve the requested commit.' }
$commit = $commit[0]
$destinationPath = [IO.Path]::GetFullPath($Destination)
if (Test-Path -LiteralPath $destinationPath) { throw 'Release destination already exists; choose a new directory.' }
$temporaryRoot = [IO.Path]::GetFullPath([IO.Path]::GetTempPath())
$work = Join-Path $temporaryRoot ('gateway-release-build-' + [guid]::NewGuid().ToString('N'))
$contextDirectory = Join-Path $work 'source'
$created = $false
if ([string]::IsNullOrWhiteSpace($BuiltAt)) { $BuiltAt = (Get-Date).ToUniversalTime().ToString("yyyy-MM-dd'T'HH:mm:ss'Z'") }
if ($BuiltAt -cnotmatch '^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$') { throw 'BuiltAt must be a canonical UTC timestamp.' }
try {
    New-Item -ItemType Directory -Path $destinationPath | Out-Null
    $created = $true
    New-Item -ItemType Directory -Path $contextDirectory | Out-Null
    $archive = Join-Path $destinationPath 'source.tar'
    & git -C $source archive --format=tar --output=$archive $commit
    if ($LASTEXITCODE -ne 0) { throw 'Cannot export the requested source commit.' }
    & tar -xf $archive -C $contextDirectory
    if ($LASTEXITCODE -ne 0) { throw 'Cannot extract the source archive.' }
    foreach ($required in @('Dockerfile', 'go.mod', 'cmd/release-tool/main.go')) {
        if (-not (Test-Path -LiteralPath (Join-Path $contextDirectory $required) -PathType Leaf)) { throw "The requested commit does not support managed release: $required" }
    }
    $arguments = @('--pull=false', '--platform', 'linux/amd64', '--build-arg', "BUILD_VERSION=$Version", '--build-arg', "BUILD_REVISION=$commit",
        '--build-arg', "BUILD_BUILT_AT=$BuiltAt", '--build-arg', 'BUILD_MODIFIED=false')
    $images = @{}
    foreach ($component in @('gateway', 'inference-worker')) {
        $idFile = Join-Path $work ($component + '.image-id')
        & docker build @arguments --target $component --iidfile $idFile $contextDirectory
        if ($LASTEXITCODE -ne 0) { throw "Cannot build $component image." }
        $imageID = (Get-Content -LiteralPath $idFile -Raw).Trim()
        if ($imageID -cnotmatch '^sha256:[a-f0-9]{64}$') { throw 'Docker did not return an immutable image ID.' }
        $images[$component] = $imageID
        & docker save --output (Join-Path $destinationPath ($component + '-image.tar')) $imageID
        if ($LASTEXITCODE -ne 0) { throw "Cannot export $component image." }
    }
    & docker build @arguments --target release-artifacts --output "type=local,dest=$destinationPath" $contextDirectory
    if ($LASTEXITCODE -ne 0) { throw 'Cannot export release binaries.' }
    $tool = Join-Path $destinationPath 'linux-amd64/release-tool'
    if (-not (Test-Path -LiteralPath $tool -PathType Leaf)) { throw 'Release packager is missing.' }
    foreach ($component in @('gateway', 'inference-worker', 'release-tool')) {
        $lines = @(& docker run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges:true `
            -v "${destinationPath}:/release:ro" --entrypoint "/release/linux-amd64/$component" $images['gateway'] --version-json)
        if ($LASTEXITCODE -ne 0) { throw "Linux metadata read failed: $component" }
        [IO.File]::WriteAllText((Join-Path $destinationPath "linux-amd64/$component.build.json"), ($lines -join "`n"), [Text.UTF8Encoding]::new($false))
    }
    $probeDirectory = Join-Path $work 'probe'
    New-Item -ItemType Directory -Path $probeDirectory | Out-Null
    foreach ($component in @('gateway', 'inference-worker', 'update-agent', 'lora-training-agent', 'mining-agent', 'system-monitor', 'release-tool')) {
        $executable = Join-Path $destinationPath "windows-amd64/$component.exe"
        $reportPath = $executable + '.build.json'
        $errorPath = Join-Path $probeDirectory ($component + '.stderr')
        $process = Start-Process -FilePath $executable -ArgumentList '--version-json' -WorkingDirectory $probeDirectory -WindowStyle Hidden -PassThru -RedirectStandardOutput $reportPath -RedirectStandardError $errorPath
        if (-not $process.WaitForExit(10000)) {
            Stop-Process -Id $process.Id -Force
            throw "Windows metadata command did not exit: $component"
        }
        $process.WaitForExit()
        if ($process.ExitCode -ne 0 -or (Get-Item -LiteralPath $errorPath).Length -ne 0) { throw "Windows metadata read failed: $component" }
    }
    & docker run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges:true `
        --user 0:0 -v "${destinationPath}:/release" --entrypoint /release/linux-amd64/release-tool $images['gateway'] `
        --mode pack --directory /release --gateway-image $images['gateway'] --inference-image $images['inference-worker'] | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Release packaging failed. No deployment is authorized.' }
    & docker run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges:true `
        --user 0:0 -v "${destinationPath}:/release:ro" --entrypoint /release/linux-amd64/release-tool $images['gateway'] `
        --mode verify --directory /release | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Release verification failed. No deployment is authorized.' }
    Write-Output "Release package verified: $destinationPath"
    Write-Output "Commit: $commit"
    Write-Output 'No services were installed, restarted or rolled back.'
} catch {
    if ($created) { Write-Warning "Incomplete build retained at $destinationPath. It must not be installed." }
    throw
} finally {
    if (Test-Path -LiteralPath $work) {
        $resolved = [IO.Path]::GetFullPath($work)
        if (-not $resolved.StartsWith($temporaryRoot, [StringComparison]::OrdinalIgnoreCase) -or
            [IO.Path]::GetFileName($resolved) -notlike 'gateway-release-build-*') { throw 'Unsafe source cleanup path.' }
        Remove-Item -LiteralPath $resolved -Recurse -Force
    }
}
