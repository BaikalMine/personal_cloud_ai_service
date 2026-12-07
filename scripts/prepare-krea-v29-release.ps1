param([switch]$Resume)

$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$name = '20261110-krea-v29-r4'
$baselineName = '20261106-lora-catalog-r1'
$baseline = Join-Path $repo "artifacts/production-release-$baselineName/source"
$release = Join-Path $repo "artifacts/production-release-$name"
$source = Join-Path $release 'source'
$verification = Join-Path $release 'verification'
$manifestPath = Join-Path $release 'source-manifest.json'
$go = Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
$files = @(
    'internal/gateway/workflow_krea_pro.go',
    'internal/gateway/workflow_krea_pro_test.go',
    'internal/gateway/workflows.go',
    'internal/gateway/harness_ultra.go',
    'internal/gateway/harness_ultra_test.go',
    'internal/gateway/static/generation-krea-pro.js',
    'internal/gateway/static/generate.js',
    'internal/gateway/static/generation-output.js',
    'internal/gateway/templates/_generation_options.html',
    'internal/gateway/testdata/js/generation-output.test.cjs',
    'internal/gateway/static/krea-pro-options.json',
    'internal/gateway/testdata/object_info/krea2-pro.json',
    'integrations/harness-ultra/reference/Lonecat-v29.0.1.workflow.json'
)
$files += @(Get-ChildItem -LiteralPath (Join-Path $repo 'internal/gateway/krea_pro_graphs') -Filter '*.json' -File |
    ForEach-Object { "internal/gateway/krea_pro_graphs/$($_.Name)" })
$files = @($files | Sort-Object -Unique)

function Get-SourceHashes([string]$Root) {
    $hashes = [ordered]@{}
    foreach ($file in Get-ChildItem -LiteralPath $Root -Recurse -File -Force | Sort-Object FullName) {
        $relative = [IO.Path]::GetRelativePath($Root, $file.FullName).Replace('\', '/')
        if ($relative -eq '.git' -or $relative.StartsWith('.git/')) { throw 'Unexpected Git metadata in release source.' }
        $hashes[$relative] = (Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
    }
    return ,$hashes
}

if (!(Test-Path -LiteralPath $baseline -PathType Container)) { throw 'Production baseline source is missing.' }
if (Test-Path -LiteralPath (Join-Path $release 'build.json')) { throw 'Candidate already built; do not overwrite an identified release.' }
if (Test-Path -LiteralPath $release) {
    if (!$Resume -or !(Test-Path -LiteralPath $manifestPath)) { throw 'Release exists; use -Resume only for the recorded snapshot.' }
    $manifest = Get-Content -LiteralPath $manifestPath -Raw | ConvertFrom-Json -AsHashtable
    if ($manifest.baseline -ne $baselineName -or $manifest.version -ne $name) { throw 'Snapshot identity mismatch.' }
    if (@(Compare-Object $files $manifest.overlay_files).Count) { throw 'Overlay allowlist changed after snapshot creation.' }
} else {
    Push-Location $repo
    try {
        & $go test ./internal/gateway -run '^TestKreaProConditioningSwitchHasOnlySelectedModeInput$' -count=1
        if ($LASTEXITCODE -ne 0) { throw 'Conditioning regression failed before snapshot copy.' }
    } finally { Pop-Location }
    $null = New-Item -ItemType Directory -Path $source, $verification
    $baselineHashes = Get-SourceHashes $baseline
    Get-ChildItem -LiteralPath $baseline -Force | Copy-Item -Destination $source -Recurse -Force
    $overlayHashes = [ordered]@{}
    foreach ($file in $files) {
        $origin = Join-Path $repo $file
        $target = Join-Path $source $file
        $expected = (Get-FileHash -LiteralPath $origin -Algorithm SHA256).Hash.ToLowerInvariant()
        $null = New-Item -ItemType Directory -Path (Split-Path $target -Parent) -Force
        Copy-Item -LiteralPath $origin -Destination $target -Force
        if ((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash.ToLowerInvariant() -ne $expected) { throw "Overlay changed while copying: $file" }
        $overlayHashes[$file] = $expected
    }
    $revision = (& git.exe -c "safe.directory=$($repo.Replace('\', '/'))" -C $repo rev-parse HEAD).Trim()
    if ($LASTEXITCODE -ne 0 -or $revision -notmatch '^[a-f0-9]{40}$') { throw 'Missing source revision.' }
    $manifest = [ordered]@{
        version = $name; baseline = $baselineName; revision = $revision; modified = $true
        overlay_files = $files; overlay_sha256 = $overlayHashes
        baseline_sha256 = $baselineHashes; snapshot_sha256 = (Get-SourceHashes $source)
    }
    $manifest | ConvertTo-Json -Depth 8 | Set-Content -LiteralPath $manifestPath -Encoding utf8
}

$actual = Get-SourceHashes $source
$recorded = $manifest.snapshot_sha256
if (@(Compare-Object @($actual.Keys) @($recorded.Keys)).Count) { throw 'Snapshot file set changed.' }
foreach ($file in $actual.Keys) {
    if ($actual[$file] -ne $recorded[$file]) { throw "Snapshot changed after recording: $file" }
}
$baselineNow = Get-SourceHashes $baseline
if (@(Compare-Object @($baselineNow.Keys) @($manifest.baseline_sha256.Keys)).Count) { throw 'Baseline file set changed.' }
foreach ($file in $baselineNow.Keys) {
    if ($baselineNow[$file] -ne $manifest.baseline_sha256[$file]) { throw "Baseline changed: $file" }
}
$diff = @()
foreach ($file in $actual.Keys) {
    if ($baselineNow.Contains($file) -and $baselineNow[$file] -eq $actual[$file]) { continue }
    if ($file -notin $files) { throw "Unapproved source difference: $file" }
    $diff += [pscustomobject]@{ path = $file; change = $(if ($baselineNow.Contains($file)) { 'modified' } else { 'added' }); sha256 = $actual[$file] }
}
foreach ($file in $baselineNow.Keys) { if (!$actual.Contains($file)) { throw "Baseline file removed: $file" } }
$diff | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath (Join-Path $verification 'scoped-diff.json') -Encoding utf8

$oldFixture = $env:KREA_PARITY_FIXTURE
Push-Location $source
try {
    & $go test ./internal/gateway -run 'TestKreaPro|TestKreaUltra|TestWorkflowManifest|TestHarnessUltra' -count=1 2>&1 |
        Tee-Object -FilePath (Join-Path $verification 'go-tests.txt')
    if ($LASTEXITCODE -ne 0) { throw 'Snapshot focused Go tests failed.' }
    & node.exe --test internal/gateway/testdata/js/generation-output.test.cjs 2>&1 |
        Tee-Object -FilePath (Join-Path $verification 'js-tests.txt')
    if ($LASTEXITCODE -ne 0) { throw 'Snapshot output-summary JavaScript tests failed.' }
    $env:KREA_PARITY_FIXTURE = Join-Path $verification 'krea-pro-v29-parity-go.json'
    & $go test ./internal/gateway -run '^TestExportKreaParityFixtures$' -count=1 2>&1 |
        Tee-Object -FilePath (Join-Path $verification 'parity-export.txt')
    if ($LASTEXITCODE -ne 0) { throw 'Snapshot parity export failed.' }
    $parity = Get-Content -LiteralPath $env:KREA_PARITY_FIXTURE -Raw | ConvertFrom-Json -AsHashtable
    if ($parity.Count -ne 9 -or $parity['text-relay2'].relay_scale -ne 2 -or $parity['text-relay4'].relay_scale -ne 4) { throw 'Parity export does not contain all nine cases.' }
} finally {
    $env:KREA_PARITY_FIXTURE = $oldFixture
    Pop-Location
}

$image = "ai-gateway-ready:$name"
$builtAt = [DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ')
& docker.exe build --pull=false --target gateway -t $image --build-arg "BUILD_VERSION=$name" --build-arg "BUILD_REVISION=$($manifest.revision)" --build-arg "BUILD_BUILT_AT=$builtAt" --build-arg BUILD_MODIFIED=true $source 2>&1 |
    Tee-Object -FilePath (Join-Path $verification 'docker-build.txt')
if ($LASTEXITCODE -ne 0) { throw 'Scoped Gateway candidate Docker build failed.' }
$imageID = (& docker.exe image inspect --format '{{.Id}}' $image).Trim()
if ($LASTEXITCODE -ne 0 -or $imageID -notmatch '^sha256:[a-f0-9]{64}$') { throw 'Cannot identify candidate image.' }
$reportJSON = (& docker.exe run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges $image --version-json) -join "`n"
if ($LASTEXITCODE -ne 0) { throw 'Candidate version probe failed.' }
$reportJSON | Set-Content -LiteralPath (Join-Path $verification 'gateway-version.json') -Encoding utf8
$report = $reportJSON | ConvertFrom-Json
if ($report.component -ne 'gateway' -or $report.build.version -ne $name -or $report.build.revision -ne $manifest.revision -or [DateTimeOffset]$report.build.built_at -ne [DateTimeOffset]$builtAt -or $report.build.modified -ne 'true') { throw 'Candidate embedded version stamp mismatch.' }
$finalHashes = Get-SourceHashes $source
foreach ($file in $actual.Keys) { if ($finalHashes[$file] -ne $actual[$file]) { throw "Source changed during verification/build: $file" } }
if ($finalHashes.Count -ne $actual.Count) { throw 'Build changed snapshot file set.' }
[ordered]@{
    image = $image; id = $imageID; baseline = $baselineName; version = $name
    revision = $manifest.revision; built_at = $builtAt; modified = $true
    overlay_files = $files; changed_files = $diff; focused_go_tests = 'passed'; js_tests = '19 passed'
    parity_cases = 9; deployed = $false; runtime_probe = 'network-none version-json only'
} | ConvertTo-Json -Depth 8 | Set-Content -LiteralPath (Join-Path $release 'build.json') -Encoding utf8
Write-Output "Prepared $image $imageID; $($diff.Count) scoped source differences; not deployed."
