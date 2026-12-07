$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root 'backups/20261104-harness-mnemon-r3'
$adminImage = 'ai-gateway-harness-admin:20261104-mnemon-r3'
$usersImage = 'ai-gateway-harness-users:20261104-mnemon-r3'
function Docker([string[]]$a) { $out = & docker.exe @a; if ($LASTEXITCODE -ne 0) { throw "Docker failed: $($a[0])" }; return ($out -join "`n") }
function AssertIdle {
  $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
  $check = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error("idle unavailable");const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
  $null = Docker @('exec','ai-gateway-harness-users','node','-e',$check)
}
function Healthy {
  $end = [DateTime]::UtcNow.AddMinutes(3)
  do {
    $states = (Docker @('inspect','--format','{{.State.Health.Status}}','ai-gateway-harness','ai-gateway-harness-users')) -split "`n"
    if (@($states | Where-Object { $_ -ne 'healthy' }).Count -eq 0) { return }
    Start-Sleep -Seconds 3
  } while ([DateTime]::UtcNow -lt $end)
  throw 'Harness did not become healthy.'
}
function ProfileBackup([string]$mode,[string]$kind,[string]$volume) {
  $null = Docker @('run','--rm','--network','none','--user','0:0','--mount',"type=volume,source=$volume,target=/source",'--mount',"type=bind,source=$backup,target=/backup",'--mount',"type=bind,source=$repo/integrations/harness/tools/mnemon-profile-backup.mjs,target=/profile-backup.mjs,readonly",'--entrypoint','node',$adminImage,'/profile-backup.mjs',$mode,$kind)
}
if (Test-Path -LiteralPath $backup) { throw 'Backup already exists.' }
$config = Get-Content -Raw -LiteralPath $file | ConvertFrom-Json -AsHashtable
if ($config.services.harness.image -ne 'ai-gateway-harness-admin:20261104-goal-editor-r1' -or $config.services.'harness-users'.image -ne 'ai-gateway-harness-users:20261104-goal-editor-r1') { throw 'Unexpected baseline.' }
if ((Docker @('image','inspect','--format','{{.Id}}',$adminImage)).Trim() -ne 'sha256:6c7daf68ea9deb580e69e4fe967232c8a1ae04af20846cde614fbd8ed4370cb1' -or (Docker @('image','inspect','--format','{{.Id}}',$usersImage)).Trim() -ne 'sha256:35d95b71b446f0636810296fa35b97c565ae3f57d2417113cc3983381981be43') { throw 'Candidate image changed.' }
AssertIdle
$protected = Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-harness-ultra','ai-gateway-postgres')
$native = @(Get-CimInstance Win32_Process | Where-Object { $_.Name -match 'SRBMiner|onezerominer|rigel|miner' -or ($_.Name -eq 'python.exe' -and $_.CommandLine -match 'ComfyUI') } | Select-Object ProcessId,Name,CreationDate)
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$profilesReady = $false
try {
  AssertIdle
  $null = Docker @('compose','--project-directory',$root,'stop','harness','harness-users')
  foreach ($entry in @(@('ai-access-gateway_harness-data','admin'),@('ai-access-gateway_harness-users-data','users'))) {
    $null = Docker @('run','--rm','--network','none','--user','0:0','--mount',"type=volume,source=$($entry[0]),target=/source,readonly",'--mount',"type=bind,source=$backup,target=/backup",'--entrypoint','sh',$adminImage,'-c',"tar -C /source -czf /backup/$($entry[1])-data.tar.gz . && tar -tzf /backup/$($entry[1])-data.tar.gz >/dev/null")
    ProfileBackup 'snapshot' $entry[1] $entry[0]
  }
  $profilesReady = $true
  $config.services.harness.image = $adminImage
  $config.services.'harness-users'.image = $usersImage
  [IO.File]::WriteAllText($file,($config | ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
  $null = Docker @('compose','--project-directory',$root,'config','-q')
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users')
  Healthy
  $null = Docker @('exec','-e','MNEMON_PRODUCTION_CHECK=true','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/mnemon-rpc-check.mjs')))
  if ((Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-harness-ultra','ai-gateway-postgres')) -cne $protected) { throw 'Protected service changed.' }
  foreach ($old in $native) { $p = Get-CimInstance Win32_Process -Filter "ProcessId=$($old.ProcessId)"; if (!$p -or $p.Name -ne $old.Name -or $p.CreationDate -ne $old.CreationDate) { throw 'Protected native process changed.' } }
  'Local memory deployed to admin and users; GPU, miner and ComfyUI unchanged.'
} catch {
  $failure = $_
  try {
    $null = Docker @('compose','--project-directory',$root,'stop','harness','harness-users')
    if ($profilesReady) { ProfileBackup 'restore' 'admin' 'ai-access-gateway_harness-data'; ProfileBackup 'restore' 'users' 'ai-access-gateway_harness-users-data' }
    Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
    $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users'); Healthy
  } catch { Write-Warning "Rollback requires attention: $_" }
  throw $failure
}
