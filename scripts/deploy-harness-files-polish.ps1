$ErrorActionPreference='Stop'
$root='C:/ai-access-gateway'
$file=Join-Path $root 'docker-compose.override.yml'
$image='ai-gateway-harness:20261016-ultra-full-r8'
$expected='sha256:17f48a86e9b098c76783129d58bbe6d0a84ae0f7d40df82c357d09b0514049fa'
function Docker([string[]]$arguments){$result=& docker.exe @arguments;if($LASTEXITCODE -ne 0){throw 'Docker operation failed.'};return $result}
function Idle {
 $sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases);"
 if((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0'){throw 'GPU work is active; Harness update deferred.'}
 $check=Get-Content -LiteralPath (Join-Path $PSScriptRoot '../integrations/harness/tools/idle-check.mjs') -Raw
 $null=Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$check)
}
Idle
if((Docker @('image','inspect','--format','{{.Id}}',$image)).Trim() -ne $expected){throw 'Candidate identity changed.'}
$settings=Get-Content -LiteralPath $file -Raw|ConvertFrom-Json -AsHashtable
if($settings.services.harness.image -ne 'ai-gateway-harness:20261016-ultra-full-r7'){throw 'Production baseline changed.'}
$ids=@{}
foreach($name in @('ai-access-gateway','ai-gateway-harness-ultra')){$ids[$name]=(Docker @('inspect','--format','{{.Id}}',$name)).Trim()}
$backup=Join-Path $root 'backups/20261016-ultra-full-r8'
if(Test-Path -LiteralPath $backup){throw 'Backup already exists.'}
$null=New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$envHash=(Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash
$settings.services.harness.image=$image
Idle
try{
 [IO.File]::WriteAllText($file,($settings|ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null=Docker @('compose','--project-directory',$root,'config','-q')
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
 $healthy=$false
 for($i=0;$i -lt 45;$i++){if((Docker @('inspect','--format','{{.State.Health.Status}}','ai-gateway-harness')).Trim() -eq 'healthy'){$healthy=$true;break};Start-Sleep -Seconds 2}
 if(!$healthy){throw 'Harness did not become healthy.'}
 foreach($name in $ids.Keys){if((Docker @('inspect','--format','{{.Id}}',$name)).Trim() -ne $ids[$name]){throw 'Unrelated container changed.'}}
 if((Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash -ne $envHash){throw 'Environment changed.'}
}catch{
 Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
 $null=Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness')
 throw
}
'Harness file-action polish deployed; Gateway, Ultra, source volume and native workers were not restarted.'
