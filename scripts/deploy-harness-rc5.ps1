$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$configPath = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root 'backups/20261104-harness-rc5-r1'
$adminImage = 'ai-gateway-harness:compat-rc5-managed'
$userImage = 'ai-gateway-harness-users:compat-rc5'
$oldAdmin = 'ai-gateway-harness:20261027-harness-upload-controls-r1'
$oldUsers = 'ai-gateway-harness-users:20261028-harness-users-r1'
function Docker([string[]]$ArgsList) {
  $result = & docker.exe @ArgsList
  if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($ArgsList[0])" }
  return ($result -join "`n")
}
function CheckIdle {
  $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
  if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'GPU work active; update deferred.' }
  $code = Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')
  $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$code)
  $userCheck = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{Authorization:"Bearer "+process.env.HARNESS_TENANT_KEY}}).then(async r=>{if(!r.ok||(await r.json()).running!==0)process.exit(1)}).catch(()=>process.exit(1))'
  $null = Docker @('exec','ai-gateway-harness-users','node','-e',$userCheck)
}
function Healthy([string]$Name) {
  $deadline = [DateTime]::UtcNow.AddMinutes(2)
  do {
    if ((Docker @('inspect','--format','{{.State.Health.Status}}',$Name)).Trim() -eq 'healthy') { return }
    Start-Sleep -Seconds 2
  } while ([DateTime]::UtcNow -lt $deadline)
  throw "Readiness failed: $Name"
}
if (Test-Path -LiteralPath $backup) { throw 'Backup directory already exists; refusing overwrite.' }
$config = Get-Content -Raw -LiteralPath $configPath | ConvertFrom-Json
if ($config.services.harness.image -ne $oldAdmin -or $config.services.'harness-users'.image -ne $oldUsers) { throw 'Production image baseline changed.' }
if ((Docker @('image','inspect','--format','{{.Id}}',$adminImage)).Trim() -ne 'sha256:eae8e729365a5873c06c9a86497c944ee657701f2958095de23a6f12e397fbc2') { throw 'Admin candidate changed.' }
if ((Docker @('image','inspect','--format','{{.Id}}',$userImage)).Trim() -ne 'sha256:21bd0fc74994e88bcc5364763998d99179d326c2de2796044e5ac01786fa226d') { throw 'User candidate changed.' }
$profileCheck = 'const p=require("/data/dsh/profiles/web/package.json");for(const n of ["dsh-context","@michengai/dsh-skills-manager"])if(p.dependencies?.[n])process.exit(1)'
$null = Docker @('exec','ai-gateway-harness','node','-e',$profileCheck)
CheckIdle
$null = New-Item -ItemType Directory -Path $backup
Copy-Item -LiteralPath $configPath -Destination (Join-Path $backup 'docker-compose.override.yml')
$stopped = $false; $changed = $false
try {
  CheckIdle
  $stopped = $true
  $null = Docker @('compose','--project-directory',$root,'stop','harness','harness-users')
  foreach ($item in @(@('ai-access-gateway_harness-data','admin-data.tar.gz'), @('ai-access-gateway_harness-users-data','users-data.tar.gz'))) {
    $volume = $item[0]; $archive = $item[1]
    $null = Docker @('run','--rm','--network','none','--user','0:0','--mount',"type=volume,source=$volume,target=/source,readonly",'--mount',"type=bind,source=$backup,target=/backup",'--entrypoint','sh',$adminImage,'-c',"tar -C /source -czf /backup/$archive . && tar -tzf /backup/$archive >/dev/null")
    if ((Get-Item -LiteralPath (Join-Path $backup $archive)).Length -lt 100) { throw "Backup incomplete: $archive" }
  }
  $config.services.harness.image = $adminImage
  $config.services.'harness-users'.image = $userImage
  $temp = "$configPath.rc5.tmp"
  [IO.File]::WriteAllText($temp, ($config | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))
  Move-Item -LiteralPath $temp -Destination $configPath -Force
  $changed = $true
  $null = Docker @('compose','--project-directory',$root,'config','-q')
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users')
  Healthy 'ai-gateway-harness'; Healthy 'ai-gateway-harness-users'
  [pscustomobject]@{ deployedAt = [DateTime]::UtcNow.ToString('o'); admin = $adminImage; users = $userImage; backup = $backup; plugins = @('dsh-context@0.81.0','@michengai/dsh-skills-manager@1.2.29') } | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $backup 'deployment.json') -Encoding utf8
  'Harness rc.5 deployed; backup and previous images retained.'
} catch {
  $failure = $_
  if ($stopped) {
    try {
      $null = Docker @('compose','--project-directory',$root,'stop','harness','harness-users')
      if ($changed) {
        Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $configPath -Force
        $null = Docker @('run','--rm','--network','none','--user','0:0','--mount','type=volume,source=ai-access-gateway_harness-data,target=/data','--mount',"type=bind,source=$backup,target=/backup,readonly",'--entrypoint','sh',$oldAdmin,'-c','tar -xzf /backup/admin-data.tar.gz -C /data ./dsh/profiles/web/package.json')
      }
      $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users')
      Healthy 'ai-gateway-harness'; Healthy 'ai-gateway-harness-users'
    } catch { Write-Error "Rollback requires attention: $_" -ErrorAction Continue }
  }
  throw $failure
}
