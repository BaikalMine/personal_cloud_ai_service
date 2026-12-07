[CmdletBinding()]
param(
    [Parameter(Mandatory)][switch] $ApproveGPU,
    [Parameter(Mandatory)][string] $ArtifactDirectory,
    [switch] $Maximum,
    [switch] $RealixDenoiseCheck
)
$ErrorActionPreference = 'Stop'
if (!$ApproveGPU) { throw 'Explicit GPU authorization required.' }
if ($Maximum -and $RealixDenoiseCheck) { throw 'Choose one comparison mode.' }
$dir = (Resolve-Path -LiteralPath $ArtifactDirectory).Path
if (!(Test-Path -LiteralPath (Join-Path $dir 'krea-comparison.test') -PathType Leaf)) {
    throw 'Compile the Linux gateway test binary into the artifact directory first.'
}
if (Get-ChildItem -LiteralPath $dir -Filter '*.result.json') {
    throw 'Use a fresh artifact directory for each run.'
}
$gateway = 'ai-access-gateway'
$info = docker.exe inspect $gateway | ConvertFrom-Json
if (!$info.State.Running) { throw 'The real Gateway must be running.' }
$start = [Diagnostics.ProcessStartInfo]::new()
$start.FileName = (Get-Command docker.exe).Source
$start.UseShellExecute = $false
foreach ($arg in @('run', '--rm', '--pull=never', '--network', "container:$gateway", '--read-only',
                    '--cap-drop=ALL', '--security-opt=no-new-privileges', '--tmpfs', '/tmp:rw,nosuid,nodev,size=64m',
                    '--mount', "type=bind,source=$dir,target=/qa", '--entrypoint', '/qa/krea-comparison.test')) {
    $start.ArgumentList.Add($arg)
}
foreach ($binding in $info.Config.Env) {
    $at = $binding.IndexOf('=')
    $key = $binding.Substring(0, $at)
    if ($key -notmatch '^[A-Za-z_][A-Za-z_0-9]*$') { throw 'Invalid inherited environment key.' }
    $start.Environment[$key] = $binding.Substring($at + 1)
    $start.ArgumentList.Add('--env')
    $start.ArgumentList.Add($key)
}
if ($Maximum) {
    $start.ArgumentList.Add('--env')
    $start.ArgumentList.Add('KREA_COMPARISON_MAXIMUM=1')
}
if ($RealixDenoiseCheck) {
    $start.ArgumentList.Add('--env')
    $start.ArgumentList.Add('KREA_REALIX_DENOISE_018=1')
}
foreach ($arg in @('--env', 'KREA_COMPARISON_APPROVED_OUTPUT=/qa', $info.Image, '-test.v',
                    '-test.run=^TestKreaLiveComparison$', '-test.timeout=30m')) {
    $start.ArgumentList.Add($arg)
}
$csv = Join-Path $dir 'gpu-samples.csv'
$writer = [IO.StreamWriter]::new($csv, $false)
try {
    $writer.WriteLine('utc,vram_mib,gpu_utilization_percent')
    $proc = [Diagnostics.Process]::Start($start)
    do {
        $sample = nvidia-smi --query-gpu=memory.used,utilization.gpu --format=csv,noheader,nounits | Select-Object -First 1
        if ($LASTEXITCODE -eq 0 -and $sample -match '^\s*(\d+),\s*(\d+)\s*$') {
            $writer.WriteLine(('{0:o},{1},{2}' -f [DateTime]::UtcNow, $Matches[1], $Matches[2]))
            $writer.Flush()
        }
    } while (!$proc.WaitForExit(850))
    if ($proc.ExitCode -ne 0) { throw "Comparison finished with exit code $($proc.ExitCode)." }
} finally {
    $writer.Dispose()
}
