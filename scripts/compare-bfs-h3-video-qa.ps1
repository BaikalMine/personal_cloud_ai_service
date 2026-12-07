param(
    [Parameter(Mandatory)][string]$Manifest,
    [Parameter(Mandatory)][string]$Output,
    [switch]$MatchPlayback
)
$ErrorActionPreference = 'Stop'
if (Test-Path -LiteralPath $Output) { throw 'Comparison output already exists.' }
$ffbin = 'C:/Work/ComfyUI/custom_nodes/ComfyUI-DLSS5-Enhancer/ffmpeg/bin'
$ffmpeg = Join-Path $ffbin 'ffmpeg.exe'
$ffprobe = Join-Path $ffbin 'ffprobe.exe'
$config = Get-Content -LiteralPath $Manifest -Raw | ConvertFrom-Json -AsHashtable
$videos = [ordered]@{ 'Source' = $config.source }
foreach ($entry in $config.cases.GetEnumerator()) { $videos.Add($entry.Key, $entry.Value) }
if ($videos.Count -lt 2 -or $videos.Count -gt 5) { throw 'Compare between 2 and 5 videos.' }

function Read-Grid([string]$path) {
    $streamInfo = & $ffprobe -v error -select_streams v:0 -show_entries stream=width,height,nb_frames,avg_frame_rate -of json $path
    if ($LASTEXITCODE) { throw 'Cannot probe video.' }
    $manifestData = $streamInfo | ConvertFrom-Json
    if ($manifestData.streams.Count -ne 1) { throw 'Missing comparison video stream.' }
    $stream = $manifestData.streams[0]
    if ($stream.avg_frame_rate -notin @('24/1','48/1') -or $stream.nb_frames -notmatch '^\d+$') { throw 'Comparison must use a known 24 or 48 FPS frame grid.' }
    $stream
}

$source = Read-Grid $config.source
$sourceFPS = [int]($source.avg_frame_rate -split '/')[0]
$inputGrids = [ordered]@{}
foreach ($entry in $videos.GetEnumerator()) { $inputGrids.Add($entry.Key, (Read-Grid $entry.Value)) }
$outFPS = $sourceFPS
if ($MatchPlayback -and @($inputGrids.Values | Where-Object avg_frame_rate -eq '48/1').Count) { $outFPS = 48 }
$outCount = [long]($source.nb_frames) * $outFPS / $sourceFPS
$argsList = @('-v','error','-nostdin','-n','-filter_complex_threads','2')
$filters = @()
$labels = @()
$i = 0
foreach ($entry in $videos.GetEnumerator()) {
    if ($entry.Key -cnotmatch '^[a-zA-Z0-9 .+()-]{1,30}$') { throw 'Invalid comparison label.' }
    $path = (Resolve-Path -LiteralPath $entry.Value).Path
    $grid = $inputGrids[$entry.Key]
    $fps = [int]($grid.avg_frame_rate -split '/')[0]
    if ([long]($grid.nb_frames) * $sourceFPS -ne [long]($source.nb_frames) * $fps) {
        throw "Duration mismatch for $($entry.Key)."
    }
    if (!$MatchPlayback -and ($fps -ne 24 -or $sourceFPS -ne 24 -or $grid.width -ne $source.width -or $grid.height -ne $source.height)) {
        throw "Frame grid mismatch for $($entry.Key)."
    }
    $argsList += @('-threads','2','-i',$path)
    $label = "[v$i]"
    $fit = if ($MatchPlayback) {
        $w = $source.width; $h = $source.height
        "fps=$outFPS,scale=${w}:${h}:flags=lanczos:force_original_aspect_ratio=decrease:force_divisible_by=2,pad=${w}:${h}:(ow-iw)/2:(oh-ih)/2:0x151a1e,"
    } else { '' }
    $filters += "[${i}:v]setpts=PTS-STARTPTS,${fit}setsar=1,pad=iw:ih+34:0:34:0x151a1e,drawtext=fontfile='C\:/Windows/Fonts/segoeui.ttf':text='$($entry.Key)':fontsize=17:fontcolor=white:x=10:y=8$label"
    $labels += $label
    $i++
}
$filters += "$($labels -join '')hstack=inputs=$($videos.Count):shortest=1[v]"
$argsList += @('-filter_complex',($filters -join ';'),'-map','[v]','-an','-pix_fmt','yuv420p','-c:v','libx264','-threads','3','-preset','fast','-crf','18','-movflags','+faststart',$Output)
& $ffmpeg @argsList
if ($LASTEXITCODE) { throw 'Comparison encode failed.' }
$combined = Read-Grid $Output
if ($combined.nb_frames -ne [string]$outCount -or $combined.avg_frame_rate -ne "$outFPS/1" -or $combined.width -ne $source.width * $videos.Count -or $combined.height -ne $source.height + 34) {
    throw 'Comparison output failed frame grid verification.'
}
"Comparison verified: $($combined.nb_frames) frames at $outFPS FPS."
