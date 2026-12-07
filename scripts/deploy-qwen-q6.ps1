$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:\ai-access-gateway'
$override = Join-Path $root 'docker-compose.override.yml'
$envPath = Join-Path $root '.env'
$backup = Join-Path $root 'backups/qwen-q6-20261011-r1'
$old = 'huihui_ai/Qwen3.8-abliterated:27b-q8_0'
$new = 'huihui_ai/Qwen3.8-abliterated:27b-q6_K'
$image = 'ai-gateway-harness:0.2.1-alpha.2-q6-r1'
$utf8 = [Text.UTF8Encoding]::new($false)
function Docker([string[]]$Arguments) {
 $result = & docker.exe @Arguments
 if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($Arguments[0])" }
 return $result
}
function AssertIdle {
 $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
 if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'GPU work active; model migration deferred.' }
 $code = Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs') -Raw
 $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$code)
}
function WaitHealthy([string]$name) {
 for ($i=0;$i -lt 60;$i++) {
  if ((Docker @('inspect','--format','{{.State.Health.Status}}',$name)).Trim() -eq 'healthy') { return }
  Start-Sleep -Seconds 2
 }
 throw "Readiness failed: $name"
}
function SetEnvironment([string]$text,[string]$key,[string]$value) {
 $pattern = '(?m)^'+[regex]::Escape($key)+'=[^\r\n]*'
 $count = [regex]::Matches($text,$pattern).Count
 if ($count -gt 1) { throw "Duplicate environment field: $key" }
 if ($count -eq 0) { return $text+"`r`n$key=$value`r`n" }
 return [regex]::Replace($text,$pattern,[System.Text.RegularExpressions.MatchEvaluator]{ param($match) "$key=$value" })
}
$overlay = Get-Content -LiteralPath $override -Raw | ConvertFrom-Json
if ($overlay.services.harness.image -ne 'ai-gateway-harness:0.2.1-alpha.2-task-retention-r1') { throw 'Harness baseline changed.' }
if ((Docker @('image','inspect','--format','{{.Id}}',$image)).Trim() -ne 'sha256:ba82c84f97c9c0348dfdb0f82ee6646b00877f0ee1903281aff7333a8838c7f3') { throw 'Candidate image changed.' }
$installed = @( (Invoke-RestMethod 'http://127.0.0.1:11434/api/tags' -TimeoutSec 10).models )
if (!($installed | Where-Object name -eq $new)) { throw 'Q6 is not installed.' }
$container = (Docker @('inspect','ai-gateway-harness') | ConvertFrom-Json)[0]
$models = @((@($container.Config.Env | Where-Object { $_.StartsWith('HARNESS_MODELS=') })[0].Substring(15) | ConvertFrom-Json) | Where-Object id -ne $old)
if (!($models | Where-Object id -eq $new)) { throw 'Q6 is not in the effective catalog.' }
$catalog = ConvertTo-Json -InputObject $models -Depth 20 -Compress
$environment = (Get-Content -LiteralPath $envPath -Raw).Replace($old,$new).Replace('Qwen 27B Q8','Qwen 27B Q6')
$environment = SetEnvironment $environment 'HARNESS_MODELS' "'$catalog'"
foreach ($p in $overlay.services.app.environment.PSObject.Properties) {
 if ($p.Value -is [string] -and $p.Value.Contains($old)) { $p.Value = $p.Value.Replace($old,$new).Replace('Qwen 27B Q8','Qwen 27B Q6') }
}
$overlay.services.harness.environment.HARNESS_MODELS = $catalog
$overlay.services.harness.image = $image
AssertIdle
if (Test-Path -LiteralPath $backup) { throw 'Backup already exists.' }
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
foreach ($file in @('.env','docker-compose.override.yml')) { Copy-Item -LiteralPath (Join-Path $root $file) -Destination (Join-Path $backup $file) }
$null = Docker @('cp','ai-gateway-harness:/data/dsh/profiles/web/cordis.patch.yml',(Join-Path $backup 'cordis.patch.yml'))
$nativeHash = (Get-FileHash 'C:\ProgramData\AI-Inference-Worker\inference-worker.exe').Hash
$configHash = (Get-FileHash 'C:\ProgramData\AI-Inference-Worker\config.json').Hash
$protected = @(Get-CimInstance Win32_Process | Where-Object { $_.Name -match 'miner|ollama|rigel|t-rex' -or $_.Name -in @('python.exe','mining-agent.exe','inference-worker.exe') } | Select-Object ProcessId,CreationDate)
$changed = $false
try {
 AssertIdle
 $null = Docker @('compose','--project-directory',$root,'stop','harness','app')
 $changed = $true
 [IO.File]::WriteAllText($envPath,$environment,$utf8)
 [IO.File]::WriteAllText($override,($overlay | ConvertTo-Json -Depth 100),$utf8)
 $null = Docker @('compose','--project-directory',$root,'config','-q')
 $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app','harness')
 WaitHealthy 'ai-access-gateway'
 WaitHealthy 'ai-gateway-harness'
 $code = Get-Content -LiteralPath (Join-Path $repo 'integrations/harness/tools/migrate-qwen-selection.mjs') -Raw
 $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',$code)
} catch {
 $failure = $_
 if ($changed) {
  $null = Docker @('compose','--project-directory',$root,'stop','harness','app')
  foreach ($file in @('.env','docker-compose.override.yml')) { Copy-Item -LiteralPath (Join-Path $backup $file) -Destination (Join-Path $root $file) -Force }
  $null = Docker @('run','--rm','--network','none','--user','1000:1000','--entrypoint','node',
   '--mount','type=volume,source=ai-access-gateway_harness-data,target=/data',
   '--mount',"type=bind,source=$(Join-Path $backup 'cordis.patch.yml'),target=/restore/cordis.patch.yml,readonly",
   '--mount',"type=bind,source=$(Join-Path $PSScriptRoot 'restore-harness-model-profile.mjs'),target=/restore-profile.mjs,readonly",
   'ai-gateway-harness:0.2.1-alpha.2-task-retention-r1','/restore-profile.mjs')
  $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','app','harness')
 }
 throw $failure
}
if ((Get-FileHash 'C:\ProgramData\AI-Inference-Worker\inference-worker.exe').Hash -ne $nativeHash -or
 (Get-FileHash 'C:\ProgramData\AI-Inference-Worker\config.json').Hash -ne $configHash) { throw 'Unrelated native configuration changed.' }
$now = @(Get-CimInstance Win32_Process | Select-Object ProcessId,CreationDate)
foreach($p in $protected) { if(!($now | Where-Object { $_.ProcessId -eq $p.ProcessId -and $_.CreationDate -eq $p.CreationDate })){ throw 'Unrelated host process changed.' } }
'Q6 configured in production; saved Harness choices migrated; Q8 not deleted yet.'
