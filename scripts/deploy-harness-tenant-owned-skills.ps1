[CmdletBinding()]
param([switch]$Execute)
$ErrorActionPreference='Stop'
$root='C:/ai-access-gateway';$active=Join-Path $root 'docker-compose.override.yml'
$source=(Resolve-Path (Join-Path $PSScriptRoot '../integrations/harness-users')).Path
$fixture=Join-Path $source 'skill-isolation.test.mjs'
$manager='ai-gateway-harness-users'
$oldTag='ai-gateway-harness-users:0.2.3-alpha.3-compaction-retry-r1'
$oldId='sha256:8f483887a797c9e42cb0829ec9c14916a036b52855d20d6ca379afeeb6d0b6b9'
$image='ai-gateway-harness-users:0.2.3-alpha.3-tenant-owned-skills-r1'
$utf8=[Text.UTF8Encoding]::new($false,$true)
function Must([bool]$ok,$why){if(!$ok){throw $why}}
function Hash([string]$p){(Get-FileHash -LiteralPath $p).Hash.ToLowerInvariant()}
function Canon($o){ConvertTo-Json -InputObject $o -Depth 100 -Compress}
function Json([string]$p){Get-Content -LiteralPath $p -Raw|ConvertFrom-Json -AsHashtable}
function D([string[]]$a){$r=& docker.exe @a;if($LASTEXITCODE){throw "Docker operation failed: $($a[0])"};($r -join "`n").Trim()}
function Compose([string[]]$a){D ($ops+$a)}
function Protected{D @('inspect','--format','{{.Name}} {{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-harness','ai-gateway-postgres','ai-gateway-harness-ultra','ai-gateway-harness-retention')}
function Idle{
    $probe='fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok||((await r.json()).running!==0))throw Error("Users tasks active or idle check unavailable");}).catch(e=>{console.error(e.message);process.exitCode=1;})'
    $null=D @('exec',$manager,'node','-e',$probe)
}
function ReplaceConfig($from,$expected){
    Must ((Hash $active) -ceq $expected) 'Concurrent Compose change'
    $t=Join-Path $root ('.tenant-skills-'+[guid]::NewGuid().ToString('N'))
    try{[IO.File]::Copy($from,$t,$false);Set-Acl -LiteralPath $t -AclObject (Get-Acl -LiteralPath $active);[IO.File]::Replace($t,$active,[NullString]::Value)}
    finally{if([IO.File]::Exists($t)){[IO.File]::Delete($t)}}
}
function StartManager($expected){
    $null=Compose @('up','-d','--no-deps','--no-build','--pull','never','--wait','--wait-timeout','90','harness-users')
    Must ((D @('inspect','--format','{{.Image}} {{.State.Health.Status}}',$manager)) -ceq "$expected healthy") 'Users Harness is not healthy'
}

$initial=Hash $active;$cfg=Json $active
Must ($cfg.services['harness-users'].image -cin @($oldId,$oldTag) -and
    (D @('image','inspect','--format','{{.Id}}',$oldTag)) -ceq $oldId -and
    (D @('inspect','--format','{{.Image}} {{.State.Health.Status}}',$manager)) -ceq "$oldId healthy") 'Unexpected Users Harness baseline'
$mounts=D @('inspect','--format','{{json .Mounts}}',$manager)|ConvertFrom-Json -AsHashtable
Must (!@($mounts|Where-Object {$_.Name -eq 'ai-access-gateway_harness-data' -or $_.Destination -like '*story-writing*'}).Count) 'Admin skill or admin data is mounted in Users Harness'
$baseline=Protected
$compose=@('compose','--project-directory',$root,'-p','ai-access-gateway','-f',(Join-Path $root 'docker-compose.yml'))
$ops=$compose+@('-f',$active)
$null=D @('build','--quiet','--network','none','--pull=false','--build-arg',"BASE_IMAGE=$oldTag",'-f',(Join-Path $source 'tenant-owned-skills.Dockerfile'),'-t',$image,$source)
$newId=D @('image','inspect','--format','{{.Id}}',$image)
$qaName='harness-tenant-skills-'+[guid]::NewGuid().ToString('N').Substring(0,12)
try{
    $null=D @('run','-d','--rm','--name',$qaName,'--pull','never','--network','none','--read-only','--memory','2g','--pids-limit','256',
        '--tmpfs','/tmp:rw,exec,nosuid,nodev,size=256m','--tmpfs','/data:rw,exec,nosuid,nodev,size=128m','--tmpfs','/workspace:rw,nosuid,nodev,size=128m',
        '-e',('HARNESS_TENANT_KEY='+('s'*64)),'-e','STORY_SKILL_ISOLATION_QA=true','-e','HARNESS_PUBLIC_URL=http://127.0.0.1:8096/harness/',
        '-e','HARNESS_GATEWAY_URL=http://127.0.0.1:8099','-e','HARNESS_TEST_DIAGNOSTICS=true','-e','HARNESS_MODELS=[{"id":"fixture-model","name":"Fixture Model"}]',
        '--mount',"type=bind,source=$fixture,target=/test.mjs,readonly",'--entrypoint','node',$image,'/opt/harness-users/server.mjs')
    Start-Sleep -Seconds 1
    $proof=D @('exec',$qaName,'node','/test.mjs')|ConvertFrom-Json -AsHashtable
    Must ($proof.cleanCatalogsEmpty -and $proof.ownerCanAddSkill -and $proof.otherTenantCannotSeeSkill -and $proof.modelCalls -eq 0) 'Synthetic users skill isolation did not pass'
}catch{& docker.exe logs --tail 35 $qaName;throw}
finally{& docker.exe stop $qaName 2>$null|Out-Null}
if(!$Execute){[ordered]@{status='isolated-pass';users_image=$newId;qa=$proof;live_changed=$false}|ConvertTo-Json -Depth 6 -Compress;return}

Idle
$backup=Join-Path $root ('backups/harness-tenant-owned-skills-'+[DateTime]::UtcNow.ToString('yyyyMMddTHHmmssfffZ'))
$null=New-Item -Path $backup -ItemType Directory
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
$before=Join-Path $backup 'previous-compose.override.yml';$after=Join-Path $backup 'candidate-compose.override.yml'
[IO.File]::Copy($active,$before,$false)
Must ((Hash $before) -ceq $initial) 'Compose changed during staging'
$cfg.services['harness-users'].image=$image
[IO.File]::WriteAllText($after,(Canon $cfg),$utf8)
foreach($p in @($before,$after)){Set-Acl -LiteralPath $p -AclObject (Get-Acl -LiteralPath $active)}
$candidateHash=Hash $after
$oldCfg=Compose @('config','--format','json')|ConvertFrom-Json -AsHashtable
$newCfg=D ($compose+@('-f',$after,'config','--format','json'))|ConvertFrom-Json -AsHashtable
Must ($newCfg.services['harness-users'].image -ceq $image) 'Candidate image did not resolve'
$newCfg.services['harness-users'].image=$oldCfg.services['harness-users'].image
Must ((Canon $oldCfg) -ceq (Canon $newCfg)) 'Unrelated Compose changes'
$changed=$false
try{
    Idle
    Must ((Protected) -ceq $baseline -and (Hash $active) -ceq $initial) 'Concurrent production change'
    ReplaceConfig $after $initial;$changed=$true
    StartManager $newId
    Must ((Protected) -ceq $baseline) 'An unrelated service changed'
    $result=[ordered]@{status='deployed';users_image=$newId;previous_users_image=$oldId;qa=$proof;rollback=$backup;
        before_compose_sha256=$initial;after_compose_sha256=$candidateHash;checked_utc=[DateTimeOffset]::UtcNow.ToString('o')}
    $receipt=Join-Path $backup 'receipt.json'
    [IO.File]::WriteAllText($receipt,(Canon $result),$utf8)
    $result.receipt=$receipt
    $result|ConvertTo-Json -Depth 10 -Compress
}catch{
    $why=$_.Exception.Message
    if($changed){ReplaceConfig $before $candidateHash;StartManager $oldId}
    throw "Users skill isolation deployment stopped: $why. Rollback files: $backup"
}
