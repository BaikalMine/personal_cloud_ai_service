param(
    [Parameter(Mandatory)][ValidateSet('models','list','create','status','events','message','cancel','upload','download','wait')][string]$Action,
    [string]$TaskId,
    [string]$Prompt,
    [string]$PromptFile,
    [string]$Model,
    [ValidateSet('','ptc','standard','cordis')][string]$Preset = '',
    [string]$Title,
    [string]$File,
    [string]$RemotePath,
    [string]$OutputPath,
    [string]$IdempotencyKey,
    [string]$BaseURL = 'https://ai.neurodock.ru',
    [string]$KeyFile = 'C:/ai-access-gateway/secrets/harness-agent-api.key',
    [ValidateRange(1,86400)][int]$TimeoutSeconds = 1800
)
$ErrorActionPreference = 'Stop'
$root = [Uri]$BaseURL
if ($root.Scheme -notin @('http','https') -or $root.UserInfo -or $root.Query -or $root.Fragment -or $root.AbsolutePath -ne '/') { throw 'BaseURL must be an HTTP origin.' }
if ($root.Scheme -ne 'https' -and !$root.IsLoopback) { throw 'Use HTTPS outside loopback.' }
$key = $env:HARNESS_AGENT_API_KEY
if (!$key) { $key = (Get-Content -LiteralPath $KeyFile -Raw).Trim() }
if ($key.Length -lt 32) { throw 'Missing Harness agent API credential.' }
$headers = @{ Authorization = "Bearer $key" }
if ($Action -in @('create','message')) {
    if (!$IdempotencyKey) { $IdempotencyKey = [Guid]::NewGuid().ToString() }
    if ($IdempotencyKey -notmatch '^[a-zA-Z0-9_-]{8,128}$') { throw 'Invalid idempotency key.' }
    $headers['Idempotency-Key'] = $IdempotencyKey
    [Console]::Error.WriteLine("Idempotency-Key: $IdempotencyKey")
}
if ($PromptFile) {
    if ($Prompt) { throw 'Specify Prompt or PromptFile, not both.' }
    $Prompt = Get-Content -LiteralPath $PromptFile -Raw
}
if ($Action -notin @('models','list','create') -and $TaskId -notmatch '^hapi-[a-f0-9]{32}$') { throw 'A valid TaskId is required.' }
$path = '/api/harness/v1/'
$method = 'GET'
$body = $null
switch ($Action) {
    'models' { $path += 'models' }
    'list' { $path += 'tasks' }
    'create' {
        $path += 'tasks'; $method = 'POST'; $body = @{}
        foreach ($entry in @{prompt=$Prompt;model=$Model;preset=$Preset;title=$Title}.GetEnumerator()) { if ($entry.Value) { $body[$entry.Key] = $entry.Value } }
    }
    'message' { if (!$Prompt) { throw 'Prompt is required.' }; $path += "tasks/$TaskId/messages"; $method = 'POST'; $body = @{prompt=$Prompt} }
    'cancel' { $path += "tasks/$TaskId/cancel"; $method = 'POST' }
    'events' { $path += "tasks/$TaskId/events" }
    'upload' {
        if (!$File) { throw 'File is required.' }
        $item = Get-Item -LiteralPath $File
        if ($item.PSIsContainer -or $item.Length -gt 20MB) { throw 'Upload requires one file up to 20 MiB.' }
        $path += "tasks/$TaskId/files"; $method = 'POST'
        $body = @{name=$item.Name;data_base64=[Convert]::ToBase64String([IO.File]::ReadAllBytes($item.FullName))}
    }
    'download' {
        if (!$RemotePath -or !$OutputPath) { throw 'RemotePath and OutputPath are required.' }
        if (Test-Path -LiteralPath $OutputPath) { throw 'OutputPath already exists; refusing to overwrite it.' }
        $path += "tasks/$TaskId/files?path=$([Uri]::EscapeDataString($RemotePath))"
    }
    default { $path += "tasks/$TaskId" }
}
function Call-API {
    $parameters = @{Uri=$BaseURL.TrimEnd('/')+$path;Method=$method;Headers=$headers;MaximumRedirection=0;TimeoutSec=300}
    if ($null -ne $body) { $parameters.ContentType='application/json; charset=utf-8'; $parameters.Body=[Text.Encoding]::UTF8.GetBytes(($body | ConvertTo-Json -Depth 10 -Compress)) }
    if ($Action -eq 'download') { $parameters.OutFile=$OutputPath; $parameters.PassThru=$true }
    try { return Invoke-WebRequest @parameters }
    catch {
        $details = $_.ErrorDetails.Message
        if ($details) { [Console]::Error.WriteLine($details) }
        throw 'Harness API request failed. Inspect the task status before retrying with the same idempotency key.'
    }
}
if ($Action -eq 'wait') {
    $deadline = [DateTime]::UtcNow.AddSeconds($TimeoutSeconds)
    $lastState = ''
    do {
        $response = Call-API
        $result = $response.Content | ConvertFrom-Json
        if ($result.state -ne $lastState) { [Console]::Error.WriteLine("Task $TaskId state: $($result.state)"); $lastState=$result.state }
        if ($result.state -in @('completed','failed','cancelled','output_limit','stopped','interrupted')) { $response.Content; if ($result.state -eq 'completed') { exit 0 }; exit 2 }
        if ([DateTime]::UtcNow -ge $deadline) { throw 'Local wait timed out; the Harness task was not cancelled.' }
        Start-Sleep -Seconds 2
    } while ($true)
}
$response = Call-API
if ($Action -eq 'download') { [pscustomobject]@{downloaded=$true;path=[IO.Path]::GetFullPath($OutputPath)} | ConvertTo-Json }
else { $response.Content }
