$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$evidence = Join-Path $repo 'artifacts/disk-maintenance-20261020-r1/sam3-dedup.json'
$source = 'C:\Work\ComfyUI\models\sam3\sam3.1_multiplex_fp16.safetensors'
$target = 'C:\Work\ComfyUI\models\checkpoints\sam3.1_multiplex_fp16.safetensors'
$hash = '9BA99C92703C2E8B4F47DE2D34A539BB8E18923049E238B780D70DBE6368EB03'
$size = 1745546848L
function File-ID([string]$path) {
    $output = (& fsutil.exe file queryfileid $path) -join ' '
    if ($LASTEXITCODE -ne 0 -or $output -notmatch '0x[0-9a-fA-F]+') { throw 'NTFS file identity unavailable.' }
    return $Matches[0]
}
foreach ($path in @($source,$target)) {
    if ([IO.Path]::GetFullPath($path) -ne $path) { throw 'Unexpected SAM3 path.' }
    $item = Get-Item -LiteralPath $path -Force
    $parent = $item.Directory
    while ($parent) { if ($parent.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'Linked model directory refused.' }; $parent = $parent.Parent }
    if (($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -or $item.Length -ne $size -or (Get-FileHash -LiteralPath $path).Hash -ne $hash) { throw 'SAM3 content changed.' }
}
$sourceID = File-ID $source
$targetID = File-ID $target
if ($sourceID -eq $targetID) { 'SAM3 is already deduplicated.'; return }
$sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM model_install_jobs WHERE state IN ('queued','running','reconciling'));"
$active = (& docker.exe exec ai-gateway-postgres psql -U ai_gateway -d ai_gateway -At -c $sql)
if ($LASTEXITCODE -ne 0 -or $active.Trim() -ne '0') { throw 'Active work; SAM3 unchanged.' }
$queue = Invoke-RestMethod -Uri 'http://127.0.0.1:8188/queue' -TimeoutSec 10
if ($queue.queue_running.Count -or $queue.queue_pending.Count) { throw 'ComfyUI is busy; SAM3 unchanged.' }
$suffix = [Guid]::NewGuid().ToString('N')
$temporary = $target + '.dedup-link-' + $suffix
$backup = $target + '.dedup-backup-' + $suffix
$result = [ordered]@{source=$source;target=$target;sha256=$hash;bytes=$size;sourceID=$sourceID;originalTargetID=$targetID;status='failed';startedAt=[DateTime]::UtcNow.ToString('o')}
try {
    $null = New-Item -ItemType HardLink -Path $temporary -Target $source
    if ((File-ID $target) -ne $targetID) { throw 'SAM3 target changed before replacement.' }
    [IO.File]::Replace($temporary,$target,$backup)
    if ((File-ID $target) -ne $sourceID -or (Get-FileHash -LiteralPath $target).Hash -ne $hash -or (Get-FileHash -LiteralPath $source).Hash -ne $hash -or (Get-FileHash -LiteralPath $backup).Hash -ne $hash) { throw 'Post-replacement SAM3 verification failed.' }
    Remove-Item -LiteralPath $backup -Force -ErrorAction Stop
    $result.status = 'completed'
    $result.targetID = File-ID $target
    $result.pathsPreserved = $true
} catch {
    $result.error = $_.Exception.Message
    if (Test-Path -LiteralPath $backup) { [IO.File]::Replace($backup,$target,$null) }
} finally {
    if (Test-Path -LiteralPath $temporary) { Remove-Item -LiteralPath $temporary -Force }
    $result.completedAt = [DateTime]::UtcNow.ToString('o')
    [IO.File]::WriteAllText($evidence,($result|ConvertTo-Json),[Text.UTF8Encoding]::new($false))
}
$result|ConvertTo-Json
if ($result.status -ne 'completed') { throw 'SAM3 deduplication did not complete; original target restored.' }
