param(
  [ValidateSet('critical','compaction','extended','retest','candidate')][string]$Phase = 'critical',
  [ValidateSet('T02','T06','T08','T11a','T11b','T11c','T11d','T12a','T12b')][string[]]$Only,
  [ValidateSet('gemma','qwen')][string[]]$Models = @('gemma','qwen'),
  [ValidateSet('A1','B-v2','B-v2-r2','B-v2-r3')][string[]]$OnlyArms,
  [ValidateSet('1536','8192')][string]$CompactionBudget = '1536',
  [ValidateSet('6144','16384')][string]$GenerationBudget = '6144',
  [switch]$WidenCompaction,
  [ValidatePattern('^(local/harness-story-m1:rc4-qa|sha256:[a-f0-9]{64})$')][string]$QaImage = 'local/harness-story-m1:rc4-qa'
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$runner = Join-Path $PSScriptRoot 'test-story-skill-live.ps1'
$cases = switch ($Phase) {
  'critical' { @('T02','T08') }
  'retest' { @('T02','T08') }
  'compaction' { @('T12a','T12b') }
  'candidate' { @('T02','T12a') }
  'extended' { @('T06','T11a','T11b','T11c','T11d') }
}
$arms = switch ($Phase) {
  'compaction' { @('B-v2-r2','A1') }
  'candidate' { @('B-v2-r3') }
  'extended' { if ($OnlyArms) { $OnlyArms } else { @('A1','B-v2-r3') } }
  'retest' { @('B-v2-r2') }
  default { @('A1','B-v2') }
}
if ($Only) { $cases = @($cases | Where-Object { $_ -in $Only }) }
if ($OnlyArms) { $arms = @($arms | Where-Object { $_ -in $OnlyArms }) }
if (-not $cases -or -not $arms) { throw 'No requested cases or arms belong to this phase.' }
if ($GenerationBudget -eq '16384' -and ($Models.Count -ne 1 -or $Models[0] -ne 'qwen' -or @($cases | Where-Object {$_ -notlike 'T11*'}).Count -gt 0)) {
  throw 'Specify Qwen and one or more T11 cases for the 16384 generation cap control.'
}
$pinnedImage = if ($cases -contains 'T12a' -or $cases -contains 'T12b') {
  $id = docker image inspect --format '{{.Id}}' $QaImage
  if ($LASTEXITCODE -ne 0 -or $id -notmatch '^sha256:[a-f0-9]{64}$') { throw 'Isolated compaction image unavailable.' }
  $id
} else { $QaImage }
$directory = Join-Path $repo ('artifacts/story-m1-inbox/live-'+$Phase+'-'+[Guid]::NewGuid().ToString('N').Substring(0,10))
New-Item -ItemType Directory -Path $directory | Out-Null
"result_dir=$directory"
$enc = [Text.UTF8Encoding]::new($false)
$matrix = Join-Path $directory 'results.jsonl'
$statusFile = Join-Path $directory 'status.jsonl'
$incomplete = $false
foreach ($caseId in $cases) {
  foreach ($model in $Models) {
    if ($Phase -eq 'candidate' -and (($caseId -eq 'T02' -and $model -ne 'gemma') -or ($caseId -eq 'T12a' -and $model -ne 'qwen'))) { continue }
    foreach ($arm in $arms) {
      $log = Join-Path $directory "$caseId-$model-$arm.log"
      $state = 'completed'
      $detail = ''
      try { & $runner -Model $model -Case $caseId -Arm $arm -QaImage $pinnedImage -CompactionBudget $CompactionBudget -GenerationBudget $GenerationBudget -WidenCompaction:$WidenCompaction 2>&1 | Tee-Object -FilePath $log | Out-Null }
      catch {
        $detail = $_.Exception.Message
        [IO.File]::AppendAllText($log,$detail+[Environment]::NewLine,$enc)
        $state = if ($detail -match 'active|idle status|job was submitted') { 'blocked-before-submission' } else { 'incomplete' }
      }
      $row = Get-Content -LiteralPath $log | Where-Object {$_.StartsWith('{"id":"qa-story-')} | Select-Object -Last 1
      if ($row) {
        $verified = $row | ConvertFrom-Json
        if ($verified.caseId -ne $caseId -or $verified.arm -ne $arm) { throw 'Output identity mismatch.' }
        [IO.File]::AppendAllText($matrix,$row+[Environment]::NewLine,$enc)
      } elseif ($state -eq 'completed') { $state = 'missing-receipt' }
      $entry = @{caseId=$caseId;model=$model;arm=$arm;state=$state;log=$log;detail=$detail;qaImage=$pinnedImage;generationBudget=[int]$GenerationBudget} | ConvertTo-Json -Compress
      [IO.File]::AppendAllText($statusFile,$entry+[Environment]::NewLine,$enc)
      $entry
      if ($state -eq 'blocked-before-submission') { exit 2 }
      $incomplete = $incomplete -or $state -ne 'completed'
    }
  }
}
if ($incomplete) { exit 2 }
