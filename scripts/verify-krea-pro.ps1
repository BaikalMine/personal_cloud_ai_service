param([switch]$Generate,[string]$Mode='text',[string]$Settings='{}',[ValidateRange(1,4)][int]$References=1,[switch]$Cancel,[ValidateRange(256,4096)][int]$Width=640,[ValidateRange(256,4096)][int]$Height=832)
$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot -Parent
$envValues=@{}
Get-Content -LiteralPath 'C:/ai-access-gateway/.env'|ForEach-Object{if($_ -match '^([A-Z_]+)=(.*)$'){$envValues[$Matches[1]]=$Matches[2].Trim('"').Trim("'")}}
function SQL([string]$query){$r=& docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -v ON_ERROR_STOP=1 -At -c $query;if($LASTEXITCODE -ne 0){throw 'Database operation failed'};return ($r -join "`n").Trim()}
$username=$envValues.ADMIN_USERNAME.Replace("'","''")
$id=SQL "SELECT id FROM users WHERE username='$username' AND role='admin' AND disabled=false;"
if($id -notmatch '^\d+$'){throw 'Administrator unavailable.'}
$token=[guid]::NewGuid().ToString('N')+[guid]::NewGuid().ToString('N')
$hash=[Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($token))).ToLowerInvariant()
$null=SQL "INSERT INTO sessions(user_id,token_hash,expires_at,user_agent,ip) VALUES($id,'$hash',now()+interval '90 minutes','krea-pro-validation','127.0.0.1');"
try{
 $env:GATEWAY_VERIFY_SESSION=$token
 $env:KREA_PRO_VERIFY_MODE=$Mode
 $env:KREA_PRO_VERIFY_SETTINGS=$Settings
 $env:KREA_PRO_VERIFY_GENERATE=$Generate.IsPresent.ToString().ToLowerInvariant()
 $env:KREA_PRO_VERIFY_REFERENCES=$References.ToString()
 $env:KREA_PRO_VERIFY_CANCEL=$Cancel.IsPresent.ToString().ToLowerInvariant()
 $env:KREA_PRO_VERIFY_WIDTH=$Width.ToString()
 $env:KREA_PRO_VERIFY_HEIGHT=$Height.ToString()
 & node.exe (Join-Path $PSScriptRoot 'verify-krea-pro.cjs')
 if($LASTEXITCODE -ne 0){throw 'Krea2 Pro validation failed; inspect saved report.'}
}finally{
 foreach($key in @('GATEWAY_VERIFY_SESSION','KREA_PRO_VERIFY_MODE','KREA_PRO_VERIFY_SETTINGS','KREA_PRO_VERIFY_GENERATE','KREA_PRO_VERIFY_REFERENCES','KREA_PRO_VERIFY_CANCEL','KREA_PRO_VERIFY_WIDTH','KREA_PRO_VERIFY_HEIGHT')){Remove-Item "Env:$key" -ErrorAction SilentlyContinue}
 $null=SQL "DELETE FROM sessions WHERE token_hash='$hash' AND user_agent='krea-pro-validation';"
}
