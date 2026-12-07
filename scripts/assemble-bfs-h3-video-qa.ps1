param(
    [Parameter(Mandatory)][string]$Directory,
    [string]$Source,
    [ValidateRange(32,4096)][int]$Width = 352,
    [ValidateRange(32,4096)][int]$Height = 640,
    [switch]$SegmentsOnly,
    [switch]$Synthetic
)
$ErrorActionPreference = 'Stop'
if ($Width % 2 -or $Height % 2) { throw 'H.264 fixture dimensions must both be even.' }
$work = (Resolve-Path -LiteralPath $Directory).Path
$ffmpeg = 'C:/Work/ComfyUI/custom_nodes/ComfyUI-DLSS5-Enhancer/ffmpeg/bin/ffmpeg.exe'
$ffprobe = 'C:/Work/ComfyUI/custom_nodes/ComfyUI-DLSS5-Enhancer/ffmpeg/bin/ffprobe.exe'
$parts = @('bfs-motion-first','bfs-motion-middle','bfs-motion-tail')
$partFrames = @(124,124,60)
$partStarts = @(0,102,204)
function Test-Clip([string]$file,[int]$frames) {
    $stats = & $ffprobe -v error -show_entries 'stream=codec_type,width,height,nb_frames,avg_frame_rate' -of json $file | ConvertFrom-Json
    $v = $stats.streams | Where-Object codec_type -eq video
    if ($LASTEXITCODE -or $v.width -ne $Width -or $v.height -ne $Height -or $v.nb_frames -ne [string]$frames -or $v.avg_frame_rate -ne '24/1' -or
        !($stats.streams | Where-Object codec_type -eq audio)) { throw "Wrong frame or audio contract: $(Split-Path $file -Leaf)" }
}
if ($Synthetic) {
    if (@(Get-ChildItem -LiteralPath $work -Force).Count) { throw 'Synthetic test needs an empty directory.' }
    foreach ($i in 0..2) {
        $file = Join-Path $work ($parts[$i] + '.mp4')
        $trim = "trim=start_frame=$($partStarts[$i]),setpts=PTS-STARTPTS"
        & $ffmpeg -nostdin -v error -f lavfi -i "testsrc2=size=${Width}x${Height}:rate=24" -f lavfi -i 'anullsrc=r=48000:cl=stereo' -vf $trim -frames:v $partFrames[$i] -c:v libx264 -preset ultrafast -threads 2 -c:a aac -shortest $file
        if ($LASTEXITCODE) { throw 'Could not encode the synthetic segment fixture.' }
    }
}
$inArgs = @(for ($i=0; $i -lt $parts.Count; $i++) {
    $file = Join-Path $work ($parts[$i] + '.mp4')
    Test-Clip $file $partFrames[$i]
    '-threads'; '2'; '-i'; $file
})
$cases = [ordered]@{}
foreach ($kind in @('hard','blend')) {
    $output = Join-Path $work "bfs-motion-stitched-$kind.mp4"
    if (Test-Path -LiteralPath $output) { throw 'An output already exists; keep the previous evidence unchanged.' }
    $cut = if ($kind -eq 'blend') { 16 } else { 22 }
    $filter = @(
        "[0:v]trim=end_frame=124,settb=1/24,setpts=PTS-STARTPTS,format=yuv420p[v0]"
        "[1:v]trim=start_frame=${cut}:end_frame=124,settb=1/24,setpts=PTS-STARTPTS,format=yuv420p[v1]"
        "[2:v]trim=start_frame=${cut}:end_frame=60,settb=1/24,setpts=PTS-STARTPTS,format=yuv420p[v2]"
        "[0:a]aresample=48000,apad,atrim=end_sample=248000,asetpts=PTS-STARTPTS[a0]"
        "[1:a]aresample=48000,apad,atrim=start_sample=$($cut*2000):end_sample=248000,asetpts=PTS-STARTPTS[a1]"
        "[2:a]aresample=48000,apad,atrim=start_sample=$($cut*2000):end_sample=120000,asetpts=PTS-STARTPTS[a2]"
    )
    if ($kind -eq 'blend') {
        $filter += "[v0][v1]xfade=transition=fade:duration=0.25:offset=4.916666667[v01]"
        $filter += "[v01][v2]xfade=transition=fade:duration=0.25:offset=9.166666667,trim=end_frame=264[v]"
        $filter += "[a0][a1]acrossfade=ns=12000:c1=tri:c2=tri[a01]"
        $filter += "[a01][a2]acrossfade=ns=12000:c1=tri:c2=tri[a]"
    } else {
        $filter += "[v0][v1][v2]concat=n=3:v=1:a=0,fps=24[v]"
        $filter += "[a0][a1][a2]concat=n=3:v=0:a=1[a]"
    }
    & $ffmpeg -nostdin -v error @inArgs -filter_complex_threads 2 -filter_complex ($filter -join ';') -map '[v]' -map '[a]' -c:v libx264 -preset fast -crf 17 -pix_fmt yuv420p -c:a aac -threads 3 -movflags +faststart $output
    if ($LASTEXITCODE) { throw "Could not assemble the $kind timeline." }
    Test-Clip $output 264
    $cases[$kind] = $output
    "Verified $kind stitch, 264 frames at 24 FPS."
}
if (!$Synthetic) {
    if (!$Source) { throw 'A source path is needed to compare actual motion.' }
    $sourcePath = (Resolve-Path -LiteralPath $Source).Path
    if (!$SegmentsOnly) {
        $full = Join-Path $work 'bfs-motion-whole.mp4'
        Test-Clip $full 264
        $cases['one-pass'] = $full
    }
    @{source=$sourcePath;cases=$cases;boundary_frames=@(124,226);blend_frames=6} |
        ConvertTo-Json -Depth 4 | Set-Content -LiteralPath (Join-Path $work 'continuity-manifest.json') -Encoding utf8NoBOM
}
