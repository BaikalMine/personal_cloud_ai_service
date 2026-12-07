param([string]$ReleaseName='20261016-harness-ultra-r7',[string]$JobID='746f9e75-7cf4-4b8a-bc06-4b94fb6a74ac')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$' -or $JobID -notmatch '^[a-f0-9-]{36}$'){throw 'Invalid verification target.'}
$settings=@{}
Get-Content -LiteralPath C:/ai-access-gateway/.env|ForEach-Object{if($_ -match '^([A-Z_]+)=(.*)$'){$settings[$Matches[1]]=$Matches[2].Trim('"').Trim("'")}}
function SQL($query){$result=& docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -v ON_ERROR_STOP=1 -c $query;if($LASTEXITCODE -ne 0){throw 'Verification session operation failed.'};return ($result -join "`n").Trim()}
$username=$settings.ADMIN_USERNAME.Replace("'","''")
$id=SQL "SELECT id FROM users WHERE username='$username' AND role='admin' AND disabled=false;"
if($id -notmatch '^\d+$'){throw 'Administrator unavailable.'}
$token=[Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
$hash=[Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($token))).ToLowerInvariant()
$null=SQL "INSERT INTO sessions(user_id,token_hash,expires_at,user_agent,ip) VALUES($id,'$hash',now()+interval '15 minutes','ultra-history-validation','127.0.0.1');"
try{
 $env:GATEWAY_VERIFY_SESSION=$token
 $env:ULTRA_HISTORY_RELEASE=$ReleaseName
 $env:ULTRA_HISTORY_JOB=$JobID
 & node.exe (Join-Path $PSScriptRoot 'verify-ultra-history-production.cjs')
 if($LASTEXITCODE -ne 0){throw 'Production history verification failed.'}
}finally{
 foreach($name in @('GATEWAY_VERIFY_SESSION','ULTRA_HISTORY_RELEASE','ULTRA_HISTORY_JOB')){Remove-Item -LiteralPath "Env:$name" -ErrorAction SilentlyContinue}
 $null=SQL "DELETE FROM sessions WHERE token_hash='$hash' AND user_agent='ultra-history-validation';"
}
