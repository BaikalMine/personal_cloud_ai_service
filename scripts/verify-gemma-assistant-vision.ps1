param([switch]$Run)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$go = Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
$name = 'qa-gemma-vision-' + [Guid]::NewGuid().ToString('N').Substring(0,12)
$id = $null
function Sql([string]$query) {
    $value = $query | docker.exe exec -i ai-gateway-postgres psql -U ai_gateway -d ai_gateway -X -qAt -v ON_ERROR_STOP=1
    if ($LASTEXITCODE) { throw 'Disposable vision test account operation failed.' }
    return ($value -join '').Trim()
}
Push-Location $repo
try {
    $env:RELAY_SMOKE_PASSWORD = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
    $hash = & $go run ./artifacts/quick-krea-no-vosr/smoke-password.go
    if ($LASTEXITCODE -ne 0 -or $hash -notmatch '^\$bcrypt-sha256\$\$2[aby]\$\d\d\$[./a-zA-Z0-9]{53}$') { throw 'Could not initialize smoke credentials.' }
    $pauseMining = $Run.IsPresent.ToString().ToLowerInvariant()
    $id = Sql "INSERT INTO users(username,password_hash,role,account_expires_at,can_use_quick_generation,can_generate_text_to_image,can_use_advanced_generation_settings,can_use_comfyui,can_use_openwebui,can_use_harness,can_manage_mining,can_train_image_lora,can_generate_image_to_image,can_generate_video,pause_mining_for_quick_generation) VALUES ('$name','$hash','admin',now()+interval '15 minutes',true,true,true,false,false,false,false,false,true,false,$pauseMining) RETURNING id;"
    if ($id -notmatch '^\d+$') { throw 'Missing disposable vision account ID.' }
    $env:GATEWAY_RELEASE_SMOKE_USER = $name
    $arguments = @('./scripts/verify-gemma-assistant-vision.cjs')
    if ($Run) { $arguments += '--run' }
    & node @arguments
    if ($LASTEXITCODE) { throw 'Gemma vision verification failed.' }
} finally {
    Remove-Item Env:RELAY_SMOKE_PASSWORD,Env:GATEWAY_RELEASE_SMOKE_USER -ErrorAction SilentlyContinue
    try {
        if ($id -match '^\d+$' -and (Sql "DELETE FROM users WHERE id=$id AND username='$name' AND NOT EXISTS (SELECT 1 FROM prompt_assistant_jobs WHERE user_id=$id AND state IN ('queued','running')) RETURNING id;") -ne $id) {
            Write-Warning 'Disposable account cleanup not confirmed; it expires automatically.'
        }
    } finally { Pop-Location }
}
