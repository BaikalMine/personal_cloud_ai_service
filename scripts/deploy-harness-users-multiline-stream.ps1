$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$configPath = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root 'backups/20261104-harness-users-multiline-stream-r2'
$oldImage = 'ai-gateway-harness-users:0.2.1-rc.5-build-r1'
$newImage = 'ai-gateway-harness-users:20261104-multiline-stream-r2'
$expected = 'sha256:47551f9027570ae92fd242a90048b5f669183f32b126e3a669e6884e60f2ceb8'
function Docker([string[]]$argsList) {
  $result = & docker.exe @argsList
  if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($argsList[0])" }
  return ($result -join "`n")
}
function AssertIdle {
  $check = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error("idle unavailable");const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
  $null = Docker @('exec','ai-gateway-harness-users','node','-e',$check)
}
function Healthy {
  $deadline = [DateTime]::UtcNow.AddMinutes(2)
  do {
    if ((Docker @('inspect','--format','{{.State.Health.Status}}','ai-gateway-harness-users')).Trim() -eq 'healthy') { return }
    Start-Sleep -Seconds 2
  } while ([DateTime]::UtcNow -lt $deadline)
  throw 'User Harness readiness failed.'
}
if (Test-Path -LiteralPath $backup) { throw 'Backup already exists.' }
$config = Get-Content -Raw -LiteralPath $configPath | ConvertFrom-Json -AsHashtable
if ($config.services.'harness-users'.image -ne $oldImage -or (Docker @('inspect','--format','{{.Config.Image}}','ai-gateway-harness-users')).Trim() -ne $oldImage) { throw 'Production baseline changed.' }
if ((Docker @('image','inspect','--format','{{.Id}}',$newImage)).Trim() -ne $expected) { throw 'Tested image changed.' }
AssertIdle
$protected = @{}
foreach ($container in @('ai-gateway-harness','ai-gateway-harness-ultra','ai-gateway-postgres','ai-access-gateway')) { $protected[$container] = (Docker @('inspect','--format','{{.Id}}',$container)).Trim() }
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $configPath -Destination (Join-Path $backup 'docker-compose.override.yml')
$stopped = $false
try {
  AssertIdle
  $null = Docker @('compose','--project-directory',$root,'stop','harness-users')
  $stopped = $true
  $null = Docker @('run','--rm','--network','none','--user','0:0','--mount','type=volume,source=ai-access-gateway_harness-users-data,target=/source,readonly','--mount',"type=bind,source=$backup,target=/backup",'--entrypoint','sh',$newImage,'-c','tar -C /source -czf /backup/users-data.tar.gz . && tar -tzf /backup/users-data.tar.gz >/dev/null')
  if ((Get-Item -LiteralPath (Join-Path $backup 'users-data.tar.gz')).Length -lt 100) { throw 'Backup incomplete.' }
  $config.services.'harness-users'.image = $newImage
  $temp = "$configPath.users-multiline.tmp"
  [IO.File]::WriteAllText($temp, ($config | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))
  Move-Item -LiteralPath $temp -Destination $configPath -Force
  $null = Docker @('compose','--project-directory',$root,'config','-q')
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness-users')
  Healthy
  foreach ($container in $protected.Keys) { if ((Docker @('inspect','--format','{{.Id}}',$container)).Trim() -ne $protected[$container]) { throw "Protected container changed: $container" } }
  'User Harness multiline and stream update deployed.'
} catch {
  $failure = $_
  if ($stopped) {
    try {
      Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $configPath -Force
      $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness-users')
      Healthy
    } catch { Write-Error "Rollback requires attention: $_" -ErrorAction Continue }
  }
  throw $failure
}
