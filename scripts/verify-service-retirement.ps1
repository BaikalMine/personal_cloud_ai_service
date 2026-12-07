param([string]$ReleaseName='20261016-service-retirement-r1')
$ErrorActionPreference='Stop'
if($ReleaseName -notmatch '^[a-z0-9-]+$'){throw 'Invalid release name.'}
$settings=@{}
Get-Content -LiteralPath C:/ai-access-gateway/.env|ForEach-Object{if($_ -match '^([A-Z_]+)=(.*)$'){$settings[$Matches[1]]=$Matches[2].Trim('"').Trim("'")}}
function SQL($query){$result=& docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -v ON_ERROR_STOP=1 -c $query;if($LASTEXITCODE -ne 0){throw 'Verification session operation failed.'};return ($result -join "`n").Trim()}
$username=$settings.ADMIN_USERNAME.Replace("'","''")
$id=SQL "SELECT id FROM users WHERE username='$username' AND role='admin' AND disabled=false;"
if($id -notmatch '^\d+$'){throw 'Administrator unavailable.'}
$token=[guid]::NewGuid().ToString('N')+[guid]::NewGuid().ToString('N')
$hash=[Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($token))).ToLowerInvariant()
$null=SQL "INSERT INTO sessions(user_id,token_hash,expires_at,user_agent,ip) VALUES($id,'$hash',now()+interval '15 minutes','service-retirement-validation','127.0.0.1');"
try{
 $env:GATEWAY_VERIFY_SESSION=$token
 $env:SERVICE_RETIREMENT_RELEASE=$ReleaseName
 & node.exe (Join-Path $PSScriptRoot 'verify-service-retirement.cjs')
 if($LASTEXITCODE -ne 0){throw 'Service retirement verification failed.'}
}finally{
 Remove-Item Env:GATEWAY_VERIFY_SESSION -ErrorAction SilentlyContinue
 Remove-Item Env:SERVICE_RETIREMENT_RELEASE -ErrorAction SilentlyContinue
 $null=SQL "DELETE FROM sessions WHERE token_hash='$hash' AND user_agent='service-retirement-validation';"
}
