$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$dir=Join-Path $repo 'artifacts/harness-image-names-20261110'
$null=New-Item -ItemType Directory -Path $dir -Force
$tags=@{harness='ai-gateway-harness-admin:20261110-image-names-r2';'harness-users'='ai-gateway-harness-users:20261110-image-names-r2';'krea-ultra'='ai-gateway-harness-ultra:20261110-image-names-r2';'harness-retention'='ai-gateway-harness-retention:20261110-image-names-r1'}
$results=@{}
foreach($name in $tags.Keys){
 $image=(& docker.exe image inspect --format '{{.Id}}' $tags[$name]).Trim()
 if($LASTEXITCODE-ne0){throw 'Missing candidate image'}
 if($name-in@('harness','harness-users')){
  $output=& docker.exe run --rm --network none --no-healthcheck --entrypoint sh $image -eu -c 'node --test --test-reporter=tap /opt/harness/integration/ui/*.test.mjs; node -e "new (require(\"node:vm\").Script)(require(\"node:fs\").readFileSync(\"/opt/harness/node_modules/@ai-gateway/harness-ui/client.js\",\"utf8\"))"' 2>&1
 }else{
  $argsList=@('run','--rm','--network','none','--no-healthcheck','--entrypoint','/usr/bin/python3',$image,'-m','unittest','-q')
  if($name-eq'harness-retention'){$argsList+='test_retention'}
  $output=& docker.exe @argsList 2>&1
 }
 $code=$LASTEXITCODE
 $log=Join-Path $dir "$name-tests.log"
 $output|ForEach-Object{"$_"}|Set-Content -LiteralPath $log
 if($code-ne0){throw "Candidate tests failed: $name; inspect $log"}
 $results[$name]=@{tag=$tags[$name];id=$image;exit_code=$code;log=$log;log_sha256=(Get-FileHash $log).Hash}
 Write-Output "$name verified"
}
@{completed_at=[DateTime]::UtcNow.ToString('o');images=$results}|ConvertTo-Json -Depth 8|Set-Content (Join-Path $dir 'unit-results.json')
