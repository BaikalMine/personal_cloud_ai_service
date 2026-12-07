param([switch]$Generate,[switch]$UIOnly,[ValidateSet(2,3)][int]$Parts=2,[ValidateSet('continuous','cinematic')][string]$Transition='continuous',[ValidateSet('http://127.0.0.1:8090','https://ai.neurodock.ru')][string]$Base='http://127.0.0.1:8090',[string]$ReleaseName='20261016-minimax-long-r2')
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
$null=SQL "INSERT INTO sessions(user_id,token_hash,expires_at,user_agent,ip) VALUES($id,'$hash',now()+interval '45 minutes','minimax-long-validation','127.0.0.1');"
try{
 $env:GATEWAY_VERIFY_SESSION=$token
 $env:MINIMAX_LONG_GENERATE=$Generate.IsPresent.ToString().ToLowerInvariant()
 $env:MINIMAX_LONG_UI_ONLY=$UIOnly.IsPresent.ToString().ToLowerInvariant()
 $env:MINIMAX_LONG_BASE=$Base
 $env:MINIMAX_LONG_RELEASE_NAME=$ReleaseName
 $env:MINIMAX_LONG_TRANSITION=$Transition
 $env:MINIMAX_LONG_PARTS="$Parts"
 & node.exe (Join-Path $PSScriptRoot 'verify-minimax-long.cjs')
 if($LASTEXITCODE -ne 0){throw 'MiniMax long-video verification failed.'}
}finally{
 Remove-Item Env:GATEWAY_VERIFY_SESSION -ErrorAction SilentlyContinue
 Remove-Item Env:MINIMAX_LONG_GENERATE -ErrorAction SilentlyContinue
 Remove-Item Env:MINIMAX_LONG_UI_ONLY -ErrorAction SilentlyContinue
 Remove-Item Env:MINIMAX_LONG_BASE -ErrorAction SilentlyContinue
 Remove-Item Env:MINIMAX_LONG_RELEASE_NAME -ErrorAction SilentlyContinue
 Remove-Item Env:MINIMAX_LONG_TRANSITION -ErrorAction SilentlyContinue
 Remove-Item Env:MINIMAX_LONG_PARTS -ErrorAction SilentlyContinue
 $null=SQL "DELETE FROM sessions WHERE token_hash='$hash' AND user_agent='minimax-long-validation';"
}
