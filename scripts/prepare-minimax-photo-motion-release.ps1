param([switch]$Rebuild)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$baseline = Join-Path $repo 'artifacts/qa/private-backup/h3-motion-benchmark-20261124/assistant-video-tail-qa-r1'
$release = Join-Path $repo 'artifacts/photo-motion-release-20261126-r1'
$source = Join-Path $release 'source'
$image = Join-Path $release 'image'
$checks = Join-Path $release 'checks'
$previous = Get-Content -LiteralPath (Join-Path $baseline 'release.json') -Raw | ConvertFrom-Json
$next = 'ai-gateway-candidate:20261126-photo-motion-r1'

function Docker([string[]]$arguments) {
    $result = & docker.exe @arguments
    if ($LASTEXITCODE) { $result | Write-Host; throw "Docker $($arguments[0]) failed." }
    return $result
}
if ($previous.id -notmatch '^sha256:[a-f0-9]{64}$' -or
    (Docker @('image','inspect','--format','{{.Id}}',$previous.image)).Trim() -cne $previous.id -or
    (Docker @('inspect','--format','{{.Image}}','ai-access-gateway')).Trim() -cne $previous.id) {
    throw 'Production has changed since the release baseline.'
}
if (Test-Path -LiteralPath $source) {
    if (!$Rebuild) { throw 'Candidate source directory already exists; use -Rebuild to refresh the scoped overlay.' }
} else {
    Copy-Item -LiteralPath (Join-Path $baseline 'source') -Destination $source -Recurse
}
$null = New-Item -ItemType Directory -Path $image -Force
$candidateGraphs = Join-Path $release 'candidate-graphs'
$null = New-Item -ItemType Directory -Path $candidateGraphs -Force
Copy-Item -LiteralPath (Join-Path $baseline 'image/Dockerfile') -Destination $image -Force

# Overlay only the photo-motion hunks of files that also have unreleased edits.
$shared = @(
    'internal/gateway/generation.go','internal/gateway/generation_companion.go','internal/gateway/minimax_h3.go',
    'internal/gateway/workflow_manifest.go','internal/gateway/workflow_manifest_test.go','internal/gateway/workflows.go',
    'internal/gateway/static/generate.js','internal/gateway/templates/_generation_sections.html'
)
$oldCeiling = $env:GIT_CEILING_DIRECTORIES
try {
    $env:GIT_CEILING_DIRECTORIES = $release
    foreach ($file in $shared) {
        $old = Join-Path $source $file
        $new = Join-Path $repo $file
        Copy-Item -LiteralPath (Join-Path (Join-Path $baseline 'source') $file) -Destination $old -Force
        $diff = (& git.exe -c core.safecrlf=false diff --no-index --no-color --no-ext-diff --unified=2 -- $old $new) -join "`n"
        if ($LASTEXITCODE -ne 1) { throw "Could not compare $file to the production baseline." }
        $hunks = @([regex]::Matches($diff,'(?ms)^@@ [^\n]*@@[^\n]*\n.*?(?=^@@ |\z)') | ForEach-Object {$_.Value} |
            Where-Object {$_ -match '(?m)^[+-].*(?:[Pp]hotoMotion|photo_motion|[Mm]inimax-photo-motion)'})
        if (!$hunks.Count) { throw "No scoped patch for $file." }
        $patch = "diff --git a/$file b/$file`n--- a/$file`n+++ b/$file`n" + (($hunks | ForEach-Object {$_.TrimEnd("`r","`n")}) -join "`n") + "`n"
        $patch | & git.exe -C $source apply --whitespace=nowarn
        if ($LASTEXITCODE) { throw "Could not apply the scoped patch for $file." }
    }
} finally { $env:GIT_CEILING_DIRECTORIES = $oldCeiling }

$featureFiles = @('internal/gateway/minimax_photo_motion.go','internal/gateway/minimax_photo_motion_test.go',
    'internal/gateway/testdata/object_info/minimax-photo-motion.json')
foreach ($file in $featureFiles) {
    Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force
}

$compile = @'
go test ./internal/gateway -run 'TestMiniMaxPhotoMotion|TestMiniMaxRTX|TestWorkflowManifest' -count=1
CGO_ENABLED=0 go build -trimpath -o /out/gateway ./cmd/gateway
'@
Docker @('run','--rm','--pull=never','--network','none','--mount',"type=bind,src=$source,dst=/src,readonly",
    '--mount',"type=bind,src=$image,dst=/out",'--mount',"type=bind,src=$checks,dst=/checks,readonly",
    '--mount',"type=bind,src=$candidateGraphs,dst=/graphs",
    '--mount','type=volume,src=ai-gateway-go-mod,dst=/go/pkg/mod','--mount','type=volume,src=ai-gateway-ui-go-cache,dst=/root/.cache/go-build',
    '-w','/src','-e','GOTOOLCHAIN=local','-e','MINIMAX_PHOTO_MOTION_SCHEMA=/checks/object-info.json','-e','MINIMAX_PHOTO_MOTION_RECIPE=/checks/recipe.json',
    '-e','MINIMAX_PHOTO_MOTION_EXPORT=/graphs',
    'golang:1.26.6-alpine','sh','-euc',$compile)
$graphHashes = [ordered]@{}
foreach ($name in @('single.json','parts.json')) {
    $hash = (Get-FileHash -LiteralPath (Join-Path $candidateGraphs $name)).Hash.ToLowerInvariant()
    if ((Get-FileHash -LiteralPath (Join-Path $checks $name)).Hash -ine $hash) { throw "Candidate graph drift: $name." }
    $graphHashes[$name] = $hash
}
Docker @('build','--pull=false','--network','none','--build-arg',"BASE_IMAGE=$($previous.image)",'-t',$next,$image)
$candidate = (Docker @('image','inspect','--format','{{.Id}}',$next)).Trim()
$files = [ordered]@{}
foreach ($file in $shared + $featureFiles) { $files[$file] = (Get-FileHash -LiteralPath (Join-Path $source $file)).Hash.ToLowerInvariant() }
@{
    image=$next;id=$candidate;previous_id=$previous.id;linux_tests=$true;photo_motion_schema=$true
    binary_sha256=(Get-FileHash -LiteralPath (Join-Path $image 'gateway')).Hash.ToLowerInvariant()
    schema_sha256=(Get-FileHash -LiteralPath (Join-Path $checks 'object-info.json')).Hash.ToLowerInvariant()
    files=$files;graphs=$graphHashes
} | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $release 'release.json') -Encoding utf8NoBOM
"Candidate built and tested: $candidate"
