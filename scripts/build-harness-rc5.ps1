param(
  [string]$GhidraDirectory,
  [string]$ManagedSettingsOrigins = 'https://ai.neurodock.ru'
)
$ErrorActionPreference = 'Stop'
throw 'The canonical Dockerfile now builds Harness 0.2.2-rc.1. Use build-harness-022.ps1; do not tag it as rc.5.'
$repo = Split-Path $PSScriptRoot -Parent
if (!$GhidraDirectory) { $GhidraDirectory = Join-Path $repo 'artifacts/rea-6.3.0-inspection' }
$directory = (Resolve-Path -LiteralPath $GhidraDirectory).Path
$archive = Join-Path $directory 'ghidra_12.1.4_PUBLIC_20260921.zip'
if ((Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant() -ne 'ddac49f903da9d5bac833e5cc79395098b9c33cfd3279be5f31bd00387d2d4db') { throw 'Ghidra archive hash mismatch.' }
Push-Location $repo
try {
  & docker build --pull=false --build-context "ghidra=$directory" --build-arg "HARNESS_MANAGED_SETTINGS_ORIGINS=$ManagedSettingsOrigins" -t ai-gateway-harness:0.2.1-rc.5-build-r1 integrations/harness
  if ($LASTEXITCODE -ne 0) { throw 'Harness build failed.' }
  & docker build --pull=false -f integrations/harness-users/Dockerfile -t ai-gateway-harness-users:0.2.1-rc.5-build-r1 .
  if ($LASTEXITCODE -ne 0) { throw 'User Harness build failed.' }
  & docker build --pull=false -t ai-gateway-harness-ultra:0.2.1-rc.5-build-r1 integrations/harness-ultra
  if ($LASTEXITCODE -ne 0) { throw 'Image service build failed.' }
  & docker run --rm --network none --entrypoint sh ai-gateway-harness:0.2.1-rc.5-build-r1 -c 'node --test /opt/harness/node_modules/@ai-gateway/harness-ui/*.test.mjs'
  if ($LASTEXITCODE -ne 0) { throw 'Harness tests failed.' }
  & docker run --rm --network none --read-only --tmpfs '/tmp:rw,nosuid,nodev,size=128m,uid=1000,gid=1000' --mount "type=bind,source=$repo/integrations/harness,target=/test,readonly" -e HARNESS_SETTINGS_CLIENT_PATH=/opt/harness/node_modules/@deepseek-ai/dsh-client-ui-settings/lib/client.js --entrypoint node ai-gateway-harness:0.2.1-rc.5-build-r1 --test /test/tools/managed-settings.test.mjs /test/managed-plugins.test.mjs
  if ($LASTEXITCODE -ne 0) { throw 'Harness settings or plugin profile tests failed.' }
  & docker run --rm --network none --tmpfs '/tmp:rw,nosuid,nodev,size=256m,uid=1000,gid=1000' --entrypoint /usr/bin/python3 ai-gateway-harness-ultra:0.2.1-rc.5-build-r1 -m unittest discover -q
  if ($LASTEXITCODE -ne 0) { throw 'Image service tests failed.' }
  Write-Output 'Built rc.5 Harness, user and image-service candidates. Production was not changed.'
} finally { Pop-Location }
