param([switch]$Apply)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$evidence = Join-Path $repo 'artifacts/disk-maintenance-20261020-r1'
$images = Get-Content -LiteralPath (Join-Path $evidence 'images-before.json') -Raw | ConvertFrom-Json
$keep = @('ai-gateway-ready:20261020-model-catalog-errors-r1','ai-gateway-ready:20261019-assistant-negative-r4','ai-gateway-ready:20261019-harness-moss-r1','ai-gateway-harness:20261019-harness-moss-r1','ai-gateway-harness:20261016-harness-compact-r2','ai-gateway-harness-ultra:20261019-harness-moss-r1','ai-gateway-harness-ultra:20261016-ultra-size-r1')
$cutoff = [DateTime]::UtcNow.AddDays(-7)
$plan = @($images | Where-Object {
    $tags = @($_.tags)
    $oldRelease = ([DateTime]$_.created) -lt $cutoff -and $tags.Count -gt 0 -and @($tags | Where-Object { $_ -notmatch '^ai-gateway-(ready|harness|harness-ultra):20[0-9]{6}-' }).Count -eq 0
    ($oldRelease -or ($tags.Count -eq 1 -and $tags[0] -eq 'ai-gateway-batch-qwen-test:20260925')) -and @($tags | Where-Object { $keep -contains $_ }).Count -eq 0
})
[IO.File]::WriteAllText((Join-Path $evidence 'image-cleanup-plan.json'),($plan|ConvertTo-Json -Depth 5),[Text.UTF8Encoding]::new($false))
if (!$Apply) { [pscustomobject]@{candidates=$plan.Count;preservedRollbackTags=$keep}|ConvertTo-Json; return }
$results = [Collections.Generic.List[object]]::new()
foreach ($image in $plan) {
    $references = @(& docker.exe ps -aq --filter "ancestor=$($image.id)")
    if ($LASTEXITCODE -ne 0) { throw 'Container reference check failed.' }
    if ($references.Count) { $results.Add(@{id=$image.id;status='kept_referenced'}); continue }
    foreach ($tag in $image.tags) {
        $current = (& docker.exe image inspect --format '{{.Id}}' $tag).Trim()
        if ($LASTEXITCODE -ne 0 -or $current -ne $image.id -or $keep -contains $tag) { throw 'Image identity changed; cleanup stopped.' }
    }
    $tags = @($image.tags)
    $log = & docker.exe image rm @tags 2>&1
    $status = if ($LASTEXITCODE -eq 0) { 'removed' } else { 'retained' }
    $log | Out-File -LiteralPath (Join-Path $evidence 'image-cleanup.txt') -Append -Encoding utf8
    $results.Add(@{id=$image.id;tags=$tags;status=$status})
    [IO.File]::WriteAllText((Join-Path $evidence 'image-cleanup-result.json'),($results|ConvertTo-Json -Depth 5),[Text.UTF8Encoding]::new($false))
}
[pscustomobject]@{removed=@($results|Where-Object {$_.status -eq 'removed'}).Count;retained=@($results|Where-Object {$_.status -ne 'removed'}).Count;volumesRemoved=0}|ConvertTo-Json
