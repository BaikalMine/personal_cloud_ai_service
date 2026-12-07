param([switch]$Apply)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$evidence = Join-Path $repo 'artifacts/docker-cleanup-20261023-r1'
$diskPath = 'C:/Users/AI-SERVER/AppData/Local/Docker/wsl/disk/docker_data.vhdx'
$cutoff = [DateTime]::UtcNow.AddHours(-48)
$keep = @(
    'ai-gateway-ready:20261020-harness-agent-api-r1',
    'ai-gateway-ready:20261020-model-catalog-errors-r1',
    'ai-gateway-ready:20261019-assistant-negative-r4',
    'ai-gateway-ready:20261019-harness-moss-r1',
    'ai-gateway-harness:20261019-harness-moss-r1',
    'ai-gateway-harness:20261016-harness-compact-r2',
    'ai-gateway-harness-ultra:20261019-harness-moss-r1',
    'ai-gateway-harness-ultra:20261016-ultra-size-r1',
    'ai-gateway-harness:0.2.1-alpha.2',
    'ai-gateway-harness:0.2.1-alpha.2-gateway-ui-r1'
)
function Docker([string[]]$Arguments) {
    $output = & docker.exe @Arguments 2>&1
    if ($LASTEXITCODE -ne 0) { throw "Docker operation failed ($($Arguments[0])): $($output -join ' ')" }
    return ($output -join "`n")
}
function Save($Value, [string]$Name) {
    [IO.File]::WriteAllText((Join-Path $evidence $Name),($Value | ConvertTo-Json -Depth 12),[Text.UTF8Encoding]::new($false))
}
function Containers {
    [string[]]$ids=@((Docker -Arguments @('ps','-aq')) -split '\s+' | Where-Object {$_})
    $all=ConvertFrom-Json -InputObject (Docker -Arguments (@('inspect')+$ids)) -NoEnumerate
    foreach ($item in $all) {
        $identity=[ordered]@{id=$item.Id;name=$item.Name.TrimStart('/');image=$item.Image;imageRef=$item.Config.Image;
            mounts=@($item.Mounts | Sort-Object Destination | ForEach-Object {[ordered]@{type=$_.Type;source=$_.Source;destination=$_.Destination;rw=$_.RW}});
            restart=$item.HostConfig.RestartPolicy}
        [pscustomobject]@{id=$item.Id;name=$item.Name.TrimStart('/');image=$item.Image;running=$item.State.Running;
            status=$item.State.Status;health=$item.State.Health.Status;started=$item.State.StartedAt;
            identity=$identity;signature=($identity | ConvertTo-Json -Depth 8 -Compress)}
    }
}
function Images {
    [string[]]$ids=@((Docker -Arguments @('image','ls','-aq','--no-trunc')) -split '\s+' | Where-Object {$_} | Sort-Object -Unique)
    $all=ConvertFrom-Json -InputObject (Docker -Arguments (@('image','inspect')+$ids)) -NoEnumerate
    foreach ($item in $all) {
        [pscustomobject]@{id=$item.Id;tags=@($item.RepoTags | Where-Object {$_});digests=@($item.RepoDigests | Where-Object {$_});created=$item.Created;size=$item.Size}
    }
}
function Native {
    Get-CimInstance Win32_Process -Filter "Name = 'python.exe' OR Name = 'SRBMiner-MULTI.exe' OR Name = 'onezerominer.exe'" |
        ForEach-Object {[pscustomobject]@{id=$_.ProcessId;name=$_.Name;created=$_.CreationDate}}
}
function Space {
    [pscustomobject]@{at=[DateTime]::UtcNow.ToString('o');freeBytes=[IO.DriveInfo]::new('C:\').AvailableFreeSpace;vhdxLengthBytes=(Get-Item -LiteralPath $diskPath).Length}
}
function Stats {
    @((Docker -Arguments @('system','df','--format','{{json .}}')) -split "`n" | Where-Object {$_} | ForEach-Object {$_ | ConvertFrom-Json})
}
function Known-ObsoleteTag([string]$Tag) {
    return $Tag -match '^ai-gateway-(ready|harness|harness-ultra|inference-worker):20[0-9]{6}-' -or
        $Tag -match '^ai-gateway-harness:0\.2\.1-alpha\.2-.+' -or $Tag -eq 'ai-gateway-harness:rea-debug'
}
function Plan($images, $containers) {
    foreach ($image in $images) {
        if (@($containers | Where-Object {$_.image -eq $image.id}).Count) { continue }
        if (([DateTime]$image.created).ToUniversalTime() -ge $cutoff -or !$image.tags.Count) { continue }
        if (@($image.tags | Where-Object {$keep -contains $_ -or !(Known-ObsoleteTag $_)}).Count) { continue }
        $image
    }
}
Push-Location $repo
try {
    # Preserve exact local parent references, including ARG defaults, without pruning generic toolchains.
    $dockerfiles=@(& rg --files integrations scripts -g '*Dockerfile' -g 'Dockerfile*')
    foreach ($file in $dockerfiles) {
        $source=Get-Content -LiteralPath $file -Raw
        $matches=[regex]::Matches($source,'(?m)^(?:FROM\s+|ARG\s+[A-Z_]+=)(ai-gateway-[^\s]+)')
        foreach ($match in $matches) { $keep += $match.Groups[1].Value }
    }
    $keep=@($keep | Sort-Object -Unique)
    if (!$Apply) {
        if (Test-Path -LiteralPath $evidence) { throw 'Evidence directory already exists; review the saved plan.' }
        $null=New-Item -ItemType Directory -Path $evidence
        $containers=@(Containers)
        $images=@(Images)
        $plan=@(Plan $images $containers)
        Save $containers 'containers-before.json'
        Save $images 'images-before.json'
        Save @(Native) 'native-before.json'
        Save (Space) 'space-before.json'
        Save @(Stats) 'docker-before.json'
        Save @((Docker -Arguments @('volume','ls','-q')) -split "`n" | Sort-Object) 'volumes-before.json'
        Save ([ordered]@{createdAt=[DateTime]::UtcNow.ToString('o');cutoff=$cutoff;keep=$keep;images=$plan;
            policy='Only unreferenced older-than-48h Gateway releases, preserving rollback and Dockerfile parents; no containers, volumes or networks removed; old unused builder cache limited to 8GB retained.'}) 'plan.json'
        (Docker -Arguments @('system','df','-v')) | Out-File -LiteralPath (Join-Path $evidence 'docker-before.txt') -Encoding utf8
        [pscustomobject]@{imagesBefore=$images.Count;candidateImages=$plan.Count;candidateFamilies=@($plan.tags | ForEach-Object {($_ -split ':')[0]} | Group-Object | Select-Object Name,Count);
            referencedImagesPreserved=@($containers.image | Sort-Object -Unique).Count;rollbackAndBuildTags=$keep;containersRemoved=0;volumesRemoved=0} | ConvertTo-Json -Depth 5
        return
    }
    if (Test-Path -LiteralPath (Join-Path $evidence 'result.json')) { throw 'This cleanup already completed.' }
    $saved=Get-Content -LiteralPath (Join-Path $evidence 'plan.json') -Raw | ConvertFrom-Json
    if (([DateTime]$saved.createdAt).ToUniversalTime() -lt [DateTime]::UtcNow.AddMinutes(-30)) { throw 'Cleanup plan expired.' }
    $keep=@($keep+$saved.keep | Sort-Object -Unique)
    $freshContainers=@(Containers)
    $freshImages=@(Images)
    $eligible=@(Plan $freshImages $freshContainers)
    $results=[Collections.Generic.List[object]]::new()
    foreach ($candidate in $saved.images) {
        $image=@($eligible | Where-Object {$_.id -eq $candidate.id})
        if ($image.Count -ne 1 -or (($image[0].tags | Sort-Object) -join "`n") -cne (($candidate.tags | Sort-Object) -join "`n")) {
            $results.Add(@{id=$candidate.id;status='kept_changed_or_referenced'}); continue
        }
        $references=(Docker -Arguments @('ps','-aq','--filter',"ancestor=$($candidate.id)"))
        if ($references.Trim()) { $results.Add(@{id=$candidate.id;status='kept_referenced'}); continue }
        $valid=$true
        foreach ($tag in $candidate.tags) {
            $actual=& docker.exe image inspect --format '{{.Id}}' $tag 2>$null
            if ($LASTEXITCODE -ne 0 -or $keep -contains $tag -or ($actual -join '').Trim() -ne $candidate.id) {$valid=$false;break}
        }
        if (!$valid) {$results.Add(@{id=$candidate.id;status='kept_identity_changed'});continue}
        [string[]]$arguments=@('image','rm',$candidate.id)
        $log=& docker.exe @arguments 2>&1
        $removed=$LASTEXITCODE -eq 0
        $log | Out-File -LiteralPath (Join-Path $evidence 'image-removal.txt') -Append -Encoding utf8
        $results.Add(@{id=$candidate.id;tags=$candidate.tags;status=$(if ($removed) {'removed'} else {'retained'})})
        Save @($results.ToArray()) 'image-removal.json'
    }
    Write-Output "Removed $(@($results | Where-Object {$_.status -eq 'removed'}).Count) obsolete image records. Pruning old unused builder cache."
    $prune=Docker -Arguments @('builder','prune','--all','--filter','until=48h','--keep-storage','8GB','--force')
    [IO.File]::WriteAllText((Join-Path $evidence 'builder-prune.txt'),$prune,[Text.UTF8Encoding]::new($false))
    $reclaimed=($prune -split "`n" | Where-Object {$_ -match '^Total:'} | Select-Object -Last 1)
    $afterContainers=@(Containers)
    $afterImages=@(Images)
    $afterVolumes=@((Docker -Arguments @('volume','ls','-q')) -split "`n" | Sort-Object)
    Save $afterContainers 'containers-after.json'
    Save $afterImages 'images-after.json'
    Save $afterVolumes 'volumes-after.json'
    Save @(Stats) 'docker-after.json'
    Save @(Native) 'native-after.json'
    Save (Space) 'space-after.json'
    $beforeContainers=Get-Content -LiteralPath (Join-Path $evidence 'containers-before.json') -Raw | ConvertFrom-Json
    $issues=[Collections.Generic.List[string]]::new()
    $externalWorkerChanges=[Collections.Generic.List[string]]::new()
    foreach ($old in $beforeContainers) {
        $now=@($afterContainers | Where-Object {$_.id -eq $old.id})
        if ($old.name -like 'aiworker-*') {
            if ($now.Count -ne 1 -or $now[0].running -ne $old.running) { $externalWorkerChanges.Add($old.id) }
            continue
        }
        if ($now.Count -ne 1 -or $now[0].signature -cne $old.signature) { $issues.Add("Container identity changed: $($old.name)");continue }
        # AIWorker owns its job lifecycle; natural job completion is not a service restart.
        if ($old.name -notlike 'aiworker-*' -and ($now[0].started -ne $old.started -or $now[0].running -ne $old.running)) { $issues.Add("Service process changed: $($old.name)") }
    }
    $beforeVolumes=@(Get-Content -LiteralPath (Join-Path $evidence 'volumes-before.json') -Raw | ConvertFrom-Json)
    if (@(Compare-Object $beforeVolumes $afterVolumes | Where-Object {$_.SideIndicator -eq '<='}).Count) { $issues.Add('A pre-existing volume disappeared.') }
    $beforeNative=@(Get-Content -LiteralPath (Join-Path $evidence 'native-before.json') -Raw | ConvertFrom-Json)
    $afterNative=@(Native)
    foreach ($old in $beforeNative | Where-Object {$_.name -in @('SRBMiner-MULTI.exe','onezerominer.exe') -or $_.id -eq 21600}) {
        $now=@($afterNative | Where-Object {$_.id -eq $old.id -and $_.name -eq $old.name})
        if ($now.Count -ne 1 -or ([DateTime]$now[0].created).ToUniversalTime() -ne ([DateTime]$old.created).ToUniversalTime()) { $issues.Add('Protected native process changed.') }
    }
    $result=[ordered]@{completedAt=[DateTime]::UtcNow.ToString('o');imagesBefore=$freshImages.Count;imagesAfter=$afterImages.Count;
        imageRecordsRemoved=@($results | Where-Object {$_.status -eq 'removed'}).Count;builderReportedReclaimed=$reclaimed;
        containersRemoved=0;volumesRemoved=0;networksRemoved=0;servicesRestarted=0;dockerRestarted=$false;vhdxCompacted=$false;
        externalWorkerLifecycleChanges=$externalWorkerChanges.Count;verificationIssues=@($issues.ToArray())}
    Save $result 'result.json'
    $result | ConvertTo-Json -Depth 5
    if ($issues.Count) { throw 'Post-cleanup state requires review; see the saved verification issues.' }
} finally { Pop-Location }
