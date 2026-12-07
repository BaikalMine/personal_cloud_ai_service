$ErrorActionPreference = 'Stop'
$config = Get-Content -LiteralPath 'C:/ProgramData/AI-Update-Agent/config.json' -Raw | ConvertFrom-Json
if ([IO.Path]::GetFullPath($config.comfyui.working_directory).TrimEnd('\') -ne 'C:\Work\ComfyUI') { throw 'Unexpected ComfyUI root.' }
$endpoint = "http://127.0.0.1:$([int]($config.listen_address.Split(':')[-1]))/v1/comfy-runtime"
$headers = @{Authorization="Bearer $($config.token)"}
$queue = Invoke-RestMethod 'http://127.0.0.1:8188/queue' -TimeoutSec 12
if (@($queue.queue_running).Count -or @($queue.queue_pending).Count) { throw 'ComfyUI queue is active.' }
$sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'));"
$active = & docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c $sql
if ($LASTEXITCODE -ne 0 -or $active.Trim() -ne '0') { throw 'Gateway GPU work is active.' }
$miners = @(Get-CimInstance Win32_Process | Where-Object { $_.Name -match 'SRBMiner|onezerominer|rigel|miner' } | Select-Object ProcessId,Name,CreationDate)
$before = Invoke-RestMethod -Uri $endpoint -Headers $headers -TimeoutSec 12
if (!$before.running -or !$before.ready -or $before.state -ne 'ready') { throw 'ComfyUI is not managed and ready.' }
$request = @{id=[guid]::NewGuid().ToString('N'); action='restart'; version=$before.version; force=$false; expires_at=[DateTime]::UtcNow.AddSeconds(20).ToString('o')} | ConvertTo-Json -Compress
$result = Invoke-RestMethod -Uri $endpoint -Method Post -Headers $headers -ContentType 'application/json' -Body $request -TimeoutSec 35
if (!$result.receipt -or $result.receipt.code -ne 'command_completed') { throw 'ComfyUI restart was not confirmed.' }
for ($attempt=0; $attempt -lt 90; $attempt++) {
  Start-Sleep -Seconds 2
  $result = Invoke-RestMethod -Uri $endpoint -Headers $headers -TimeoutSec 12
  if ($result.ready) { break }
  if (!$result.running -and $attempt -gt 4) { throw 'ComfyUI exited during startup.' }
}
if (!$result.ready) { throw 'ComfyUI is not ready.' }
$models = Invoke-RestMethod 'http://127.0.0.1:8188/api/lm/loras/base-models?limit=0' -TimeoutSec 25
if (!$models.success) { throw 'LoRA Manager unavailable after restart.' }
foreach ($old in $miners) { $p = Get-CimInstance Win32_Process -Filter "ProcessId=$($old.ProcessId)"; if (!$p -or $p.Name -ne $old.Name -or $p.CreationDate -ne $old.CreationDate) { throw 'Miner process changed.' } }
"ComfyUI ready; LoRA Manager available; miner unchanged; base models: $(@($models.base_models).Count)."
