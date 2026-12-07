$ErrorActionPreference = 'Stop'
$repo=Split-Path $PSScriptRoot -Parent
$evidence=Join-Path $repo 'artifacts/docker-cleanup-20261023-r1'
$receipt=Join-Path $evidence 'previews-and-cache.json'
if (Test-Path -LiteralPath $receipt) { throw 'This one-shot cleanup already completed.' }
function Docker([string[]]$Arguments) {
    $output=& docker.exe @Arguments 2>&1
    if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($Arguments[0])" }
    return ($output -join "`n")
}
$candidates=@(
    @{id='297a70c2756ea9e8f5a4b899f3d9b6c9ea9d5527e66d7a052ae84b6c30318fde';name='ai-gateway-mining-files-preview-20261005';source=$repo;image='sha256:d4dd140eba30ba8992260850774cc37b7eeaa327819c9253248b188327147728'},
    @{id='3736866eee6af900e3d270ccba4f8ae79abcca906240cd38c369abcc51a23328';name='ai-gateway-ui-40768-preview';source='C:/ai-access-gateway';image='sha256:0178a641fbb4858c5f1b48e34bdaabe0350a330a1b1149aabd498d0699ff5fb2'},
    @{id='f92080b3c4e14fc01226c84d9fbaf283116ea503825a7f0fbe3f2c571c7125f2';name='ai-gateway-ui-38312-preview';source='C:/ai-access-gateway';image='sha256:0178a641fbb4858c5f1b48e34bdaabe0350a330a1b1149aabd498d0699ff5fb2'}
)
$before=Docker -Arguments @('system','df','--format','{{json .}}')
$filesystemBefore=& wsl.exe -d docker-desktop -u root -- df -B1 /mnt/docker-desktop-disk
if ($LASTEXITCODE -ne 0) { throw 'Docker filesystem measurement failed.' }
$results=[Collections.Generic.List[object]]::new()
foreach ($expected in $candidates) {
    $raw=& docker.exe inspect --size $expected.id 2>$null
    if ($LASTEXITCODE -ne 0) { $results.Add(@{id=$expected.id;status='already_absent'});continue }
    $items=ConvertFrom-Json -InputObject ($raw -join "`n") -NoEnumerate
    $item=$items[0]
    $binds=@($item.Mounts | Where-Object {$_.Type -eq 'bind'})
    $volumes=@($item.Mounts | Where-Object {$_.Type -eq 'volume'})
    $valid=$item.Id -eq $expected.id -and $item.Name -eq '/'+$expected.name -and $item.Image -eq $expected.image -and
        $item.State.Status -eq 'exited' -and !$item.State.Running -and $item.HostConfig.RestartPolicy.Name -eq 'no' -and
        (($item.Config.Cmd -join ' ') -match '(^|\s)go\s+run\s+\./cmd/ui-preview(?:\s|$)') -and
        $binds.Count -eq 1 -and $binds[0].Destination -eq '/src' -and
        [IO.Path]::GetFullPath($binds[0].Source).TrimEnd('\') -eq [IO.Path]::GetFullPath($expected.source).TrimEnd('\') -and
        @($volumes | Where-Object {$_.Destination -notin @('/go/pkg/mod','/root/.cache/go-build')}).Count -eq 0 -and
        $item.Mounts.Count -eq $binds.Count+$volumes.Count
    if (!$valid) { $results.Add(@{id=$expected.id;status='kept_guard_mismatch'});continue }
    $log=& docker.exe rm $item.Id 2>&1
    $status=if ($LASTEXITCODE -eq 0) {'removed'} else {'retained'}
    $log | Out-File -LiteralPath (Join-Path $evidence 'preview-removal.txt') -Append -Encoding utf8
    $results.Add(@{id=$item.Id;name=$expected.name;status=$status;writableBytes=$item.SizeRw})
}
$prune=Docker -Arguments @('builder','prune','--all','--filter','until=48h','--keep-storage','2GB','--force')
[IO.File]::WriteAllText((Join-Path $evidence 'builder-prune-2gb.txt'),$prune,[Text.UTF8Encoding]::new($false))
$after=Docker -Arguments @('system','df','--format','{{json .}}')
$filesystemAfter=& wsl.exe -d docker-desktop -u root -- df -B1 /mnt/docker-desktop-disk
if ($LASTEXITCODE -ne 0) { throw 'Docker filesystem measurement failed.' }
$result=[ordered]@{completedAt=[DateTime]::UtcNow.ToString('o');previews=@($results.ToArray());
    stoppedPreviewsRemoved=@($results | Where-Object {$_.status -eq 'removed'}).Count;
    removedWritableBytes=(@($results | Where-Object {$_.status -eq 'removed'}) | Measure-Object writableBytes -Sum).Sum;
    builderReportedReclaimed=($prune -split "`n" | Where-Object {$_ -match '^Total:'} | Select-Object -Last 1);
    dockerBefore=@($before -split "`n" | ForEach-Object {$_ | ConvertFrom-Json});
    dockerAfter=@($after -split "`n" | ForEach-Object {$_ | ConvertFrom-Json});
    filesystemBefore=$filesystemBefore;filesystemAfter=$filesystemAfter;
    volumesRemoved=0;hostSourceFilesRemoved=0;servicesStopped=0;vhdxCompacted=$false}
[IO.File]::WriteAllText($receipt,($result | ConvertTo-Json -Depth 8),[Text.UTF8Encoding]::new($false))
$result | ConvertTo-Json -Depth 6
