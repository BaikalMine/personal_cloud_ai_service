[CmdletBinding()]
param([switch]$Execute)
$ErrorActionPreference='Stop'
$root='C:/ai-access-gateway';$base=Join-Path $root 'docker-compose.yml';$override=Join-Path $root 'docker-compose.override.yml'
$backupRoot=Join-Path $root 'backups';$app='ai-gateway-harness';$users='ai-gateway-harness-users'
$id='qwen4-uncensored:35b-a3b-q6-k';$label='Qwen4 35B A3B Uncensored Q6'
$row=[ordered]@{id=$id;name=$label;contextWindow=65536;maxTokens=8192}
$profilePath='/data/dsh/profiles/web/cordis.patch.yml'
$modelStore='C:/Users/AI-SERVER/.ollama/models'
$import='C:/Work/Models/harness-qwen4-q6/ollama-import.json'
$utf8=[Text.UTF8Encoding]::new($false,$true)
function Must([bool]$ok,[string]$why){if(!$ok){throw $why}}
function Plain([string]$p){Must (!((Get-Item -LiteralPath $p -Force).Attributes -band [IO.FileAttributes]::ReparsePoint)) "Redirected path: $p"}
function Hash([string]$p){(Get-FileHash -LiteralPath $p).Hash.ToLowerInvariant()}
function Json($v){ConvertTo-Json -InputObject $v -Depth 100 -Compress}
function D([string[]]$a){$r=& docker.exe @a;if($LASTEXITCODE){throw "Docker $($a[0]) failed ($LASTEXITCODE)"};($r -join "`n").Trim()}
function Incumbent([string]$n){D @('inspect','--format','{{.Id}} {{.State.StartedAt}}',$n)}
function Protected{(Incumbent 'ai-access-gateway') + (Incumbent $users) + (Incumbent 'ai-gateway-postgres') + (Incumbent 'ai-gateway-harness-ultra') + (Incumbent 'ai-gateway-harness-retention')}
function Catalog($cfg){$cfg.services.harness.environment.HARNESS_MODELS|ConvertFrom-Json -AsHashtable -NoEnumerate}
function ProfileState([string]$marker){
    $code=@'
const fs=require('node:fs');const yaml=require('yaml');const p=yaml.parse(fs.readFileSync(process.argv[1],'utf8'));
const models=p.find(x=>x.id==='llm-pi-ai').config.providers['ollama-local'].models;
console.log(JSON.stringify({default:p.find(x=>x.id==='agent-default-model').config.model,
  entries:models.filter(x=>x.id===process.argv[2]), others:models.filter(x=>x.id!==process.argv[2])}));
'@
    D @('exec','-w','/opt/harness',$app,'node','-e',$code,$profilePath,$marker)|ConvertFrom-Json -AsHashtable
}
function Idle{
    $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
    Must ((D @('exec','-e','PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000','ai-gateway-postgres','psql','-X','-qAt','-v','ON_ERROR_STOP=1','-U','ai_gateway','-d','ai_gateway','-c',$sql)) -ceq '0') 'GPU work active; admin Harness was not restarted'
}
function Swap([string]$from,[string]$expected){
    Plain $override;Plain $from;Must ((Hash $override) -ceq $expected) 'Compose changed concurrently'
    $tmp=Join-Path $root ('.harness-qwen4-'+[guid]::NewGuid().ToString('N')+'.tmp')
    try{[IO.File]::Copy($from,$tmp,$false);Set-Acl -LiteralPath $tmp -AclObject (Get-Acl -LiteralPath $override);[IO.File]::Replace($tmp,$override,[NullString]::Value)}
    finally{if([IO.File]::Exists($tmp)){[IO.File]::Delete($tmp)}}
}
function StartAdmin{
    $null=D ($ops+@('up','-d','--no-deps','--no-build','--pull','never','--wait','--wait-timeout','90','harness'))
    Must ((D @('inspect','--format','{{.Image}} {{.State.Health.Status}}',$app)) -ceq "$appImage healthy") 'Unexpected admin Harness image or readiness'
}

foreach($p in @($root,$base,$override,$backupRoot,$import)){Plain $p}
$installed=Get-Content -Raw -LiteralPath $import|ConvertFrom-Json -AsHashtable
Must ($installed.status -ceq 'registered' -and $installed.model -ceq $id -and $installed.architecture -ceq 'qwen4exp' -and
    $installed.quantization -ceq 'Q6_K' -and $installed.vision -and $installed.context -eq 65536) 'Qwen4 registration proof missing'
foreach($rel in $installed.manifests){
    Must ($rel -cmatch '^manifests(?:-v2)?\\(?:registry\.ollama\.ai|ollama\.com)\\library\\qwen4-uncensored\\35b-a3b-q6-k$') 'Unexpected model manifest path'
    $path=Join-Path $modelStore $rel;Plain $path
    $ref=Get-Content -Raw -LiteralPath $path|ConvertFrom-Json -AsHashtable
    foreach($d in @($installed.files.Values)){Must (@($ref.layers|Where-Object digest -ceq $d).Count -eq 1) 'Installed model no longer matches weights and projector'}
}
$oldSha=Hash $override
$before=Get-Content -Raw -LiteralPath $override|ConvertFrom-Json -AsHashtable
$after=Get-Content -Raw -LiteralPath $override|ConvertFrom-Json -AsHashtable
$models=Catalog $before
Must ($models.Count -gt 0 -and !@($models|Where-Object id -ceq $id).Count) 'Model already configured or missing existing admin catalog'
$after.services.harness.environment.HARNESS_MODELS=Json ($models+@($row))
$appImage=D @('inspect','--format','{{.Image}}',$app)
Must ((D @('inspect','--format','{{.State.Health.Status}}',$app)) -ceq 'healthy') 'Admin Harness is not healthy'
$oldState=ProfileState $id
Must (@($oldState.entries).Count -eq 0) 'Persisted Harness config already offers the model'
$baseline=Protected
$compose=@('compose','--project-directory',$root,'-p','ai-access-gateway','-f',$base)
$ops=$compose+@('-f',$override)
$null=D ($ops+@('config','-q'))
Idle
if(!$Execute){'Preflight passed: only the admin model catalog will change.';return}

$backup=Join-Path $backupRoot ('harness-qwen4-q6-'+[datetime]::UtcNow.ToString('yyyyMMddTHHmmssfffZ'))
$null=New-Item -Path $backup -ItemType Directory
$oldConf=Join-Path $backup 'previous-compose.override.yml';$newConf=Join-Path $backup 'candidate-compose.override.yml';$oldProfile=Join-Path $backup 'cordis.patch.yml'
[IO.File]::Copy($override,$oldConf,$false);Set-Acl -LiteralPath $oldConf -AclObject (Get-Acl -LiteralPath $override)
Must ((Hash $oldConf) -ceq $oldSha) 'Compose snapshot differs'
$null=D @('cp',"${app}:$profilePath",$oldProfile)
Set-Acl -LiteralPath $oldProfile -AclObject (Get-Acl -LiteralPath $override)
$profileSha=Hash $oldProfile
[IO.File]::WriteAllText($newConf,($after|ConvertTo-Json -Depth 100),$utf8)
Set-Acl -LiteralPath $newConf -AclObject (Get-Acl -LiteralPath $override)
$confOld=D ($ops+@('config','--format','json'))|ConvertFrom-Json -AsHashtable
$confNew=D ($compose+@('-f',$newConf,'config','--format','json'))|ConvertFrom-Json -AsHashtable
Must ($confNew.services.harness.environment.HARNESS_MODELS -ceq $after.services.harness.environment.HARNESS_MODELS) 'New admin catalog did not resolve'
$confNew.services.harness.environment.HARNESS_MODELS=$confOld.services.harness.environment.HARNESS_MODELS
Must ((Json $confOld) -ceq (Json $confNew)) 'Candidate would modify unrelated Compose settings'
$changed=$false
try {
    Idle
    Must ((Protected) -ceq $baseline -and (Hash $override) -ceq $oldSha) 'Live baseline changed during preparation'
    Swap $newConf $oldSha;$changed=$true
    StartAdmin
    $state=ProfileState $id
    Must ($state.default -ceq $oldState.default -and (Json $state.others) -ceq (Json $oldState.others) -and
        @($state.entries).Count -eq 1 -and $state.entries[0].name -ceq $label -and
        $state.entries[0].contextWindow -eq $row.contextWindow -and $state.entries[0].maxTokens -eq $row.maxTokens -and (Protected) -ceq $baseline) 'Harness catalog or protected services changed unexpectedly'
    $record=[ordered]@{status='added';audience='admin';model=$row;effective_default=$state.default;rollback=$backup;
        previous_compose_sha256=$oldSha;previous_profile_sha256=$profileSha;runtime_model_generated=$false;checked_utc=[DateTimeOffset]::UtcNow.ToString('o')}
    [IO.File]::WriteAllText((Join-Path $backup 'receipt.json'),(Json $record),$utf8)
    $record|ConvertTo-Json -Depth 7 -Compress
}catch{
    $why=$_.Exception.Message
    if($changed){
        $null=D ($ops+@('stop','-t','45','harness'))
        Swap $oldConf (Hash $newConf)
        Must ((Hash $oldProfile) -ceq $profileSha) 'Profile backup changed'
        $restorer=(Resolve-Path (Join-Path $PSScriptRoot 'restore-harness-model-profile.mjs')).Path
        $null=D @('run','--rm','--pull','never','--network','none','--user','1000:1000','--entrypoint','node',
            '--mount','type=volume,source=ai-access-gateway_harness-data,target=/data',
            '--mount',"type=bind,source=$oldProfile,target=/restore/cordis.patch.yml,readonly",'--mount',"type=bind,source=$restorer,target=/restore.mjs,readonly",$appImage,'/restore.mjs')
        StartAdmin
        throw "Admin Harness restored after Qwen4 setup failed: $why"
    }
    throw
}
