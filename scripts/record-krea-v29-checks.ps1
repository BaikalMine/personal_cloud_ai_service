$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$folder=Join-Path $repo 'artifacts/krea2-v29-20261110/recorded-checks'
$null=New-Item -ItemType Directory -Force $folder
$source=Join-Path $repo 'artifacts/production-release-20261110-krea-v29-r4/source'
$results=@{}
function Record([string]$Name,[string]$Exe,[string[]]$Arguments){
 $output=& $Exe @Arguments 2>&1 | ForEach-Object {"$_"}
 $code=$LASTEXITCODE
 $log=Join-Path $folder "$Name.log"
 $output|Set-Content -LiteralPath $log
 $script:results[$Name]=@{exit_code=$code;log=$log;sha256=(Get-FileHash $log).Hash}
 if($code-ne0){throw "Recorded verification failed: $Name"}
 Write-Output "$Name passed"
 return ,$output
}
$null=Record 'go' (Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe') @('-C',$source,'test','-json','./internal/gateway','-run','TestKreaPro|TestKreaUltra|TestWorkflowManifest|TestHarnessUltra','-count=1')
$null=Record 'javascript' 'node.exe' @('--test','--test-reporter=tap',(Join-Path $source 'internal/gateway/testdata/js/generation-output.test.cjs'))
$null=Record 'parity' 'C:/Work/Python312/python.exe' @((Join-Path $repo 'integrations/harness-ultra/check_modes_parity.py'),(Join-Path $repo 'artifacts/production-release-20261110-krea-v29-r4/verification/krea-pro-v29-parity-go.json'))
$images=@{app='ai-gateway-ready:20261110-krea-v29-r4';harness='ai-gateway-harness-admin:20261110-krea-v29-r2';'harness-users'='ai-gateway-harness-users:20261110-krea-v29-r2';'krea-ultra'='ai-gateway-harness-ultra:20261110-krea-v29-r3'}
$pins=@{}
foreach($name in $images.Keys){
 $id=(& docker.exe image inspect --format '{{.Id}}' $images[$name]).Trim()
 if($LASTEXITCODE-ne0){throw "Missing candidate $name"}
 $pins[$name]=@{tag=$images[$name];id=$id}
 if($name-eq'app'){continue}
 if($name-eq'krea-ultra'){
  $null=Record $name 'docker.exe' @('run','--rm','--network','none','--no-healthcheck','--entrypoint','/usr/bin/python3',$id,'-m','unittest','-q')
 }else{
  $null=Record $name 'docker.exe' @('run','--rm','--network','none','--no-healthcheck','--entrypoint','sh',$id,'-eu','-c','node --test --test-reporter=tap /opt/harness/integration/ui/*.test.mjs')
 }
}
@{completed_at=[DateTime]::UtcNow.ToString('o');images=$pins;commands=$results}|ConvertTo-Json -Depth 10|Set-Content (Join-Path $folder 'results.json')
