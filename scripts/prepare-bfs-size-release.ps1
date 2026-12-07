param([switch]$Resume)
$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$base=Join-Path $repo 'artifacts/bfs-video-release-20261126-r1'
$release=Join-Path $repo 'artifacts/bfs-size-release-20261128-r1'
$source=Join-Path $release 'source'
$image=Join-Path $release 'image'
$previous=Get-Content -LiteralPath (Join-Path $base 'release.json') -Raw|ConvertFrom-Json
$tag='ai-gateway-candidate:20261128-bfs-size-r1'
$utf8=[Text.UTF8Encoding]::new($false)

function Docker([string[]]$argsList) {
    & docker.exe @argsList
    if($LASTEXITCODE){throw "Docker $($argsList[0]) failed"}
}
if((Docker @('inspect','--format','{{.Image}}','ai-access-gateway')) -cne $previous.id -or
   (Docker @('image','inspect','--format','{{.Id}}',$previous.image)) -cne $previous.id){
    throw 'Production no longer matches the pinned BFS baseline.'
}
if(Test-Path -LiteralPath $release){
    if(!$Resume -or (Test-Path -LiteralPath (Join-Path $release 'release.json'))){throw 'Release directory already exists.'}
} else {
    $null=New-Item -ItemType Directory -Path $release,$image
    Copy-Item -LiteralPath (Join-Path $base 'source') -Destination $source -Recurse
    Copy-Item -LiteralPath (Join-Path $base 'image/Dockerfile') -Destination $image
}

# These files contain no differences outside the audited BFS size change.
$copy=@('minimax_bfs.go','minimax_bfs_test.go','minimax_h3.go','workflows.go','workflow_manifest.go',
    'generation_companion.go','static/generation-video.js','testdata/js/generation_modules.test.cjs')
foreach($leaf in $copy){
    Copy-Item -Force -LiteralPath (Join-Path $repo "internal/gateway/$leaf") -Destination (Join-Path $source "internal/gateway/$leaf")
}

$selectors=[ordered]@{
    'generation.go'='resolveMiniMaxH3ReferenceDimensions|video\["bfs_canvas"\]'
    'static/generate.js'='const compactBFS|const referenceLimit|referenceLimit: referenceLimit|const bfsCanvas|source === "video" \|\| miniMaxBFSMode'
    'templates/_generation_sections.html'='value="bfs_native"'
}
$expect=@{'generation.go'=5;'static/generate.js'=5;'templates/_generation_sections.html'=1}
$ceiling=$env:GIT_CEILING_DIRECTORIES
try {
    $env:GIT_CEILING_DIRECTORIES=$release
    foreach($leaf in $selectors.Keys){
        $file="internal/gateway/$leaf"
        Copy-Item -Force -LiteralPath (Join-Path $base "source/$file") -Destination (Join-Path $source $file)
        $diff=(& git.exe -c core.safecrlf=false diff --no-index --no-color --no-ext-diff --unified=1 -- (Join-Path $source $file) (Join-Path $repo $file)) -join [char]10
        if($LASTEXITCODE -ne 1){throw "Expected a scoped diff for $file"}
        $hunks=@([regex]::Matches($diff,'(?ms)^@@ [^\n]*@@[^\n]*\n.*?(?=^@@ |\z)')|ForEach-Object {$_.Value}|Where-Object {$_ -match $selectors[$leaf]})
        if($hunks.Count -ne $expect[$leaf] -or ($hunks -join '') -match 'turboLocked|MiniMaxTurboFrames|confirmRestoreOriginal|videoReferenceWindow'){
            throw "Unexpected release hunk selection for $file"
        }
        $patchPath=Join-Path $release ((Split-Path $leaf -Leaf)+'.patch')
        $patch=@("diff --git a/$file b/$file","--- a/$file","+++ b/$file")+@($hunks|ForEach-Object {$_.TrimEnd([char]13,[char]10)})+@('')
        [IO.File]::WriteAllText($patchPath,($patch -join [char]10),$utf8)
        & git.exe -C $source apply --recount --whitespace=nowarn $patchPath
        if($LASTEXITCODE){throw "Scoped patch failed for $file"}
    }
} finally {$env:GIT_CEILING_DIRECTORIES=$ceiling}

& node.exe --check (Join-Path $source 'internal/gateway/static/generate.js')
if($LASTEXITCODE){throw 'Candidate generate.js failed syntax validation'}
& node.exe --test --test-reporter=dot (Join-Path $source 'internal/gateway/testdata/js/generation_modules.test.cjs') (Join-Path $source 'internal/gateway/testdata/js/generation-output.test.cjs')
if($LASTEXITCODE){throw 'Candidate UI tests failed'}

$checks=Join-Path $repo 'artifacts/photo-motion-release-20261126-r1/checks'
$testImage='ai-gateway-candidate:20261128-bfs-size-tests'
$testDockerfile=@'
ARG BASE_IMAGE
FROM golang:1.26.6-alpine AS toolchain
FROM ${BASE_IMAGE}
USER root
COPY --from=toolchain /usr/local/go /usr/local/go
ENV PATH="/usr/local/go/bin:${PATH}" GOPATH=/go CGO_ENABLED=0
ENTRYPOINT []
'@
$testFile=Join-Path $release 'test.Dockerfile'
[IO.File]::WriteAllText($testFile,$testDockerfile,$utf8)
Docker @('build','--pull=false','--network','none','--build-arg',"BASE_IMAGE=$($previous.image)",'-f',$testFile,'-t',$testImage,$image)
$compile=@'
go test ./internal/gateway -count=1
CGO_ENABLED=0 go build -trimpath -buildvcs=false -o /out/gateway ./cmd/gateway
'@
Docker @('run','--rm','--pull=never','--network','none','--mount',"type=bind,src=$source,dst=/src,readonly",
    '--mount',"type=bind,src=$image,dst=/out",'--mount',"type=bind,src=$checks,dst=/checks,readonly",
    '--mount','type=volume,src=ai-gateway-go-mod,dst=/go/pkg/mod','--mount','type=volume,src=ai-gateway-ui-go-cache,dst=/root/.cache/go-build',
    '-w','/src','-e','GOTOOLCHAIN=local','-e','MINIMAX_BFS_SCHEMA=/checks/object-info.json',
    $testImage,'sh','-euc',$compile)
Docker @('build','--pull=false','--network','none','--build-arg',"BASE_IMAGE=$($previous.image)",'-t',$tag,$image)
$id=Docker @('image','inspect','--format','{{.Id}}',$tag)
@{image=$tag;id=$id;previous_id=$previous.id;linux_tests=$true;ui_unit=$true;bfs_size_profiles_only=$true;
  binary_sha256=(Get-FileHash -LiteralPath (Join-Path $image 'gateway')).Hash.ToLowerInvariant()} |
    ConvertTo-Json | Set-Content -LiteralPath (Join-Path $release 'release.json') -Encoding utf8NoBOM
"BFS size candidate: $id"
