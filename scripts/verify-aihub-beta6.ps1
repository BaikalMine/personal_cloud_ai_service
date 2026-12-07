param([switch]$Generate,[ValidateSet('http://127.0.0.1:8090','https://ai.neurodock.ru')][string]$Base='http://127.0.0.1:8090')
$ErrorActionPreference='Stop'
$envValues=@{}
Get-Content -LiteralPath 'C:/ai-access-gateway/.env'|ForEach-Object{if($_ -match '^([A-Z_]+)=(.*)$'){$envValues[$Matches[1]]=$Matches[2].Trim('"').Trim("'")}}
function SQL([string]$query){$r=& docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -v ON_ERROR_STOP=1 -At -c $query;if($LASTEXITCODE -ne 0){throw 'Database operation failed'};return ($r -join "`n").Trim()}
$username=$envValues.ADMIN_USERNAME.Replace("'","''")
$id=SQL "SELECT id FROM users WHERE username='$username' AND role='admin' AND disabled=false;"
if($id -notmatch '^\d+$'){throw 'Administrator unavailable.'}
$token=[guid]::NewGuid().ToString('N')+[guid]::NewGuid().ToString('N')
$hash=[Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($token))).ToLowerInvariant()
$null=SQL "INSERT INTO sessions(user_id,token_hash,expires_at,user_agent,ip) VALUES($id,'$hash',now()+interval '45 minutes','aihub-beta6-validation','127.0.0.1');"
try{
 $env:GATEWAY_VERIFY_SESSION=$token
 $env:AIHUB_VERIFY_GENERATE=$Generate.IsPresent.ToString().ToLowerInvariant()
 $env:AIHUB_VERIFY_BASE=$Base
 & node.exe (Join-Path $PSScriptRoot 'verify-aihub-beta6.cjs')
 if($LASTEXITCODE -ne 0){throw 'AIHUB beta6 verification failed.'}
}finally{
 Remove-Item Env:GATEWAY_VERIFY_SESSION -ErrorAction SilentlyContinue
 Remove-Item Env:AIHUB_VERIFY_GENERATE -ErrorAction SilentlyContinue
 Remove-Item Env:AIHUB_VERIFY_BASE -ErrorAction SilentlyContinue
 $null=SQL "DELETE FROM sessions WHERE token_hash='$hash' AND user_agent='aihub-beta6-validation';"
}
