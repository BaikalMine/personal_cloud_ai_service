param([switch]$InstallNodes,[switch]$Generate,[switch]$SpeedBoost,[double]$Megapixels=1,[int]$TimeoutMinutes=15)
$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$report=Join-Path $repo 'artifacts/production-release-20261013-krea-ultra-r1'
$settings=@{}
Get-Content -LiteralPath 'C:/ai-access-gateway/.env'|ForEach-Object{if($_ -match '^([A-Z_]+)=(.*)$'){$settings[$Matches[1]]=$Matches[2].Trim('"').Trim("'")}}
function SQL([string]$query){$r=& docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -v ON_ERROR_STOP=1 -At -c $query;if($LASTEXITCODE -ne 0){throw 'Database operation failed'};return ($r -join "`n").Trim()}
$username=$settings.ADMIN_USERNAME.Replace("'","''")
$adminID=SQL "SELECT id FROM users WHERE username='$username' AND role='admin' AND disabled=false;"
if($adminID -notmatch '^\d+$'){throw 'Configured administrator is unavailable.'}
$token=[guid]::NewGuid().ToString('N')+[guid]::NewGuid().ToString('N')
$hash=[Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($token))).ToLowerInvariant()
$session=[Microsoft.PowerShell.Commands.WebRequestSession]::new()
$session.Cookies.Add([Net.Cookie]::new('gateway_session',$token,'/','127.0.0.1'))
$session.Cookies.Add([Net.Cookie]::new('gateway_session',$token,'/','192.168.1.86'))
$null=SQL "INSERT INTO sessions(user_id,token_hash,expires_at,user_agent,ip) VALUES($adminID,'$hash',now()+interval '45 minutes','krea-ultra-validation','127.0.0.1');"
function Web([string]$path,[string]$method='GET',$body=$null,[string]$csrf=''){
 $base=if($path.StartsWith('/admin/')){'http://192.168.1.86:8091'}else{'http://127.0.0.1:8090'}
 $params=@{Uri="$base$path";WebSession=$session;Method=$method;TimeoutSec=120;Headers=@{Origin=$base}}
 if($null -ne $body){$params.Body=$body}
 if($csrf){$params.Headers['X-CSRF-Token']=$csrf;$params.ContentType='application/json'}
 return Invoke-WebRequest @params
}
try {
 $page=Web '/generate'
 $csrf=[regex]::Match($page.Content,'name="csrf"\s+value="([^"]+)"').Groups[1].Value
 if(!$csrf){throw 'Missing CSRF token.'}
 if($InstallNodes){
  if((SQL "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed');") -ne '0'){throw 'Active GPU work; node installation deferred.'}
  $state=(Web '/admin/services/comfyui/runtime').Content|ConvertFrom-Json
  if(!$state.available -or !$state.version){throw 'Managed ComfyUI runtime is unavailable; no files changed.'}
  $target=[IO.Path]::GetFullPath('C:/Work/ComfyUI/custom_nodes/AI-Gateway-Krea2-Ultra')
  $parent=[IO.Path]::GetFullPath('C:/Work/ComfyUI/custom_nodes')
  if([IO.Path]::GetDirectoryName($target) -ne $parent){throw 'Unexpected node install path.'}
  if(Test-Path -LiteralPath $target){throw 'Node directory already exists; inspect before replacement.'}
  $source=Join-Path $repo 'integrations/comfy/krea2-ultra'
  $manifest=Get-Content -LiteralPath (Join-Path $source 'vendor/upstream.json') -Raw|ConvertFrom-Json
  foreach($p in $manifest.files.PSObject.Properties){if((Get-FileHash -LiteralPath (Join-Path $source "vendor/$($p.Name)")).Hash.ToLowerInvariant() -ne $p.Value){throw 'Vendor source hash changed.'}}
  $null=New-Item -ItemType Directory -Path $target
  Copy-Item -LiteralPath (Join-Path $source '__init__.py') -Destination $target
  Copy-Item -LiteralPath (Join-Path $source 'vendor') -Destination $target -Recurse
  $command=[guid]::NewGuid().ToString('N')
  $request=@{id=$command;action='restart';version=$state.version;force=$false;expires_at=[DateTime]::UtcNow.AddSeconds(18).ToString('o')}|ConvertTo-Json -Compress
  $response=(Web '/admin/services/comfyui/runtime' 'POST' $request $csrf).Content|ConvertFrom-Json
  if($response.receipt.state -eq 'failed'){throw 'Managed ComfyUI restart failed; inspect the runtime receipt. No generation submitted.'}
  $ready=$false
  for($i=0;$i -lt 90;$i++){
   $runtime=(Web "/admin/services/comfyui/runtime?id=$command").Content|ConvertFrom-Json
   if($runtime.receipt.state -eq 'failed'){throw 'Managed ComfyUI restart failed; inspect the runtime receipt. No generation submitted.'}
   try{$s=(Invoke-WebRequest 'http://127.0.0.1:8188/object_info/GatewayKreaUltraSampler' -TimeoutSec 3).Content|ConvertFrom-Json;if($s.GatewayKreaUltraSampler){$ready=$true;break}}catch{}
   Start-Sleep -Seconds 2
  }
  if(!$ready){throw 'ComfyUI did not register Ultra; no GPU generation submitted.'}
  'Ultra node registration confirmed.'
 }
 $page=Web '/generate'
 $csrf=[regex]::Match($page.Content,'name="csrf"\s+value="([^"]+)"').Groups[1].Value
 if(!$Generate){return}
 $button=[regex]::Match($page.Content,'<button[^>]*data-preset-id="krea2-ultra"[^>]*>').Value
 $model=[regex]::Match($button,'data-default-model-id="([^"]+)"').Groups[1].Value
 if(!$model){throw 'Ultra preset was not rendered.'}
 $width=[int]([Math]::Floor([Math]::Sqrt($Megapixels*1024*1024*3/4)/16)*16)
 $height=[int]([Math]::Floor([Math]::Sqrt($Megapixels*1024*1024*4/3)/16)*16)
 $requestID=[guid]::NewGuid().ToString('N')
 $body=@{csrf=$csrf;template_id='text-to-image';generation_workflow='krea2-ultra';model=$model;positive_prompt='An editorial photograph of an adult woman aged 35 wearing a navy cotton jacket over a white shirt, sitting at a wooden workbench in a bright ceramics studio. Both hands rest naturally beside a handmade ceramic cup. Natural skin texture, individual hair strands, fine woven fabric and subtle glaze imperfections. Soft window side light, neutral color balance, realistic proportions, uncluttered background, eye level 50mm lens.';negative_prompt='';width="$width";height="$height";aspect_ratio='3:4';output_megapixels="$Megapixels";steps='10';cfg='2';denoise='1';sampler='euler';scheduler='simple';seed='424242';dimension_multiple='16';max_longest_side='0';loras_configured='true';krea_ultra_step_swap='6';krea_ultra_low_cfg='1';krea_ultra_detail_amount='0.34';krea_ultra_speed_boost=$SpeedBoost.IsPresent.ToString().ToLowerInvariant();krea_ultra_grow_step='4';client_request_id=$requestID}
 $preflight=(Web '/generate/preflight' 'POST' $body).Content|ConvertFrom-Json
 if(!$preflight.ok){throw ('Ultra preflight failed: '+($preflight|ConvertTo-Json -Compress -Depth 8))}
 $accepted=(Web '/generate/run' 'POST' $body).Content|ConvertFrom-Json
 $jobID=$accepted.job_id
 $requestID=$accepted.request_id
 if(!$jobID){throw 'Gateway did not return a job identifier.'}
 [pscustomobject]@{accepted=$true;job_id=$jobID;request_id=$requestID;speed_boost=$SpeedBoost.IsPresent;size=@($width,$height)}|ConvertTo-Json -Compress
 $deadline=[DateTime]::UtcNow.AddMinutes($TimeoutMinutes)
 $terminal=$false
 while([DateTime]::UtcNow -lt $deadline){
  Start-Sleep -Seconds 4
  $status=(Web "/generate/recover?request_id=$requestID").Content|ConvertFrom-Json
  if($status.job_state -in @('completed','failed','cancelled')){$terminal=$true;break}
 }
 if(!$terminal){throw "Ultra job $jobID remains active; no automatic cancellation performed."}
 $status|ConvertTo-Json -Depth 30|Set-Content -LiteralPath (Join-Path $report "live-$requestID.json") -Encoding utf8
 [pscustomobject]@{job_id=$jobID;state=$status.job_state;message=$status.message;speed_boost=$SpeedBoost.IsPresent}|ConvertTo-Json -Compress
 if($status.job_state -ne 'completed'){throw 'Ultra validation generation did not complete.'}
} finally {$null=SQL "DELETE FROM sessions WHERE token_hash='$hash' AND user_agent='krea-ultra-validation';"}
