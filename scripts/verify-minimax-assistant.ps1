param([switch]$Run,[string]$ReadID='',[string]$ReplayID='',[ValidateSet('continuous','cinematic')][string]$Transition='continuous',[ValidateSet('http://127.0.0.1:8090','https://ai.neurodock.ru')][string]$Base='https://ai.neurodock.ru',[string]$ReleaseName='20261016-minimax-assistant-r1')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$settings=@{}
Get-Content -LiteralPath 'C:/ai-access-gateway/.env'|ForEach-Object{if($_ -match '^([A-Z_]+)=(.*)$'){$settings[$Matches[1]]=$Matches[2].Trim('"').Trim("'")}}
function SQL([string]$query){$r=& docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -v ON_ERROR_STOP=1 -At -c $query;if($LASTEXITCODE -ne 0){throw 'Database operation failed'};return ($r -join "`n").Trim()}
$username=$settings.ADMIN_USERNAME.Replace("'","''")
$id=SQL "SELECT id FROM users WHERE username='$username' AND role='admin' AND disabled=false;"
if($id -notmatch '^\d+$'){throw 'Administrator unavailable.'}
$token=[guid]::NewGuid().ToString('N')+[guid]::NewGuid().ToString('N')
$hash=[Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($token))).ToLowerInvariant()
$null=SQL "INSERT INTO sessions(user_id,token_hash,expires_at,user_agent,ip) VALUES($id,'$hash',now()+interval '45 minutes','minimax-assistant-validation','127.0.0.1');"
try{
 $env:GATEWAY_VERIFY_SESSION=$token
 $env:MINIMAX_ASSISTANT_RUN=$Run.IsPresent.ToString().ToLowerInvariant()
 $env:MINIMAX_ASSISTANT_BASE=$Base
 $env:MINIMAX_ASSISTANT_RELEASE=$ReleaseName
 $env:MINIMAX_ASSISTANT_READ_ID=$ReadID
 $env:MINIMAX_ASSISTANT_REPLAY_ID=$ReplayID
 $env:MINIMAX_ASSISTANT_TRANSITION=$Transition
 & node.exe (Join-Path $PSScriptRoot 'verify-minimax-assistant.cjs')
 if($LASTEXITCODE -ne 0){throw 'Long-video assistant verification failed.'}
}finally{
 Remove-Item Env:GATEWAY_VERIFY_SESSION -ErrorAction SilentlyContinue
 Remove-Item Env:MINIMAX_ASSISTANT_RUN -ErrorAction SilentlyContinue
 Remove-Item Env:MINIMAX_ASSISTANT_BASE -ErrorAction SilentlyContinue
 Remove-Item Env:MINIMAX_ASSISTANT_RELEASE -ErrorAction SilentlyContinue
 Remove-Item Env:MINIMAX_ASSISTANT_READ_ID -ErrorAction SilentlyContinue
 Remove-Item Env:MINIMAX_ASSISTANT_REPLAY_ID -ErrorAction SilentlyContinue
 Remove-Item Env:MINIMAX_ASSISTANT_TRANSITION -ErrorAction SilentlyContinue
 $null=SQL "DELETE FROM sessions WHERE token_hash='$hash' AND user_agent='minimax-assistant-validation';"
}
