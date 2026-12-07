param([Parameter(Mandatory)][string]$TestReceipt)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$stamp = [DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss')
$backup = Join-Path $root "backups/harness-022-$stamp"
$receipt = Get-Content -Raw -LiteralPath $TestReceipt | ConvertFrom-Json -AsHashtable
foreach ($test in @('runtime','ui_admin','ui_users','migration','rea','auto_continue','generation_tools','user_isolation')) {
  if ($receipt.checks[$test] -ne $true) { throw "Missing passed compatibility check: $test" }
}
$old = @{ harness = 'ai-gateway-harness-admin:20261109-long-stream-r1'; 'harness-users' = 'ai-gateway-harness-users:20261109-long-stream-r1' }
function Docker([string[]]$Arguments) {
  $result = & docker.exe @Arguments
  if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($Arguments[0])" }
  return ($result -join "`n")
}
function AssertIdle {
  $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
  $check = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error();const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
  $null = Docker @('exec','ai-gateway-harness-users','node','-e',$check)
  $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
  if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'Active GPU work; deployment deferred.' }
}
function AssertHealthy {
  $end = [DateTime]::UtcNow.AddMinutes(3)
  do {
    $status = (Docker @('inspect','--format','{{.State.Health.Status}}','ai-gateway-harness','ai-gateway-harness-users')) -split "`n"
    if (@($status | Where-Object { $_ -ne 'healthy' }).Count -eq 0) { return }
    Start-Sleep -Seconds 3
  } while ([DateTime]::UtcNow -lt $end)
  throw 'Harness readiness failed.'
}
function SaveConfig($value) { [IO.File]::WriteAllText($file, ($value | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false)) }
$cfg = Get-Content -Raw -LiteralPath $file | ConvertFrom-Json -AsHashtable
$mounts = @{}
foreach ($name in $old.Keys) {
  if ($cfg.services[$name].image -ne $old[$name] -or (Docker @('inspect','--format','{{.Config.Image}}',"ai-gateway-$name")).Trim() -ne $old[$name]) { throw "Unexpected baseline: $name" }
  $candidate = $receipt.images[$name]
  if (!$candidate.tag -or !$candidate.id -or (Docker @('image','inspect','--format','{{.Id}}',$candidate.tag)).Trim() -ne $candidate.id) { throw "Candidate not tested: $name" }
  $mounts[$name] = (Docker @('inspect','--format','{{json .Mounts}}',"ai-gateway-$name")) | ConvertFrom-Json
  foreach ($mount in $mounts[$name]) { if ($mount.Type -ne 'volume' -or $mount.Name -notlike 'ai-access-gateway_harness*') { throw 'Unexpected storage mount.' } }
}
AssertIdle
$protected = Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-postgres','ai-gateway-harness-ultra','ai-gateway-harness-retention')
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
Copy-Item -LiteralPath $TestReceipt -Destination (Join-Path $backup 'test-receipt.json')
$snapshots = @{}
$stopped = $false
$changed = $false
try {
  AssertIdle
  $stopped = $true
  $null = Docker @('compose','--project-directory',$root,'stop','-t','60','harness','harness-users')
  foreach ($mount in @($mounts.Values | ForEach-Object { $_ } | Sort-Object Name -Unique)) {
    $snapshot = "$($mount.Name)-pre-022-$stamp"
    $null = Docker @('volume','create','--label','ai-gateway.backup=harness-022',$snapshot)
    $null = Docker @('run','--rm','--network','none','--user','0','--entrypoint','sh','--mount',"type=volume,src=$($mount.Name),dst=/source,readonly",'--mount',"type=volume,src=$snapshot,dst=/backup",'ai-gateway-harness:0.2.2-rc.1-deps','-eu','-c','cp -a /source/. /backup/')
    $snapshots[$mount.Name] = $snapshot
  }
  [IO.File]::WriteAllText((Join-Path $backup 'volume-snapshots.json'), ($snapshots | ConvertTo-Json), [Text.UTF8Encoding]::new($false))
  foreach ($name in $old.Keys) { $cfg.services[$name].image = $receipt.images[$name].tag }
  SaveConfig $cfg
  $changed = $true
  $null = Docker @('compose','--project-directory',$root,'config','-q')
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users')
  AssertHealthy
  foreach ($name in $old.Keys) {
    $version = (Docker @('exec',"ai-gateway-$name",'node','-p','require("/opt/harness/node_modules/@deepseek-ai/dsh/package.json").version')).Trim()
    if ($version -ne '0.2.2-rc.1') { throw 'Unexpected deployed Harness version.' }
  }
  if ((Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-postgres','ai-gateway-harness-ultra','ai-gateway-harness-retention')) -cne $protected) { throw 'Protected service changed.' }
  "Updated Harness admin/users. Backup: $backup"
} catch {
  $failure = $_
  if ($changed) {
    # Roll back onto copied pre-migration volumes; never erase either data generation.
    $restore = Get-Content -Raw -LiteralPath (Join-Path $backup 'docker-compose.override.yml') | ConvertFrom-Json -AsHashtable
    if (!$restore.volumes) { $restore.volumes = @{} }
    foreach ($name in $old.Keys) {
      $restore.services[$name].volumes = @($mounts[$name] | ForEach-Object {
        $alias = 'rollback-' + ($_.Name -replace '_','-')
        $restore.volumes[$alias] = @{ external = $true; name = $snapshots[$_.Name] }
        @{ type = 'volume'; source = $alias; target = $_.Destination; read_only = !$_.RW }
      })
    }
    SaveConfig $restore
    $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users')
    AssertHealthy
  } elseif ($stopped) {
    $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users')
  }
  throw $failure
}
