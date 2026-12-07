param(
  [string]$GhidraDirectory,
  [string]$ManagedSettingsOrigins = 'https://ai.neurodock.ru'
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
if (!$GhidraDirectory) { $GhidraDirectory = Join-Path $repo 'artifacts/rea-6.3.0-inspection' }
$directory = (Resolve-Path -LiteralPath $GhidraDirectory).Path
$archive = Join-Path $directory 'ghidra_12.1.4_PUBLIC_20260921.zip'
if ((Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant() -ne 'ddac49f903da9d5bac833e5cc79395098b9c33cfd3279be5f31bd00387d2d4db') { throw 'Ghidra archive hash mismatch.' }
Push-Location $repo
try {
  & docker build --pull=false --build-context "ghidra=$directory" --build-arg "HARNESS_MANAGED_SETTINGS_ORIGINS=$ManagedSettingsOrigins" -t ai-gateway-harness-admin:0.2.2-rc.1-build-r1 integrations/harness
  if ($LASTEXITCODE -ne 0) { throw 'Harness build failed.' }
  & docker build --pull=false -f integrations/harness-users/Dockerfile -t ai-gateway-harness-users:0.2.2-rc.1-build-r1 .
  if ($LASTEXITCODE -ne 0) { throw 'User Harness build failed.' }
  foreach ($image in @('ai-gateway-harness-admin:0.2.2-rc.1-build-r1', 'ai-gateway-harness-users:0.2.2-rc.1-build-r1')) {
    & docker run --rm --network none --entrypoint sh $image -c 'node --test /opt/harness/integration/ui/*.test.mjs /opt/harness/integration/model-policy.test.mjs /opt/harness/integration/managed-plugins.test.mjs /opt/harness/integration/mnemon-policy.test.mjs /opt/harness/integration/local-model-fetch.test.mjs /opt/harness/integration/large-bash-transport.test.mjs'
    if ($LASTEXITCODE -ne 0) { throw "Harness regression tests failed: $image" }
  }
  Write-Output 'Built Harness 0.2.2-rc.1 admin/user candidates. Production was not changed. Browser, migration, REA and GPU integration checks remain required.'
} finally { Pop-Location }
