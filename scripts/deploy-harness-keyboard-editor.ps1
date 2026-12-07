$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$backup = Join-Path $root 'backups/20261104-harness-keyboard-editor-r1'
function Docker([string[]]$a) { $out = & docker.exe @a; if ($LASTEXITCODE -ne 0) { throw "Docker failed: $($a[0])" }; return ($out -join "`n") }
function AssertIdle {
  $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
  $check = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error("idle unavailable");const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
  $null = Docker @('exec','ai-gateway-harness-users','node','-e',$check)
}
function Healthy {
  $end = [DateTime]::UtcNow.AddMinutes(3)
  do {
    $states = (Docker @('inspect','--format','{{.State.Health.Status}}','ai-gateway-harness','ai-gateway-harness-users')) -split "`n"
    if (@($states | Where-Object { $_ -ne 'healthy' }).Count -eq 0) { return }
    Start-Sleep -Seconds 3
  } while ([DateTime]::UtcNow -lt $end)
  throw 'Harness did not become healthy.'
}
if (Test-Path -LiteralPath $backup) { throw 'Backup already exists.' }
$config = Get-Content -Raw -LiteralPath $file | ConvertFrom-Json -AsHashtable
if ($config.services.harness.image -ne 'ai-gateway-harness-admin:20261104-goal-editor-r1' -or $config.services.'harness-users'.image -ne 'ai-gateway-harness-users:20261104-goal-editor-r1') { throw 'Unexpected baseline.' }
AssertIdle
$protected = Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-harness-ultra','ai-gateway-postgres')
$miners = @(Get-CimInstance Win32_Process | Where-Object { $_.Name -match 'SRBMiner|onezerominer|rigel|miner' } | Select-Object ProcessId,Name,CreationDate)
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
try {
  AssertIdle
  $config.services.harness.image = 'ai-gateway-harness-admin:20261104-keyboard-editor-r1'
  $config.services.'harness-users'.image = 'ai-gateway-harness-users:20261104-keyboard-editor-r1'
  [IO.File]::WriteAllText($file,($config | ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
  $null = Docker @('compose','--project-directory',$root,'config','-q')
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users')
  Healthy
  if ((Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-access-gateway','ai-gateway-harness-ultra','ai-gateway-postgres')) -cne $protected) { throw 'Protected service changed.' }
  foreach ($old in $miners) { $p = Get-CimInstance Win32_Process -Filter "ProcessId=$($old.ProcessId)"; if (!$p -or $p.Name -ne $old.Name -or $p.CreationDate -ne $old.CreationDate) { throw 'Miner process changed.' } }
  'Keyboard editor deployed to admin and users.'
} catch {
  $failure = $_
  Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
  try { $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness','harness-users'); Healthy } catch { Write-Warning "Rollback requires attention: $_" }
  throw $failure
}
