$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$name = 'harness-agent-api-20261020-qa'
$network = $name + '-network'
$label = 'ai-gateway.harness-agent-api-test=20261020'
$containerId = $null
$runnerId = $null
$networkId = $null
function Docker([string[]]$Arguments) {
    $output = & docker.exe @Arguments
    if ($LASTEXITCODE -ne 0) { throw "Test Docker operation failed: $($Arguments[0])" }
    return ($output -join "`n")
}
if (Docker -Arguments @('ps','-aq','--filter',"name=^/$name$")) { throw 'Test container already exists.' }
if (Docker -Arguments @('network','ls','-q','--filter',"name=^$network$")) { throw 'Test network already exists.' }
try {
    $testDirectory = Join-Path $repo 'artifacts/harness-agent-api-qa'
    $null = New-Item -ItemType Directory -Path $testDirectory -Force
    Push-Location $repo
    $oldGOOS = $env:GOOS
    $oldCGO = $env:CGO_ENABLED
    try {
        $env:GOOS = 'linux'; $env:CGO_ENABLED = '0'
        & (Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe') test -c -o (Join-Path $testDirectory 'gateway.test') ./internal/gateway
        if ($LASTEXITCODE -ne 0) { throw 'Integration test build failed.' }
    } finally { $env:GOOS=$oldGOOS; $env:CGO_ENABLED=$oldCGO; Pop-Location }
    $networkId = Docker -Arguments @('network','create','--internal','--subnet','10.253.240.0/24','--label',$label,$network)
    $containerId = Docker -Arguments @('run','-d','--name',$name,'--label',$label,'--network',$network,
        '--read-only','--security-opt','no-new-privileges:true','--cap-drop','ALL','--pids-limit','256','--memory','2g',
        '--tmpfs','/tmp:rw,exec,nosuid,nodev,size=256m,uid=1000,gid=1000',
        '--tmpfs','/data:rw,nosuid,nodev,size=128m,uid=1000,gid=1000',
        '--tmpfs','/workspace:rw,exec,nosuid,nodev,size=128m,uid=1000,gid=1000',
        '--mount',"type=bind,source=$repo/integrations/harness,target=/fixture,readonly",
        '-e','HARNESS_PUBLIC_URL=http://agent-api-fixture:3099/harness/',
        '-e','HARNESS_TRUSTED_HOSTS=agent-api-fixture:3099',
        '-e',('HARNESS_BOOTSTRAP_KEY=' + ('b' * 64)),
        '-e',('HARNESS_MODEL_KEY=' + ('m' * 64)),
        '-e','HARNESS_MODEL_URL=http://127.0.0.1:3099/v1',
        '-e','HARNESS_MODELS=[{"id":"fixture-model","name":"Synthetic model"}]',
        '-e','HARNESS_PYTHON_ENV=false','-e','HARNESS_TASK_RETENTION=false','-e','HARNESS_REA_ENABLED=false',
        '--entrypoint','node','ai-gateway-harness:20261019-harness-moss-r1','/fixture/agent-api-fixture-entry.mjs')
    $deadline = [DateTime]::UtcNow.AddMinutes(2)
    do {
        & docker.exe exec $containerId node -e 'const a=Object.values(require("os").networkInterfaces()).flat().find(x=>x.family==="IPv4"&&!x.internal).address;fetch(`http://${a}:3082/healthz`).then(r=>process.exit(r.ok?0:1)).catch(()=>process.exit(1))' 2>$null
        $ready = $LASTEXITCODE -eq 0
        if ($ready) { break }
        if ([DateTime]::UtcNow -ge $deadline) { throw 'Synthetic Harness did not start.' }
        Start-Sleep -Seconds 2
    } while ($true)
    $runnerId = Docker -Arguments @('create','--name',"$name-runner",'--label',$label,'--network',$network,
        '--read-only','--security-opt','no-new-privileges:true','--cap-drop','ALL',
        '--mount',"type=bind,source=$testDirectory,target=/qa,readonly",
        '-e',"HARNESS_AGENT_TEST_UPSTREAM=http://${name}:3080",'-e',"HARNESS_AGENT_TEST_BOOTSTRAP=http://${name}:3082",
        '--entrypoint','/qa/gateway.test','ai-gateway-ready:20261020-model-catalog-errors-r1',
        '-test.run=^TestHarnessAgentAPIIntegration$','-test.v','-test.timeout=5m')
    & docker.exe start -a $runnerId
    if ($LASTEXITCODE -ne 0) { throw 'Installed Harness API integration test failed.' }
} catch {
    if ($containerId) { & docker.exe logs --tail 50 $containerId }
    throw
} finally {
    if ($runnerId) {
        $inspect = ConvertFrom-Json -InputObject (Docker -Arguments @('inspect',$runnerId)) -NoEnumerate
        if ($inspect[0].Name -ne "/$name-runner" -or $inspect[0].Config.Labels.'ai-gateway.harness-agent-api-test' -ne '20261020') { throw 'Test runner identity changed; refusing cleanup.' }
        $null = Docker -Arguments @('rm','-f',$runnerId)
    }
    if ($containerId) {
        $inspect = ConvertFrom-Json -InputObject (Docker -Arguments @('inspect',$containerId)) -NoEnumerate
        if ($inspect[0].Name -ne "/$name" -or $inspect[0].Config.Labels.'ai-gateway.harness-agent-api-test' -ne '20261020') { throw 'Test container identity changed; refusing cleanup.' }
        $null = Docker -Arguments @('rm','-f',$containerId)
    }
    if ($networkId) {
        $inspect = ConvertFrom-Json -InputObject (Docker -Arguments @('network','inspect',$networkId)) -NoEnumerate
        if ($inspect[0].Name -ne $network -or $inspect[0].Labels.'ai-gateway.harness-agent-api-test' -ne '20261020') { throw 'Test network identity changed; refusing cleanup.' }
        $null = Docker -Arguments @('network','rm',$networkId)
    }
}
