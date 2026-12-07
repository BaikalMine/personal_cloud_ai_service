param([switch]$StageOnly,[switch]$BuildOnly)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$qa = Join-Path $repo 'artifacts/qa/private-backup/h3-motion-benchmark-20261124'
$baseline = Join-Path $qa 'production-release-compat'
$release = Join-Path $qa 'production-release-video-rtx-r2'
$source = Join-Path $release 'source'
$image = Join-Path $release 'image'
$checks = Join-Path $release 'checks'
$previous = 'sha256:ca04e08cc39fd41a87d8734a23e8a5583d9981d9467eb75d47480507007265f4'
$baseTag = 'ai-gateway-candidate:20261124-h3-motion-r2'
$next = 'ai-gateway-candidate:20261125-h3-video-rtx-r2'

function Docker([string[]]$arguments) {
    & docker.exe @arguments
    if ($LASTEXITCODE) { throw "Docker $($arguments[0]) failed." }
}

function Copy-Hunks([string]$path, [int[]]$allow) {
    $oldFile = Join-Path $baseline "source/$path"
    $newFile = Join-Path $repo $path
    $opts = @()
    if ($path -eq 'internal/gateway/workflows.go') { $opts += '-w' }
    $diff = & git.exe -c core.autocrlf=false diff --no-index --no-ext-diff --no-color -U0 @opts -- $oldFile $newFile
    if ($LASTEXITCODE -ne 1) { throw "Expected scoped changes for $path." }
    $hunks = [regex]::Matches(($diff -join "`n"), '(?ms)^@@ -(\d+)(?:,(\d+))? \+[^\n]*\n(.*?)(?=^@@ |\z)')
    $selected = @($hunks | Where-Object { [int]$_.Groups[1].Value -in $allow })
    if ($selected.Count -ne $allow.Count) { throw "The reviewed source hunks changed: $path." }
    $lines = [Collections.Generic.List[string]]::new([IO.File]::ReadAllLines($oldFile))
    foreach ($hunk in ($selected | Sort-Object Index -Descending)) {
        $start = [int]$hunk.Groups[1].Value
        $size = if ($hunk.Groups[2].Success) { [int]$hunk.Groups[2].Value } else { 1 }
        $index = if ($size -eq 0) { $start } else { $start - 1 }
        $oldLines = @($hunk.Groups[3].Value.Split("`n") | Where-Object { $_.StartsWith('-') } | ForEach-Object { $_.Substring(1) })
        $newLines = [string[]]@($hunk.Groups[3].Value.Split("`n") | Where-Object { $_.StartsWith('+') } | ForEach-Object { $_.Substring(1) })
        if ($oldLines.Count -ne $size) { throw "Unexpected diff context: $path line $start." }
        for ($i = 0; $i -lt $size; $i++) {
            if ($lines[$index + $i] -cne $oldLines[$i]) { throw "Invalid baseline context: $path line $start." }
        }
        $lines.RemoveRange($index, $size)
        $lines.InsertRange($index, $newLines)
    }
    [IO.File]::WriteAllText((Join-Path $source $path), ($lines -join "`n") + "`n")
}

function Replace-Once([string]$path, [string]$before, [string]$after) {
    $file = Join-Path $source $path
    $text = [IO.File]::ReadAllText($file)
    if ([regex]::Matches($text, [regex]::Escape($before)).Count -ne 1) { throw "Staging contract changed: $path." }
    [IO.File]::WriteAllText($file, $text.Replace($before, $after))
}

if ((Get-Content -Raw -LiteralPath (Join-Path $baseline 'release.json') | ConvertFrom-Json).id -cne $previous) {
    throw 'The source snapshot does not match the pinned baseline image.'
}
$files = @(
    'aihub_duration.go','generation_batches.go','generation_comfy_failure.go','generation_jobs.go',
    'generation_test.go','generation_video_preview.go','minimax_h3.go','minimax_h3_dimensions_test.go',
    'minimax_reference_duration.go','minimax_rtx_interpolation_test.go','workflow_compatibility.go',
    'workflow_manifest.go','workflow_manifest_test.go','testdata/generation_dimensions.json',
    'testdata/object_info/minimax-rtx-interpolation.json','static/generation-batch.js',
    'static/generation-studio.js','static/generation-video.js','static/gallery-viewer.js','templates/_generation_options.html'
)
$hunks = [ordered]@{
    'aihub_manifest.go' = @(68)
    'aihub_minimax.go' = @(47,48,177,231)
    'generation.go' = @(785,807,816,2171,2180,2190,2192,2201,2204,2653,2665)
    'generation_companion.go' = @(500,504)
    'workflows.go' = @(245,293,1909,1922)
    'static/generate.js' = @(137,346,524,529,532,557,584,640,2076,2083,2105,2127,2131,2177,2883,3294,4282)
    'static/generation-output.js' = @(160)
    'templates/_generation_sections.html' = @(320,669,671,675)
}
if ($StageOnly -and $BuildOnly) { throw 'Choose staging or building.' }
if (!$BuildOnly) {
if (Test-Path -LiteralPath $release) { throw 'Release staging already exists; preserve its evidence.' }
$null = New-Item -ItemType Directory -Path $release,$image,$checks
Copy-Item -LiteralPath (Join-Path $baseline 'source') -Destination $source -Recurse
Copy-Item -LiteralPath (Join-Path $baseline 'image/Dockerfile') -Destination $image
foreach ($file in $files) {
    $rel = "internal/gateway/$file"
    Copy-Item -LiteralPath (Join-Path $repo $rel) -Destination (Join-Path $source $rel) -Force
}
foreach ($entry in $hunks.GetEnumerator()) { Copy-Hunks "internal/gateway/$($entry.Key)" $entry.Value }
Replace-Once 'internal/gateway/aihub_duration.go' 'if w, _ := input.aiHubNativeMotionSize(); w == 0 && input.miniMaxCanvasSource() == "video" {' 'if input.miniMaxCanvasSource() == "video" {'
Replace-Once 'internal/gateway/generation.go' 'if w, _ := input.aiHubNativeMotionSize(); w != 0 || !input.VideoUseSourceAspect {' 'if !input.VideoUseSourceAspect {'
Replace-Once 'internal/gateway/static/generate.js' 'const locked = isAIHubMotionSelected() && ["portrait_720", "landscape_720"].includes(form.elements.aihub_motion_canvas?.value);' 'const locked = false;'
Replace-Once 'internal/gateway/static/generate.js' 'if (isAIHubMotionSelected()) names.push("aihub_motion_canvas");' ''
New-Item -ItemType File -Path (Join-Path $release 'scope-staged.ok') | Out-Null
}

$changed = @($files + @($hunks.Keys))
if ($StageOnly) { "Release source staged: $source ($($changed.Count) reviewed paths)."; return }

if (!(Test-Path -LiteralPath (Join-Path $release 'scope-staged.ok') -PathType Leaf) -or (Test-Path -LiteralPath (Join-Path $release 'release.json'))) {
    throw 'Staging is incomplete or the release is already pinned.'
}
if ((Docker @('inspect','--format','{{.Image}}','ai-access-gateway')).Trim() -cne $previous -or
    (Docker @('image','inspect','--format','{{.Id}}',$baseTag)).Trim() -cne $previous) { throw 'Current Gateway unexpectedly changed.' }
$editPaths = @('aihub_duration.go','aihub_minimax.go','generation.go','workflows.go') | ForEach-Object { "internal/gateway/$_" }
Docker (@('run','--rm','--pull=never','--network','none','--mount',"type=bind,src=$source,dst=/src",'-w','/src','golang:1.26.6-alpine','gofmt','-w') + $editPaths)
Docker @('run','--rm','--pull=never','--network','none','--mount',"type=bind,src=$source,dst=/src,readonly",'--mount',"type=bind,src=$image,dst=/out",
    '--mount',"type=bind,src=$checks,dst=/checks",'--mount','type=volume,src=ai-gateway-go-mod,dst=/go/pkg/mod',
    '--mount','type=volume,src=ai-gateway-ui-go-cache,dst=/root/.cache/go-build','-w','/src','-e','GOTOOLCHAIN=local','-e','CGO_ENABLED=0','-e','GOMAXPROCS=4',
    'golang:1.26.6-alpine','sh','-euc','go test ./internal/promptassistant -run "AIHub|Motion|Video" -count=1; go test -c -o /checks/gateway.test ./internal/gateway; go build -trimpath -o /out/gateway ./cmd/gateway')
Docker @('build','--pull=false','--network','none','--build-arg',"BASE_IMAGE=$baseTag",'-t',$next,$image)
Docker @('run','--rm','--pull=never','--network','none','--mount',"type=bind,src=$checks,dst=/checks,readonly",
    '--mount',"type=bind,src=$source,dst=/src,readonly",'-w','/src/internal/gateway','--entrypoint','/checks/gateway.test',$next,
    '-test.run','MiniMax|AIHub|RTX|Dimension|WorkflowManifest|ReferencePreview|GenerationQuality|Contract','-test.count=1')
$hashes = [ordered]@{}
foreach ($file in $changed) {
    $hashes["internal/gateway/$file"] = (Get-FileHash -LiteralPath (Join-Path $source "internal/gateway/$file")).Hash.ToLowerInvariant()
}
$receipt = @{ image=$next; id=(Docker @('image','inspect','--format','{{.Id}}',$next)).Trim(); previous_id=$previous;
    binary_sha256=(Get-FileHash -LiteralPath (Join-Path $image 'gateway')).Hash.ToLowerInvariant(); files=$hashes; linux_tests=$true }
$receipt | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath (Join-Path $release 'release.json') -Encoding utf8NoBOM
"Built $next ($($receipt.id))."
