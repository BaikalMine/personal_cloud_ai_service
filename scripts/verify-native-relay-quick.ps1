$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
function Sql([string]$sql) {
  $rows=$sql | docker exec -i ai-gateway-postgres psql -U ai_gateway -d ai_gateway -X -qAt -v ON_ERROR_STOP=1
  if ($LASTEXITCODE) {throw 'Smoke database operation failed'}
  return ($rows -join '').Trim()
}
$login='relay-smoke-'+[Guid]::NewGuid().ToString('N')
$id=$null
Push-Location $repo
try {
  $env:RELAY_SMOKE_LOGIN=$login
  $env:RELAY_SMOKE_PASSWORD=[Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
  $hash=& ./artifacts/native-tools/go1.26.6/go/bin/go.exe run ./artifacts/quick-krea-no-vosr/smoke-password.go
  if ($LASTEXITCODE -ne 0 -or $hash -notmatch '^\$bcrypt-sha256\$\$2[aby]\$\d\d\$[./a-zA-Z0-9]{53}$') {throw 'Could not initialize smoke password'}
  $id=Sql "INSERT INTO users(username,password_hash,role,account_expires_at,can_use_quick_generation,can_generate_text_to_image,can_use_advanced_generation_settings,can_use_comfyui,can_use_openwebui,can_use_harness,can_manage_mining,can_train_image_lora,can_generate_image_to_image,can_generate_video) VALUES ('$login','$hash','user',now()+interval '10 minutes',true,true,true,false,false,false,false,false,false,false) RETURNING id;"
  if ($id -notmatch '^\d+$') {throw 'Missing smoke id'}
  & node scripts/verify-native-relay-quick.cjs
  if ($LASTEXITCODE) {throw 'Quick preflight smoke failed'}
} finally {
  Remove-Item Env:RELAY_SMOKE_PASSWORD,Env:RELAY_SMOKE_LOGIN -ErrorAction SilentlyContinue
  if ($id -match '^\d+$') {
    if ((Sql "DELETE FROM users WHERE id=$id AND username='$login' AND role='user' RETURNING id;") -ne $id) {throw 'Smoke account cleanup failed'}
    Write-Output 'Temporary smoke user removed'
  }
  Pop-Location
}
