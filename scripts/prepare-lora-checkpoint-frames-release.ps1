[CmdletBinding()]
param([switch]$BuildImage)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$baseline = Join-Path $repo 'artifacts/production-release-20261113-lora-checkpoint-pilot-r1'
$release = Join-Path $repo 'artifacts/production-release-20261113-lora-checkpoint-frames-r1'
$source = Join-Path $release 'source'
$image = Join-Path $release 'image'
$baseImage = 'sha256:29e0ee933c00b30a8cbb8a8d7eef1120090ef311aee0ea203aef6ca9315b38e2'
$tag = 'ai-gateway-ready:20261113-lora-checkpoint-frames'
$null = New-Item -ItemType Directory -Force -Path $source,$image
Copy-Item -Path (Join-Path $baseline 'source/*') -Destination $source -Recurse -Force
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'Dockerfile.lora-checkpoint-frames') -Destination (Join-Path $image 'Dockerfile') -Force
$files = @(
    'cmd/lora-training-agent/main.go',
    'internal/trainingagent/controller.go',
    'internal/trainingagent/controller_test.go',
    'internal/trainingagent/checkpoint_comparison.go',
    'internal/trainingagent/checkpoint_comparison_test.go',
    'internal/trainingagent/checkpoint_frames.go',
    'internal/trainingagent/server.go',
    'internal/loratraining/types.go',
    'internal/loratraining/client.go',
    'internal/gateway/lora_checkpoint_versions.go',
    'internal/gateway/lora_checkpoint_versions_test.go',
    'internal/gateway/static/lora-training.js',
    'internal/gateway/static/lora-auto-verification.js',
    'internal/gateway/static/lora-auto-verification.css'
)
foreach ($file in $files) {
    Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $source $file) -Force
}

# The workspace also has an unreleased private-selection pipeline. Take only
# the comparison preview component for the deployed My LoRA page.
$relative = 'internal/gateway/static/lora-library.js'
$library = Join-Path $source $relative
$original = [IO.File]::ReadAllText((Join-Path $baseline ('source/' + $relative)))
$working = [IO.File]::ReadAllText((Join-Path $repo $relative))
$preview = [regex]::Match($working, '(?s)  function renderCheckpointPreview\(parent, id\) \{.*?(?=  function renderPrivateReview)')
$call = '    if (job.state === "completed") renderUsage(body, selected);'
$definition = '  function renderUsage(parent, id) {'
if (!$preview.Success -or !$original.Contains($call) -or !$original.Contains($definition)) { throw 'Unexpected My LoRA source.' }
$newLibrary = $original.Replace($call, '    if (job.state === "completed") { renderCheckpointPreview(body, selected); renderUsage(body, selected); }').Replace($definition, $preview.Value + $definition)
[IO.File]::WriteAllText($library, $newLibrary, [Text.UTF8Encoding]::new($false))

# The baseline includes a test assertion for an unpublished inspection field.
$inspectionTest = Join-Path $source 'internal/trainingagent/inspection_test.go'
$inspectionSource = [IO.File]::ReadAllText($inspectionTest)
$inspectionContract = [IO.File]::ReadAllText((Join-Path $source 'internal/loratraining/inspection.go'))
if (!$inspectionContract.Contains('LoraRoot')) {
    [IO.File]::WriteAllText($inspectionTest, $inspectionSource.Replace(' || result.LoraRoot != controller.config.ComfyLoraDir', ''), [Text.UTF8Encoding]::new($false))
}

$env:GOCACHE = Join-Path $repo 'artifacts/native-tools/go-build-cache'
$env:GOPATH = Join-Path $repo 'artifacts/native-tools/gopath'
$env:GOPROXY = 'off'
$env:GOSUMDB = 'off'
$env:CGO_ENABLED = '0'
$go = Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
$ldflags = '-s -w -X ai-access-gateway/internal/buildinfo.Version=20261113-lora-checkpoint-frames-r1 -X ai-access-gateway/internal/buildinfo.Modified=true'
Push-Location $source
try {
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    & $go test ./internal/trainingagent ./internal/loratraining ./internal/gateway -run 'Checkpoint|MirrorsTrainingLogs|FullConsole'
    if ($LASTEXITCODE) { throw 'Targeted release tests failed.' }
    & $go build -trimpath -buildvcs=false -ldflags $ldflags -o (Join-Path $image 'agent.exe') ./cmd/lora-training-agent
    if ($LASTEXITCODE) { throw 'Agent build failed.' }
    $env:GOOS = 'linux'
    & $go build -trimpath -buildvcs=false -ldflags $ldflags -o (Join-Path $image 'gateway') ./cmd/gateway
    if ($LASTEXITCODE) { throw 'Gateway build failed.' }
} finally { Pop-Location }
if ($BuildImage) {
    $localBase = 'ai-gateway-ready:20261113-lora-checkpoint-mobile'
    $actualBase = docker.exe image inspect --format '{{.Id}}' $localBase
    if ($LASTEXITCODE -or $actualBase -ne $baseImage) { throw 'Local base image does not match production.' }
    $env:DOCKER_BUILDKIT = '0'
    docker.exe build --pull=false --build-arg "BASE_IMAGE=$localBase" -t $tag $image
    if ($LASTEXITCODE) { throw 'Gateway image build failed.' }
}
