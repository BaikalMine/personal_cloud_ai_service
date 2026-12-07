param([string]$ReleaseName='20261016-ultra-full-r7')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$repo=Split-Path $PSScriptRoot -Parent
$root='C:/ai-access-gateway'
$file=Join-Path $root 'docker-compose.override.yml'
$release=Join-Path $repo "artifacts/production-release-$ReleaseName"
function Docker([string[]]$arguments){$r=& docker.exe @arguments;if($LASTEXITCODE -ne 0){throw 'Docker operation failed.'};return $r}
function Idle {
 $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
 if((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0'){throw 'Active GPU work; update deferred.'}
 $check=Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
 $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$check)
 $check=@'
import sqlite3
print(sqlite3.connect('/data/jobs.sqlite3').execute("SELECT count(*) FROM jobs WHERE state NOT IN ('completed','failed','cancelled')").fetchone()[0])
'@
 if((Docker @('exec','ai-gateway-harness-ultra','/usr/bin/python3','-c',$check)).Trim() -ne '0'){throw 'Active Ultra job; update deferred.'}
}
function Healthy([string]$name){for($i=0;$i -lt 60;$i++){if((Docker @('inspect','--format','{{.State.Health.Status}}',$name)).Trim() -eq 'healthy'){return};Start-Sleep -Seconds 2};throw "Not healthy: $name"}
Idle
$settings=Get-Content -LiteralPath $file -Raw|ConvertFrom-Json -AsHashtable
$build=Get-Content -LiteralPath (Join-Path $release 'build.json') -Raw|ConvertFrom-Json -AsHashtable
if($settings.services.app.image -ne "ai-gateway-ready:$($build.baseline)" -or $settings.services['krea-ultra'].image -ne "ai-gateway-harness-ultra:$($build.baseline)" -or $settings.services.harness.image -ne "ai-gateway-harness:$($build.harness_baseline)"){throw 'Production baseline changed.'}
if($settings.services.app.environment.HARNESS_ULTRA_IDLE_CACHE_MIB -ne '512'){throw 'Measured full-pipeline idle profile is not configured.'}
foreach($image in @($build.image,$build.harness,$build.ultra)){if((Docker @('image','inspect','--format','{{.Id}}',$image)).Trim() -ne $build.ids[$image]){throw 'Candidate image changed.'}}
$oldMount=@($settings.services.harness.volumes|Where-Object {$_ -like 'harness-ultra-source*:/workspace/services/krea-ultra'})
if($oldMount.Count -ne 1){throw 'Unexpected editable-source mount.'}
$oldKey=$oldMount[0].Split(':')[0]
$oldVolume=$settings.volumes[$oldKey].name
if(!$oldVolume){throw 'Editable-source volume missing.'}
$volume="ai-access-gateway_harness-ultra-source-$ReleaseName"
if((Docker @('volume','ls','--filter',"name=^$volume$",'--format','{{.Name}}'))){throw 'Candidate source volume already exists.'}
$backup=Join-Path $root "backups/$ReleaseName"
if(Test-Path -LiteralPath $backup){throw 'Backup exists.'}
$null=New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$envHash=(Get-FileHash (Join-Path $root '.env')).Hash
$nativeHash=(Get-FileHash C:/ProgramData/AI-Inference-Worker/inference-worker.exe).Hash
$expected=@{}
foreach($name in @('server.py','builder.py','history.py','README.md','test_service.py','test_history.py','Dockerfile')){
 $expected[$name]=(Get-FileHash (Join-Path $repo "artifacts/production-release-$($build.baseline)/ultra-source/$name") -Algorithm SHA256).Hash.ToLowerInvariant()
}
$priorGraphs=Join-Path $repo "artifacts/production-release-$($build.baseline)/ultra-source/graphs"
foreach($graph in Get-ChildItem -LiteralPath $priorGraphs -File){$expected['graphs/'+$graph.Name]=(Get-FileHash -LiteralPath $graph.FullName -Algorithm SHA256).Hash.ToLowerInvariant()}
$encoded=[Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes(($expected|ConvertTo-Json -Compress)))
$seed=@'
import base64,hashlib,json,os,shutil
from pathlib import Path
root=Path('/seed')
if any(root.iterdir()):raise RuntimeError('Candidate source is not empty')
expected=json.loads(base64.b64decode(os.environ['ULTRA_SOURCE_EXPECTED']))
shutil.copytree('/prior',root,dirs_exist_ok=True,symlinks=True)
for name,digest in expected.items():
    target=root/name
    if target.is_symlink() or hashlib.sha256(target.read_bytes()).hexdigest()!=digest:
        raise RuntimeError('Editable source changed; preserve and merge before deploying: '+name)
source=Path('/app')
for path in source.rglob('*'):
    if not path.is_file():continue
    name=path.relative_to(source).as_posix()
    target=root/name
    if name not in expected and (target.exists() or target.is_symlink()):
        raise RuntimeError('New source path conflicts with preserved agent work: '+name)
    target.parent.mkdir(parents=True,exist_ok=True)
    shutil.copy2(path,target)
for directory,dirs,files in os.walk(root,followlinks=False):
    for name in dirs+files:os.chown(Path(directory)/name,1000,1000,follow_symlinks=False)
os.chown(root,1000,1000)
'@
$null=Docker @('volume','create',$volume)
$null=Docker @('run','--rm','--network','none','--user','0:0','-e',"ULTRA_SOURCE_EXPECTED=$encoded",'-v',"${oldVolume}:/prior:ro",'-v',"${volume}:/seed",'--entrypoint','/usr/bin/python3',$build.ultra,'-c',$seed)
$newKey="harness-ultra-source-$ReleaseName"
$settings.volumes[$newKey]=@{external=$true;name=$volume}
$settings.services.harness.volumes=@($settings.services.harness.volumes|Where-Object {$_ -ne $oldMount[0]})+@("${newKey}:/workspace/services/krea-ultra")
$settings.services.app.image=$build.image
$settings.services.harness.image=$build.harness
$settings.services['krea-ultra'].image=$build.ultra
Idle
$changed=$false
try{
 $changed=$true
 $null=Docker @('compose','--project-directory',$root,'stop','harness','krea-ultra')
 [IO.File]::WriteAllText($file,($settings|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null=Docker @('compose','--project-directory',$root,'config','-q')
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app')
 Healthy 'ai-access-gateway'
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','krea-ultra')
 Healthy 'ai-gateway-harness-ultra'
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
 Healthy 'ai-gateway-harness'
 if((Get-FileHash (Join-Path $root '.env')).Hash -ne $envHash -or (Get-FileHash C:/ProgramData/AI-Inference-Worker/inference-worker.exe).Hash -ne $nativeHash){throw 'Unrelated configuration changed.'}
}catch{
 if($changed){Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force;$null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app','krea-ultra','harness')}
 throw
}
'Full Ultra workflow, documentation, preflight and mobile file management deployed. Separate history, source edits, mining and native workers preserved.'
