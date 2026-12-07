param([Parameter(Mandatory)][ValidateSet('stop','start')][string]$Action)
$ErrorActionPreference='Stop'
$stateFile='C:/ai-access-gateway/backups/pre-nvidia-driver-20261105-105932/miner-resume.json'
function SQL([string]$query) {
  $result=& docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c $query
  if($LASTEXITCODE -ne 0){throw 'GPU coordination database unavailable'}
  return ($result -join "`n").Trim()
}
if((SQL "SELECT pg_try_advisory_lock(hashtextextended('gateway_gpu_admission_and_mining_resume',0));") -ne 'f'){throw 'GPU admission guard not held'}
if((SQL "SELECT (SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM gpu_work WHERE state NOT IN ('waiting','released','cancelled'))+(SELECT count(*) FROM quick_generation_mining_leases);") -ne '0'){throw 'Active GPU work; refusing mining command'}
$config=Get-Content -Raw -LiteralPath 'C:/ProgramData/AI-Mining-Agent/config.json' | ConvertFrom-Json
$headers=@{Authorization='Bearer '+$config.token}
function Agent([string]$path,[object]$body=$null){
  $args=@{Uri="http://127.0.0.1:8092/$path";Headers=$headers;TimeoutSec=30}
  if($body){$args.Method='POST';$args.ContentType='application/json; charset=utf-8';$args.Body=[Text.Encoding]::UTF8.GetBytes(($body|ConvertTo-Json -Depth 8 -Compress))}
  return Invoke-RestMethod @args
}
if($Action -eq 'stop'){
  if(Test-Path -LiteralPath $stateFile){throw 'Miner resume state already exists'}
  $inventory=Agent 'v1/inventory'
  $active=@($inventory.states|Where-Object{$_.running})
  if($active.Count -ne 1 -or !$active[0].available -or !$active[0].script_path -or !$active[0].process_name){throw 'Running miner identity not confirmed'}
  $profile=@{script_path=$active[0].script_path;process_name=$active[0].process_name}
  [IO.File]::WriteAllText($stateFile,($profile|ConvertTo-Json -Compress),[Text.UTF8Encoding]::new($false))
}else{
  if(!(Test-Path -LiteralPath $stateFile -PathType Leaf)){throw 'Miner resume state is missing'}
  $profile=Get-Content -Raw -LiteralPath $stateFile | ConvertFrom-Json
}
$session=Agent 'v2/session'
if($session.protocol -ne 2 -or !$session.required){throw 'Mining command fencing is unavailable'}
$revision=[long](SQL "SELECT nextval('mining_command_revision_seq');")
$result=Agent 'v2/command' @{session=$session.session;revision=$revision;action=$Action;miner=$profile}
if(!$result.state.available -or ($Action -eq 'stop' -and $result.state.running) -or ($Action -eq 'start' -and !$result.state.running)){throw 'Miner command not confirmed'}
[pscustomobject]@{action=$Action;running=[bool]$result.state.running;profile_saved=$true}|ConvertTo-Json -Compress
