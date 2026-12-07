#Requires -Version 7.2
<#
Run only after deploying the native agent and confirming the maintenance window.
This performs ONE live restart. Never rerun automatically after an uncertain result.
No chats, prompts, generation tests, miner controls, or agent credentials are used.
#>
[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$base = 'http://127.0.0.1:8090'
$endpoint = "$base/admin/services/comfyui/runtime"
$repo = Split-Path $PSScriptRoot -Parent
$stage = 'precheck'
$hash = $null
$sessionAttempted = $false
$failed = $false

# Bound local clients too; capture all native output so errors cannot print SQL or secrets.
function Docker([string[]]$Arguments, [string]$InputText = '') {
    $info = [Diagnostics.ProcessStartInfo]::new('docker.exe')
    $info.UseShellExecute = $false
    $info.CreateNoWindow = $true
    $info.RedirectStandardInput = $true
    $info.RedirectStandardOutput = $true
    $info.RedirectStandardError = $true
    foreach ($argument in $Arguments) { $info.ArgumentList.Add($argument) }
    $process = [Diagnostics.Process]::new()
    $process.StartInfo = $info
    try {
        $null = $process.Start()
        $stdout = $process.StandardOutput.ReadToEndAsync()
        $stderr = $process.StandardError.ReadToEndAsync()
        $process.StandardInput.WriteLine($InputText)
        $process.StandardInput.Close()
        if (!$process.WaitForExit(30000)) {
            $process.Kill($true)
            $null = $process.WaitForExit(5000)
            throw 'native_timeout'
        }
        if ($process.ExitCode -ne 0) { throw 'native_failed' }
        return $stdout.GetAwaiter().GetResult().Trim()
    } finally { $process.Dispose() }
}
function SQL([string]$Query) {
    Docker @('exec','-i','-e','PGOPTIONS=-c statement_timeout=10000 -c lock_timeout=3000',
        'ai-gateway-postgres','psql','-X','-qAt','-U','ai_gateway','-d','ai_gateway',
        '-v','ON_ERROR_STOP=1','-f','-') $Query
}
function ReadRuntime([string]$URL, [int]$Timeout = 12) {
    try {
        $response = Invoke-WebRequest $URL -WebSession $web -TimeoutSec $Timeout `
            -MaximumRedirection 0 -MaximumRetryCount 0 -SkipHttpErrorCheck
        if ($response.StatusCode -in 401,403) { return @{ code = [int]$response.StatusCode; value = $null } }
        return @{ code = [int]$response.StatusCode; value = ($response.Content | ConvertFrom-Json -AsHashtable) }
    } catch { return @{ code = 0; value = $null } }
}

try {
    # Counts only, across all users; uncertain work and waiting jobs are not idle.
    $busy = SQL @'
SELECT
 (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+
 (SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+
 (SELECT count(*) FROM quick_generation_mining_leases)+
 (SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+
 (SELECT count(*) FROM lora_training_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+
 (SELECT count(*) FROM lora_caption_jobs WHERE state NOT IN ('completed','failed','cancelled'))+
 (SELECT count(*) FROM prompt_assistant_jobs WHERE state NOT IN ('completed','failed','cancelled'))+
 (SELECT count(*) FROM gpu_inference_requests r WHERE state IN ('queued','running') OR
   (state='uncertain' AND NOT EXISTS(SELECT 1 FROM gpu_work w WHERE w.id=r.id AND w.state IN ('released','cancelled'))))+
 (SELECT count(*) FROM model_install_jobs WHERE state NOT IN ('completed','failed','cancelled'))+
 (SELECT count(*) FROM training_storage_operations WHERE state IN ('dispatching','unconfirmed'))+
 (SELECT count(*) FROM comfy_storage_operations WHERE state IN ('dispatching','unconfirmed'));
'@
    if ($busy -cne '0') { throw 'database_not_idle' }
    # The optional verification feature is not installed in every production schema.
    if ((SQL "SELECT to_regclass('public.lora_auto_verifications') IS NOT NULL;") -ceq 't') {
        if ((SQL "SELECT count(*) FROM lora_auto_verifications WHERE state IN ('queued','running');") -cne '0') { throw 'verification_not_idle' }
    }
    $idleCode = Get-Content -Raw -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')
    $adminIdle = Docker @('exec','-i','ai-gateway-harness','node','--input-type=module') `
        ("setTimeout(() => process.exit(1), 20000).unref();`n" + $idleCode)
    $adminIdle = $adminIdle | ConvertFrom-Json -AsHashtable
    if (!$adminIdle.ContainsKey('running') -or $adminIdle.running -cne 0) { throw 'harness_admin_not_idle' }
    $usersCode = @'
setTimeout(() => process.exit(1), 20000).unref();
fetch('http://127.0.0.1:8098/control/idle', {
 headers: {authorization: 'Bearer ' + process.env.HARNESS_TENANT_KEY},
 signal: AbortSignal.timeout(15000), redirect: 'error'
}).then(async r => {
 if (!r.ok) throw Error();
 const x = await r.json(); process.exit(x.running === 0 ? 0 : 2);
}).catch(() => process.exit(1));
'@
    $null = Docker @('exec','-i','ai-gateway-harness-users','node') $usersCode
    Write-Output 'precheck=idle'

    $stage = 'session'
    $names = @([IO.File]::ReadLines('C:/ai-access-gateway/.env') | ForEach-Object {
        if ($_ -match '^ADMIN_USERNAME=(.*)$') { $Matches[1].Trim().Trim('"').Trim("'") }
    })
    if ($names.Count -ne 1 -or [string]::IsNullOrWhiteSpace($names[0])) { throw 'admin_unavailable' }
    $username = $names[0].Replace("'", "''")
    $adminID = SQL "SELECT id FROM users WHERE username='$username' AND role='admin' AND disabled=false AND (account_expires_at IS NULL OR account_expires_at>now());"
    if ($adminID -notmatch '^[1-9][0-9]*$') { throw 'admin_unavailable' }
    $token = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).ToLowerInvariant()
    $hash = [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($token))).ToLowerInvariant()
    $sessionAttempted = $true
    $null = SQL "INSERT INTO sessions(user_id,token_hash,expires_at,user_agent,ip) VALUES($adminID,'$hash',now()+interval '10 minutes','comfy-runtime-live-verification','127.0.0.1');"
    $web = [Microsoft.PowerShell.Commands.WebRequestSession]::new()
    $web.Cookies.Add([uri]$base, [Net.Cookie]::new('gateway_session', $token, '/'))

    $stage = 'admin_csrf'
    # Read HTML as text only: no page scripts, subresources, navigation, or private APIs.
    $html = Invoke-WebRequest "$base/admin/services/comfyui" -WebSession $web -TimeoutSec 15 `
        -MaximumRedirection 0 -MaximumRetryCount 0 -SkipHttpErrorCheck
    if ($html.StatusCode -ne 200) { throw 'admin_unavailable' }
    $main = [regex]::Matches($html.Content, '(?is)<main\b(?=[^>]*\bdata-resource-page\b)(?=[^>]*\bdata-service="comfyui")[^>]*>')
    if ($main.Count -ne 1) { throw 'admin_markup_invalid' }
    $csrfMatch = [regex]::Match($main[0].Value, '\bdata-csrf="([^"]+)"')
    $ownerMatch = [regex]::Match($main[0].Value, '\bdata-owner="([0-9]+)"')
    if (!$csrfMatch.Success -or !$ownerMatch.Success -or $ownerMatch.Groups[1].Value -cne $adminID) { throw 'admin_markup_invalid' }
    $csrf = [Net.WebUtility]::HtmlDecode($csrfMatch.Groups[1].Value)
    $html = $null

    $stage = 'runtime_before'
    $before = ReadRuntime $endpoint
    if ($before.code -ne 200 -or $before.value.available -ne $true -or $before.value.running -ne $true -or
        $before.value.ready -ne $true -or $before.value.state -cne 'ready' -or $before.value.pid -le 0 -or
        $before.value.version -cnotmatch '^[a-f0-9]{64}$') { throw 'runtime_not_ready' }
    $until = [DateTimeOffset]::MinValue
    if (![DateTimeOffset]::TryParse($before.value.command_until, [ref]$until) -or
        $until -le [DateTimeOffset]::UtcNow.AddSeconds(5) -or $until -gt [DateTimeOffset]::UtcNow.AddSeconds(25)) { throw 'command_expiry_invalid' }
    Write-Output 'runtime_before=ready'
    $id = [guid]::NewGuid().ToString('N')
    $body = @{ id = $id; action = 'restart'; version = $before.value.version; force = $false;
        expires_at = $until.ToUniversalTime().ToString('o') } | ConvertTo-Json -Compress

    $stage = 'restart'
    $clock = [Diagnostics.Stopwatch]::StartNew()
    Write-Output 'restart_attempted=once'
    # Exactly one POST. Even a timeout may mean accepted: only GETs are allowed below.
    try {
        $post = Invoke-WebRequest $endpoint -WebSession $web -Method Post -ContentType 'application/json' `
            -Headers @{ Origin = $base; 'X-CSRF-Token' = $csrf } -Body $body -TimeoutSec 40 `
            -MaximumRedirection 0 -MaximumRetryCount 0 -SkipHttpErrorCheck
        if ($post.StatusCode -in 400,401,403,404,405,409) {
            Write-Output 'restart_response=rejected'
            throw 'restart_rejected'
        }
        Write-Output 'restart_response=received'
    } catch {
        if ($_.Exception.Message -ceq 'restart_rejected') { throw 'restart_rejected' }
        Write-Output 'restart_response=unconfirmed'
    }
    $post = $null
    $body = $null
    $csrf = $null
    $stage = 'receipt_and_readiness'
    $completed = $false
    $ready = $false
    while ($clock.Elapsed.TotalSeconds -lt 300) {
        $remaining = [int][Math]::Floor(300 - $clock.Elapsed.TotalSeconds)
        if ($remaining -lt 1) { break }
        $receipt = ReadRuntime ($endpoint + '?id=' + $id) ([Math]::Min(10, $remaining))
        if ($receipt.code -in 401,403) { throw 'session_unavailable' }
        $r = $receipt.value.receipt
        if ($null -ne $r) {
            if ($r.id -cne $id -or $r.action -cne 'restart') { throw 'receipt_mismatch' }
            if ($r.state -ceq 'failed') { Write-Output 'receipt=failed'; throw 'restart_failed' }
            if ($receipt.code -eq 200 -and $r.state -ceq 'completed' -and $r.code -ceq 'command_completed') {
                if (!$completed) { Write-Output 'receipt=completed' }
                $completed = $true
            }
        }
        $remaining = [int][Math]::Floor(300 - $clock.Elapsed.TotalSeconds)
        if ($remaining -lt 1) { break }
        $latest = ReadRuntime $endpoint ([Math]::Min(10, $remaining))
        if ($latest.code -in 401,403) { throw 'session_unavailable' }
        $s = $latest.value
        if ($completed -and $latest.code -eq 200 -and $s.available -eq $true -and $s.running -eq $true -and
            $s.ready -eq $true -and $s.state -ceq 'ready' -and $s.pid -gt 0 -and $s.pid -ne $before.value.pid -and
            $s.version -cmatch '^[a-f0-9]{64}$' -and $s.version -cne $before.value.version) { $ready = $true; break }
        $sleep = [Math]::Min(2000, [Math]::Max(0, [int](300000 - $clock.Elapsed.TotalMilliseconds)))
        if ($sleep -gt 0) { Start-Sleep -Milliseconds $sleep }
    }
    if (!$completed -or !$ready) {
        Write-Output 'poll=timeout restart_retry=false'
        throw 'verification_timeout_no_restart_retry'
    }
    Write-Output 'runtime_after=ready pid_changed=true'
} catch {
    $failed = $true
    Write-Output "verification=failed stage=$stage"
} finally {
    if ($sessionAttempted) {
        try {
            $removed = SQL "WITH removed AS (DELETE FROM sessions WHERE token_hash='$hash' AND user_id=$adminID AND user_agent='comfy-runtime-live-verification' RETURNING 1) SELECT count(*) FROM removed;"
            if ($removed -notmatch '^[01]$') { throw 'cleanup_unconfirmed' }
            Write-Output 'session_cleanup=complete'
        } catch { $failed = $true; Write-Output 'session_cleanup=unconfirmed ttl_minutes=10' }
    }
    $web = $null
    $token = $null
    $hash = $null
    $csrf = $null
}
if ($failed) { throw 'Live verification failed; inspect coarse states above. Do not automatically retry restart.' }
Write-Output 'verification=passed'
