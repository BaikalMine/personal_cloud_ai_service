param([ValidateSet('prompt','video')][string]$Source='prompt', [ValidateSet('flux','qwen21')][string]$Refiner='flux')
$ErrorActionPreference='Stop'
$root=Split-Path $PSScriptRoot -Parent
function SQL([string]$query){$r=docker exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -v ON_ERROR_STOP=1 -tA -c $query;if($LASTEXITCODE -ne 0){throw 'Test session SQL failed'};return $r}
if((SQL "SELECT id FROM users WHERE username='workflow-test' AND role='user' AND pause_mining_for_quick_generation") -ne '193'){throw 'Test account or mining policy mismatch'}
$token=[Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
$hash=[Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($token))).ToLowerInvariant()
try{
 SQL "INSERT INTO sessions(user_id,token_hash,expires_at,user_agent,ip) VALUES(193,'$hash',now()+interval '25 minutes','aihub-v2-production-smoke','127.0.0.1')" | Out-Null
 docker run --rm --entrypoint node -e "SMOKE_SESSION=$token" -e "SMOKE_SOURCE=$Source" -e "SMOKE_REFINER=$Refiner" -v "${root}:/workspace" -w /workspace ai-access-gateway-playwright-tests:1.62.1 scripts/verify-aihub-v2-production.cjs
 if($LASTEXITCODE -ne 0){throw 'AIHUB V2 production smoke failed'}
}finally{SQL "DELETE FROM sessions WHERE token_hash='$hash' AND user_id=193" | Out-Null;$token=$null}
