param(
  [Parameter(Mandatory)][ValidateSet('Install','Rollback')][string]$Action,
  [string]$ReleaseDir
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$admin = 'ai-gateway-harness'
$active = Join-Path $root 'docker-compose.override.yml'
$primary = Join-Path $root 'docker-compose.yml'
$base = 'sha256:518308115c2dd60ec7425831a95bbd4e8c004c92906bd31bef69d24f6ee5c194'
$candidate = 'sha256:3748402f08e5159076b0ba0e40773cf3c5f5ab4aa1e5d2a2892011803281314d'
$target = '/data/dsh/skills/story-writing-v2'
$tool = Get-Content -Raw -LiteralPath (Join-Path $repo 'integrations/harness/tools/verify-story-m1-profile.mjs')
$oldSkill = 'const fs=require("node:fs"),c=require("node:crypto");for(const n of ["story-writing","story-writing-local"]){const d="/data/dsh/skills/"+n;if(!fs.existsSync(d)){console.log(n+":absent");continue}const h=c.createHash("sha256");for(const p of fs.readdirSync(d,{recursive:true}).sort()){const s=fs.lstatSync(d+"/"+p);h.update(p+"\0");if(s.isFile())h.update(fs.readFileSync(d+"/"+p));else if(s.isSymbolicLink())h.update(fs.readlinkSync(d+"/"+p));}console.log(n+":"+h.digest("hex"))}'

function Docker([string[]]$Arguments) {
  $result = & docker.exe @Arguments
  if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($Arguments[0])" }
  $result -join "`n"
}
function Compose([string[]]$Arguments) { Docker (@('compose','--project-directory',$root) + $Arguments) }
function ImageNow { (Docker @('inspect','--format','{{.Image}}',$admin)).Trim() }
function Sha($Path) { (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLowerInvariant() }
function Json($Object) { ConvertTo-Json -InputObject $Object -Compress -Depth 100 }
function Protected {
  $output = Docker @('ps','-q','--filter','label=com.docker.compose.project=ai-access-gateway')
  $ids = @($output -split "`n" | Where-Object {$_})
  (Docker (@('inspect','--format','{{.Name}} {{.Id}} {{.Image}} {{.State.StartedAt}}') + $ids)) -split "`n" |
    Where-Object { -not $_.StartsWith('/ai-gateway-harness ') } | Sort-Object
}
function Idle {
  $idle = Get-Content -Raw -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')
  $null = Docker @('exec',$admin,'node','--input-type=module','-e',$idle)
  $tenant = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error();process.exit((await r.json()).running===0?0:2)}).catch(()=>process.exit(1))'
  $null = Docker @('exec','ai-gateway-harness-users','node','-e',$tenant)
  $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
  if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') {
    throw 'GPU work is active: Story release deferred.'
  }
}
function Health($Expected) {
  if ((ImageNow) -cne $Expected) { throw 'Unexpected running admin image.' }
  $deadline = [DateTime]::UtcNow.AddMinutes(3)
  do {
    $state = (Docker @('inspect','--format','{{.State.Health.Status}}',$admin)).Trim()
    if ($state -eq 'healthy') { return }
    Start-Sleep -Seconds 2
  } while ([DateTime]::UtcNow -lt $deadline)
  throw 'Admin Harness did not become healthy.'
}
function ReplaceConfig($From) {
  $tmp = Join-Path $root ('docker-compose.story-m1-'+[guid]::NewGuid().ToString('N')+'.tmp')
  Copy-Item -LiteralPath $From -Destination $tmp
  try { [IO.File]::Replace($tmp,$active,[System.Management.Automation.Language.NullString]::Value) }
  finally { if (Test-Path -LiteralPath $tmp) { Remove-Item -LiteralPath $tmp } }
}
function ServiceUp($Expected) {
  $null = Compose @('config','-q')
  $null = Compose @('up','-d','--no-deps','--no-build','--pull','never','harness')
  Health $Expected
}
function Smoke($Kind) {
  $row = $tool | & docker.exe exec -i $admin node --input-type=module - $Kind
  if ($LASTEXITCODE -ne 0) { throw "Admin synthetic check failed: $Kind" }
  $row | ConvertFrom-Json -AsHashtable
}
function RemoveEmptyMountpoint {
  $node = 'const fs=require("node:fs");const p="/data/dsh/skills/story-writing-v2";const s=fs.lstatSync(p,{throwIfNoEntry:false});if(!s)return;if(!s.isDirectory()||fs.readdirSync(p).length)throw Error("V2 mountpoint not empty; not removed");fs.rmdirSync(p)'
  $node = '(async()=>{' + $node + '})()'
  $null = Docker @('exec',$admin,'node','-e',$node)
}

if ($Action -eq 'Rollback') {
  if (-not $ReleaseDir) { throw 'Specify the recorded -ReleaseDir.' }
  $resolved = (Resolve-Path -LiteralPath $ReleaseDir).Path
  $prefix = (Join-Path $root 'backups/story-m1-admin-v2-').Replace('/','\')
  if (-not $resolved.StartsWith($prefix,[StringComparison]::OrdinalIgnoreCase)) { throw 'Not a Story M1 release folder.' }
  $receipt = Get-Content -Raw -LiteralPath (Join-Path $resolved 'receipt.json') | ConvertFrom-Json -AsHashtable
  $saved = Join-Path $resolved 'docker-compose.before.yml'
  if ($receipt.base -cne $base -or $receipt.candidate -cne $candidate -or (Sha $saved) -cne $receipt.beforeSha -or
    (Sha $active) -cne $receipt.afterSha -or (ImageNow) -cne $candidate) { throw 'Config/image changed since this release; no automatic rollback.' }
  Idle
  $protected = @(Protected)
  ReplaceConfig $saved
  ServiceUp $base
  RemoveEmptyMountpoint
  $check = Smoke catalog
  if ($check.catalogV2 -or -not $check.original -or (Json @(Protected)) -cne (Json $protected)) { throw 'Rollback verification failed.' }
  [pscustomobject]@{rolledBack=$true;image=$base;originalStoryWriting=$true;v2Absent=$true;dataPreserved=$true;protectedUnchanged=$true} | ConvertTo-Json -Compress
  exit
}

if ((ImageNow) -cne $base -or (Docker @('image','inspect','--format','{{.Id}}','local/harness-story-m1:admin-v2-candidate')).Trim() -cne $candidate) {
  throw 'Unexpected base or candidate image; no deployment.'
}
Health $base
Idle
$protected = @(Protected)
$skillBefore = Docker @('exec',$admin,'node','-e',$oldSkill)
$null = Docker @('exec',$admin,'node','-e','const fs=require("node:fs"); const d="/data/dsh/skills"; if(fs.realpathSync(d)!==d||fs.lstatSync(d+"/story-writing-v2",{throwIfNoEntry:false}))throw Error("Unexpected skills root or existing V2 path; not replaced")')
$volume = (Docker @('inspect','--format','{{range .Mounts}}{{if and (eq .Destination "/data") (eq .Type "volume")}}{{.Name}}{{end}}{{end}}',$admin)).Trim()
if ($volume -cne 'ai-access-gateway_harness-data') { throw 'Production data mount does not match the expected volume.' }
$rootConfigSha = Sha $active
$ReleaseDir = Join-Path $root ('backups/story-m1-admin-v2-'+[DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss'))
$null = New-Item -ItemType Directory -Path $ReleaseDir
Set-Acl -LiteralPath $ReleaseDir -AclObject (Get-Acl -LiteralPath $root)
$saved = Join-Path $ReleaseDir 'docker-compose.before.yml'
$preview = Join-Path $ReleaseDir 'docker-compose.story-v2.yml'
Copy-Item -LiteralPath $active -Destination $saved
if ((Sha $saved) -cne $rootConfigSha) { throw 'Compose config changed while backing up.' }

$source = Join-Path $repo 'artifacts/story-m1-inbox/B-v2-r3/story-writing-v2'
$record = Get-Content -Raw -LiteralPath (Join-Path $repo 'artifacts/story-m1-inbox/B-preserved-transfer.json') -Encoding utf8 | ConvertFrom-Json -AsHashtable
$skill = Join-Path $ReleaseDir 'story-writing-v2'
Copy-Item -LiteralPath $source -Destination $skill -Recurse
if (@(Get-ChildItem -LiteralPath $skill -Recurse -File -Force).Count -ne 19 -or $record.source_sha256.Count -ne 19) { throw 'Wrong release file count.' }
foreach ($name in $record.source_sha256.Keys) {
  if ($name -cnotmatch '^story-writing/[A-Za-z0-9./_-]+$' -or $name.Split('/') -contains '..') { throw 'Invalid R3 manifest path.' }
  $rel = $name.Substring('story-writing/'.Length)
  $expected = if ($rel -ceq 'SKILL.md') {'0d6983a7012136dcb459ec3686b6b526feb0be40a1040fca83e70dc06106d45f'} elseif ($record.updates.Contains($name)) {
    [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($record.updates[$name]))).ToLowerInvariant()
  } else {$record.source_sha256[$name]}
  if ((Sha (Join-Path $skill $rel)) -cne $expected) { throw "R3 file changed: $rel" }
}
$null = Docker @('run','--rm','--network','none','--read-only','--user','0:0','--mount',"type=volume,source=$volume,target=/source,readonly",'--mount',"type=bind,source=$ReleaseDir,target=/backup",'--entrypoint','/bin/sh',$base,'-ec','tar -C /source/dsh/skills -czf /backup/story-writing.original.tar.gz story-writing && tar -tzf /backup/story-writing.original.tar.gz >/dev/null')

$cfg = Get-Content -Raw -LiteralPath $saved | ConvertFrom-Json -AsHashtable
if ($cfg.services.harness.image -cne $base -or $cfg.services.harness.environment.Contains('HARNESS_STORY_M1')) { throw 'Unexpected admin Compose configuration.' }
$cfg.services.harness.image = $candidate
$cfg.services.harness.environment['HARNESS_STORY_M1'] = 'admin-v2'
if (-not $cfg.services.harness.environment.Contains('HARNESS_WORKSPACE')) { $cfg.services.harness.environment['HARNESS_WORKSPACE'] = '/workspace' }
$cfg.services.harness.volumes = @($cfg.services.harness.volumes | Where-Object {$_}) + @(@{
    type='bind'; source=$skill.Replace('\','/'); target=$target; read_only=$true; bind=@{create_host_path=$false}
})
[IO.File]::WriteAllText($preview,(Json $cfg),[Text.UTF8Encoding]::new($false))
$oldRendered = (Compose @('config','--format','json')) | ConvertFrom-Json -AsHashtable
$newRendered = (Compose @('-f',$primary,'-f',$preview,'config','--format','json')) | ConvertFrom-Json -AsHashtable
$changedServices = @($oldRendered.services.Keys | Where-Object {(Json $oldRendered.services[$_]) -cne (Json $newRendered.services[$_])})
if ($changedServices.Count -ne 1 -or $changedServices[0] -cne 'harness' -or $oldRendered.services.Count -ne $newRendered.services.Count) {
  throw 'Rendered Compose modifies more than the admin Harness.'
}
foreach ($k in $oldRendered.Keys) {
  if ($k -ne 'services' -and (Json $oldRendered[$k]) -cne (Json $newRendered[$k])) { throw "Rendered infrastructure changed: $k" }
}
$baselineAdmin = $oldRendered.services.harness
$nextAdmin = $newRendered.services.harness
foreach ($k in $baselineAdmin.Keys) {
  if ($k -notin @('image','environment','volumes') -and (Json $baselineAdmin[$k]) -cne (Json $nextAdmin[$k])) {
    throw "Unexpected admin service difference: $k"
  }
}
$oldVolumes = @($baselineAdmin.volumes)
$newVolumes = @($nextAdmin.volumes | Where-Object {$_.target -ne $target})
$skillBind = @($nextAdmin.volumes | Where-Object {$_.target -eq $target})
if ((Json $oldVolumes) -cne (Json $newVolumes) -or $skillBind.Count -ne 1 -or -not $skillBind[0].read_only) { throw 'Rendered volume isolation changed.' }
foreach ($k in $baselineAdmin.environment.Keys) {
  if ((Json $baselineAdmin.environment[$k]) -cne (Json $nextAdmin.environment[$k])) { throw "Baseline admin setting changed: $k" }
}
if ($nextAdmin.environment.HARNESS_WORKSPACE -cne '/workspace' -or $nextAdmin.environment.HARNESS_STORY_M1 -cne 'admin-v2') { throw 'Admin opt-in was not rendered.' }

$receipt = [ordered]@{base=$base;candidate=$candidate;beforeSha=$rootConfigSha;afterSha=(Sha $preview);skill=$skill;skillTarget=$target;
  changedServices=@('harness');oldSkillFingerprint=$skillBefore;oldSkillArchiveSha=(Sha (Join-Path $ReleaseDir 'story-writing.original.tar.gz'))}
$receiptPath = Join-Path $ReleaseDir 'receipt.json'
[IO.File]::WriteAllText($receiptPath,(Json $receipt),[Text.UTF8Encoding]::new($false))
Idle
if ((Sha $active) -cne $rootConfigSha -or (ImageNow) -cne $base) { throw 'Production changed while preparing the release.' }
$switched = $false
try {
  ReplaceConfig $preview
  $switched = $true
  ServiceUp $candidate
  if ((Docker @('exec',$admin,'node','-e',$oldSkill)) -cne $skillBefore -or (Json @(Protected)) -cne (Json $protected)) {
    throw 'Original skills or protected services changed.'
  }
  $check = Smoke live
  if ($check.capture -cne 'file_write' -or -not $check.original -or -not $check.plainToolAbsent -or $check.projectionPersisted) {
    throw 'Incomplete production proof.'
  }
  if ((Json @(Protected)) -cne (Json $protected)) { throw 'Protected services changed during the smoke.' }
  $receipt['productionSmoke'] = $check
  $receipt['protectedUnchanged'] = $true
  [IO.File]::WriteAllText($receiptPath,(Json $receipt),[Text.UTF8Encoding]::new($false))
  [pscustomobject]@{deployed=$true;releaseDir=$ReleaseDir;image=$candidate;priorImage=$base;changedServices=@('harness');smoke=$check} | ConvertTo-Json -Compress -Depth 6
} catch {
  $failure = $_
  if ($switched) {
    try {
      if ((Sha $active) -cne $receipt.afterSha) { throw 'Concurrent Compose change; refusing to overwrite it.' }
      ReplaceConfig $saved
      ServiceUp $base
      RemoveEmptyMountpoint
      $check = Smoke catalog
      if ($check.catalogV2 -or -not $check.original) { throw 'Baseline skill catalog did not recover.' }
      Write-Warning "Previous admin image restored. Release files: $ReleaseDir"
    } catch { Write-Warning "Admin rollback needs attention: $($_.Exception.Message)" }
  }
  throw $failure
}
