param([ValidateSet('chromium','webkit')][string]$Browser = 'chromium', [string]$ReleaseName = '20261019-assistant-negative-r4', [ValidateSet('assistant-negative','model-library')][string]$Suite = 'assistant-negative')
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
if ($ReleaseName -notmatch '^[a-z0-9-]+$') { throw 'Invalid release name.' }
$release = Join-Path $repo "artifacts/production-release-$ReleaseName"
$source = Join-Path $release 'source'
$verification = Join-Path $release 'verification'
$output = Join-Path $verification "playwright-$Browser"
$null = New-Item -ItemType Directory -Path $output -Force
$qa = Join-Path $verification 'qa'
$null = New-Item -ItemType Directory -Path (Join-Path $qa 'tests/ui') -Force
$previewSource = Join-Path $verification 'preview-source'
$null = New-Item -ItemType Directory -Path $previewSource -Force
Get-ChildItem -LiteralPath $source -Force | Copy-Item -Destination $previewSource -Recurse -Force
if ($Suite -eq 'model-library') {
    $assets = Join-Path $previewSource 'docs/frontend/prototype/assets'
    $null = New-Item -ItemType Directory -Path $assets -Force
    Copy-Item -LiteralPath (Join-Path $repo 'docs/frontend/prototype/assets/portrait.jpg') -Destination (Join-Path $assets 'portrait.jpg') -Force
}
Copy-Item -LiteralPath (Join-Path $repo 'playwright.config.cjs') -Destination (Join-Path $qa 'playwright.config.cjs') -Force
foreach ($name in @('helpers.cjs','assistant-negative.spec.cjs','qwen21.spec.cjs','assistant-original.spec.cjs','assistant-session.spec.cjs','model-library.spec.cjs')) {
    $test = Join-Path $source "tests/ui/$name"
    if (!(Test-Path -LiteralPath $test)) { $test = Join-Path $repo "tests/ui/$name" }
    Copy-Item -LiteralPath $test -Destination (Join-Path $qa "tests/ui/$name") -Force
}
$go = Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
$old = @{}
foreach ($key in @('GOOS','GOARCH','CGO_ENABLED')) { $old[$key] = [Environment]::GetEnvironmentVariable($key) }
try {
    $env:GOOS='linux'; $env:GOARCH='amd64'; $env:CGO_ENABLED='0'
    Push-Location $source
    try { & $go build -trimpath -buildvcs=false -o (Join-Path $verification 'ui-preview') ./cmd/ui-preview; if ($LASTEXITCODE -ne 0) { throw 'Preview build failed.' } } finally { Pop-Location }
} finally { foreach ($key in $old.Keys) { [Environment]::SetEnvironmentVariable($key,$old[$key]) } }
$network = "qa-assistant-negative-$Browser-$PID"
$preview = "$network-preview"
$networkCreated = $false
$previewStarted = $false
try {
    & docker.exe network create --internal --subnet 172.31.251.0/28 $network
    if ($LASTEXITCODE -ne 0) { throw 'Isolated QA network could not be created.' }
    $networkCreated = $true
    & docker.exe run -d --name $preview --network $network --network-alias preview --mount "type=bind,source=$verification,target=/preview,readonly" --mount "type=bind,source=$previewSource,target=/src,readonly" -w /src --entrypoint /preview/ui-preview "ai-gateway-ready:$ReleaseName"
    if ($LASTEXITCODE -ne 0) { throw 'Preview could not start.' }
    $previewStarted = $true
    $ready = $false
    for ($i=0; $i -lt 40; $i++) {
        & docker.exe exec $preview wget -q -O /dev/null http://127.0.0.1:18080/static/generation-assistant.js
        if ($LASTEXITCODE -eq 0) { $ready=$true; break }
        Start-Sleep -Seconds 1
    }
    if (!$ready) { throw 'Preview readiness not confirmed.' }
    [string[]]$tests = @(if ($Suite -eq 'model-library') { 'tests/ui/model-library.spec.cjs' } else { 'tests/ui/assistant-negative.spec.cjs'; 'tests/ui/qwen21.spec.cjs'; '--grep'; 'negative' })
    & docker.exe run --rm --name "$network-tests" --network "container:$preview" -e 'UI_PREVIEW_URL=http://127.0.0.1:18080' -e "PLAYWRIGHT_BROWSER=$Browser" -e 'PLAYWRIGHT_OUTPUT_DIR=/artifacts' --mount "type=bind,source=$qa,target=/workspace,readonly" --mount "type=bind,source=$output,target=/artifacts" -w /workspace ai-access-gateway-playwright-tests:1.62.1 test --config=/workspace/playwright.config.cjs @tests --project=mobile-390 --project=desktop-1440 --max-failures=1
    if ($LASTEXITCODE -ne 0) { throw 'Assistant browser checks failed.' }
} finally {
    if ($previewStarted) { & docker.exe rm -f $preview | Out-Null }
    if ($networkCreated) { & docker.exe network rm $network | Out-Null }
}
