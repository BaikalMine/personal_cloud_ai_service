$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$go = Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
$name = 'qa-minimax-' + [Guid]::NewGuid().ToString('N').Substring(0, 12)
$id = $null
function Sql([string]$query) {
    $value = $query | docker.exe exec -i ai-gateway-postgres psql -U ai_gateway -d ai_gateway -X -qAt -v ON_ERROR_STOP=1
    if ($LASTEXITCODE) { throw 'Disposable smoke account operation failed.' }
    return ($value -join '').Trim()
}
Push-Location $repo
try {
    $env:RELAY_SMOKE_PASSWORD = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
    $hash = & $go run ./artifacts/quick-krea-no-vosr/smoke-password.go
    if ($LASTEXITCODE -ne 0 -or $hash -notmatch '^\$bcrypt-sha256\$\$2[aby]\$\d\d\$[./a-zA-Z0-9]{53}$') {
        throw 'Could not initialize smoke credentials.'
    }
    $id = Sql "INSERT INTO users(username,password_hash,role,account_expires_at,can_use_quick_generation,can_generate_text_to_image,can_use_advanced_generation_settings,can_use_comfyui,can_use_openwebui,can_use_harness,can_manage_mining,can_train_image_lora,can_generate_image_to_image,can_generate_video) VALUES ('$name','$hash','user',now()+interval '5 minutes',true,true,true,false,false,false,false,false,true,false) RETURNING id;"
    if ($id -notmatch '^\d+$') { throw 'Missing disposable smoke account ID.' }
    $env:GATEWAY_RELEASE_SMOKE_USER = $name
    & node ./scripts/verify-minimax-curtain-release.cjs
    if ($LASTEXITCODE) { throw 'Authenticated production smoke failed.' }
} finally {
    Remove-Item Env:RELAY_SMOKE_PASSWORD,Env:GATEWAY_RELEASE_SMOKE_USER -ErrorAction SilentlyContinue
    try {
        if ($id -match '^\d+$' -and (Sql "DELETE FROM users WHERE id=$id AND username='$name' RETURNING id;") -ne $id) {
            Write-Warning 'Disposable login cleanup not confirmed; the account expires automatically.'
        }
    } finally { Pop-Location }
}
