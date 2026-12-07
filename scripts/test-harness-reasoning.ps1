$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$root = (Resolve-Path (Join-Path $PSScriptRoot '../integrations/harness')).Path
$ui = Join-Path $root 'tools'
if (!$env:HARNESS_PLAYWRIGHT_TEST) {
    $env:HARNESS_PLAYWRIGHT_TEST = (Resolve-Path (Join-Path $PSScriptRoot '../node_modules/.pnpm/@playwright+test@1.62.1/node_modules/@playwright/test')).Path
}
if (!$env:HARNESS_CHROMIUM_BINARY) {
    $env:HARNESS_CHROMIUM_BINARY = "${env:ProgramFiles(x86)}/Microsoft/Edge/Application/msedge.exe"
}

node --test "$root/model-policy.test.mjs"
foreach ($role in @('admin', 'users')) {
    $repo, $tag, $uid = if ($role -eq 'admin') {
        'ai-gateway-harness', '0.2.3-alpha.3-compaction-retry-r1', '1000:1000'
    } else {
        'ai-gateway-harness-users', '0.2.3-alpha.3-tenant-owned-skills-r1', '0:0'
    }
    $image = "${repo}:reasoning-qa"
    $build = @('build','--network','none','--pull=false','-f',"$root/Dockerfile.023-alpha3-reasoning",
        '--build-arg',"BASE_IMAGE=${repo}:$tag",'--build-arg',"RUN_USER=$uid",'-t',$image,$root)
    docker @build

    $models = "type=bind,source=$ui/reasoning-fixture-models.mjs,target=/qa/reasoning-fixture-models.mjs,readonly"
    $sdk = @('run','--rm','--pull','never','--network','none','--read-only','-i','-w','/opt/harness',
        '--mount',$models,'--entrypoint','node',$image,'--input-type=module','-',$role)
    Get-Content -Raw -LiteralPath "$ui/reasoning-sdk-smoke.mjs" | docker @sdk
    $test = '/opt/harness/node_modules/@ai-gateway/harness-ui/compaction-calls.test.mjs'
    $compact = @('run','--rm','--pull','never','--network','none','--read-only',
        '--mount',"type=bind,source=$root/ui/compaction-calls.test.mjs,target=$test,readonly",
        '--entrypoint','node',$image,'--test',$test)
    docker @compact

    $name = "harness-reasoning-qa-$role-$([guid]::NewGuid().ToString('N').Substring(0,8))"
    $fixture = "type=bind,source=$ui/reasoning-ui-fixture.mjs,target=/qa/reasoning-ui-fixture.mjs,readonly"
    $ownership = if ($role -eq 'admin') { ',uid=1000,gid=1000' } else { '' }
    $server = @('run','-d','--name',$name,'--pull','never','--network','none','--read-only','--pids-limit','512',
        '--tmpfs',"/tmp:rw,nosuid,nodev,size=512m$ownership",'--tmpfs',"/data:rw,nosuid,nodev,size=256m$ownership",
        '--tmpfs',"/workspace:rw,nosuid,nodev,size=256m$ownership",
        '--mount',$models,'--mount',$fixture,'--entrypoint','node',$image,'/qa/reasoning-ui-fixture.mjs',$role)
    docker @server | Out-Null
    try {
        docker exec $name node -e '(async()=>{for(let i=0;i<60;i++){try{const r=await fetch("http://127.0.0.1:8096/harness/",{signal:AbortSignal.timeout(1000)});if(r.ok){await r.body.cancel();return}}catch{};await new Promise(r=>setTimeout(r,500))};process.exitCode=1})()'
        node "$ui/reasoning-ui-smoke.cjs" $role $name
    } catch {
        docker logs --tail 60 $name
        throw
    } finally {
        docker rm -f $name | Out-Null
    }
}
