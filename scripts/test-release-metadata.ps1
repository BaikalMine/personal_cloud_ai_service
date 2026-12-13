param(
    [Parameter(Mandatory = $true)][string]$ArtifactDirectory,
    [Parameter(Mandatory = $true)][string]$ExpectedVersion,
    [Parameter(Mandatory = $true)][string]$ExpectedRevision,
    [Parameter(Mandatory = $true)][string]$ExpectedBuiltAt,
    [ValidateSet('true', 'false', 'unknown')][string]$ExpectedModified = 'true'
)

$ErrorActionPreference = 'Stop'
$directory = (Resolve-Path -LiteralPath $ArtifactDirectory).Path
$components = @('gateway', 'inference-worker', 'update-agent', 'lora-training-agent', 'mining-agent', 'system-monitor')
$temporaryRoot = [IO.Path]::GetFullPath([IO.Path]::GetTempPath())
$work = Join-Path $temporaryRoot ('gateway-metadata-test-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $work | Out-Null
try {
    foreach ($component in $components) {
        $executable = Join-Path $directory ($component + '.exe')
        if (-not (Test-Path -LiteralPath $executable -PathType Leaf)) { throw "Missing fixture artifact: $component" }
        $output = Join-Path $work ($component + '.json')
        $errorOutput = Join-Path $work ($component + '.stderr')
        $process = Start-Process -FilePath $executable -ArgumentList '--version-json' -WorkingDirectory $work -PassThru -WindowStyle Hidden -RedirectStandardOutput $output -RedirectStandardError $errorOutput
        if (-not $process.WaitForExit(10000)) {
            Stop-Process -Id $process.Id -Force
            throw "Metadata command did not exit: $component"
        }
        $process.WaitForExit()
        if ($process.ExitCode -ne 0) { throw "Metadata command failed: $component" }
        $report = Get-Content -LiteralPath $output -Raw | ConvertFrom-Json
        $builtAt = $report.build.built_at
        if ($builtAt -is [datetime]) { $builtAt = $builtAt.ToUniversalTime().ToString("yyyy-MM-dd'T'HH:mm:ss'Z'") }
        if ($report.schema_version -ne 1 -or $report.component -cne $component) { throw "Wrong report identity: $component" }
        if ($report.build.version -cne $ExpectedVersion -or $report.build.revision -cne $ExpectedRevision -or
            $builtAt -cne $ExpectedBuiltAt -or $report.build.modified -cne $ExpectedModified -or
            $report.build.platform -cne 'windows/amd64' -or $report.build.go_version -notmatch '^go[0-9]') { throw "Wrong embedded build: $component" }
        if (@($report.contracts).Count -lt 1 -or @($report.contracts | Group-Object name | Where-Object Count -gt 1).Count -gt 0) { throw "Invalid contracts: $component" }
        if ((Get-Item -LiteralPath $errorOutput).Length -ne 0) { throw "Unexpected startup output: $component" }
        Write-Output "$component metadata OK"
    }
    $unexpected = @(Get-ChildItem -LiteralPath $work -Force | Where-Object { $_.Extension -notin @('.json', '.stderr') })
    if ($unexpected.Count -ne 0) { throw 'Metadata command created startup state' }
} finally {
    $resolved = [IO.Path]::GetFullPath($work)
    if (-not $resolved.StartsWith($temporaryRoot, [StringComparison]::OrdinalIgnoreCase) -or
        [IO.Path]::GetFileName($resolved) -notlike 'gateway-metadata-test-*') { throw 'Unsafe test cleanup path' }
    Remove-Item -LiteralPath $resolved -Recurse -Force
}
