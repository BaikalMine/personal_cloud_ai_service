param(
    [string]$ComfyRoot = 'C:/Work/ComfyUI',
    [string]$Python = 'C:/Work/Python312/python.exe',
    [Parameter(Mandatory)][string]$LogDirectory
)

$ErrorActionPreference = 'Stop'
$main = Join-Path $ComfyRoot 'main.py'
if (!(Test-Path -LiteralPath $main) -or !(Test-Path -LiteralPath $Python)) {
    throw 'ComfyUI or its Python executable is missing.'
}
$existing = @(Get-CimInstance Win32_Process | Where-Object {
    $_.Name -match '^python(w)?\.exe$' -and $_.CommandLine -match 'ComfyUI[\\/]main\.py'
})
if ($existing.Count -or @(Get-NetTCPConnection -LocalPort 8188 -State Listen -ErrorAction SilentlyContinue).Count) {
    throw 'ComfyUI process or listener already exists; no second instance started.'
}
New-Item -ItemType Directory -Path $LogDirectory -Force | Out-Null
$stamp = [DateTime]::UtcNow.ToString('yyyyMMddTHHmmssfffZ')
$stdout = Join-Path $LogDirectory "$stamp.stdout.log"
$stderr = Join-Path $LogDirectory "$stamp.stderr.log"
$lifecycle = Join-Path $LogDirectory "$stamp.lifecycle.jsonl"
function Write-Lifecycle($entry) {
    $entry.utc = [DateTime]::UtcNow.ToString('o')
    $entry | ConvertTo-Json -Compress | Add-Content -LiteralPath $lifecycle -Encoding utf8
}
try {
    $process = Start-Process -FilePath $Python -ArgumentList @('-u', '-X', 'faulthandler', $main, '--enable-manager', '--listen', '0.0.0.0') -WorkingDirectory $ComfyRoot -NoNewWindow -RedirectStandardOutput $stdout -RedirectStandardError $stderr -PassThru
    Write-Lifecycle @{event='started'; pid=$process.Id; stdout=$stdout; stderr=$stderr}
    $process.WaitForExit()
    Write-Lifecycle @{event='exited'; pid=$process.Id; exit_code=$process.ExitCode}
} catch {
    Write-Lifecycle @{event='launcher_error'; message=$_.Exception.Message}
    throw
}
