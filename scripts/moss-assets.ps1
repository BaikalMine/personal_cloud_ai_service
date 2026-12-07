param([ValidateSet('workflow','model','encoder')][string]$Asset = 'workflow')
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$dir = Join-Path $repo 'artifacts/moss-image-20261019'
$null = New-Item -ItemType Directory -Path $dir -Force
$assets = @{
    workflow = @{name='civitai-workflows-3411184.zip'; url='https://civitai.com/api/download/models/3411184?fileId=3307205'; sha='E0C0A65241782D523EF07A88E2E26CA5DC8EC2EC8F454CDC640C695913EDA1F0'}
    model = @{name='pornmasterMoss_v1.safetensors'; url='https://civitai.com/api/download/models/3413227?fileId=3305738'; sha='1FEF4582C4D052BAA1D63195512E0483417CD813BB3A3842773FEA25C2B5F568'}
    encoder = @{name='qwen3.5_9b_int8_convrot.safetensors'; url='https://huggingface.co/Comfy-Org/MOSS-Image/resolve/main/text_encoders/qwen3.5_9b_int8_convrot.safetensors'; sha='32E3787472F708FA5F83624ACBF5EF23F7FC89C439E05065EA57CFE5A97F025A'}
}
$item = $assets[$Asset]
$target = Join-Path $dir $item.name
if (Test-Path -LiteralPath $target) {
    if ($item.sha -and (Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash -eq $item.sha) { Write-Output "Already verified: $($item.name)"; exit 0 }
    throw 'Existing unverified download; inspect before replacement.'
}
$partial = "$target.partial"
if (Test-Path -LiteralPath $partial) { throw 'Partial download already exists; inspect before retry.' }
$handler = [Net.Http.HttpClientHandler]::new()
$handler.AllowAutoRedirect = $false
$client = [Net.Http.HttpClient]::new($handler)
$client.Timeout = [TimeSpan]::FromHours(2)
$response = $null
$stream = $null
$output = $null
try {
    $uri = [uri]$item.url
    for ($redirect = 0; $redirect -lt 8; $redirect++) {
        $request = [Net.Http.HttpRequestMessage]::new([Net.Http.HttpMethod]::Get, $uri)
        $request.Headers.UserAgent.ParseAdd('AI-Gateway-MOSS-setup/1.0')
        if ($uri.Host -eq 'civitai.com') {
            $settings = Get-Content -LiteralPath 'C:/Users/AI-SERVER/AppData/Local/ComfyUI-LoRA-Manager/settings.json' -Raw | ConvertFrom-Json
            if (!$settings.civitai_api_key) { throw 'Configured Civitai credential is unavailable.' }
            $request.Headers.Authorization = [Net.Http.Headers.AuthenticationHeaderValue]::new('Bearer', $settings.civitai_api_key.Trim())
        }
        try { $response = $client.SendAsync($request, [Net.Http.HttpCompletionOption]::ResponseHeadersRead).GetAwaiter().GetResult() } finally { $request.Dispose() }
        if ([int]$response.StatusCode -in @(301,302,303,307,308)) {
            $next = [uri]::new($uri, $response.Headers.Location)
            $response.Dispose()
            if ($next.Scheme -ne 'https' -or $next.UserInfo -or $next.Host -in @('localhost','127.0.0.1','::1')) { throw 'Unsafe download redirect.' }
            $uri = $next
            continue
        }
        break
    }
    if (!$response.IsSuccessStatusCode) { throw "Download returned HTTP $([int]$response.StatusCode)" }
    $length = $response.Content.Headers.ContentLength
    $stream = $response.Content.ReadAsStream()
    $output = [IO.File]::Open($partial, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write, [IO.FileShare]::Read)
    $buffer = [byte[]]::new(4 * 1024 * 1024)
    $bytes = 0L
    $clock = [Diagnostics.Stopwatch]::StartNew()
    $lastReport = 0.0
    while (($read = $stream.Read($buffer, 0, $buffer.Length)) -gt 0) {
        $output.Write($buffer, 0, $read)
        $bytes += $read
        if ($clock.Elapsed.TotalSeconds - $lastReport -ge 10) {
            $lastReport = $clock.Elapsed.TotalSeconds
            [pscustomobject]@{asset=$Asset; downloadedGiB=[math]::Round($bytes/1GB,2); totalGiB=[math]::Round($length/1GB,2); MiBps=[math]::Round($bytes/1MB/$lastReport,1)} | ConvertTo-Json -Compress
        }
    }
    $output.Dispose(); $output = $null
    if ($length -and $bytes -ne $length) { throw 'Download length mismatch.' }
    $sha = (Get-FileHash -LiteralPath $partial -Algorithm SHA256).Hash
    if ($item.sha -and $sha -ne $item.sha) { throw 'Download checksum mismatch.' }
    Move-Item -LiteralPath $partial -Destination $target
    [pscustomobject]@{asset=$Asset; name=$item.name; bytes=$bytes; sha256=$sha.ToLowerInvariant(); civitaiChecksumVerified=[bool]$item.sha} |
        ConvertTo-Json | Set-Content -LiteralPath (Join-Path $dir "$Asset-download.json") -Encoding utf8
    Write-Output "Downloaded and verified: $($item.name)"
} finally {
    if ($output) { $output.Dispose() }
    if ($stream) { $stream.Dispose() }
    if ($response) { $response.Dispose() }
    $client.Dispose()
}
