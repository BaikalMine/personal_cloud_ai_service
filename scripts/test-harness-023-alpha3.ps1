param([ValidateSet('AdminUI','UserUI','Isolation')][string]$Check='AdminUI')

$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$h=Join-Path $repo 'integrations/harness'
function Docker([string[]]$opts) {
    & docker.exe @opts
    if($LASTEXITCODE){throw "Docker operation failed: $($opts[0])"}
}
if($Check -eq 'Isolation'){
    $name="harness-alpha3-isolation-$PID"
    $image='ai-gateway-harness-users:0.2.3-alpha.3-candidate'
    $opts=@('run','--rm','--pull','never','-d','--name',$name,'--read-only','--cap-drop','ALL',
        '--cap-add','SETUID','--cap-add','SETGID','--cap-add','NET_ADMIN','--cap-add','CHOWN','--cap-add','FOWNER',
        '--cap-add','DAC_OVERRIDE','--cap-add','KILL','--security-opt','no-new-privileges:true','--pids-limit','512',
        '--memory','3g','--cpus','3','--tmpfs','/tmp:rw,nosuid,nodev,size=1536m','--tmpfs','/data:rw,nosuid,nodev,size=256m',
        '--tmpfs','/workspace:rw,nosuid,nodev,size=256m','-e',('HARNESS_TENANT_KEY='+('t'*64)),
        '-e','HARNESS_PUBLIC_URL=http://127.0.0.1:8096/harness/','-e','HARNESS_GATEWAY_URL=http://127.0.0.1:8099',
        '--mount',"type=bind,source=$repo/integrations/harness-users/runtime.test.mjs,target=/opt/harness-users/runtime.test.mjs,readonly",
        '-e','HARNESS_TEST_DIAGNOSTICS=true','-e','HARNESS_MODELS=[{"id":"fixture-model","name":"Fixture Model"}]',$image)
    $net="$name-net"
    $null=Docker @('network','create','--internal',$net)
    try {
        $opts=@('run','--network',$net)+$opts[1..($opts.Count-1)]
        $null=Docker $opts
        Start-Sleep -Seconds 2
        Docker @('exec',$name,'node','/opt/harness-users/runtime.test.mjs')
    } catch {
        docker.exe logs --tail 70 $name
        throw
    } finally {
        $null=& docker.exe stop $name 2>$null
        $null=& docker.exe network rm $net 2>$null
    }
    return
}

$project="harness-alpha3-browser-$PID"
$compose=@('compose','--project-name',$project,'-f',(Join-Path $h 'ui-test.compose.yml'))
if($Check -eq 'UserUI'){
    $compose+=@('-f',(Join-Path $h 'ui-test.022-users.compose.yml'))
    $env:HARNESS_ALPHA3_QA_IMAGE='ai-gateway-harness-users:0.2.3-alpha.3-candidate'
}else{
    $env:HARNESS_ALPHA3_QA_IMAGE='ai-gateway-harness:0.2.3-alpha.3-candidate'
}
$compose+=@('-f',(Join-Path $h 'ui-test.023-alpha3.compose.yml'))
if(!$env:HARNESS_PLAYWRIGHT_TEST){throw 'Set HARNESS_PLAYWRIGHT_TEST to the local Playwright or Playwright Core package'}
$env:HARNESS_CHROMIUM_BINARY='C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe'
$env:HARNESS_BROWSER_ALPHA3_TLS='1'
try{
    Docker ($compose+@('up','-d','--no-build','--pull','never','gateway-fixture','harness-fixture','harness-web'))
    $available=$false
    for($i=0;$i -lt 30;$i++){
        $probe=& curl.exe --disable --noproxy '*' -sS --insecure --max-time 2 -o NUL -w '%{http_code}' --connect-to 'ai.neurodock.ru:443:127.0.0.1:34489' 'https://ai.neurodock.ru/harness/' 2>$null
        if(!$LASTEXITCODE -and $probe -eq '200'){$available=$true;break}
        Start-Sleep -Milliseconds 500
    }
    if(!$available){throw "Isolated browser fixture not available (HTTP $probe)"}
    & node.exe (Join-Path $h 'rc4-synthetic-ui.cjs')
    if($LASTEXITCODE){throw "$Check integrated browser tests failed"}
    & node.exe (Join-Path $h 'rc4-synthetic-ui.cjs') --mobile-settings
    if($LASTEXITCODE){throw "$Check mobile settings check failed"}
}catch{
    docker.exe @compose logs --tail 80 gateway-fixture harness-web
    throw
}finally{
    $null=& docker.exe @compose down --volumes
}
