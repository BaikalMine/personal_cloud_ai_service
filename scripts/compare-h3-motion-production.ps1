$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$work = Join-Path $repo 'artifacts/qa/private-backup/h3-motion-benchmark-20261124'
$mediaRoot = (Resolve-Path -LiteralPath 'C:/Work/ComfyUI/input').Path.TrimEnd('\') + '\'
$source = Get-Content -Raw -LiteralPath (Join-Path $work 'source.json') | ConvertFrom-Json
$approved = Get-Content -Raw -LiteralPath (Join-Path $work 'approved-source-receipt.json') | ConvertFrom-Json
$video = (Resolve-Path -LiteralPath (Join-Path $mediaRoot $source.video)).Path
if (!$video.StartsWith($mediaRoot,[StringComparison]::OrdinalIgnoreCase) -or (Get-FileHash -LiteralPath $video).Hash -ine $approved.video_sha256) { throw 'Benchmark video does not match the approved input.' }
$clips = [ordered]@{}
foreach ($name in @('01-rgb-detailed','02-rgb-compact','03-rgb-sapiens','04-ref2va-pose','02-rgb-compact-identity','03-rgb-sapiens-identity','03-rgb-sapiens-full-body')) {
    $path = Join-Path $work "production-$name.mp4"
    $receiptPath = Join-Path $work "production-$name.result.json"
    if (!(Test-Path -LiteralPath $receiptPath)) { continue }
    $receipt = Get-Content -Raw -LiteralPath $receiptPath | ConvertFrom-Json
    if (!$receipt.mining_cycled -or $receipt.workflow -ne 'minimax-h3-motion' -or $receipt.bytes -ne (Get-Item -LiteralPath $path).Length) { throw "Unverified GPU result: $name." }
    $clips[$name] = $path
}
if (!$clips.Count) { throw 'No verified Motion results to compare.' }
$manifest = Join-Path $work 'production-motion-comparison.input.json'
@{source=$video;cases=$clips} | ConvertTo-Json -Depth 3 | Set-Content -LiteralPath $manifest -Encoding utf8NoBOM
& 'C:/Work/Python312/python.exe' -B (Join-Path $PSScriptRoot 'measure-h3-motion.py') --seconds 11 `
    --model (Join-Path $work 'pose_landmarker_full_v1.task') --manifest $manifest --output (Join-Path $work 'production-motion-comparison.result.json')
if ($LASTEXITCODE) { throw 'CPU motion metrics failed.' }
