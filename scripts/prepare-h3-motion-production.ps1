param([switch]$Compatibility)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$baseline = Join-Path $repo 'artifacts/candidate-20261124-aihub-eros-guide-r1/source'
$releaseName = if ($Compatibility) { 'production-release-compat' } else { 'production-release-r3' }
$release = Join-Path $repo "artifacts/qa/private-backup/h3-motion-benchmark-20261124/$releaseName"
$previous = 'ai-gateway-candidate:20261124-aihub-eros-guide-r1'
$previousID = 'sha256:45324df7657127e6413ffd72defd5ec20ad95f2c6b82c6ba64d7fc147c8180f0'
$next = if ($Compatibility) { 'ai-gateway-candidate:20261124-h3-motion-r2' } else { 'ai-gateway-candidate:20261124-h3-motion-r1' }

function Docker([string[]]$arguments) {
    & docker.exe @arguments
    if ($LASTEXITCODE) { throw "Docker $($arguments[0]) failed." }
}

if ((Docker @('image','inspect','--format','{{.Id}}',$previous)).Trim() -cne $previousID) { throw 'Unexpected baseline image.' }
if (Test-Path -LiteralPath $release) { throw 'Release directory already exists; preserve its evidence and choose a fresh attempt.' }
$source = Join-Path $release 'source'
$image = Join-Path $release 'image'
$checks = Join-Path $release 'checks'
$null = New-Item -ItemType Directory -Path $release,$image,$checks
Copy-Item -LiteralPath $baseline -Destination $source -Recurse
$files = @(
    'internal/gateway/aihub_duration.go','internal/gateway/aihub_editing_test.go','internal/gateway/aihub_manifest.go',
    'internal/gateway/aihub_minimax.go','internal/gateway/aihub_minimax_test.go','internal/gateway/aihub_motion_guide.go',
    'internal/gateway/aihub_motion_transfer_test.go','internal/gateway/aihub_pose.go','internal/gateway/aihub_pose_test.go',
    'internal/gateway/aihub_sampling.go','internal/gateway/generation.go','internal/gateway/generation_companion.go',
    'internal/gateway/generation_draft.go','internal/gateway/generation_gallery_destinations.go','internal/gateway/generation_jobs.go',
    'internal/gateway/generation_models.go','internal/gateway/prompt_assistant.go','internal/gateway/prompt_assistant_media.go',
    'internal/gateway/workflow_manifest.go','internal/gateway/workflow_manifest_test.go','internal/gateway/workflows.go',
    'internal/gateway/workflows/minimax-h3-motion.json','internal/gateway/testdata/aihub_pose_object_info.json',
    'internal/gateway/static/generate.js','internal/gateway/static/generation-assistant.js','internal/gateway/static/generation-output.js',
    'internal/gateway/static/generation-payload.js','internal/gateway/templates/_generation_sections.html',
    'internal/promptassistant/client.go','internal/promptassistant/instructions.go','internal/promptassistant/result.go'
)
$hashes = [ordered]@{}
foreach ($file in $files) {
    Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force
    $hashes[$file] = (Get-FileHash -LiteralPath (Join-Path $source $file) -Algorithm SHA256).Hash.ToLowerInvariant()
}
Copy-Item -LiteralPath (Join-Path $baseline '../image/Dockerfile') -Destination $image
Docker @('run','--rm','--pull=never','--network','none','--mount',"type=bind,src=$source,dst=/src,readonly",'--mount',"type=bind,src=$image,dst=/out",'--mount',"type=bind,src=$checks,dst=/checks",'--mount','type=volume,src=ai-gateway-go-mod,dst=/go/pkg/mod','--mount','type=volume,src=ai-gateway-ui-go-cache,dst=/root/.cache/go-build','-w','/src','-e','GOTOOLCHAIN=local','golang:1.26.6-alpine','sh','-euc','go test ./internal/promptassistant -run "AIHub|Motion|VideoWorkspace" -count=1; CGO_ENABLED=0 go test -c -o /checks/gateway.test ./internal/gateway; CGO_ENABLED=0 go build -trimpath -o /out/gateway ./cmd/gateway')
Docker @('build','--pull=false','--network','none','--build-arg',"BASE_IMAGE=$previous",'-t',$next,$image)
Docker @('run','--rm','--pull=never','--network','none','--mount',"type=bind,src=$checks,dst=/checks,readonly",'--mount',"type=bind,src=$source,dst=/src,readonly",'-w','/src/internal/gateway','--entrypoint','/checks/gateway.test',$next,'-test.run','AIHub|Motion|VideoWorkspace','-test.count=1')
$receipt = @{image=$next;id=(Docker @('image','inspect','--format','{{.Id}}',$next)).Trim();previous_id=$previousID;binary_sha256=(Get-FileHash -LiteralPath (Join-Path $image 'gateway')).Hash.ToLowerInvariant();files=$hashes}
$receipt | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath (Join-Path $release 'release.json') -Encoding UTF8
"Built $next ($($receipt.id))"
