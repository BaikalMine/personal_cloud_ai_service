param([switch]$Resume)

$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$qa = Join-Path $repo 'artifacts/qa/private-backup/h3-motion-benchmark-20261124'
$base = Join-Path $qa 'production-release-video-rtx-r2'
$release = Join-Path $qa 'production-release-stage-progress-r1'
$source = Join-Path $release 'source'
$image = Join-Path $release 'image'
$check = Join-Path $release 'checks'
$previous = 'sha256:d849146f046683593c9ba6f20cb1d679703f1233e998c0ac2f9afb0e3e6f046a'
$baseTag = 'ai-gateway-candidate:20261125-h3-video-rtx-r2'
$next = 'ai-gateway-candidate:20261125-stage-progress-r1'

function Docker([string[]]$argsToRun) {
    & docker.exe @argsToRun
    if ($LASTEXITCODE) { throw "Docker $($argsToRun[0]) failed." }
}

function Stage-ReviewedHunks([string]$name, [int[]]$include) {
    $old = Join-Path $base "source/$name"
    $current = Join-Path $repo $name
    $diff = & git.exe -c core.autocrlf=false diff --no-index --no-color --no-ext-diff -w -U0 -- $old $current
    if ($LASTEXITCODE -ne 1) { throw "Expected reviewed diff: $name." }
    $hunks = [regex]::Matches(($diff -join "`n"), '(?ms)^@@ -(\d+)(?:,(\d+))? \+[^\n]*\n(.*?)(?=^@@ |\z)')
    $selected = @($hunks | Where-Object { [int]$_.Groups[1].Value -in $include } | Sort-Object Index -Descending)
    if ($selected.Count -ne $include.Count) { throw "Reviewed hunks changed: $name." }
    $lines = [Collections.Generic.List[string]]::new([IO.File]::ReadAllLines($old))
    foreach ($hunk in $selected) {
        $start = [int]$hunk.Groups[1].Value
        $size = if ($hunk.Groups[2].Success) { [int]$hunk.Groups[2].Value } else { 1 }
        $pos = if ($size) { $start - 1 } else { $start }
        $removed = @($hunk.Groups[3].Value.Split("`n") | Where-Object { $_.StartsWith('-') } | ForEach-Object { $_.Substring(1) })
        $added = [string[]]@($hunk.Groups[3].Value.Split("`n") | Where-Object { $_.StartsWith('+') } | ForEach-Object { $_.Substring(1) })
        if ($removed.Count -ne $size) { throw "Invalid diff: $name line $start." }
        for ($i = 0; $i -lt $size; $i++) {
            if ($lines[$pos + $i] -cne $removed[$i]) { throw "Invalid baseline: $name line $start." }
        }
        $lines.RemoveRange($pos, $size)
        $lines.InsertRange($pos, $added)
    }
    [IO.File]::WriteAllText((Join-Path $source $name), ($lines -join "`n") + "`n")
}

if ((Get-Content -LiteralPath (Join-Path $base 'release.json') -Raw | ConvertFrom-Json).id -cne $previous -or
    (Docker @('image','inspect','--format','{{.Id}}',$baseTag)).Trim() -cne $previous -or
    (Docker @('inspect','--format','{{.Image}}','ai-access-gateway')).Trim() -cne $previous) {
    throw 'The pinned running baseline does not match.'
}
if ($Resume) {
    if (!(Test-Path -LiteralPath $source -PathType Container) -or
        (Test-Path -LiteralPath (Join-Path $release 'release.json'))) {
        throw 'Expected an incomplete staging directory.'
    }
} else {
    if (Test-Path -LiteralPath $release) { throw 'Release staging already exists.' }
    New-Item -ItemType Directory -Path $release,$image,$check | Out-Null
    Copy-Item -LiteralPath (Join-Path $base 'source') -Destination $source -Recurse
    Copy-Item -LiteralPath (Join-Path $base 'image/Dockerfile') -Destination $image
}
$reviewed = [ordered]@{
    'internal/config/config.go' = @(145,455,533)
    'internal/gateway/generation.go' = @(85,1183)
    'internal/gateway/generation_jobs.go' = @(98)
    'internal/gateway/release_validation.go' = @(36)
    'internal/gateway/static/generate.js' = @(931,937,1080,1084,4206)
    'internal/gateway/static/style.css' = @(1101)
    'internal/gateway/templates/_generation_sections.html' = @(549)
}
foreach ($entry in $reviewed.GetEnumerator()) { Stage-ReviewedHunks $entry.Key $entry.Value }
foreach ($file in @('generation_stage_progress.go','generation_stage_progress_test.go')) {
    $name = "internal/gateway/$file"
    Copy-Item -LiteralPath (Join-Path $repo $name) -Destination (Join-Path $source $name)
}
$plugin = Join-Path $release 'native'
New-Item -ItemType Directory -Path $plugin -Force | Out-Null
$nativeHashes = @{}
foreach ($file in @('__init__.py','generation_progress.py','test_generation_progress.py')) {
    Copy-Item -LiteralPath (Join-Path $repo "integrations/comfyui_generation_progress/$file") -Destination $plugin
    if ($file -ne 'test_generation_progress.py') { $nativeHashes[$file] = (Get-FileHash -LiteralPath (Join-Path $plugin $file)).Hash }
}
Push-Location $plugin
try {
    & 'C:/Work/Python312/python.exe' -B -m unittest -q test_generation_progress
    if ($LASTEXITCODE) { throw 'Native telemetry tests failed.' }
} finally { Pop-Location }
Docker @('run','--rm','--pull=never','--network','none','--mount',"type=bind,src=$source,dst=/src",
    '--mount',"type=bind,src=$image,dst=/out",'--mount',"type=bind,src=$check,dst=/checks",'--mount','type=volume,src=ai-gateway-go-mod,dst=/go/pkg/mod',
    '--mount','type=volume,src=ai-gateway-ui-go-cache,dst=/root/.cache/go-build','-w','/src','-e','GOTOOLCHAIN=local','-e','CGO_ENABLED=0','-e','GOMAXPROCS=4',
    'golang:1.26.6-alpine','sh','-euc','gofmt -w internal/config/config.go internal/gateway/generation.go; go test -count=1 ./internal/config; go test -c -o /checks/gateway.test ./internal/gateway; go build -trimpath -o /out/gateway ./cmd/gateway')
Docker @('run','--rm','--pull=never','--network','none','--entrypoint','/bin/sh',
    '--mount',"type=bind,src=$source,dst=/src,readonly",'--mount',"type=bind,src=$check,dst=/checks,readonly",
    '-w','/src/internal/gateway','-e','GOMAXPROCS=4',$baseTag,'-euc',
    'command -v ffmpeg >/dev/null; command -v ffprobe >/dev/null; /checks/gateway.test -test.count=1')
Docker @('build','--pull=false','--network','none','--build-arg',"BASE_IMAGE=$baseTag",'-t',$next,$image)
$receipt = @{image=$next; id=(Docker @('image','inspect','--format','{{.Id}}',$next)).Trim(); previous_id=$previous;
    binary_sha256=(Get-FileHash -LiteralPath (Join-Path $image 'gateway')).Hash; native_sha256=$nativeHashes; linux_tests=$true}
$receipt | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath (Join-Path $release 'release.json') -Encoding utf8NoBOM
"Stage progress candidate built: $($receipt.id)."
