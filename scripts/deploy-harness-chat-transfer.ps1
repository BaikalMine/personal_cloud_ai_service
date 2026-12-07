[CmdletBinding()]
param([switch]$Execute)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if (!$Execute) { throw 'Explicit -Execute is required.' }
$root = 'C:/ai-access-gateway'
$repo = Split-Path $PSScriptRoot -Parent
$config = Join-Path $root 'docker-compose.override.yml'
$services = @('harness','harness-users')
$old = @{
  harness = 'sha256:fd9a942f293e28890b65ee39c609e67603bee6f5efded20f2de47cc15faeb531'
  'harness-users' = 'sha256:bb091e5f3cb1a3e42a42f98b1adc46389fdd31292ce5a2a5c6426afb7bc1deeb'
}
$new = @{
  harness = 'sha256:d6032392aa77f3a6e834523fa1d8448b37a4ab591f281b63ff383fcae2569222'
  'harness-users' = 'sha256:a9be65ff1a001093a35891a99af5019afec453e5a39e816c6b4026bb02fe9d7c'
}
$effectiveUser = @{ harness='1000:1000'; 'harness-users'='0:0' }
$oldMounts = @{}

function Docker([string[]]$Arguments) {
  $out = & docker.exe @Arguments
  if ($LASTEXITCODE -ne 0) { throw "Docker $($Arguments[0]) failed ($LASTEXITCODE)." }
  return ($out -join "`n")
}
function State($service) {
  return ((Docker @('inspect','--format','{{.Image}} {{.State.Health.Status}} {{.Config.User}}',"ai-gateway-$service")).Trim() -split ' ')
}
function Mounts($service) {
  $mounts = Docker @('inspect','--format','{{json .Mounts}}',"ai-gateway-$service") | ConvertFrom-Json
  return (ConvertTo-Json -InputObject @($mounts | Sort-Object Destination) -Depth 10 -Compress)
}
function AssertIdle {
  $out = & docker.exe exec ai-gateway-harness node --input-type=module -e (Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs'))
  if ($LASTEXITCODE -eq 2) { throw 'Harness is busy: admin chat. Deployment deferred.' }
  if ($LASTEXITCODE -ne 0 -or ($out | ConvertFrom-Json).running -ne 0) { throw 'Could not verify admin chat is idle.' }
  $probe = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error();const x=await r.json();if(!Number.isSafeInteger(x.running)||x.running<0)throw Error();console.log(x.running)}).catch(()=>process.exit(1))'
  if ((Docker @('exec','ai-gateway-harness-users','node','-e',$probe)).Trim() -ne '0') { throw 'Harness is busy: user chat. Deployment deferred.' }
  $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
  if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'GPU work is active. Deployment deferred.' }
}
function AssertRelease($expected) {
  $end = [DateTime]::UtcNow.AddMinutes(2)
  do {
    $ready = $true
    foreach ($service in $services) {
      $image,$health,$user = State $service
      if ($image -ne $expected[$service] -or $user -ne $effectiveUser[$service] -or (Mounts $service) -cne $oldMounts[$service]) { throw "Unexpected image, user or mounts: $service" }
      if ($health -ne 'healthy') { $ready = $false }
    }
    if ($ready) { return }
    Start-Sleep -Seconds 2
  } while ([DateTime]::UtcNow -lt $end)
  throw 'Harness health check did not pass.'
}

$hash = (Get-FileHash -LiteralPath $config).Hash
$cfg = Get-Content -Raw -LiteralPath $config | ConvertFrom-Json -AsHashtable
foreach ($service in $services) {
  $image,$health,$user = State $service
  if ($image -ne $old[$service] -or $cfg.services[$service].image -ne $old[$service] -or $health -ne 'healthy' -or $user -ne $effectiveUser[$service]) { throw "Unexpected baseline: $service" }
  if ((Docker @('image','inspect','--format','{{.Id}}',$new[$service])).Trim() -ne $new[$service]) { throw "Release image missing: $service" }
  $oldMounts[$service] = Mounts $service
}
AssertIdle
$backup = Join-Path $root ('backups/harness-chat-transfer-' + [DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss-fff'))
$null = New-Item -ItemType Directory -Path $backup
$acl = [Security.AccessControl.DirectorySecurity]::new()
$acl.SetAccessRuleProtection($true, $false)
foreach ($sid in @([Security.Principal.WindowsIdentity]::GetCurrent().User.Value,'S-1-5-18','S-1-5-32-544')) {
  $rule = [Security.AccessControl.FileSystemAccessRule]::new([Security.Principal.SecurityIdentifier]::new($sid),'FullControl','ContainerInherit,ObjectInherit','None','Allow')
  $acl.AddAccessRule($rule)
}
Set-Acl -LiteralPath $backup -AclObject $acl
$previous = Join-Path $backup 'docker-compose.override.yml'
Copy-Item -LiteralPath $config -Destination $previous
$next = Join-Path $backup 'next.json'
foreach ($service in $services) { $cfg.services[$service].image = $new[$service] }
[IO.File]::WriteAllText($next, ($cfg | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))
$changed = $false
$recreated = $false
try {
  AssertIdle
  if ((Get-FileHash -LiteralPath $config).Hash -ne $hash) { throw 'Compose changed concurrently.' }
  [IO.File]::Replace($next,$config,[NullString]::Value)
  $changed = $true
  $null = Docker @('compose','--project-directory',$root,'config','-q')
  AssertIdle
  $recreated = $true
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','--pull','never','harness','harness-users')
  AssertRelease $new
  $probe = 'const fs=require("node:fs"),p="/opt/harness/node_modules/@ai-gateway/harness-ui/";for(const [f,x] of [["client.js","GatewayTransferChatPicker"],["chat-memory-http.mjs","transferPreview"],["chat-memory-http.mjs","moveFact"],["chat-memory-http.mjs","setStatus"],["workspace-files.mjs","copyTree"]])if(!fs.readFileSync(p+f,"utf8").includes(x))process.exit(1);'
  foreach ($service in $services) {
    $null = Docker @('exec',"ai-gateway-$service",'node','-e',$probe)
  }
  Write-Output "Harness admin and users updated and healthy. Backup: $backup"
} catch {
  if ($changed) {
    try {
      $restore = Join-Path $backup 'restore.json'
      Copy-Item -LiteralPath $previous -Destination $restore
      [IO.File]::Replace($restore,$config,[NullString]::Value)
      if ($recreated) {
        $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','--pull','never','harness','harness-users')
        AssertRelease $old
      }
    } catch { Write-Warning "Rollback requires attention. Backup: $previous" }
  }
  throw
}
