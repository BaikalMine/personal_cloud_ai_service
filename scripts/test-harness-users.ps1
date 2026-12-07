$ErrorActionPreference = 'Stop'
$name = 'harness-users-isolation-qa-20261028'
$image = 'ai-gateway-harness-users:rc5-isolation-test'
$root = Split-Path $PSScriptRoot -Parent
docker build --pull=false -f "$root/integrations/harness-users/Dockerfile" -t $image $root
if ($LASTEXITCODE) { throw 'User Harness build failed' }
$created = $false
try {
    $key = 't' * 64
    $models = '[{"id":"fixture-model","name":"Fixture model"}]'
    $modelEnv = Join-Path $root 'artifacts/harness-users-qa.env'
    [IO.File]::WriteAllText($modelEnv, "HARNESS_MODELS=$models`n", [Text.UTF8Encoding]::new($false))
    docker run -d --name $name --read-only --cap-drop ALL --cap-add SETUID --cap-add SETGID --cap-add NET_ADMIN --cap-add CHOWN --cap-add FOWNER --cap-add DAC_OVERRIDE --cap-add KILL --security-opt no-new-privileges:true --pids-limit 512 --memory 3g --cpus 3 --tmpfs /tmp:rw,nosuid,nodev,size=1536m --tmpfs /data:rw,nosuid,nodev,size=256m --tmpfs /workspace:rw,nosuid,nodev,size=256m --env-file $modelEnv -e "HARNESS_TENANT_KEY=$key" -e HARNESS_PUBLIC_URL=http://127.0.0.1:8096/harness/ -e HARNESS_GATEWAY_URL=http://127.0.0.1:8099 -e HARNESS_TEST_DIAGNOSTICS=true $image
    if ($LASTEXITCODE) { throw 'QA container start failed' }
    $created = $true
    Start-Sleep -Seconds 2
    docker exec $name node /opt/harness-users/runtime.test.mjs
    if ($LASTEXITCODE) { docker logs --tail 140 $name; throw 'Tenant runtime isolation failed' }
    docker exec $name node --test /opt/harness-users/policy.test.mjs /opt/harness/node_modules/@ai-gateway/harness-ui/workspace-files.test.mjs
    if ($LASTEXITCODE) { throw 'Retention or workspace tests failed' }
    docker exec -d $name node /opt/harness-users/ui-fixture.mjs
    if ($LASTEXITCODE) { throw 'UI fixture start failed' }
    Start-Sleep -Seconds 1
    docker run --rm --entrypoint node --network "container:$name" --mount "type=bind,source=$root,target=/work" -w /work ai-access-gateway-playwright-tests:1.62.1 scripts/test-harness-users-ui.cjs
    if ($LASTEXITCODE) { throw 'User Harness mobile UI check failed' }
} finally {
    if ($created) { docker rm -f $name }
}
