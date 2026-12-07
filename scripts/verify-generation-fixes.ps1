$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$settings=@{}
Get-Content -LiteralPath 'C:/ai-access-gateway/.env'|ForEach-Object{if($_ -match '^([A-Z_]+)=(.*)$'){$settings[$Matches[1]]=$Matches[2].Trim('"').Trim("'")}}
function SQL([string]$query){$r=& docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -v ON_ERROR_STOP=1 -At -c $query;if($LASTEXITCODE -ne 0){throw 'Database operation failed'};return ($r -join "`n").Trim()}
$username=$settings.ADMIN_USERNAME.Replace("'","''")
$adminID=SQL "SELECT id FROM users WHERE username='$username' AND role='admin' AND disabled=false;"
if($adminID -notmatch '^\d+$'){throw 'Configured administrator is unavailable.'}
$token=[guid]::NewGuid().ToString('N')+[guid]::NewGuid().ToString('N')
$hash=[Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($token))).ToLowerInvariant()
$null=SQL "INSERT INTO sessions(user_id,token_hash,expires_at,user_agent,ip) VALUES($adminID,'$hash',now()+interval '15 minutes','generation-fixes-validation','127.0.0.1');"
try{
 $env:GATEWAY_VERIFY_SESSION=$token
 & node.exe (Join-Path $PSScriptRoot 'verify-generation-fixes.cjs')
 if($LASTEXITCODE -ne 0){throw 'Production browser verification failed.'}
}finally{
 Remove-Item Env:GATEWAY_VERIFY_SESSION -ErrorAction SilentlyContinue
 $null=SQL "DELETE FROM sessions WHERE token_hash='$hash' AND user_agent='generation-fixes-validation';"
}
