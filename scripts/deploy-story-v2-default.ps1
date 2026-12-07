[CmdletBinding()]
param([switch]$Execute)
$ErrorActionPreference='Stop'
$root='C:/ai-access-gateway';$active=Join-Path $root 'docker-compose.override.yml'
$tools=(Resolve-Path (Join-Path $PSScriptRoot '../integrations/harness/tools')).Path
$tool=Join-Path $tools 'story-default-policy.mjs';$smoke=Join-Path $tools 'story-m1-web-smoke.mjs'
$admin='ai-gateway-harness';$volume='ai-access-gateway_harness-data'
$v2='/data/dsh/skills/story-writing-v2';$legacy='/data/dsh/skills/story-writing'
$v2OriginalSha='0d6983a7012136dcb459ec3686b6b526feb0be40a1040fca83e70dc06106d45f'
$utf8=[Text.UTF8Encoding]::new($false,$true)
function Must([bool]$ok,$why){if(!$ok){throw $why}}
function Hash([string]$p){(Get-FileHash -LiteralPath $p).Hash.ToLowerInvariant()}
function Canon($o){ConvertTo-Json -InputObject $o -Depth 100 -Compress}
function Json([string]$p){Get-Content -LiteralPath $p -Raw|ConvertFrom-Json -AsHashtable}
function Plain([string]$p){Must (!((Get-Item -LiteralPath $p -Force).Attributes -band [IO.FileAttributes]::ReparsePoint)) 'Unexpected redirected deployment path'}
function D([string[]]$a){$r=& docker.exe @a;if($LASTEXITCODE){throw "Docker operation failed: $($a[0])"};($r -join "`n").Trim()}
function Compose([string[]]$a){D ($ops+$a)}
function Protected{D @('inspect','--format','{{.Name}} {{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-harness-users','ai-gateway-postgres','ai-gateway-harness-ultra','ai-gateway-harness-retention')}
function Idle{
    $idle=Get-Content -LiteralPath (Join-Path $tools 'idle-check.mjs') -Raw
    $null=D @('exec',$admin,'node','--input-type=module','-e',$idle)
    $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
    Must ((D @('exec','-e','PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000','ai-gateway-postgres','psql','-X','-qAt','-v','ON_ERROR_STOP=1','-U','ai_gateway','-d','ai_gateway','-c',$sql)) -ceq '0') 'GPU work active; admin restart deferred'
}
function ReplaceConfig([string]$from,[string]$expected){
    Plain $active;Plain $from;Must ((Hash $active) -ceq $expected) 'Concurrent Compose change'
    $t=Join-Path $root ('.story-default-'+[guid]::NewGuid().ToString('N'))
    try{[IO.File]::Copy($from,$t,$false);Set-Acl -LiteralPath $t -AclObject (Get-Acl -LiteralPath $active);[IO.File]::Replace($t,$active,[NullString]::Value)}
    finally{if([IO.File]::Exists($t)){[IO.File]::Delete($t)}}
}
function StartAdmin{
    $null=Compose @('up','-d','--no-deps','--no-build','--pull','never','--wait','--wait-timeout','90','harness')
    Must ((D @('inspect','--format','{{.Image}} {{.State.Health.Status}}',$admin)) -ceq "$imageId healthy") 'Admin Harness is not ready'
}
function InstallLegacy([string]$action,[string]$expected){
    $null=D @('run','--rm','--network','none','--pull','never','--user','1000:1000','--entrypoint','node',
        '--mount',"type=volume,source=$volume,target=/data",
        '--mount',"type=bind,source=$release,target=/release,readonly",'--mount',"type=bind,source=$tool,target=/policy.mjs,readonly",
        $imageId,'/policy.mjs',$action,$expected)
}
function Tree([string]$path){
    Plain $path
    $rows=[ordered]@{}
    foreach($p in Get-ChildItem -LiteralPath $path -Recurse -Force | Sort-Object FullName){
        Plain $p.FullName
        if(!$p.PSIsContainer){$rows[[IO.Path]::GetRelativePath($path,$p.FullName).Replace('\','/')]=Hash $p.FullName}
    }
    return ,$rows
}
foreach($p in @($root,$active,(Join-Path $root 'backups'),$tool,$smoke)){Plain $p}
$config=Json $active;$initialSha=Hash $active
$mount=@($config.services.harness.volumes|Where-Object target -ceq $v2)
Must ($mount.Count -eq 1 -and $mount[0].read_only -and $mount[0].bind.create_host_path -eq $false -and
    $config.services.harness.environment.HARNESS_STORY_M1 -ceq 'admin-v2') 'Expected installed admin-only Story V2 mount'
$source=[IO.Path]::GetFullPath($mount[0].source)
Must ($source.Replace('\','/') -cmatch '^C:/ai-access-gateway/backups/story-m1-admin-v2-[0-9-]+/story-writing-v2$') 'Unexpected V2 source'
$v2Tree=Tree $source
Must ($v2Tree.Count -eq 19 -and $v2Tree['SKILL.md'] -ceq $v2OriginalSha) 'Installed Story V2 differs from approved source'
$imageId=D @('image','inspect','--format','{{.Id}}',$config.services.harness.image)
Must ((D @('inspect','--format','{{.Image}} {{.State.Health.Status}} {{range .Mounts}}{{if eq .Destination "/data"}}{{.Name}}{{end}}{{end}}',$admin)) -ceq "$imageId healthy $volume") 'Admin Harness baseline differs'
$hookCheck='const s=require("node:fs").readFileSync(require.resolve("@deepseek-ai/dsh-agent-loop"),"utf8");console.log(s.includes("agent/story-prepare-step")&&s.includes("agent/story-volatile-context")?"on":"off")'
$checkpoint=D @('exec','-w','/opt/harness',$admin,'node','-e',$hookCheck)
Must ($checkpoint -cin @('on','off')) 'Unknown checkpoint overlay state'
$baseline=Protected
$compose=@('compose','--project-directory',$root,'-p','ai-access-gateway','-f',(Join-Path $root 'docker-compose.yml'))
$ops=$compose+@('-f',$active)
Idle
$lock=[IO.File]::Open((Join-Path $root 'backups/story-default.lock'),[IO.FileMode]::OpenOrCreate,[IO.FileAccess]::Write,[IO.FileShare]::None)
$release=Join-Path $root ('backups/story-v2-default-'+[DateTime]::UtcNow.ToString('yyyyMMddTHHmmssfffZ'))
$stopped=$false;$retagged=$false;$configChanged=$false
try {
    $null=New-Item -Path $release -ItemType Directory
    Set-Acl -LiteralPath $release -AclObject (Get-Acl -LiteralPath $root)
    $before=Join-Path $release 'previous-compose.override.yml';$after=Join-Path $release 'candidate-compose.override.yml'
    [IO.File]::Copy($active,$before,$false);Set-Acl -LiteralPath $before -AclObject (Get-Acl -LiteralPath $active)
    Must ((Hash $before) -ceq $initialSha) 'Compose backup differs'
    $oldLegacy=Join-Path $release 'legacy-original';$newLegacy=Join-Path $release 'legacy-candidate'
    $newV2=Join-Path $release 'story-writing-v2'
    $null=D @('cp',"${admin}:$legacy",$oldLegacy)
    $legacyTree=Tree $oldLegacy
    Must ($legacyTree.Contains('SKILL.md')) 'Existing legacy skill entry missing'
    Copy-Item -LiteralPath $oldLegacy -Destination $newLegacy -Recurse
    Copy-Item -LiteralPath $source -Destination $newV2 -Recurse
    $policy=D @('run','--rm','--network','none','--pull','never','--entrypoint','node',
        '--mount',"type=bind,source=$release,target=/release",'--mount',"type=bind,source=$tool,target=/policy.mjs,readonly",
        $imageId,'/policy.mjs','prepare')|ConvertFrom-Json -AsHashtable
    $v2After=Tree $newV2;$legacyAfter=Tree $newLegacy
    Must ($policy.v2.modelInvocable -and !$policy.old.modelInvocable -and $policy.v2.userInvocable -and $policy.old.userInvocable -and
        $policy.v2.sha256 -ceq $v2After['SKILL.md'] -and $policy.old.sha256 -ceq $legacyAfter['SKILL.md']) 'Candidate policy differs'
    $v2After['SKILL.md']=$v2Tree['SKILL.md'];$legacyAfter['SKILL.md']=$legacyTree['SKILL.md']
    Must ((Canon $v2After) -ceq (Canon $v2Tree) -and (Canon $legacyAfter) -ceq (Canon $legacyTree)) 'Skill references changed'
    $mount[0].source=$newV2.Replace('\','/')
    [IO.File]::WriteAllText($after,(Canon $config),$utf8)
    Set-Acl -LiteralPath $after -AclObject (Get-Acl -LiteralPath $active)
    $afterSha=Hash $after
    $oldCfg=Compose @('config','--format','json')|ConvertFrom-Json -AsHashtable
    $newCfg=D ($compose+@('-f',$after,'config','--format','json'))|ConvertFrom-Json -AsHashtable
    $oldBind=@($oldCfg.services.harness.volumes|Where-Object target -ceq $v2)
    $newBind=@($newCfg.services.harness.volumes|Where-Object target -ceq $v2)
    Must ($oldBind.Count -eq 1 -and $newBind.Count -eq 1 -and $newBind[0].read_only -and
        $newBind[0].source.Replace('\','/') -ieq $newV2.Replace('\','/')) 'Prepared V2 mount differs'
    $newBind[0].source=$oldBind[0].source
    Must ((Canon $oldCfg) -ceq (Canon $newCfg)) 'Unrelated Compose changes'
    $qa=D @('run','--rm','--network','none','--pull','never','--memory','1g','--entrypoint','node',
        '-e','STORY_QA_ISOLATED=true','-e','STORY_QA_DEFAULT_V2=true','-e',"STORY_QA_EXPECT_CHECKPOINT=$checkpoint",'-e','HARNESS_STORY_M1=admin-v2','-e','HARNESS_WORKSPACE=/workspace',
        '-e','HARNESS_MODEL_URL=http://127.0.0.1:1/v1','-e','DSH_HOME=/data/dsh',
        '--tmpfs','/data:rw,exec,nosuid,nodev,size=128m,uid=1000,gid=1000','--tmpfs','/workspace:rw,nosuid,nodev,size=32m,uid=1000,gid=1000',
        '--tmpfs','/tmp:rw,exec,nosuid,nodev,mode=1777,size=128m',
        '--mount',"type=bind,source=$newV2,target=/qa-skills/story-writing-v2,readonly",
        '--mount',"type=bind,source=$newLegacy,target=/qa-a1/story-writing,readonly",
        '--mount',"type=bind,source=$smoke,target=/story-web-smoke.mjs,readonly",$imageId,'/story-web-smoke.mjs')|ConvertFrom-Json -AsHashtable
    Must ($qa.modelCatalogV2 -and $qa.modelInvokedV2 -and $qa.legacyManual -and $qa.parallelIsolation -and !$qa.projectionPersisted) 'Isolated native tool did not confirm the routing policy'
    $result=[ordered]@{status='isolated-pass';admin_only=$true;model_default='story-writing-v2';legacy_manual='story-writing';live_changed=$false;
        image=$imageId;checkpoint_overlay=$checkpoint;qa=$qa;policy=$policy;before_compose_sha256=$initialSha;after_compose_sha256=$afterSha;rollback=$release}
    if(!$Execute){$result|ConvertTo-Json -Compress -Depth 10;return}

    Idle
    Must ((Hash $active) -ceq $initialSha -and (Protected) -ceq $baseline -and
        (((D @('exec',$admin,'sha256sum',"$legacy/SKILL.md")) -split '\s+')[0]) -ceq $legacyTree['SKILL.md']) 'Live baseline changed during preparation'
    $null=Compose @('stop','-t','45','harness');$stopped=$true
    InstallLegacy 'install-legacy-policy' $legacyTree['SKILL.md'];$retagged=$true
    ReplaceConfig $after $initialSha;$configChanged=$true
    StartAdmin
    $installed=Get-Content -LiteralPath $tool -Raw|& docker.exe exec -i $admin node --input-type=module - check
    Must ($LASTEXITCODE -eq 0) 'Live skill provider verification failed'
    $actual=$installed|ConvertFrom-Json -AsHashtable
    Must ($actual['story-writing-v2'].sha256 -ceq $policy.v2.sha256 -and $actual['story-writing'].sha256 -ceq $policy.old.sha256 -and
        (Protected) -ceq $baseline) 'Changed skill bytes or protected service identity'
    $result.status='deployed';$result.live_changed=$true;$result.catalog=$actual;$result.checked_utc=[DateTimeOffset]::UtcNow.ToString('o')
    $receipt=Join-Path $release 'receipt.json';[IO.File]::WriteAllText($receipt,(Canon $result),$utf8)
    $result.receipt=$receipt
    $result|ConvertTo-Json -Compress -Depth 10
}catch{
    $why=$_.Exception.Message
    if($stopped){
        $null=Compose @('stop','-t','45','harness')
        if($configChanged){ReplaceConfig $before $afterSha}
        if($retagged){InstallLegacy 'restore-legacy-policy' $policy.old.sha256}
        StartAdmin
    }
    throw "Story Writing V2 activation stopped: $why. Rollback files: $release"
}finally{$lock.Dispose()}
