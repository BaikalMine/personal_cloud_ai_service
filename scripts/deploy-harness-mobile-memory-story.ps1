$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root ('backups/20261105-harness-mobile-story-' + [DateTime]::UtcNow.ToString('HHmmss'))
$oldAdmin = 'ai-gateway-harness-admin:20261105-long-chat-r1'
$oldUsers = 'ai-gateway-harness-users:20261105-long-chat-r1'
$admin = 'ai-gateway-harness-mobile-files:preview'
$users = 'ai-gateway-harness-users-chat-memory:preview'
function Docker([string[]]$arguments) {
  $out = & docker.exe @arguments
  if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($arguments[0])" }
  return ($out -join "`n")
}
function AssertIdle {
  $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
  $check = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error("idle unavailable");const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
  $null = Docker @('exec','ai-gateway-harness-users','node','-e',$check)
  $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
  if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'GPU work active; update deferred.' }
}
function Healthy {
  $deadline = [DateTime]::UtcNow.AddMinutes(3)
  do {
    $states = (Docker @('inspect','--format','{{.State.Health.Status}}','ai-gateway-harness','ai-gateway-harness-users')) -split "`n"
    if (@($states | Where-Object { $_ -ne 'healthy' }).Count -eq 0) { return }
    Start-Sleep -Seconds 3
  } while ([DateTime]::UtcNow -lt $deadline)
  throw 'Harness readiness failed.'
}
$config = Get-Content -Raw -LiteralPath $file | ConvertFrom-Json -AsHashtable
if ($config.services.harness.image -ne $oldAdmin -or $config.services.'harness-users'.image -ne $oldUsers -or (Docker @('inspect','--format','{{.Config.Image}}','ai-gateway-harness')).Trim() -ne $oldAdmin -or (Docker @('inspect','--format','{{.Config.Image}}','ai-gateway-harness-users')).Trim() -ne $oldUsers) { throw 'Unexpected production baseline.' }
if ((Docker @('image','inspect','--format','{{.Id}}',$admin)).Trim() -ne 'sha256:e9ef448179c67b6ab98b9a71c43ec73fc3d55139e5ca97217ff64282479fea0f' -or (Docker @('image','inspect','--format','{{.Id}}',$users)).Trim() -ne 'sha256:c93e835b01d27802d2fde85e4a146addee0b19eb2bec158b759214ac0395438c') { throw 'Candidate image changed.' }
AssertIdle
$protected = Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-harness-ultra','ai-gateway-postgres','ai-gateway-harness-retention')
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$replaced = $false
$original = $null
try {
  AssertIdle
  $null = Docker @('compose','--project-directory',$root,'stop','harness','harness-users')
  $null = Docker @('run','--rm','--network','none','--user','0:0','--mount','type=volume,source=ai-access-gateway_harness-data,target=/source,readonly','--mount',"type=bind,source=$backup,target=/backup",'--entrypoint','sh',$admin,'-c','tar -C /source/dsh/skills -czf /backup/story-writing-original.tar.gz story-writing && tar -tzf /backup/story-writing-original.tar.gz >/dev/null')
  $result = Docker @('run','--rm','--network','none','--user','1000:1000','-e','DSH_HOME=/data/dsh','--mount','type=volume,source=ai-access-gateway_harness-data,target=/data','--mount',"type=bind,source=$repo/integrations/harness/skills/story-writing,target=/candidate,readonly",'--mount',"type=bind,source=$repo/integrations/harness/tools/install-story-skill.mjs,target=/installer.mjs,readonly",'--entrypoint','node',$admin,'/installer.mjs','/candidate','--replace-existing','--confirm-quiesced')
  $original = ($result | ConvertFrom-Json).original
  if (!$original -or !$original.StartsWith('/data/dsh/.story-writing-backups/')) { throw 'Skill backup location was not confirmed.' }
  $replaced = $true
  $config.services.harness.image = $admin
  $config.services.'harness-users'.image = $users
  [IO.File]::WriteAllText($file,($config | ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
  $null = Docker @('compose','--project-directory',$root,'config','-q')
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users')
  Healthy
  $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/story-skill-production-check.mjs')))
  if ((Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-harness-ultra','ai-gateway-postgres','ai-gateway-harness-retention')) -cne $protected) { throw 'Protected service changed.' }
  "Updated. Backup: $backup; original skill: $original"
} catch {
  $failure = $_
  try {
    $null = Docker @('compose','--project-directory',$root,'stop','harness','harness-users')
    if ($replaced) {
      $restore = 'const fs=require("node:fs");const p=process.argv[1], t="/data/dsh/skills/story-writing";if(!p.startsWith("/data/dsh/.story-writing-backups/")||!p.endsWith("/original"))throw Error("bad path");fs.renameSync(t,p+".candidate");fs.renameSync(p,t)'
      $null = Docker @('run','--rm','--network','none','--user','1000:1000','--mount','type=volume,source=ai-access-gateway_harness-data,target=/data','--entrypoint','node',$admin,'-e',$restore,$original)
    }
    Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
    $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users')
    Healthy
  } catch { Write-Warning "Rollback requires attention: $_" }
  throw $failure
}
