$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$image = 'ai-gateway-harness-mobile-files:preview'
function Docker([string[]]$arguments) { $out = & docker.exe @arguments; if ($LASTEXITCODE -ne 0) { throw "Docker failed: $($arguments[0])" }; return ($out -join "`n") }
if ((Docker @('inspect','--format','{{.Config.Image}}','ai-gateway-harness')).Trim() -ne $image) { throw 'Unexpected Harness image.' }
$null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
$backup = Join-Path $root ('backups/story-skill-5-' + [DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss'))
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
$original = $null
try {
  $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
  $null = Docker @('compose','--project-directory',$root,'stop','harness')
  $null = Docker @('run','--rm','--network','none','--user','0:0','--mount','type=volume,source=ai-access-gateway_harness-data,target=/source,readonly','--mount',"type=bind,source=$backup,target=/backup",'--entrypoint','sh',$image,'-c','tar -C /source/dsh/skills -czf /backup/story-writing-original.tar.gz story-writing && tar -tzf /backup/story-writing-original.tar.gz >/dev/null')
  $result = Docker @('run','--rm','--network','none','--user','1000:1000','-e','DSH_HOME=/data/dsh','--mount','type=volume,source=ai-access-gateway_harness-data,target=/data','--mount',"type=bind,source=$repo/artifacts/story-skill-5-candidate/story-writing,target=/candidate,readonly",'--mount',"type=bind,source=$repo/integrations/harness/tools/install-story-skill.mjs,target=/installer.mjs,readonly",'--entrypoint','node',$image,'/installer.mjs','/candidate','--replace-existing','--confirm-quiesced')
  $original = ($result | ConvertFrom-Json).original
  if (!$original -or !$original.StartsWith('/data/dsh/.story-writing-backups/')) { throw 'Skill backup not confirmed.' }
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
  $deadline = [DateTime]::UtcNow.AddMinutes(3)
  do { $health = (Docker @('inspect','--format','{{.State.Health.Status}}','ai-gateway-harness')).Trim(); if ($health -eq 'healthy') { break }; Start-Sleep -Seconds 3 } while ([DateTime]::UtcNow -lt $deadline)
  if ($health -ne 'healthy') { throw 'Harness did not become healthy.' }
  $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/story-skill-production-check.mjs')))
  "Updated; backup: $backup; original: $original"
} catch {
  $failure = $_
  try {
    $null = Docker @('compose','--project-directory',$root,'stop','harness')
    if ($original) {
      $restore = 'const fs=require("node:fs");const p=process.argv[1],t="/data/dsh/skills/story-writing";if(!p.startsWith("/data/dsh/.story-writing-backups/")||!p.endsWith("/original"))throw Error("bad path");fs.renameSync(t,p+".candidate");fs.renameSync(p,t)'
      $null = Docker @('run','--rm','--network','none','--user','1000:1000','--mount','type=volume,source=ai-access-gateway_harness-data,target=/data','--entrypoint','node',$image,'-e',$restore,$original)
    }
    $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
  } catch { Write-Warning "Rollback requires attention: $_" }
  throw $failure
}
