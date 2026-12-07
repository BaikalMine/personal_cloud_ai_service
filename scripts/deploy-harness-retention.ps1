$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$name = '20261029-harness-retention-r1'
$backup = Join-Path $root "backups/$name"
function Docker([string[]]$ArgsList) { $out = & docker.exe @ArgsList; if ($LASTEXITCODE) { throw "Docker failed: $($ArgsList[0])" }; return ($out -join "`n") }
if (Test-Path $backup) { throw 'Backup already exists' }
$settings = Get-Content -Raw $file | ConvertFrom-Json -AsHashtable
if ($settings.services.ContainsKey('harness-retention') -or $settings.services.'krea-ultra'.image -ne 'ai-gateway-harness-ultra:20261019-harness-moss-r1') { throw 'Unexpected production baseline' }
$image = "ai-gateway-harness-retention:$name"
$null = Docker @('build','--pull=false','-f',(Join-Path $repo 'scripts/harness-retention.Dockerfile'),'-t',$image,$repo)
$protected = @('ai-access-gateway','ai-gateway-harness','ai-gateway-harness-users','ai-gateway-harness-ultra','ai-gateway-harness-egress','ai-gateway-postgres','ai-content-moderator','interminer-fleet','interminer-fleet-postgres','comfyui-nginx')
$before = Docker (@('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}') + $protected)
$native = @(Get-CimInstance Win32_Process | Where-Object { $_.Name -match 'miner|ollama|rigel|inference-worker' -or ($_.Name -eq 'python.exe' -and $_.CommandLine -match 'ComfyUI') } | Select-Object ProcessId,Name,CreationDate)
$null = New-Item -ItemType Directory -Path $backup
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
$settings.services['harness-retention'] = @{
 image=$image;container_name='ai-gateway-harness-retention';user='1000:1000';read_only=$true;network_mode='none';restart='unless-stopped';init=$true
 volumes=@('harness-ultra-data:/data','harness-workspace:/workspace',@{type='bind';source='C:/Work/ComfyUI/output';target='/comfy-output'})
 tmpfs=@('/tmp:rw,noexec,nosuid,nodev,size=16m');security_opt=@('no-new-privileges:true');cap_drop=@('ALL');mem_limit='256m';cpus=0.5;pids_limit=64
 logging=@{driver='json-file';options=@{'max-size'='2m';'max-file'='3'}}
}
try {
 [IO.File]::WriteAllText($file,($settings | ConvertTo-Json -Depth 100),[Text.UTF8Encoding]::new($false))
 $null = Docker @('compose','--project-directory',$root,'config','-q')
 $null = Docker @('compose','--project-directory',$root,'up','-d','--no-deps','harness-retention')
 $deadline=[DateTime]::UtcNow.AddMinutes(2)
 do {
  Start-Sleep -Seconds 2
  $out = Docker @('logs','--tail','1','ai-gateway-harness-retention')
  try { $report = $out | ConvertFrom-Json } catch { $report=$null }
  if ([DateTime]::UtcNow -gt $deadline) { throw 'Retention worker did not complete initial scan' }
 } while (!$report)
 if ($report.error -or $report.errors -gt 0) { throw 'Retention worker reported an error; inspect counts and retry' }
 if ((Docker (@('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}') + $protected)) -cne $before) { throw 'A protected service changed' }
 foreach ($old in $native) { $current=Get-CimInstance Win32_Process -Filter "ProcessId=$($old.ProcessId)"; if (!$current -or $current.Name -ne $old.Name -or $current.CreationDate -ne $old.CreationDate) { throw 'A native process changed' } }
 $report | ConvertTo-Json -Compress
} catch {
 try { $null = Docker @('compose','--project-directory',$root,'stop','harness-retention') } catch {}
 Copy-Item -LiteralPath (Join-Path $backup 'docker-compose.override.yml') -Destination $file -Force
 throw
}
