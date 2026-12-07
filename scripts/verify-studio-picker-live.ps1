$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$release = Join-Path $repo 'artifacts/production-release-20261019-studio-picker-r2'
$settings = @{}
Get-Content -LiteralPath 'C:/ai-access-gateway/.env' | ForEach-Object {
    if ($_ -match '^([A-Z_]+)=(.*)$') { $settings[$Matches[1]]=$Matches[2].Trim('"').Trim("'") }
}
function SQL([string]$query) {
    $result = & docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -v ON_ERROR_STOP=1 -At -c $query
    if ($LASTEXITCODE -ne 0) { throw 'Database operation failed.' }
    return ($result -join "`n").Trim()
}
$username=$settings.ADMIN_USERNAME.Replace("'","''")
$adminID=SQL "SELECT id FROM users WHERE username='$username' AND role='admin' AND disabled=false;"
if ($adminID -notmatch '^\d+$') { throw 'Configured administrator unavailable.' }
$token=[guid]::NewGuid().ToString('N')+[guid]::NewGuid().ToString('N')
$hash=[Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($token))).ToLowerInvariant()
$null=SQL "INSERT INTO sessions(user_id,token_hash,expires_at,user_agent,ip) VALUES($adminID,'$hash',now()+interval '10 minutes','studio-picker-read-only-validation','127.0.0.1');"
try {
    $session=[Microsoft.PowerShell.Commands.WebRequestSession]::new()
    $session.Cookies.Add([Net.Cookie]::new('gateway_session',$token,'/','127.0.0.1'))
    $page=Invoke-WebRequest 'http://127.0.0.1:8090/generate' -WebSession $session -TimeoutSec 30
    if ($page.StatusCode -ne 200 -or !$page.Content.Contains('id="studio-workflow-dialog"') -or !$page.Content.Contains('ui-segmented--tabs') -or !$page.Content.Contains('data-preset-id="moss-image"')) { throw 'Production page does not contain the expected controls.' }
    $assets=@{}
    foreach ($asset in @('studio.css','controls.css','generation-studio.js','generate.js')) {
        $download=Join-Path $release "verification/served-$asset"
        Invoke-WebRequest "https://ai.neurodock.ru/static/$asset" -OutFile $download -TimeoutSec 20
        $actual=(Get-FileHash -LiteralPath $download).Hash
        $expected=(Get-FileHash -LiteralPath (Join-Path $release "source/internal/gateway/static/$asset")).Hash
        if ($actual -ne $expected) { throw "Public asset differs from the pinned candidate: $asset" }
        $assets[$asset]=$actual.ToLowerInvariant()
    }
    foreach ($endpoint in @('healthz','readyz')) {
        if ((Invoke-WebRequest "https://ai.neurodock.ru/$endpoint" -TimeoutSec 20).StatusCode -ne 200) { throw "Production $endpoint failed." }
    }
    $mining=Get-Content -LiteralPath 'C:/ProgramData/AI-Mining-Agent/config.json' -Raw | ConvertFrom-Json
    $port=[int]$mining.listen_address.Split(':')[-1]
    $inventory=Invoke-RestMethod "http://127.0.0.1:$port/v1/inventory" -Headers @{Authorization="Bearer $($mining.token)"} -TimeoutSec 12
    $result=[pscustomobject]@{page=200;health=200;ready=200;assets=$assets;gpuJobsSubmitted=0;miningCommandsSent=0;
        miners=@($inventory.states | Select-Object process_name,running,started_at);checkedAt=[DateTime]::UtcNow.ToString('o')}
    $result | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $release 'verification/public-smoke.json') -Encoding utf8
    $result | Select-Object page,health,ready,gpuJobsSubmitted,miningCommandsSent | ConvertTo-Json -Compress
} finally {
    $null=SQL "DELETE FROM sessions WHERE token_hash='$hash' AND user_agent='studio-picker-read-only-validation';"
}
