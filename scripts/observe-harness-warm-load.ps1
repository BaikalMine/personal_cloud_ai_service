param([ValidateRange(5,300)][int]$WaitSeconds = 100)
$ErrorActionPreference = 'Stop'
$root = 'C:/ProgramData/AI-Inference-Worker'
$address = (Get-Content -Raw -LiteralPath (Join-Path $root 'config.json') | ConvertFrom-Json).INFERENCE_MODEL_ADDR
if ($address -notmatch '^127\.0\.0\.1:([1-9][0-9]{3,4})$') { throw 'Unexpected owned Ollama route.' }
$port = [int]$Matches[1]
$worker = (Get-Process -Name inference-worker).Id
function DiskBytes {
    [uint64](Get-CimInstance Win32_PerfRawData_PerfDisk_PhysicalDisk -Filter "Name='_Total'" -OperationTimeoutSec 5).DiskReadBytesPersec
}
function SampleModel {
    try {
        $reply = Invoke-RestMethod "http://127.0.0.1:$port/api/ps" -TimeoutSec 1
        @($reply.models | Where-Object { $_.size_vram -gt 0 } | Select-Object -First 1)[0]
    } catch { $null }
}
function ListenReady {
    $socket = [Net.Sockets.TcpClient]::new()
    try { $socket.ConnectAsync('127.0.0.1',$port).Wait(150) -and $socket.Connected }
    catch { $false }
    finally { $socket.Dispose() }
}
$clock = [Diagnostics.Stopwatch]::StartNew()
$active = $false
$hadIdle = $false
$lastIdle = 0
while ($clock.Elapsed.TotalSeconds -lt $WaitSeconds) {
    if ((Get-Process -Name inference-worker).Id -ne $worker) { throw 'Worker restarted during observation.' }
    $bytes = DiskBytes
    if (ListenReady) {
        if ($hadIdle -and !$active) { $active = $true; $start = $lastIdle; $seconds = $clock.Elapsed.TotalSeconds }
        if ($active) {
            $model = SampleModel
            if ($model) {
                $end = DiskBytes
                if ($end -lt $start) { throw 'Physical disk counter reset.' }
                [pscustomobject]@{
                    ObservedLoad=$true
                    PhysicalReadMiBAllDisks=[math]::Round(($end-$start)/1MB,1)
                    ModelSizeMiB=[math]::Round([double]$model.size/1MB,1)
                    ModelVRAMMiB=[math]::Round([double]$model.size_vram/1MB,1)
                    SecondsUntilGPU=[math]::Round(($clock.Elapsed.TotalSeconds-$seconds),2)
                } | ConvertTo-Json -Compress
                exit 0
            }
        }
    } else {
        $lastIdle = $bytes
        $hadIdle = $true
        $active = $false
    }
    Start-Sleep -Milliseconds 300
}
[pscustomobject]@{ObservedLoad=$false;WaitSeconds=$WaitSeconds} | ConvertTo-Json -Compress
