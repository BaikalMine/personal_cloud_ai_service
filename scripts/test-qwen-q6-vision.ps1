$ErrorActionPreference = 'Stop'
$sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'));"
$active = & docker exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c $sql
if ($LASTEXITCODE -ne 0 -or $active.Trim() -ne '0') { throw 'GPU work active; vision smoke test deferred.' }
$config = Get-Content 'C:\ProgramData\AI-Inference-Worker\config.json' -Raw | ConvertFrom-Json
$image = [Drawing.Bitmap]::new(32,32)
$graphics = [Drawing.Graphics]::FromImage($image)
$stream = [IO.MemoryStream]::new()
try {
 $graphics.Clear([Drawing.Color]::Red)
 $image.Save($stream,[Drawing.Imaging.ImageFormat]::Png)
 $body = @{
  model='huihui_ai/Qwen3.8-abliterated:27b-q6_K'; stream=$false; think=$false; keep_alive=0
  options=@{num_predict=64}
  messages=@(@{role='user';content='Name the dominant color of this square in one English word.';images=@([Convert]::ToBase64String($stream.ToArray()))})
 } | ConvertTo-Json -Depth 10 -Compress
 $response = Invoke-RestMethod 'http://192.168.1.86:8197/api/chat' -Method Post -ContentType 'application/json' -Headers @{Authorization="Bearer $($config.INFERENCE_OLLAMA_CLIENT_KEY)"} -Body $body -TimeoutSec 180
 if (!$response.done -or $response.message.content -notmatch '\bred\b') { throw 'Q6 synthetic vision check failed.' }
 [pscustomobject]@{model=$response.model;visionPassed=$true;completionTokens=$response.eval_count;ordinaryOneShot=$true} | ConvertTo-Json -Compress
} finally { $graphics.Dispose(); $image.Dispose(); $stream.Dispose() }
