param([switch]$Resume)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$qa = Join-Path $repo 'artifacts/qa/private-backup/h3-motion-benchmark-20261124'
$base = Join-Path $qa 'production-release-stage-progress-r1'
$schema = Join-Path $qa 'h3-release-live-object-info.json'
$release = Join-Path $qa 'production-release-h3-ref2va-geometry-r2'
$source = Join-Path $release 'source'
$image = Join-Path $release 'image'
$checks = Join-Path $release 'checks'
$baseTag = 'ai-gateway-candidate:20261125-stage-progress-r1'
$baseId = 'sha256:62480c1b10eafcb3cd6f462a5b561f7d669df360f79a0950bb39d11f851fe022'
$next = 'ai-gateway-candidate:20261125-h3-ref2va-geometry-r2'

function Docker([string[]]$arguments) {
    & docker.exe @arguments
    if ($LASTEXITCODE) { throw "Docker $($arguments[0]) failed." }
}

if ((Get-Content -LiteralPath (Join-Path $base 'release.json') -Raw | ConvertFrom-Json).id -cne $baseId -or
    (Docker @('image','inspect','--format','{{.Id}}',$baseTag)).Trim() -cne $baseId -or
    (Docker @('inspect','--format','{{.Image}}','ai-access-gateway')).Trim() -cne $baseId -or
    !(Test-Path -LiteralPath $schema -PathType Leaf)) { throw 'The expected production baseline or live schema is missing.' }
if ($Resume) {
    if (!(Test-Path -LiteralPath $source -PathType Container) -or (Test-Path -LiteralPath (Join-Path $release 'release.json'))) {
        throw 'Expected an incomplete staging directory.'
    }
} else {
    if (Test-Path -LiteralPath $release) { throw 'Release staging already exists.' }
    New-Item -ItemType Directory -Path $release,$image,$checks | Out-Null
    Copy-Item -LiteralPath (Join-Path $base 'source') -Destination $source -Recurse
    Copy-Item -LiteralPath (Join-Path $base 'image/Dockerfile') -Destination $image
}

$reviewed = @(
    'aihub_manifest.go','aihub_minimax.go','aihub_duration.go','aihub_pose.go','aihub_native_motion.go',
    'generation_models.go','generation_companion.go','generation.go','workflows.go','minimax_h3.go',
    'workflow_manifest.go','workflow_compatibility_admin.go','prompt_assistant_media.go',
    'static/generate.js','templates/_generation_sections.html',
    'workflow_compatibility_fixture_test.go','workflow_moss_test.go','aihub_motion_transfer_test.go',
    'aihub_motion_controls_test.go','aihub_minimax_test.go','minimax_rtx_interpolation_test.go'
)
foreach ($name in $reviewed) {
    $file = "internal/gateway/$name"
    Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file)
}
& node --check (Join-Path $source 'internal/gateway/static/generate.js')
if ($LASTEXITCODE) { throw 'Invalid generation JavaScript.' }

Docker @('run','--rm','--pull=never','--network','none','--mount',"type=bind,src=$source,dst=/src,readonly",
    '--mount',"type=bind,src=$image,dst=/out",'--mount',"type=bind,src=$checks,dst=/checks",
    '--mount','type=volume,src=ai-gateway-go-mod,dst=/go/pkg/mod','--mount','type=volume,src=ai-gateway-ui-go-cache,dst=/root/.cache/go-build',
    '-w','/src','-e','GOTOOLCHAIN=local','-e','CGO_ENABLED=0','-e','GOMAXPROCS=4','golang:1.26.6-alpine','sh','-euc',
    'go test -count=1 ./internal/config; go test -c -o /checks/gateway.test ./internal/gateway; go build -trimpath -o /out/gateway ./cmd/gateway')
Docker @('run','--rm','--pull=never','--network','none','--entrypoint','/bin/sh',
    '--mount',"type=bind,src=$source,dst=/src,readonly",'--mount',"type=bind,src=$checks,dst=/checks,readonly",
    '--mount',"type=bind,src=$schema,dst=/comfy-schema.json,readonly",'-w','/src/internal/gateway','-e','GOMAXPROCS=4',
    '-e','H3_RELEASE_OBJECT_INFO=/comfy-schema.json',$baseTag,'-euc',
    'command -v ffmpeg >/dev/null; command -v ffprobe >/dev/null; /checks/gateway.test -test.count=1')
Docker @('build','--pull=false','--network','none','--build-arg',"BASE_IMAGE=$baseTag",'-t',$next,$image)
$receipt = @{
    image=$next; id=(Docker @('image','inspect','--format','{{.Id}}',$next)).Trim(); previous_id=$baseId;
    binary_sha256=(Get-FileHash -LiteralPath (Join-Path $image 'gateway')).Hash;
    schema_sha256=(Get-FileHash -LiteralPath $schema).Hash; linux_tests=$true; live_schema_test=$true
}
$receipt | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath (Join-Path $release 'release.json') -Encoding utf8NoBOM
"H3 Ref2VA candidate ready: $($receipt.id)"
