[CmdletBinding()]
param([switch]$Execute)
$ErrorActionPreference='Stop'
$root='C:/ai-access-gateway';$override=Join-Path $root 'docker-compose.override.yml'
$backupRoot=Join-Path $root 'backups';$app='ai-gateway-harness'
$previousImage='ai-gateway-harness:0.2.3-alpha.3-qwen4-context-r1'
$previousId='sha256:f21dcd836e9427ded009b2ac414be3bc34d4ca39d7296a3a67074212cda17ecf'
$image='ai-gateway-harness:0.2.3-alpha.3-compaction-retry-r1'
$imageId='sha256:27f4c764f22aa9d8c3a71633b4bb7cc1232d51e8c20069770a48b241c95e2b7f'
$volume='ai-access-gateway_harness-data';$profile='/data/dsh/profiles/web/cordis.patch.yml'
$model='qwen4-uncensored:35b-a3b-q6-k';$retired="$model-1m";$extended="$model-256k"
$label='Qwen4 35B A3B Uncensored Q6 (256K)'
$standardContext=131072;$extendedContext=262144;$output=65536
$utf8=[Text.UTF8Encoding]::new($false,$true)
function Must([bool]$ok,[string]$reason){if(!$ok){throw $reason}}
function Plain([string]$path){Must (!((Get-Item -LiteralPath $path -Force).Attributes -band [IO.FileAttributes]::ReparsePoint)) 'Unexpected redirected deployment path'}
function Sha([string]$path){(Get-FileHash -LiteralPath $path).Hash.ToLowerInvariant()}
function Json($value){ConvertTo-Json -InputObject $value -Depth 100 -Compress}
function ReadJson([string]$path){Get-Content -LiteralPath $path -Raw|ConvertFrom-Json -AsHashtable -NoEnumerate}
function D([string[]]$argsList){$result=& docker.exe @argsList;if($LASTEXITCODE){throw "Docker operation failed: $($argsList[0])"};($result -join "`n").Trim()}
function Protected{D @('inspect','--format','{{.Name}} {{.Id}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-harness-users','ai-gateway-postgres','ai-gateway-harness-ultra','ai-gateway-harness-retention')}
function Idle{
    $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
    Must ((D @('exec','-e','PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000','ai-gateway-postgres','psql','-X','-qAt','-v','ON_ERROR_STOP=1','-U','ai_gateway','-d','ai_gateway','-c',$sql)) -ceq '0') 'GPU work active; no Harness switch'
}
function Swap([string]$dest,[string]$source,[string]$expected){
    Plain $dest;Plain $source;Must ((Sha $dest) -ceq $expected) 'Concurrent file change'
    $tmp=Join-Path (Split-Path -Parent $dest) ('.qwen4-'+[guid]::NewGuid().ToString('N'))
    try{[IO.File]::Copy($source,$tmp,$false);Set-Acl -LiteralPath $tmp -AclObject (Get-Acl -LiteralPath $dest);[IO.File]::Replace($tmp,$dest,[NullString]::Value)}
    finally{if([IO.File]::Exists($tmp)){[IO.File]::Delete($tmp)}}
}
function PublishNew([string]$source,[string]$dest){
    $tmp=Join-Path (Split-Path -Parent $dest) ('.qwen4-'+[guid]::NewGuid().ToString('N'))
    try{[IO.File]::Copy($source,$tmp,$false);[IO.File]::Move($tmp,$dest)}
    finally{if([IO.File]::Exists($tmp)){[IO.File]::Delete($tmp)}}
}

$worker=ReadJson 'C:/ProgramData/AI-Inference-Worker/config.json'
$store=[IO.Path]::GetFullPath($worker.INFERENCE_MODEL_DIRECTORY);$ollama=[IO.Path]::GetFullPath($worker.INFERENCE_MODEL_EXECUTABLE)
Must ($worker.INFERENCE_RUNTIME -ceq 'windows-owned' -and $store -ieq 'C:\Users\AI-SERVER\.ollama\models' -and
    "$($worker.INFERENCE_MODEL_CONTEXT_LENGTH)" -ceq '131072' -and "$($worker.INFERENCE_MODEL_FLASH_ATTENTION)" -ceq 'true' -and
    $worker.INFERENCE_MODEL_KV_CACHE_TYPE -ceq 'q8_0') 'Worker configuration differs from the baseline'
$import=ReadJson 'C:/Work/Models/harness-qwen4-q6/ollama-import.json'
$relative=@($import.manifests)
Must ($relative.Count -eq 1 -and $relative[0] -cmatch '^manifests-v2\\(?:registry\.ollama\.ai|ollama\.com)\\library\\qwen4-uncensored\\35b-a3b-q6-k$') 'Unexpected tag layout'
$liveManifest=Join-Path $store $relative[0];$retiredManifest="$liveManifest-1m";$aliasManifest="$liveManifest-256k";$blobs=Join-Path $store 'blobs'
foreach($p in @($root,$backupRoot,$override,$store,$blobs,(Split-Path -Parent $liveManifest),$liveManifest,$retiredManifest,$ollama)){Plain $p}
Must (!(Test-Path -LiteralPath $aliasManifest)) '256K tag already exists'
$manifestSha=Sha $liveManifest;$manifest=ReadJson $liveManifest
foreach($digest in $import.files.Values){Must (@($manifest.layers|Where-Object digest -ceq $digest).Count -eq 1) 'Model or projector reference changed'}
function CheckModelParams($tag,[int]$context){
    $params=@($tag.layers|Where-Object mediaType -ceq 'application/vnd.ollama.image.params')
    Must ($params.Count -eq 1 -and $params[0].digest -cmatch '^sha256:[a-f0-9]{64}$') 'Missing model parameter blob'
    $path=Join-Path $blobs ($params[0].digest.Replace(':','-'));Plain $path
    Must ((Sha $path) -ceq $params[0].digest.Substring(7) -and (Json (ReadJson $path)) -ceq (Json @{num_ctx=$context})) 'Unexpected existing model parameters'
}
CheckModelParams $manifest $standardContext
$retiredSha=Sha $retiredManifest;$oldAlias=ReadJson $retiredManifest
CheckModelParams $oldAlias 1048576
$oldAlias.layers=@($oldAlias.layers|Where-Object mediaType -cne 'application/vnd.ollama.image.params')
$compare=ReadJson $liveManifest;$compare.layers=@($compare.layers|Where-Object mediaType -cne 'application/vnd.ollama.image.params')
Must ((Json $oldAlias) -ceq (Json $compare)) 'Retired alias did not reference the same weights and configuration'

$oldConfSha=Sha $override;$config=ReadJson $override
$models=$config.services.harness.environment.HARNESS_MODELS|ConvertFrom-Json -AsHashtable -NoEnumerate
$row=@($models|Where-Object id -ceq $model)
$retiredRow=@($models|Where-Object id -ceq $retired)
Must ($config.services.harness.image -ceq $previousImage -and $row.Count -eq 1 -and $row[0].contextWindow -eq $standardContext -and
    $row[0].maxTokens -eq $output -and $retiredRow.Count -eq 1 -and $retiredRow[0].contextWindow -eq 1048576 -and
    !@($models|Where-Object id -ceq $extended).Count) 'Existing admin catalog differs'
$retiredRow[0].id=$extended;$retiredRow[0].name=$label;$retiredRow[0].contextWindow=$extendedContext
$config.services.harness.environment.HARNESS_MODELS=Json $models
$config.services.harness.image=$image
Must ((D @('image','inspect','--format','{{.Id}}',$image)) -ceq $imageId -and
    (D @('image','inspect','--format','{{.Id}}',$previousImage)) -ceq $previousId -and
    (D @('inspect','--format','{{.Image}} {{.State.Health.Status}} {{range .Mounts}}{{if eq .Destination "/data"}}{{.Name}}{{end}}{{end}}',$app)) -ceq "$previousId healthy $volume") 'Admin Harness baseline differs'
$protected=Protected
$compose=@('compose','--project-directory',$root,'-p','ai-access-gateway','-f',(Join-Path $root 'docker-compose.yml'))
$ops=$compose+@('-f',$override)
$null=D ($ops+@('config','-q'))
Idle
if(!$Execute){[ordered]@{status='preflight-pass';admin_only=$true;profiles=@($standardContext,$extendedContext);retired=$retired;output=$output}|ConvertTo-Json -Compress;return}

$lock=[IO.File]::Open((Join-Path $backupRoot 'qwen4-context.lock'),[IO.FileMode]::OpenOrCreate,[IO.FileAccess]::Write,[IO.FileShare]::None)
$backup=Join-Path $backupRoot ('harness-qwen4-context-'+[datetime]::UtcNow.ToString('yyyyMMddTHHmmssfffZ'))
$changed='none';$profileTouched=$false;$retiredMoved=$false;$aliasAdded=$false;$appStopped=$false
try{
    $null=New-Item -Path $backup -ItemType Directory
    $oldConf=Join-Path $backup 'previous-compose.override.yml';$newConf=Join-Path $backup 'candidate-compose.override.yml'
    $oldManifest=Join-Path $backup 'standard-model-manifest.json'
    $savedRetired=Join-Path $backup 'retired-1m-manifest.json'
    [IO.File]::Copy($override,$oldConf,$false);[IO.File]::Copy($liveManifest,$oldManifest,$false)
    foreach($p in @($oldConf,$oldManifest)){Set-Acl -LiteralPath $p -AclObject (Get-Acl -LiteralPath $override)}
    $null=D @('cp',"${app}:$profile",(Join-Path $backup 'previous-profile.yml'))
    Set-Acl -LiteralPath (Join-Path $backup 'previous-profile.yml') -AclObject (Get-Acl -LiteralPath $override)
    $profileSha=Sha (Join-Path $backup 'previous-profile.yml')
    [IO.File]::WriteAllText($newConf,(Json $config),$utf8)
    Set-Acl -LiteralPath $newConf -AclObject (Get-Acl -LiteralPath $override)
    Must ((Sha $oldConf) -ceq $oldConfSha -and (Sha $oldManifest) -ceq $manifestSha) 'Snapshot differs'
    $newConfSha=Sha $newConf
    $resolvedOld=D ($ops+@('config','--format','json'))|ConvertFrom-Json -AsHashtable
    $resolvedNew=D ($compose+@('-f',$newConf,'config','--format','json'))|ConvertFrom-Json -AsHashtable
    Must ($resolvedNew.services.harness.image -ceq $image -and $resolvedNew.services.harness.environment.HARNESS_MODELS -ceq (Json $models)) 'New admin configuration did not resolve'
    $resolvedNew.services.harness.image=$resolvedOld.services.harness.image
    $resolvedNew.services.harness.environment.HARNESS_MODELS=$resolvedOld.services.harness.environment.HARNESS_MODELS
    Must ((Json $resolvedNew) -ceq (Json $resolvedOld)) 'Candidate would modify an unrelated Compose setting'

    $catalog=Json $models
    $null=D @('run','--rm','--pull','never','--network','none','--entrypoint','node',$image,'--input-type=module','-e',
        "import {modelPolicy} from '/opt/harness/model-policy.mjs'; if(modelPolicy(JSON.parse(process.argv[1])).length!==5) throw Error('Unexpected validated catalog');",$catalog)

    $scratch=Join-Path $backup 'private-ollama-check'
    $checkBlobs=Join-Path $scratch 'blobs'
    $null=New-Item -Path $checkBlobs -ItemType Directory -Force
    $candidates=@{}
    try {
        foreach($ctx in @($standardContext,$extendedContext)){
            $candidate=ReadJson $oldManifest
            $parameter=@($candidate.layers|Where-Object mediaType -ceq 'application/vnd.ollama.image.params')[0]
            $p=$oldManifest;$newBlob=$null;$digest=$null
            if($ctx -eq $extendedContext){
                $blobData=$utf8.GetBytes((Json @{num_ctx=$ctx}))
                $digest=[Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($blobData)).ToLowerInvariant()
                $parameter.digest="sha256:$digest";$parameter.size=$blobData.Length
                $p=Join-Path $backup "candidate-model-${ctx}.json";[IO.File]::WriteAllText($p,(Json $candidate),$utf8)
                $newBlob=Join-Path $backup "sha256-$digest";[IO.File]::WriteAllBytes($newBlob,$blobData)
                $candidates[$ctx]=@{manifest=$p;blob=$newBlob}
            }
            foreach($ref in @($candidate.config)+@($candidate.layers)){
                Must ($ref.digest -cmatch '^sha256:[a-f0-9]{64}$') 'Invalid Ollama digest'
                $leaf=$ref.digest.Replace(':','-')
                $dest=Join-Path $checkBlobs $leaf
                $from=if($ref.digest -ceq "sha256:$digest"){$newBlob}else{Join-Path $blobs $leaf}
                Plain $from;Must ((Get-Item -LiteralPath $from).Length -eq $ref.size) 'Ollama blob size mismatch'
                if(!(Test-Path -LiteralPath $dest)){$null=New-Item -Path $dest -ItemType HardLink -Target $from}
            }
            $relativeTag=if($ctx -eq $standardContext){$relative[0]}else{"$($relative[0])-256k"}
            $target=Join-Path $scratch $relativeTag;$null=New-Item -Path (Split-Path -Parent $target) -ItemType Directory -Force
            [IO.File]::Copy($p,$target,$false)
        }
        $listener=[Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback,0)
        try{$listener.Start();$port=$listener.LocalEndpoint.Port}finally{$listener.Stop()}
        $child=$null
        try{
            $child=Start-Process -FilePath $ollama -ArgumentList @('serve') -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $scratch 'out.log') -RedirectStandardError (Join-Path $scratch 'err.log') -Environment @{
                OLLAMA_HOST="127.0.0.1:$port";OLLAMA_MODELS=$scratch;OLLAMA_NO_CLOUD='1';OLLAMA_NOPRUNE='1';CUDA_VISIBLE_DEVICES='-1';OLLAMA_CONTEXT_LENGTH='131072'
            }
            $addr="http://127.0.0.1:$port";$ready=$null
            for($i=0;$i -lt 40 -and !$ready;$i++){
                if($child.HasExited){throw 'Isolated Ollama stopped before metadata check'}
                try{$ready=Invoke-RestMethod "$addr/api/version" -TimeoutSec 2 -NoProxy}catch{Start-Sleep -Milliseconds 250}
            }
            Must ($null -ne $ready) 'Isolated Ollama did not start'
            foreach($ctx in @($standardContext,$extendedContext)){
                $id=if($ctx -eq $standardContext){$model}else{$extended}
                $show=Invoke-RestMethod "$addr/api/show" -Method Post -ContentType 'application/json' -Body (Json @{model=$id}) -TimeoutSec 15 -NoProxy
                $parameterContext=if($show.parameters -is [string] -and $show.parameters -match '(?mi)^num_ctx[ \t]+([0-9]+(?:\.[0-9]+)?(?:e[+-]?[0-9]+)?)[ \t\r]*$'){
                    [double]::Parse($Matches[1],[Globalization.CultureInfo]::InvariantCulture)
                }
                Must ($show.model_info.'general.architecture' -ceq 'qwen4exp' -and $show.model_info.'qwen4exp.context_length' -ge $ctx -and
                    $show.capabilities -contains 'vision' -and $show.capabilities -contains 'completion' -and
                    $parameterContext -eq $ctx) "Ollama metadata mismatch for ${ctx}: architecture=$($show.model_info.'general.architecture') native=$($show.model_info.'qwen4exp.context_length') caps=$($show.capabilities -join ',') num_ctx=$parameterContext"
            }
        }finally{if($child -and !$child.HasExited){Stop-Process -Id $child.Id;$child.WaitForExit()}}
    }finally{
        if(Test-Path -LiteralPath $scratch){
            $safe=[IO.Path]::GetFullPath($scratch);Plain $safe
            Must ($safe -ieq (Join-Path ([IO.Path]::GetFullPath($backup)) 'private-ollama-check')) 'Unexpected cleanup target'
            Remove-Item -LiteralPath $safe -Recurse -Force
        }
    }

    $transform=@'
const fs=require('node:fs');const yaml=require('yaml');const {isDeepStrictEqual:eq}=require('node:util');
const [model,retired,extended,label]=process.argv.slice(1,5),ctx=Number(process.argv[5]),output=Number(process.argv[6]);
const baseline=yaml.parse(fs.readFileSync('/in/cordis.patch.yml','utf8')),next=structuredClone(baseline);
const models=next.find(x=>x.id==='llm-pi-ai').config.providers['ollama-local'].models;
const [m]=models.filter(x=>x.id===model);
const [old]=models.filter(x=>x.id===retired);
const defaults=next.find(x=>x.id==='agent-default-model')?.config;
if(!m||m.contextWindow!==131072||m.maxTokens!==output||!old||old.contextWindow!==1048576||
   old.maxTokens!==output||models.some(x=>x.id===extended))throw Error('Live Qwen4 profile changed');
if(defaults?.provider==='ollama-local'&&defaults.model===retired)defaults.model=model;
Object.assign(old,{id:extended,name:label,contextWindow:ctx});
if(!eq(yaml.parse(yaml.stringify(next)),next))throw Error('Profile serialization changed unrelated settings');
process.stdout.write(yaml.stringify(next));
'@
    $newProfile=Join-Path $backup 'candidate-profile.yml'
    $candidateProfile=D @('run','--rm','--pull','never','--network','none','--entrypoint','node','-w','/opt/harness',
        '--mount',"type=bind,source=$(Join-Path $backup 'previous-profile.yml'),target=/in/cordis.patch.yml,readonly",$image,'-e',$transform,$model,$retired,$extended,$label,"$extendedContext","$output")
    [IO.File]::WriteAllText($newProfile,$candidateProfile+$([char]10),$utf8)
    Set-Acl -LiteralPath $newProfile -AclObject (Get-Acl -LiteralPath $override)
    $restorer=(Resolve-Path (Join-Path $PSScriptRoot 'restore-harness-model-profile.mjs')).Path
    function RestoreProfile([string]$source){
        $null=D @('run','--rm','--pull','never','--network','none','--user','1000:1000','--entrypoint','node',
            '--mount',"type=volume,source=$volume,target=/data",
            '--mount',"type=bind,source=$source,target=/restore/cordis.patch.yml,readonly",
            '--mount',"type=bind,source=$restorer,target=/restore.mjs,readonly",$imageId,'/restore.mjs')
    }
    function StartAdmin([string]$expected){
        $null=D ($ops+@('up','-d','--no-deps','--no-build','--pull','never','--wait','--wait-timeout','90','harness'))
        Must ((D @('inspect','--format','{{.Image}} {{.State.Health.Status}}',$app)) -ceq "$expected healthy") 'Admin Harness failed readiness'
    }
    $alias=$candidates[$extendedContext].manifest
    [IO.File]::WriteAllText((Join-Path $backup 'rollback-map.json'),(Json @{
        profile=$profile;previous_profile_sha256=$profileSha;compose=$override;previous_compose_sha256=$oldConfSha;
        standard_model_manifest=$liveManifest;standard_manifest_sha256=$manifestSha;
        retired_model_manifest=$retiredManifest;previous_retired_sha256=$retiredSha;retired_manifest_backup=$savedRetired;
        new_alias=$aliasManifest;previous_image=$previousId
    }),$utf8)
    Idle
    Must ((Protected) -ceq $protected -and (Sha $override) -ceq $oldConfSha -and (Sha $liveManifest) -ceq $manifestSha -and
        (Sha $retiredManifest) -ceq $retiredSha -and !(Test-Path -LiteralPath $aliasManifest) -and
        (((D @('exec',$app,'sha256sum',$profile)) -split '\s+')[0]) -ceq $profileSha) 'Protected baseline changed during preparation'
    $null=D ($ops+@('stop','-t','45','harness'));$appStopped=$true
    Idle
    foreach($item in $candidates.Values){
        $dest=Join-Path $blobs (Split-Path -Leaf $item.blob)
        if(Test-Path -LiteralPath $dest){Plain $dest;Must ((Sha $dest) -ceq (Sha $item.blob)) 'Parameter blob collision'}
        else{PublishNew $item.blob $dest}
    }
    PublishNew $alias $aliasManifest;$aliasAdded=$true
    [IO.File]::Move($retiredManifest,$savedRetired);$retiredMoved=$true
    RestoreProfile $newProfile;$profileTouched=$true
    Swap $override $newConf $oldConfSha;$changed='compose'
    StartAdmin $imageId
    $verify=@'
const fs=require('node:fs');const yaml=require('yaml');const {isDeepStrictEqual:eq}=require('node:util');
const source=yaml.parse(fs.readFileSync('/data/dsh/profiles/web/cordis.patch.yml','utf8'));
const list=source.find(x=>x.id==='llm-pi-ai').config.providers['ollama-local'].models;
const configured=JSON.parse(process.env.HARNESS_MODELS),ids=configured.map(x=>x.id);
if(list.length!==ids.length||!eq(list.map(m=>m.id).sort(),ids.sort()))throw Error('Catalog mismatch');
const defaults=source.find(x=>x.id==='agent-default-model')?.config;
if(defaults?.provider==='ollama-local'&&!ids.includes(defaults.model))throw Error('Local default model is missing from the catalog');
for(const m of list){
 const expected=configured.find(x=>x.id===m.id);
 if(m.contextWindow!==(expected.contextWindow??131072)||m.maxTokens!==(expected.maxTokens??65536)||!eq(m.input,['text','image']))throw Error('Model settings mismatch');
}
process.stdout.write(JSON.stringify({default_model:defaults?.model,models:list.map(({id,contextWindow,maxTokens,input})=>({id,contextWindow,maxTokens,input}))}));
'@
    $effective=D @('exec','-w','/opt/harness',$app,'node','-e',$verify)|ConvertFrom-Json -AsHashtable
    Must ((Protected) -ceq $protected -and (Sha $liveManifest) -ceq $manifestSha -and (Sha $aliasManifest) -ceq (Sha $alias) -and
        !(Test-Path -LiteralPath $retiredManifest) -and (Sha $savedRetired) -ceq $retiredSha) 'Protected services or runtime tags differ'
    $result=[ordered]@{status='deployed';audience='admin';image=$imageId;models=$effective.models;default_model=$effective.default_model;retired=$retired;metadata_verified=$true;generated=$false;
        rollback=$backup;checked_utc=[DateTimeOffset]::UtcNow.ToString('o')}
    [IO.File]::WriteAllText((Join-Path $backup 'receipt.json'),(Json $result),$utf8)
    Json $result
}catch{
    $failure=$_.Exception.Message
    if($appStopped){
        $null=D ($ops+@('stop','-t','45','harness'))
        if($changed -eq 'compose'){Swap $override $oldConf $newConfSha}
        if($profileTouched){RestoreProfile (Join-Path $backup 'previous-profile.yml')}
        if($retiredMoved){Must ((Sha $savedRetired) -ceq $retiredSha) 'Retired tag backup changed';[IO.File]::Move($savedRetired,$retiredManifest)}
        if($aliasAdded){Must ((Sha $aliasManifest) -ceq (Sha $alias)) '256K tag changed concurrently';[IO.File]::Delete($aliasManifest)}
        StartAdmin $previousId
    }
    throw "Qwen4 context deployment stopped: $failure. Backup: $backup"
}finally{$lock.Dispose()}
