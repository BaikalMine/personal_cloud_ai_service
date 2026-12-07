param([Parameter(Mandatory)][ValidatePattern('^[0-9a-f]{24}$')][string]$Job,
      [Parameter(Mandatory)][string]$OutputDirectory)

$ErrorActionPreference = 'Stop'
$sql = @"
SELECT encode(e.payload_cipher,'hex'),e.payload_sha256,j.seed,j.prompt_id,
       coalesce(round(extract(epoch from j.finished_at-j.started_at))::text,''),
       coalesce((SELECT jsonb_agg(jsonb_build_object('name',m.original_name,'subfolder',m.subfolder,'storage_type',m.storage_type,'bytes',m.size_bytes))::text
          FROM content_events ev JOIN content_media m ON m.event_id=ev.id
          WHERE ev.generation_job_id=j.id AND m.media_type='video'),'[]')
FROM generation_jobs j JOIN generation_job_executions e ON e.job_id=j.id
WHERE j.public_id='$Job' AND j.state='completed' AND j.template_id='minimax-h3-video';
"@
$response = @(& docker.exe exec -e 'PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000' ai-gateway-postgres psql -U ai_gateway -d ai_gateway -X -qAt -F ([string][char]9) -v ON_ERROR_STOP=1 -c $sql)
if ($LASTEXITCODE -or $response.Count -ne 1) { throw 'The specific completed generation execution is unavailable.' }
$hex,$digest,$seed,$promptID,$seconds,$outputs = $response[0] -split "\t",6
if ($hex -notmatch '^[a-f0-9]{56,}$' -or $digest -notmatch '^[a-f0-9]{64}$' -or $seed -notmatch '^\d+$') { throw 'Invalid stored execution envelope.' }
$secret = & docker.exe exec ai-access-gateway sh -ec 'printf %s "$SESSION_SECRET"'
if ($LASTEXITCODE -or $secret.Length -lt 32) { throw 'Execution key is unavailable.' }
$utf8 = [System.Text.UTF8Encoding]::new($false,$true)
$mac = [Security.Cryptography.HMACSHA256]::new($utf8.GetBytes($secret))
$secret = $null
try { $key = $mac.ComputeHash($utf8.GetBytes('ai-access-gateway:content:v1')) } finally { $mac.Dispose() }
$value = [Convert]::FromHexString($hex)
$plain = [byte[]]::new($value.Length - 28)
$aes = [Security.Cryptography.AesGcm]::new($key,16)
try { $aes.Decrypt([byte[]]($value[0..11]),[byte[]]($value[12..($value.Length-17)]),[byte[]]($value[($value.Length-16)..($value.Length-1)]),$plain) } finally { $aes.Dispose(); [Array]::Clear($key) }
function Hash-Text([string]$s) { [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($utf8.GetBytes($s))).ToLowerInvariant() }
if ([Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($plain)) -ine $digest) { throw 'Execution evidence digest mismatch.' }
$json = $utf8.GetString($plain)
$snapshot = $json | ConvertFrom-Json -AsHashtable -Depth 70
$doc = [Text.Json.JsonDocument]::Parse($json)
try { $originalGraph = $doc.RootElement.GetProperty('graph').GetRawText() } finally { $doc.Dispose() }
if ($snapshot.version -ne 1 -or $snapshot.job_id -cne $Job -or $snapshot.seed -cne $seed -or (Hash-Text $originalGraph) -cne $snapshot.graph_sha256) { throw 'Stored graph identity mismatch.' }
$kinds = @($snapshot.assets | ForEach-Object kind | Sort-Object)
if (($kinds -join ',') -ne 'image,video') { throw 'Expected exactly one photo and one video in the chosen run.' }
$root = (Resolve-Path -LiteralPath 'C:/Work/ComfyUI/input').Path.TrimEnd('\') + '\'
$sources = @{}
foreach ($asset in $snapshot.assets) {
    $file = Get-Item -LiteralPath (Join-Path $root $asset.input_name)
    if ($file.PSIsContainer -or !$file.FullName.StartsWith($root,[StringComparison]::OrdinalIgnoreCase)) { throw 'The exact source asset is unavailable.' }
    $sources[$asset.kind] = @{name=$asset.input_name;path=$file.FullName;bytes=$file.Length;sha256=(Get-FileHash -LiteralPath $file.FullName).Hash.ToLowerInvariant();role=$asset.role}
}
$items = $outputs | ConvertFrom-Json -AsHashtable
$graphNames = @($snapshot.graph.GetEnumerator() | ForEach-Object { "$($_.Key)=$($_.Value.class_type)" })
$resolved = $snapshot.resolved_input
$params = [ordered]@{}
foreach ($k in @('PresetID','VideoMode','ModelName','VideoSteps','VideoSageAttention','VideoTurbo','VideoIntegratedTurbo','Width','Height','VideoQuality','VideoAspect','VideoDurationSeconds','VideoReferenceStart','VideoReferenceEnd','AIHubSteps','AIHubTask','AIHubMask','AIHubReferenceDetail','AIHubMatchDuration','AIHubAudioSource','VideoRTXEnabled','VideoRTXInterpolationEnabled','AIHubDLSS','AIHubFG','Sampler','Scheduler','VideoShiftVideo','VideoShiftAudio','VideoCFG','AudioCFG')) {
    if ($resolved.Contains($k)) { $params[$k] = $resolved[$k] }
}
$base = (Resolve-Path -LiteralPath (Join-Path (Split-Path $PSScriptRoot -Parent) 'artifacts/qa/private-backup')).Path.TrimEnd('\') + '\'
$dest = [IO.Path]::GetFullPath($OutputDirectory)
if (!$dest.StartsWith($base,[StringComparison]::OrdinalIgnoreCase) -or (Test-Path -LiteralPath $dest)) { throw 'Choose a new private QA directory.' }
New-Item -ItemType Directory -Path $dest | Out-Null
[IO.File]::WriteAllText((Join-Path $dest 'graph.json'),$originalGraph,$utf8)
$selected = @{job_id=$Job;prompt_id=$promptID;seed=$seed;graph_sha256=$snapshot.graph_sha256;positive_sha256=(Hash-Text $resolved.Positive);sources=$sources;outputs=$items;seconds=[int]$seconds;parameters=$params}
[IO.File]::WriteAllText((Join-Path $dest 'source.json'),($selected | ConvertTo-Json -Depth 8),$utf8)
[pscustomobject]@{job=$Job;parameters=$params;seed=$seed;graph_nodes=$graphNames;videos=@($items).Count;seconds=[int]$seconds} | ConvertTo-Json -Depth 6 -Compress
