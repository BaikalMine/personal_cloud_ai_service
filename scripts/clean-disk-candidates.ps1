param([switch]$Apply)
$ErrorActionPreference = 'Stop'
$repo = [IO.Path]::GetFullPath((Split-Path $PSScriptRoot -Parent))
$evidence = Join-Path $repo 'artifacts/disk-maintenance-20261020-r1'
$null = New-Item -ItemType Directory -Path $evidence -Force
$stage = Join-Path $repo 'artifacts/krea2-full-20261013'
$models = 'C:\Work\ComfyUI\models'
$local = 'C:\Users\AI-SERVER\AppData\Local'
$cutoff = [DateTime]::UtcNow.AddHours(-48)
function Save-Report($value, [string]$name) {
    [IO.File]::WriteAllText((Join-Path $evidence $name), ($value | ConvertTo-Json -Depth 10), [Text.UTF8Encoding]::new($false))
}
function Assert-PlainPath([string]$path, [string]$allowedRoot) {
    $absolute = [IO.Path]::GetFullPath($path)
    $allowed = [IO.Path]::GetFullPath($allowedRoot).TrimEnd('\')
    if ($absolute -ne $allowed -and !$absolute.StartsWith($allowed + '\', [StringComparison]::OrdinalIgnoreCase)) { throw 'Cleanup path escapes its explicitly named directory.' }
    $current = Get-Item -LiteralPath $absolute -Force -ErrorAction Stop
    while ($null -ne $current) {
        if ($current.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'Cleanup refuses reparse points and linked parent directories.' }
        $current = if ($current -is [IO.FileInfo]) { $current.Directory } else { $current.Parent }
    }
    if ((Resolve-Path -LiteralPath $absolute).ProviderPath -ne $absolute) { throw 'Resolved cleanup path changed.' }
    return $absolute
}
function Read-Tree([string]$path, [string]$allowedRoot) {
    $null = Assert-PlainPath $path $allowedRoot
    $entries = @(Get-ChildItem -LiteralPath $path -Recurse -Force -ErrorAction Stop)
    if ($entries | Where-Object { $_.Attributes -band [IO.FileAttributes]::ReparsePoint }) { throw 'Cleanup refuses a tree containing links.' }
    return @($entries | Where-Object { !($_ -is [IO.DirectoryInfo]) })
}
$plan = [Collections.Generic.List[object]]::new()
foreach ($relative in @('downloads','comfy-stage/models')) {
    $path = [IO.Path]::GetFullPath((Join-Path $stage $relative))
    if (Test-Path -LiteralPath $path) {
        $files = @(Read-Tree $path $stage)
        if ($files | Where-Object LastWriteTimeUtc -GT $cutoff) { throw 'Staging contains recently changed files; not removed.' }
        $plan.Add([pscustomobject]@{path=$path;allowedRoot=$stage;mode='verified-staging';files=$files.Count;bytes=[long](($files | Measure-Object Length -Sum).Sum);status='planned'})
    }
}
foreach ($relative in @('Temp/wsl-crashes','CrashDumps','Ollama/updates_v2','pip/cache')) {
    $path = [IO.Path]::GetFullPath((Join-Path $local $relative))
    if (Test-Path -LiteralPath $path) {
        $files = @(Read-Tree $path $path | Where-Object LastWriteTimeUtc -LT $cutoff)
        $plan.Add([pscustomobject]@{path=$path;allowedRoot=$path;mode='old-cache-files';files=$files.Count;bytes=[long](($files | Measure-Object Length -Sum).Sum);status='planned'})
    }
}
$before = (Get-Volume -DriveLetter C).SizeRemaining
Save-Report ([pscustomobject]@{createdAt=[DateTime]::UtcNow.ToString('o');apply=[bool]$Apply;cutoff=$cutoff;freeBefore=$before;targets=@($plan)}) 'native-plan.json'
if (!$Apply) { $plan | Select-Object path,mode,files,bytes,status | ConvertTo-Json -Depth 4; return }
if (@($plan | Where-Object mode -EQ 'verified-staging').Count) {
    $activeStage = @(Get-CimInstance Win32_Process -Filter "Name='python.exe'" | Where-Object { $_.CommandLine -match 'krea2-full-20261013|comfy-stage' })
    if ($activeStage.Count) { throw 'A staging Python process is active.' }
    if (Test-Path -LiteralPath 'C:/Work/ComfyUI/extra_model_paths.yaml') {
        if ((Get-Content -LiteralPath 'C:/Work/ComfyUI/extra_model_paths.yaml' -Raw) -match 'krea2-full-20261013|comfy-stage') { throw 'ComfyUI configuration references staging.' }
    }
    $manifest = Get-Content -LiteralPath (Join-Path $repo 'integrations/comfy/krea2-full/assets.json') -Raw | ConvertFrom-Json
    if ($manifest.Count -ne 18) { throw 'Reviewed Krea asset inventory changed.' }
    foreach ($asset in $manifest) {
        $path = Assert-PlainPath (Join-Path $models $asset.relative) $models
        if ($asset.sha256 -notmatch '^[a-f0-9]{64}$' -or (Get-Item -LiteralPath $path).Length -ne $asset.size -or
            (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash.ToLowerInvariant() -ne $asset.sha256) { throw 'A live Krea asset is missing or differs; staging retained.' }
    }
}
foreach ($target in $plan) {
    $removed = 0L; $count = 0
    try {
        $absolute = Assert-PlainPath $target.path $target.allowedRoot
        $files = @(Read-Tree $absolute $target.allowedRoot)
        if ($target.mode -eq 'verified-staging') {
            if ($files.Count -ne $target.files -or [long](($files | Measure-Object Length -Sum).Sum) -ne $target.bytes -or @($files | Where-Object LastWriteTimeUtc -GT $cutoff).Count) { throw 'Staging changed since the removal plan.' }
            Remove-Item -LiteralPath $absolute -Recurse -Force -ErrorAction Stop
            $removed = $target.bytes; $count = $target.files
        } else {
            foreach ($file in $files | Where-Object LastWriteTimeUtc -LT $cutoff) {
                $safe = Assert-PlainPath $file.FullName $target.allowedRoot
                $current = Get-Item -LiteralPath $safe -Force
                if ($current.LastWriteTimeUtc -ge $cutoff -or $current.Length -ne $file.Length) { continue }
                try { Remove-Item -LiteralPath $safe -Force -ErrorAction Stop; $removed += $current.Length; $count++ } catch [IO.IOException] { } catch [UnauthorizedAccessException] { }
            }
        }
        $target.status = 'completed'
    } catch { $target.status = 'failed'; $target | Add-Member -NotePropertyName error -NotePropertyValue $_.Exception.Message -Force }
    $target | Add-Member -NotePropertyName removedBytes -NotePropertyValue $removed -Force
    $target | Add-Member -NotePropertyName removedFiles -NotePropertyValue $count -Force
    Save-Report ([pscustomobject]@{completedAt=[DateTime]::UtcNow.ToString('o');freeBefore=$before;freeAfter=(Get-Volume -DriveLetter C).SizeRemaining;targets=@($plan)}) 'native-result.json'
    [pscustomobject]@{path=$target.path;status=$target.status;removedBytes=$removed;removedFiles=$count} | ConvertTo-Json -Compress
}
