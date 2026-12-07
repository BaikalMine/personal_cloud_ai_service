$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root ('backups/harness-reader-markdown-' + [DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss'))
$oldAdmin='ai-gateway-harness-mobile-files:preview'; $oldUsers='ai-gateway-harness-users-chat-memory:preview'
$admin='ai-gateway-harness-markdown:preview'; $users='ai-gateway-harness-users-markdown:preview'
function Docker([string[]]$args2) { $out=& docker.exe @args2; if($LASTEXITCODE -ne 0){throw "Docker failed: $($args2[0])"}; return ($out -join "`n") }
function Idle {
  $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
  $check='fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error();const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
  $null=Docker @('exec','ai-gateway-harness-users','node','-e',$check)
}
function Healthy {
  $end=[DateTime]::UtcNow.AddMinutes(3)
  do { $s=(Docker @('inspect','--format','{{.State.Health.Status}}','ai-gateway-harness','ai-gateway-harness-users')) -split "`n"; if(@($s | Where-Object {$_ -ne 'healthy'}).Count -eq 0){return}; Start-Sleep -Seconds 3 } while([DateTime]::UtcNow -lt $end)
  throw 'Harness readiness failed.'
}
$cfg=Get-Content -Raw -LiteralPath $file | ConvertFrom-Json -AsHashtable
if($cfg.services.harness.image -ne $oldAdmin -or $cfg.services.'harness-users'.image -ne $oldUsers -or (Docker @('inspect','--format','{{.Config.Image}}','ai-gateway-harness')).Trim() -ne $oldAdmin -or (Docker @('inspect','--format','{{.Config.Image}}','ai-gateway-harness-users')).Trim() -ne $oldUsers){throw 'Unexpected production baseline.'}
if((Docker @('image','inspect','--format','{{.Id}}',$admin)).Trim() -ne 'sha256:9187af5460b339d635a5848aa9d74501c697c52cf33a4712ab3ba5865713fb55' -or (Docker @('image','inspect','--format','{{.Id}}',$users)).Trim() -ne 'sha256:6d7afcb381a73d9599c70fcd6ec78ad24e7adb4482aa519cd8d4d69579cd6d64'){throw 'Candidate image changed.'}
Idle
$protected=Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-harness-ultra','ai-gateway-postgres','ai-gateway-harness-retention')
$null=New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
try {
  Idle
  $cfg.services.harness.image=$admin; $cfg.services.'harness-users'.image=$users
  [IO.File]::WriteAllText($file,($cfg | ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
  $null=Docker @('compose','--project-directory',$root,'config','-q')
  $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users')
  Healthy
  $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/story-skill-production-check.mjs')))
  if((Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-harness-ultra','ai-gateway-postgres','ai-gateway-harness-retention')) -cne $protected){throw 'Protected service changed.'}
  "Updated. Config backup: $backup"
} catch {
  $failure=$_
  try { Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force; $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users'); Healthy }
  catch { Write-Warning "Rollback requires attention: $_" }
  throw $failure
}
