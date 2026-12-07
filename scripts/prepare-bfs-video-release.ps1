param([switch]$Resume)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$baseline = Join-Path $repo 'artifacts/photo-motion-release-20261126-r1'
$release = Join-Path $repo 'artifacts/bfs-video-release-20261126-r1'
$source = Join-Path $release 'source'
$image = Join-Path $release 'image'
$checks = Join-Path $baseline 'checks'
$candidateGraphs = Join-Path $release 'candidate-graphs'
$previous = Get-Content -LiteralPath (Join-Path $baseline 'release.json') -Raw | ConvertFrom-Json
$tag = 'ai-gateway-candidate:20261126-bfs-video-r1'

function Docker([string[]]$arguments) {
    $reply = & docker.exe @arguments
    if ($LASTEXITCODE) { $reply | Write-Host; throw "Docker $($arguments[0]) failed." }
    return $reply
}

if ($previous.id -notmatch '^sha256:[a-f0-9]{64}$' -or
    (Docker @('image','inspect','--format','{{.Id}}',$previous.image)).Trim() -cne $previous.id -or
    (Docker @('inspect','--format','{{.Image}}','ai-access-gateway')).Trim() -cne $previous.id) {
    throw 'Production no longer matches the BFS release baseline.'
}
if ((Test-Path -LiteralPath $release) -and (!$Resume -or (Test-Path -LiteralPath (Join-Path $release 'release.json')))) {
    throw 'Use a fresh release directory.'
}
$null = New-Item -ItemType Directory -Path $release -Force
if (!(Test-Path -LiteralPath $source)) { Copy-Item -LiteralPath (Join-Path $baseline 'source') -Destination $source -Recurse }
$null = New-Item -ItemType Directory -Path $image,$candidateGraphs -Force
Copy-Item -LiteralPath (Join-Path $baseline 'image/Dockerfile') -Destination $image -Force

$shared = @(
    'internal/gateway/generation.go','internal/gateway/workflows.go','internal/gateway/workflow_manifest.go','internal/gateway/workflow_manifest_test.go',
    'internal/gateway/generation_companion.go','internal/gateway/minimax_h3.go','internal/gateway/minimax_photo_motion.go','internal/gateway/static/generate.js',
    'internal/gateway/templates/_generation_sections.html'
)
$added = @('internal/gateway/minimax_bfs.go','internal/gateway/minimax_bfs_test.go')
$ceiling = $env:GIT_CEILING_DIRECTORIES
try {
    $env:GIT_CEILING_DIRECTORIES = $release
    foreach ($file in $shared) {
        $old = Join-Path $source $file
        $new = Join-Path $repo $file
        Copy-Item -LiteralPath (Join-Path (Join-Path $baseline 'source') $file) -Destination $old -Force
        $diff = (& git.exe -c core.safecrlf=false diff --no-index --no-color --no-ext-diff --unified=2 -- $old $new) -join "`n"
        if ($LASTEXITCODE -ne 1) { throw "Expected a scoped diff for $file." }
        $hunks = @([regex]::Matches($diff,'(?ms)^@@ [^\n]*@@[^\n]*\n.*?(?=^@@ |\z)') | ForEach-Object {$_.Value} |
            Where-Object {$_ -match '(?m)^[+-].*(?:BFS|bfs|addMiniMaxPerformerMask)' -or
                ($file -like '*/workflow_manifest.go' -and $_ -match '^@@[^\n]+miniMaxH3WorkflowManifest' -and $_ -match '(?m)^\+\s*Version:') -or
                ($file -like '*/workflow_manifest_test.go' -and $_ -match '(?m)^\+\s*if manifest.Version != "7"')})
        if ($file -like '*/generate.js') {
            $hunks = @($hunks | Where-Object {$_ -notmatch 'const turboAvailable =|if \(turboLocked &&'})
        }
        if ($file -like '*/generation.go') {
            $hunks = @($hunks | ForEach-Object {
                $_ -replace '(?m)^\+\s*"MiniMaxTurbo(?:Frames|References)":[^\n]*\n',''
            })
        }
        if (!$hunks.Count) { throw "Missing BFS diff for $file." }
        $patch = "diff --git a/$file b/$file`n--- a/$file`n+++ b/$file`n" + (($hunks | ForEach-Object {$_.TrimEnd("`r","`n")}) -join "`n") + "`n"
        $patchPath = Join-Path $release ((Split-Path $file -Leaf) + '.patch')
        [IO.File]::WriteAllText($patchPath,$patch,[Text.UTF8Encoding]::new($false))
        & git.exe -C $source apply --recount --whitespace=nowarn $patchPath
        if ($LASTEXITCODE) { throw "Could not apply the BFS-only patch for $file." }
    }
} finally { $env:GIT_CEILING_DIRECTORIES = $ceiling }
foreach ($file in $added) {
    Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file)
}

# Keep the ordinary Turbo profile from the production baseline.
$jsPath = Join-Path $source 'internal/gateway/static/generate.js'
$js = [IO.File]::ReadAllText($jsPath)
$old = '    if (miniMaxVideoTurbo) miniMaxVideoTurbo.disabled = integratedTurbo;'
if ([regex]::Matches($js,[regex]::Escape($old)).Count -ne 1) { throw 'Ordinary Turbo control moved unexpectedly.' }
$replacement = @'
    const bfs = Boolean(miniMaxBFSMode());
    if (miniMaxVideoTurbo) miniMaxVideoTurbo.disabled = integratedTurbo || bfs;
    if (miniMaxVideoTurboControl) miniMaxVideoTurboControl.hidden = bfs;
    if (miniMaxVideoSteps) {
      miniMaxVideoSteps.disabled = bfs;
      miniMaxVideoSteps.closest("label").hidden = bfs;
    }
'@
$js = $js.Replace($old,$replacement.TrimEnd("`r","`n"))
[IO.File]::WriteAllText($jsPath,$js,[Text.UTF8Encoding]::new($false))
& node.exe --check $jsPath
if ($LASTEXITCODE) { throw 'BFS UI does not parse.' }

$compile = @'
go test ./internal/gateway -run 'TestMiniMax|TestWorkflowManifest' -count=1
CGO_ENABLED=0 go build -trimpath -buildvcs=false -o /out/gateway ./cmd/gateway
'@
Docker @('run','--rm','--pull=never','--network','none','--mount',"type=bind,src=$source,dst=/src,readonly",
    '--mount',"type=bind,src=$image,dst=/out",
    '--mount',"type=bind,src=$checks,dst=/checks,readonly",'--mount',"type=bind,src=$candidateGraphs,dst=/graphs",
    '--mount','type=volume,src=ai-gateway-go-mod,dst=/go/pkg/mod','--mount','type=volume,src=ai-gateway-ui-go-cache,dst=/root/.cache/go-build',
    '-w','/src','-e','GOTOOLCHAIN=local','-e','MINIMAX_PHOTO_MOTION_SCHEMA=/checks/object-info.json','-e','MINIMAX_PHOTO_MOTION_RECIPE=/checks/recipe.json',
    '-e','MINIMAX_PHOTO_MOTION_EXPORT=/graphs','golang:1.26.6-alpine','sh','-euc',$compile)
foreach ($name in @('single.json','parts.json')) {
    if ((Get-FileHash -LiteralPath (Join-Path $candidateGraphs $name)).Hash -cne (Get-FileHash -LiteralPath (Join-Path $checks $name)).Hash) {
        throw "Existing MiniMax video graph changed: $name."
    }
}
Docker @('build','--pull=false','--network','none','--build-arg',"BASE_IMAGE=$($previous.image)",'-t',$tag,$image)
$id = (Docker @('image','inspect','--format','{{.Id}}',$tag)).Trim()
$files = [ordered]@{}
foreach ($file in $shared + $added) { $files[$file] = (Get-FileHash -LiteralPath (Join-Path $source $file)).Hash.ToLowerInvariant() }
@{image=$tag;id=$id;previous_id=$previous.id;linux_tests=$true;bfs_video_only=$true;files=$files;
    binary_sha256=(Get-FileHash -LiteralPath (Join-Path $image 'gateway')).Hash.ToLowerInvariant()} |
    ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $release 'release.json') -Encoding utf8NoBOM
"BFS Video candidate: $id"
