$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$go = Join-Path $repo 'artifacts/native-tools/go1.26.6/go/bin/go.exe'
$name = 'qa-h3-motion-' + [Guid]::NewGuid().ToString('N').Substring(0,12)
$id = $null

function Invoke-QaSql([string]$query) {
    $value = $query | docker.exe exec -i ai-gateway-postgres psql -U ai_gateway -d ai_gateway -X -qAt -v ON_ERROR_STOP=1
    if ($LASTEXITCODE) { throw 'Disposable H3 prompt account operation failed.' }
    return ($value -join '').Trim()
}

Push-Location $repo
try {
    $active = Invoke-QaSql "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled')) + (SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'));"
    if ($active -ne '0') { throw 'GPU queue is not idle; did not enqueue benchmark assistant.' }
    $env:RELAY_SMOKE_PASSWORD = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
    $hash = & $go run ./artifacts/quick-krea-no-vosr/smoke-password.go
    if ($LASTEXITCODE -ne 0 -or $hash -notmatch '^\$bcrypt-sha256\$\$2[aby]\$\d\d\$[./a-zA-Z0-9]{53}$') { throw 'Could not initialize QA credentials.' }
    $id = Invoke-QaSql "INSERT INTO users(username,password_hash,role,account_expires_at,can_use_quick_generation,can_generate_text_to_image,can_use_advanced_generation_settings,can_use_comfyui,can_use_openwebui,can_use_harness,can_manage_mining,can_train_image_lora,can_generate_image_to_image,can_generate_video,pause_mining_for_quick_generation) VALUES ('$name','$hash','admin',now()+interval '15 minutes',true,false,true,false,false,false,false,false,false,true,true) RETURNING id;"
    if ($id -notmatch '^\d+$') { throw 'Missing disposable H3 account ID.' }
    $env:H3_MOTION_ASSISTANT_USER = $name
    & node ./scripts/prepare-h3-motion-prompt.cjs
    if ($LASTEXITCODE) { throw 'H3 benchmark assistant request failed.' }
} finally {
    Remove-Item Env:RELAY_SMOKE_PASSWORD,Env:H3_MOTION_ASSISTANT_USER -ErrorAction SilentlyContinue
    try {
        if ($id -match '^\d+$' -and (Invoke-QaSql "DELETE FROM users WHERE id=$id AND username='$name' AND NOT EXISTS (SELECT 1 FROM prompt_assistant_jobs WHERE user_id=$id AND state IN ('queued','running')) AND NOT EXISTS (SELECT 1 FROM quick_generation_mining_leases WHERE user_id=$id) RETURNING id;") -ne $id) {
            Write-Warning 'Disposable account kept while inference or its durable mining lease settles; its login expires automatically.'
        }
    } finally { Pop-Location }
}
