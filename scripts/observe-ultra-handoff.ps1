param([string]$ReleaseName='20261016-ultra-handoff-r3',[int]$TimeoutSeconds=600,[switch]$AssessOnly)
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$repo=Split-Path $PSScriptRoot -Parent
$directory=Join-Path $repo "artifacts/production-release-$ReleaseName"
if(!(Test-Path -LiteralPath $directory)){throw 'Release directory is missing.'}
$samples=[Collections.Generic.List[object]]::new()
$deadline=[DateTime]::UtcNow.AddSeconds($TimeoutSeconds)
$read=@'
import {readFile} from 'node:fs/promises';
try { console.log(await readFile('/workspace/generated/krea-ultra-handoff-phase.json','utf8')); }
catch { console.log('{}'); }
'@
$done=$false
if($AssessOnly){
 foreach($sample in @(Get-Content -LiteralPath (Join-Path $directory 'handoff-memory-samples.json') -Raw|ConvertFrom-Json)){$samples.Add($sample)}
 $done=$true
}else{
 try {
 while([DateTime]::UtcNow -lt $deadline){
  $raw=& docker.exe exec ai-gateway-harness node --input-type=module -e $read
  if($LASTEXITCODE -ne 0){throw 'Cannot read the verification phase.'}
  $phase=$raw|ConvertFrom-Json
  $textProcess=@(Get-NetTCPConnection -LocalPort 11436 -State Listen -ErrorAction SilentlyContinue).Count -gt 0
  $models=@()
  if($textProcess){
   try{$models=@((Invoke-RestMethod -Uri 'http://127.0.0.1:11436/api/ps' -TimeoutSec 3).models|ForEach-Object {[pscustomobject]@{name=$_.name;size=[long]$_.size;size_vram=[long]$_.size_vram;context_length=$_.context_length}})}catch{}
  }
  $stats=Invoke-RestMethod -Uri 'http://127.0.0.1:8188/system_stats' -TimeoutSec 5
  $torch=($stats.devices|Measure-Object -Property torch_vram_total -Sum).Sum
  $sameModel=@($models|Where-Object {$_.name -eq $phase.model -and $_.size -gt 0 -and $_.size_vram -ge $_.size}).Count -gt 0
  $samples.Add([pscustomobject]@{at=[DateTime]::UtcNow.ToString('o');phase=$phase.phase;text_process=$textProcess;text_models=$models;expected_model_loaded=$sameModel;torch_bytes=[long]$torch})
  if($phase.phase -eq 'done'){$done=$true;break}
  Start-Sleep -Seconds 1
 }
 } finally {
 $samples|ConvertTo-Json -Depth 10|Set-Content -LiteralPath (Join-Path $directory 'handoff-memory-samples.json') -Encoding utf8
 }
}
if(!$done){throw 'Verification did not reach its final phase.'}
$idle=256MB
$checks=[ordered]@{
 text_loaded_before=@($samples|Where-Object {$_.phase -eq 'text_loaded_before' -and $_.text_process -and $_.expected_model_loaded}).Count -gt 0
 text_stopped_before_image=@($samples|Where-Object {$_.phase -eq 'image_dispatch' -and !$_.text_process}).Count -gt 0
 image_model_loaded=@($samples|Where-Object {$_.phase -eq 'image_running' -and !$_.text_process -and $_.torch_bytes -gt $idle}).Count -gt 0
 # A different admitted task may already restart Ollama after ComfyUI releases VRAM.
 image_model_unloaded=@($samples|Where-Object {$_.phase -eq 'image_unloaded' -and $_.torch_bytes -le $idle}).Count -gt 0
 text_loaded_after=@($samples|Where-Object {$_.phase -eq 'text_loaded_after' -and $_.text_process -and $_.expected_model_loaded -and $_.torch_bytes -le $idle}).Count -gt 0
}
$checks|ConvertTo-Json|Set-Content -LiteralPath (Join-Path $directory 'handoff-memory-checks.json') -Encoding utf8
$checks|ConvertTo-Json -Compress
if(@($checks.Values|Where-Object {!$_}).Count){throw 'One or more physical GPU handoff checks failed.'}
