param([switch]$Activate)
$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$stage=Join-Path $repo 'artifacts/krea2-full-20261013'
$comfy='C:/Work/ComfyUI'
$models=Join-Path $comfy 'models'
$sourceModels=Join-Path $stage 'comfy-stage/models'
$manifest=Get-Content -LiteralPath (Join-Path $repo 'integrations/comfy/krea2-full/assets.json') -Raw|ConvertFrom-Json
foreach($asset in $manifest){
 $target=[IO.Path]::GetFullPath((Join-Path $models $asset.relative))
 $source=[IO.Path]::GetFullPath((Join-Path $sourceModels $asset.relative))
 if(!$target.StartsWith([IO.Path]::GetFullPath($models)+[IO.Path]::DirectorySeparatorChar) -or !$source.StartsWith([IO.Path]::GetFullPath($sourceModels)+[IO.Path]::DirectorySeparatorChar)){throw 'Asset path escapes model root.'}
 if((Get-Item -LiteralPath $source).Length -ne $asset.size -or (Get-FileHash -LiteralPath $source -Algorithm SHA256).Hash.ToLowerInvariant() -ne $asset.sha256){throw "Source verification failed: $($asset.relative)"}
 if(Test-Path -LiteralPath $target){
  if((Get-Item -LiteralPath $target).Length -ne $asset.size -or (Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash.ToLowerInvariant() -ne $asset.sha256){throw "Existing resource differs; not overwritten: $($asset.relative)"}
 }else{
  $null=New-Item -ItemType Directory -Path ([IO.Path]::GetDirectoryName($target)) -Force
  Copy-Item -LiteralPath $source -Destination $target
  if((Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash.ToLowerInvariant() -ne $asset.sha256){throw "Installed hash differs: $($asset.relative)"}
 }
 "Verified: $($asset.relative)"
}
if(!$Activate){return}
$sql="SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
$active=& docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c $sql
if($LASTEXITCODE -ne 0 -or $active.Trim() -ne '0'){throw 'GPU tasks active; ComfyUI unchanged.'}
$check=Get-Content (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
& docker.exe exec ai-gateway-harness node --input-type=module -e $check
if($LASTEXITCODE -ne 0){throw 'Harness is active; ComfyUI unchanged.'}
$listener=Get-NetTCPConnection -LocalPort 8188 -State Listen -ErrorAction Stop|Select-Object -First 1
$process=Get-CimInstance Win32_Process -Filter "ProcessId=$($listener.OwningProcess)"
if($process.ExecutablePath -ne 'C:\Work\Python312\python.exe' -or $process.CommandLine -notmatch '(?i)C:[/\\]Work[/\\]ComfyUI[/\\]main.py'){throw 'Unexpected listener; not stopped.'}
$backup=Join-Path $comfy 'gateway-backups/krea-pro-20261013-r1'
if(Test-Path -LiteralPath $backup){throw 'Backup already exists; inspect before activation.'}
$null=New-Item -ItemType Directory -Path $backup
$packages=@{
 'ComfyUI_LC123_nodes'=(Join-Path $stage 'LC123')
 'ComfyUI_LC_MaskMaker_nodes'=(Join-Path $stage 'MaskMaker')
 'ComfyUI_LC_Vision_nodes'=(Join-Path $stage 'Vision')
 'AI-Gateway-Krea2-Pro'=(Join-Path $repo 'integrations/comfy/krea2-full')
}
$custom=[IO.Path]::GetFullPath((Join-Path $comfy 'custom_nodes'))
foreach($name in $packages.Keys){
 $target=[IO.Path]::GetFullPath((Join-Path $custom $name))
 if([IO.Path]::GetDirectoryName($target) -ne $custom){throw 'Unexpected package target.'}
 if(!(Test-Path -LiteralPath $packages[$name])){throw 'Missing staged package.'}
}
Copy-Item -LiteralPath (Join-Path $custom 'AI-Gateway-Krea2-Ultra/__init__.py') -Destination (Join-Path $backup 'ultra-init.py')
Stop-Process -Id $process.ProcessId -ErrorAction Stop
foreach($name in $packages.Keys){
 $target=Join-Path $custom $name
 if(Test-Path -LiteralPath $target){Move-Item -LiteralPath $target -Destination (Join-Path $backup $name)}
 Copy-Item -LiteralPath $packages[$name] -Destination $target -Recurse
}
Copy-Item -LiteralPath (Join-Path $repo 'integrations/comfy/krea2-ultra/__init__.py') -Destination (Join-Path $custom 'AI-Gateway-Krea2-Ultra/__init__.py') -Force
$worker=@"
`$env:PYTHONUNBUFFERED='1'; `$env:PYTHONFAULTHANDLER='1'; `$env:PYTHONIOENCODING='utf-8'
Start-Process -FilePath 'C:/Work/Python312/python.exe' -ArgumentList '-X utf8 C:/Work/ComfyUI/main.py --enable-manager --listen 0.0.0.0' -WorkingDirectory 'C:/Work/ComfyUI' -WindowStyle Hidden -RedirectStandardOutput '$($backup.Replace('\','/'))/comfy.stdout.log' -RedirectStandardError '$($backup.Replace('\','/'))/comfy.stderr.log'
"@
$encoded=[Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($worker))
$startup=New-CimInstance -ClassName Win32_ProcessStartup -ClientOnly -Property @{ShowWindow=[uint16]0}
$created=Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{CommandLine="powershell.exe -NoLogo -NoProfile -NonInteractive -EncodedCommand $encoded";CurrentDirectory=$comfy;ProcessStartupInformation=$startup}
if($created.ReturnValue -ne 0){throw 'ComfyUI launcher failed; package backups preserved.'}
$ready=$false
for($i=0;$i -lt 120;$i++){
 try{$info=Invoke-RestMethod 'http://127.0.0.1:8188/object_info/GatewayKreaProOptimizer' -TimeoutSec 3;if($info.GatewayKreaProOptimizer.input.required.assets[0] -contains 'ready'){$ready=$true;break}}catch{}
 Start-Sleep -Seconds 2
}
if(!$ready){throw 'Full package readiness not confirmed; inspect saved launch logs and backups.'}
[pscustomobject]@{assets=$manifest.Count;ready=$true;backup=$backup;mining_changed=$false}|ConvertTo-Json
