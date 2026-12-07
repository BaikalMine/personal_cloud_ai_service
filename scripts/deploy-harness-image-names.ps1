# Prepared only; do not build or execute during preparation.
# Receipt: release, images copied from unit-results.json, unit_results_sha256,
# smoke={exit_code,log,log_sha256}, deployment_window={expires_at}. Evidence is hash-verified.
# smoke.log is JSON proving session-title naming, frozen job output_name and retrieve path reuse.
# App/core/DB schema stay unchanged; stopping all five services is the admission fence.
[CmdletBinding()]
param(
  [Parameter(Mandatory)][string]$TestReceipt,
  [string]$PinsPath = (Join-Path $PSScriptRoot '../artifacts/harness-image-names-20261110/deployment-hash-report.json'),
  [string]$ReviewedMergeDirectory,
  [switch]$Execute
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
if (!$Execute) { throw 'Preparation only. Deployment requires explicit -Execute and all safety receipts.' }
$repo = Split-Path $PSScriptRoot -Parent
$root = 'C:/ai-access-gateway'
$file = Join-Path $root 'docker-compose.override.yml'
$release = '20261110-image-names-r2'
$stamp = [DateTime]::UtcNow.ToString('yyyyMMdd-HHmmss-fff')
$backup = Join-Path $root "backups/harness-image-names-r2-$stamp"
$containers = @{ app = 'ai-access-gateway'; harness = 'ai-gateway-harness'; 'harness-users' = 'ai-gateway-harness-users'; 'krea-ultra' = 'ai-gateway-harness-ultra'; 'harness-retention' = 'ai-gateway-harness-retention' }
$candidateServices = @('harness','harness-users','krea-ultra','harness-retention')
$tags = @{ harness = "ai-gateway-harness-admin:$release"; 'harness-users' = "ai-gateway-harness-users:$release"; 'krea-ultra' = "ai-gateway-harness-ultra:$release"; 'harness-retention' = 'ai-gateway-harness-retention:20261110-image-names-r1' }
$services = @('app','krea-ultra','harness','harness-users','harness-retention')
$sourceAlias = 'harness-ultra-source-20261019-harness-moss-r1'
$pins = Get-Content -Raw -LiteralPath $PinsPath | ConvertFrom-Json -AsHashtable -DateKind String
$receipt = Get-Content -Raw -LiteralPath $TestReceipt | ConvertFrom-Json -AsHashtable -DateKind String
$pinsHash = (Get-FileHash -LiteralPath $PinsPath -Algorithm SHA256).Hash
$receiptHash = (Get-FileHash -LiteralPath $TestReceipt -Algorithm SHA256).Hash
$evidenceRoot = Split-Path ([IO.Path]::GetFullPath($TestReceipt)) -Parent
$evidenceHashes = @{}
function Docker([string[]]$Arguments) {
  $output = & docker.exe @Arguments
  if ($LASTEXITCODE -ne 0) { throw "Docker operation failed: $($Arguments[0]); no container logs were requested." }
  return ($output -join "`n")
}
function WriteJson([string]$Path, $Value) {
  [IO.File]::WriteAllText($Path, ($Value | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))
}
function AssertWindow {
  $window = $receipt.deployment_window
  if (!$window -or !$window.expires_at) { throw 'A bounded maintenance window is required; no external fence attestation is used.' }
  $expires = [DateTimeOffset]::Parse($window.expires_at)
  if ($expires -le [DateTimeOffset]::UtcNow -or $expires -gt [DateTimeOffset]::UtcNow.AddHours(1)) { throw 'Maintenance window is expired or exceeds one hour.' }
}
function AssertInputs {
  if ((Get-FileHash -LiteralPath $PinsPath -Algorithm SHA256).Hash -ne $pinsHash -or (Get-FileHash -LiteralPath $TestReceipt -Algorithm SHA256).Hash -ne $receiptHash) { throw 'Pins or receipt changed during deployment.' }
  foreach ($entry in $evidenceHashes.GetEnumerator()) {
    if ((Get-FileHash -LiteralPath $entry.Key -Algorithm SHA256).Hash -ine $entry.Value) { throw 'Test evidence changed during deployment.' }
  }
}
function ConfirmEvidenceFile([string]$Path, [string]$ExpectedHash) {
  if (!$Path -or $ExpectedHash -notmatch '^[0-9a-fA-F]{64}$') { throw 'Missing evidence path or SHA-256.' }
  $resolved = [IO.Path]::GetFullPath($(if ([IO.Path]::IsPathRooted($Path)) { $Path } else { Join-Path $evidenceRoot $Path }))
  if (!$resolved.StartsWith($evidenceRoot.TrimEnd('/','\') + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) { throw 'Evidence must stay inside the receipt artifact directory.' }
  if (!(Test-Path -LiteralPath $resolved -PathType Leaf) -or ((Get-Item -LiteralPath $resolved).Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Evidence missing or linked.' }
  $actual = (Get-FileHash -LiteralPath $resolved -Algorithm SHA256).Hash
  if ($actual -ine $ExpectedHash) { throw 'Evidence SHA-256 mismatch.' }
  $evidenceHashes[$resolved] = $actual
  return $resolved
}
function AssertSuccessfulRecord($Record, [string]$Label) {
  if ($Record -isnot [System.Collections.IDictionary] -or !$Record.Contains('exit_code') -or ($Record.exit_code -isnot [int] -and $Record.exit_code -isnot [long]) -or $Record.exit_code -ne 0) { throw "Missing actual successful exit code: $Label" }
  $null = ConfirmEvidenceFile $Record.log $Record.log_sha256
}
function AssertTitleProbe($Probe) {
  if ($Probe -isnot [System.Collections.IDictionary] -or $Probe.naming_source -cne 'session-title') { throw 'Smoke must use trusted session-title naming; subject-name evidence is not accepted.' }
  $stem = $Probe.expected_title_stem
  if ($stem -isnot [string] -or [string]::IsNullOrWhiteSpace($stem) -or $Probe.actualjob.parameters.output_name -isnot [string] -or $Probe.actualjob.parameters.output_name -cne $stem) { throw 'Persisted job output_name must exactly match expected_title_stem.' }
  if ($Probe.retrieval_reused_path -isnot [bool] -or $Probe.retrieval_reused_path -ne $true) { throw 'Smoke must verify retrieval reused the original named path.' }
  foreach ($service in $candidateServices) {
    if ($Probe.images[$service].id -ne $pins.candidate_images[$service].id -or $Probe.images[$service].tag -ne $pins.candidate_images[$service].tag) { throw "Title-probe image mismatch: $service" }
  }
}
if ($pins.release -ne $release -or $pins.pinned -ne $true -or $receipt.release -ne $release) { throw 'Pinned image-name release and matching evidence-backed receipt are required.' }
$unitPath = ConfirmEvidenceFile 'unit-results.json' $receipt.unit_results_sha256
$unit = Get-Content -Raw -LiteralPath $unitPath | ConvertFrom-Json -AsHashtable -DateKind String
foreach ($service in $candidateServices) {
  $tested = $unit.images[$service]
  AssertSuccessfulRecord $tested $service
  if ($tested.id -ne $pins.candidate_images[$service].id -or $tested.tag -ne $pins.candidate_images[$service].tag) { throw "Unit-test image mismatch: $service" }
}
AssertSuccessfulRecord $receipt.smoke 'named generate/retrieve smoke'
$smokePath = ConfirmEvidenceFile $receipt.smoke.log $receipt.smoke.log_sha256
AssertTitleProbe (Get-Content -Raw -LiteralPath $smokePath | ConvertFrom-Json -AsHashtable -DateKind String)
$completed = [DateTimeOffset]::Parse($unit.completed_at)
if ($completed -gt [DateTimeOffset]::UtcNow) { throw 'Unit-test completion timestamp is in the future.' }
AssertWindow
if ([DateTimeOffset]::Parse($receipt.deployment_window.expires_at) -lt [DateTimeOffset]::UtcNow.AddMinutes(15)) { throw 'At least fifteen minutes must remain in the maintenance window.' }
$cfg = Get-Content -Raw -LiteralPath $file | ConvertFrom-Json -AsHashtable -DateKind String
$composeHash = (Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash
$mounts = @{}
foreach ($service in $candidateServices) {
  $candidate = $pins.candidate_images[$service]
  if ($candidate.tag -ne $tags[$service] -or $candidate.id -notmatch '^sha256:[0-9a-f]{64}$') { throw "Unpinned final candidate: $service" }
  if ($receipt.images[$service].tag -ne $candidate.tag -or $receipt.images[$service].id -ne $candidate.id) { throw "Receipt image mismatch: $service" }
  if ((Docker @('image','inspect','--format','{{.Id}}',$candidate.tag)).Trim() -ne $candidate.id) { throw "Candidate tag moved: $service" }
}
foreach ($service in $containers.Keys) {
  $current = (Docker @('inspect',$containers[$service]) | ConvertFrom-Json -DateKind String)[0]
  $baseline = $pins.baseline_images[$service]
  if ($cfg.services[$service].image -ne $baseline.compose_image -or $current.Config.Image -ne $baseline.configured_image -or $current.Image -ne $baseline.id -or !$current.State.Running) { throw "Unexpected production baseline: $service" }
  $mounts[$service] = @($current.Mounts)
}
$expected = @{
  harness = @{ '/data' = 'ai-access-gateway_harness-data'; '/workspace' = 'ai-access-gateway_harness-workspace'; '/workspace/services/krea-ultra' = $pins.source_volume }
  'harness-users' = @{ '/data' = 'ai-access-gateway_harness-users-data'; '/workspace' = 'ai-access-gateway_harness-users-workspace' }
  'krea-ultra' = @{ '/data' = 'ai-access-gateway_harness-ultra-data' }
  app = @{ '/var/lib/gateway-spool' = 'ai-access-gateway_gateway-spool' }
}
foreach ($service in $expected.Keys) {
  if ($mounts[$service].Count -ne $expected[$service].Count) { throw "Unexpected mount count: $service" }
  foreach ($mount in $mounts[$service]) {
    if ($mount.Type -ne 'volume' -or !$mount.RW -or $expected[$service][$mount.Destination] -ne $mount.Name) { throw "Unexpected storage mount: $service" }
  }
}
if ($mounts['harness-retention'].Count -ne 3) { throw 'Unexpected retention mounts.' }
foreach ($mount in $mounts['harness-retention']) {
  $source = ($mount.Source -replace '\\','/').TrimEnd('/')
  $knownOutput = $source -iin @('C:/Work/ComfyUI/output','/run/desktop/mnt/host/c/Work/ComfyUI/output')
  $valid = ($mount.Type -eq 'volume' -and (($mount.Destination -eq '/data' -and $mount.Name -eq $expected['krea-ultra']['/data']) -or ($mount.Destination -eq '/workspace' -and $mount.Name -eq $expected.harness['/workspace']))) -or ($mount.Type -eq 'bind' -and $mount.Destination -eq '/comfy-output' -and $knownOutput)
  if (!$valid) { throw 'Unexpected retention storage binding.' }
}
if ($cfg.volumes[$sourceAlias].name -ne $pins.source_volume -or !$cfg.volumes[$sourceAlias].external) { throw 'Unexpected editable-source volume alias.' }

# This helper reads only source hashes. Its apply mode writes only a newly cloned volume.
# A reviewed conflict requires receipt.source_merge.approved=true and files[path] containing
# baseline_sha256, prior_sha256, candidate_sha256, merged_sha256, plus the reviewed file directory.
$sourceHelper = @'
import hashlib, json, os, pathlib, shutil, stat, sys

def inventory(root):
    result = {}
    def walk(folder):
        for item in sorted(folder.iterdir()):
            mode = item.lstat().st_mode
            if stat.S_ISLNK(mode):
                raise ValueError('Source symlink rejected: ' + str(item.relative_to(root)))
            if stat.S_ISDIR(mode):
                if item.name not in ('.git', '__pycache__'):
                    walk(item)
            elif stat.S_ISREG(mode):
                result[item.relative_to(root).as_posix()] = {'sha256': hashlib.sha256(item.read_bytes()).hexdigest(), 'size': item.stat().st_size}
            else:
                raise ValueError('Special source entry rejected')
    walk(root)
    return result

def digest(files, name):
    return files.get(name, {}).get('sha256')

def plan(baseline, prior, candidate, approval):
    actions = {}
    used = set()
    reviewed = approval.get('files', {}) if approval.get('approved') is True else {}
    for name in sorted(candidate):
        path = pathlib.PurePosixPath(name)
        if path.is_absolute() or '..' in path.parts or '\\' in name:
            raise ValueError('Unsafe source path')
        old, current, new = digest(baseline, name), digest(prior, name), digest(candidate, name)
        if current == new:
            action = 'keep'
        elif current == old:
            action = 'candidate'
        elif new == old:
            action = 'preserve-agent-edit'
        else:
            review = reviewed.get(name, {})
            if (review.get('baseline_sha256'), review.get('prior_sha256'), review.get('candidate_sha256')) != (old, current, new):
                raise ValueError('Reviewed merge required for overlapping source edit: ' + name)
            merged = review.get('merged_sha256', '')
            if len(merged) != 64 or any(c not in '0123456789abcdef' for c in merged):
                raise ValueError('Invalid reviewed merge hash: ' + name)
            used.add(name)
            action = 'reviewed-merge'
        actions[name] = action
    if set(reviewed) != used:
        raise ValueError('Unused or stale source merge approvals')
    return actions

def main():
    mode = sys.argv[1]
    candidate_root = pathlib.Path('/app')
    all_candidate = inventory(candidate_root)
    if mode == 'inventory':
        print(json.dumps(all_candidate, sort_keys=True))
        return
    pins = json.loads(pathlib.Path('/pins.json').read_text(encoding='utf-8-sig'))
    receipt = json.loads(pathlib.Path('/receipt.json').read_text(encoding='utf-8-sig'))
    overlay = {'builder.py', 'history.py', 'moss.py', 'output_names.py', 'IMAGE-FILES.md'}
    def allowed(name):
        return name in overlay or ('/' not in name and name.startswith('test_') and name.endswith('.py'))
    if not overlay.issubset(all_candidate):
        raise ValueError('Required image-name adapter files are absent')
    for name in pins['baseline_app']:
        if not allowed(name) and digest(all_candidate, name) != digest(pins['baseline_app'], name):
            raise ValueError('Unexpected protected candidate source change: ' + name)
    candidate = {name: value for name, value in all_candidate.items() if allowed(name)}
    prior_root = pathlib.Path('/prior')
    prior = inventory(prior_root)
    if prior != pins['prior_source']:
        raise ValueError('Editable source changed since hash audit; refresh/review hashes first')
    approval = receipt.get('source_merge', {})
    actions = plan(pins['baseline_app'], prior, candidate, approval)
    reviewed_root = pathlib.Path('/reviewed')
    reviewed = inventory(reviewed_root) if reviewed_root.exists() else {}
    for name, action in actions.items():
        if action == 'reviewed-merge' and digest(reviewed, name) != approval['files'][name]['merged_sha256']:
            raise ValueError('Reviewed file missing or hash mismatch: ' + name)
        if action in ('candidate', 'reviewed-merge'):
            dst = prior_root / name
            if dst.is_dir() or any(parent.is_file() for parent in dst.parents):
                raise ValueError('Source file/directory collision: ' + name)
    if mode == 'apply':
        expected = dict(prior)
        for name, action in actions.items():
            if action not in ('candidate', 'reviewed-merge'):
                continue
            src = (reviewed_root if action == 'reviewed-merge' else candidate_root) / name
            dst = prior_root / name
            missing = []
            parent = dst.parent
            while not parent.exists():
                missing.append(parent)
                parent = parent.parent
            dst.parent.mkdir(parents=True, exist_ok=True)
            for parent in missing:
                os.chown(parent, 1000, 1000)
            shutil.copy2(src, dst)
            os.chown(dst, 1000, 1000)
            expected[name] = (reviewed if action == 'reviewed-merge' else candidate)[name]
        if inventory(prior_root) != expected:
            raise ValueError('Merged source verification failed')
    elif mode != 'plan':
        raise ValueError('Unsupported mode')
    print(json.dumps({'actions': actions, 'candidate_app': all_candidate, 'overlay_files': sorted(candidate), 'source': inventory(prior_root)}, sort_keys=True))

if __name__ == '__main__':
    main()
'@
function SourceCheck([string]$Image, [string]$Mode, [string]$Volume) {
  AssertInputs
  $argsList = @('run','--rm','--network','none','--read-only','--cap-drop','ALL','--security-opt','no-new-privileges','--entrypoint','python3')
  if ($Mode -ne 'inventory') {
    $argsList += @('--mount',"type=bind,src=$([IO.Path]::GetFullPath($PinsPath)),dst=/pins.json,readonly",'--mount',"type=bind,src=$([IO.Path]::GetFullPath($TestReceipt)),dst=/receipt.json,readonly")
    $volumeMount = "type=volume,src=$Volume,dst=/prior"
    if ($Mode -eq 'apply') { $argsList += @('--user','0','--cap-add','CHOWN','--cap-add','DAC_OVERRIDE','--cap-add','FOWNER') } else { $volumeMount += ',readonly' }
    $argsList += @('--mount',$volumeMount)
    if ($ReviewedMergeDirectory) { $argsList += @('--mount',"type=bind,src=$([IO.Path]::GetFullPath($ReviewedMergeDirectory)),dst=/reviewed,readonly") }
  }
  $result = Docker ($argsList + @($Image,'-B','-c',$sourceHelper,$Mode))
  AssertInputs
  return $result
}
function AssertInventory($Actual, $Expected) {
  if ($Actual.Count -ne $Expected.Count) { throw 'Baseline /app file inventory changed.' }
  foreach ($name in $Expected.Keys) {
    if (!$Actual.ContainsKey($name) -or $Actual[$name].sha256 -ne $Expected[$name].sha256 -or $Actual[$name].size -ne $Expected[$name].size) { throw "Baseline source hash mismatch: $name" }
  }
}
function AssertExternalIdle {
  $knownContainers = (Docker @('ps','-a','--format','{{.Names}}')) -split "`n"
  foreach ($testContainer in @('krea-v29-test-broker','krea-v29-test-ultra','harness-image-names-test-broker','harness-image-names-test-ultra')) {
    if ($testContainer -in $knownContainers -and (Docker @('inspect','--format','{{.State.Running}}',$testContainer)).Trim() -ne 'false') { throw "Stop private test container $testContainer after tests before deployment." }
  }
  $sql = "SELECT (SELECT count(*) FROM gpu_work WHERE state NOT IN ('released','cancelled'))+(SELECT count(*) FROM gpu_executor_permits WHERE state<>'closed')+(SELECT count(*) FROM quick_generation_mining_leases)+(SELECT count(*) FROM generation_jobs WHERE state NOT IN ('completed','failed','cancelled','expired'))+(SELECT count(*) FROM prompt_assistant_jobs WHERE state IN ('queued','running'))+(SELECT count(*) FROM gpu_inference_requests WHERE state IN ('queued','running'))+(SELECT count(*) FROM lora_training_jobs WHERE state IN ('queued','preparing','caching','running','installing'));"
  if ((Docker @('exec','ai-gateway-postgres','psql','-U','ai_gateway','-d','ai_gateway','-At','-c',$sql)).Trim() -ne '0') { throw 'Active gateway jobs, permits, GPU work, or mining leases; deployment deferred.' }
  $queue = Invoke-RestMethod -Uri 'http://127.0.0.1:8188/queue' -TimeoutSec 15
  if (!$queue.PSObject.Properties['queue_running'] -or !$queue.PSObject.Properties['queue_pending'] -or @($queue.queue_running).Count -ne 0 -or @($queue.queue_pending).Count -ne 0) { throw 'Comfy queue not confirmed empty.' }
  $training = Get-Content -Raw -LiteralPath 'C:/ProgramData/AI-LoRA-Training-Agent/config.json' | ConvertFrom-Json -DateKind String
  $activity = Invoke-RestMethod -Uri 'http://127.0.0.1:8095/v1/activity' -Headers @{ Authorization = 'Bearer ' + $training.token } -TimeoutSec 5
  $cleanupActive = $activity.PSObject.Properties['storage_cleanup_active'] -and $activity.storage_cleanup_active
  if ($activity.protocol_version -ne 1 -or $activity.state -ne 'idle' -or $activity.active_jobs -ne 0 -or $activity.pending_submissions -ne 0 -or $activity.unconfirmed_jobs -ne 0 -or $cleanupActive) { throw 'Native training agent not confirmed idle.' }
}
function AssertIdle {
  AssertWindow
  $null = Docker @('exec','ai-gateway-harness','node','--input-type=module','-e',(Get-Content -Raw -LiteralPath (Join-Path $repo 'integrations/harness/tools/idle-check.mjs')))
  $usersCheck = 'fetch("http://127.0.0.1:8098/control/idle",{headers:{authorization:"Bearer "+process.env.HARNESS_TENANT_KEY},signal:AbortSignal.timeout(15000)}).then(async r=>{if(!r.ok)throw Error();const x=await r.json();process.exit(x.running===0?0:2)}).catch(()=>process.exit(1))'
  $null = Docker @('exec','ai-gateway-harness-users','node','-e',$usersCheck)
  $sqlite = 'import sqlite3; c=sqlite3.connect("file:/data/jobs.sqlite3?mode=ro",uri=True); print(c.execute("SELECT count(*) FROM jobs WHERE state NOT IN (''completed'',''failed'',''cancelled'')").fetchone()[0])'
  if ((Docker @('exec','ai-gateway-harness-ultra','python3','-B','-c',$sqlite)).Trim() -ne '0') { throw 'Active Ultra SQLite jobs; deployment deferred.' }
  AssertExternalIdle
}
function AssertStopped {
  foreach ($name in $containers.Values) {
    $state = (Docker @('inspect','--format','{{json .State}}',$name)) | ConvertFrom-Json -DateKind String
    if ($state.Running -or $state.Restarting -or $state.Paused -or $state.Status -ne 'exited') { throw "Runtime admission fence failed: $name is not stopped." }
  }
}
function AssertStoppedIdle {
  AssertWindow
  AssertStopped
  AssertExternalIdle
  $sqlite = 'import sqlite3; c=sqlite3.connect("file:/data/jobs.sqlite3?mode=ro",uri=True); print(c.execute("SELECT count(*) FROM jobs WHERE state NOT IN (''completed'',''failed'',''cancelled'')").fetchone()[0])'
  if ((Docker @('run','--rm','--network','none','--read-only','--cap-drop','ALL','--security-opt','no-new-privileges','--entrypoint','python3','--mount',"type=volume,src=$($expected['krea-ultra']['/data']),dst=/data,readonly",$pins.baseline_images['krea-ultra'].id,'-B','-c',$sqlite)).Trim() -ne '0') { throw 'Ultra work appeared before the admission fence; restart baseline without deploying.' }
  AssertStopped
}
function WaitHealthy {
  $end = [DateTime]::UtcNow.AddMinutes(3)
  do {
    $states = (Docker @('inspect','--format','{{if .State.Running}}{{if .State.Health}}{{.State.Health.Status}}{{else}}missing{{end}}{{else}}stopped{{end}}','ai-access-gateway','ai-gateway-harness','ai-gateway-harness-users','ai-gateway-harness-ultra')) -split "`n"
    $retentionState = (Docker @('inspect','--format','{{if .State.Running}}{{if .State.Health}}{{.State.Health.Status}}{{else}}healthy{{end}}{{else}}stopped{{end}}','ai-gateway-harness-retention')).Trim()
    if ($states.Count -eq 4 -and @($states | Where-Object { $_.Trim() -ne 'healthy' }).Count -eq 0 -and $retentionState -eq 'healthy') { return }
    Start-Sleep -Seconds 3
  } while ([DateTime]::UtcNow -lt $end)
  throw 'Candidate readiness failed; no logs or chat data were read.'
}
function CloneVolume([string]$From, [string]$To) {
  $existing = (Docker @('volume','ls','--format','{{.Name}}')) -split "`n"
  if ($To -in $existing) { throw 'Refusing to overwrite an existing backup/seed volume.' }
  $null = Docker @('volume','create','--label',"ai-gateway.backup=$release",$To)
  $null = Docker @('run','--rm','--network','none','--user','0','--entrypoint','sh','--mount',"type=volume,src=$From,dst=/source,readonly",'--mount',"type=volume,src=$To,dst=/backup",$pins.baseline_images['krea-ultra'].id,'-eu','-c','cp -a /source/. /backup/')
}
function RemapSnapshots($Config, $Snapshots) {
  foreach ($service in @('harness','harness-users','krea-ultra','harness-retention')) {
    $Config.services[$service].volumes = @($mounts[$service] | ForEach-Object {
      if ($_.Type -eq 'bind') { @{ type = 'bind'; source = 'C:/Work/ComfyUI/output'; target = $_.Destination; read_only = !$_.RW } }
      else {
        $alias = 'rollback-' + ($_.Name -replace '_','-')
        $Config.volumes[$alias] = @{ external = $true; name = $Snapshots[$_.Name] }
        @{ type = 'volume'; source = $alias; target = $_.Destination; read_only = !$_.RW }
      }
    })
  }
}

AssertIdle
AssertInventory (SourceCheck $pins.baseline_images['krea-ultra'].id 'inventory' '' | ConvertFrom-Json -AsHashtable -DateKind String) $pins.baseline_app
$plan = SourceCheck $pins.candidate_images['krea-ultra'].id 'plan' $pins.source_volume | ConvertFrom-Json -AsHashtable -DateKind String
$protected = Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-gateway-postgres')
$null = New-Item -ItemType Directory -Path $backup
Set-Acl -LiteralPath $backup -AclObject (Get-Acl -LiteralPath $root)
Copy-Item -LiteralPath $file -Destination (Join-Path $backup 'docker-compose.override.yml')
Copy-Item -LiteralPath $TestReceipt -Destination (Join-Path $backup 'test-receipt.json')
Copy-Item -LiteralPath $PinsPath -Destination (Join-Path $backup 'image-source-pins.json')
WriteJson (Join-Path $backup 'source-plan.json') $plan
$snapshots = @{}
$stopped = $false
$changed = $false
$candidateStarted = $false
$writtenComposeHash = $null
try {
  AssertIdle
  if ((Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash -ne $composeHash) { throw 'Compose changed after preflight.' }
  $stopped = $true
  $null = Docker (@('compose','--project-directory',$root,'stop','-t','60') + $services)
  AssertInputs
  AssertStoppedIdle
  foreach ($volume in @($mounts.harness + $mounts['harness-users'] + $mounts['krea-ultra'] | Select-Object -ExpandProperty Name -Unique)) {
    $snapshot = "$volume-pre-image-names-r2-$stamp"
    CloneVolume $volume $snapshot
    $snapshots[$volume] = $snapshot
    WriteJson (Join-Path $backup 'volume-snapshots.json') $snapshots
  }
  $newSource = "ai-access-gateway_harness-ultra-source-image-names-r2-$stamp"
  CloneVolume $snapshots[$pins.source_volume] $newSource
  $merge = SourceCheck $pins.candidate_images['krea-ultra'].id 'apply' $newSource | ConvertFrom-Json -AsHashtable -DateKind String
  WriteJson (Join-Path $backup 'source-merge.json') $merge
  WriteJson (Join-Path $backup 'new-source-volume.json') @{ name = $newSource; original_retained = $pins.source_volume }
  foreach ($service in $candidateServices) { $cfg.services[$service].image = $pins.candidate_images[$service].id }
  $cfg.volumes[$sourceAlias] = @{ external = $true; name = $newSource }
  $preview = Join-Path $backup 'candidate-compose.json'
  WriteJson $preview $cfg
  $null = Docker @('compose','--project-directory',$root,'-f',(Join-Path $root 'docker-compose.yml'),'-f',$preview,'config','-q')
  AssertStoppedIdle
  if ((Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash -ne $composeHash) { throw 'Compose changed during snapshots; refusing overwrite.' }
  $changed = $true
  Copy-Item -LiteralPath $preview -Destination $file -Force
  $writtenComposeHash = (Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash
  $candidateStarted = $true
  $null = Docker (@('compose','--project-directory',$root,'up','-d','--no-deps') + $services)
  WaitHealthy
  foreach ($service in @('app','harness','harness-users','krea-ultra')) {
    $wantedImage = $(if ($service -eq 'app') { $pins.baseline_images.app.id } else { $pins.candidate_images[$service].id })
    if ((Docker @('inspect','--format','{{.Image}}',$containers[$service])).Trim() -ne $wantedImage) { throw "Deployed image mismatch: $service" }
    $actualMounts = (Docker @('inspect','--format','{{json .Mounts}}',$containers[$service])) | ConvertFrom-Json -DateKind String
    if (@($actualMounts).Count -ne $expected[$service].Count) { throw "Deployed mount count mismatch: $service" }
    foreach ($mount in $actualMounts) {
      $wanted = $expected[$service][$mount.Destination]
      if ($service -eq 'harness' -and $mount.Destination -eq '/workspace/services/krea-ultra') { $wanted = $newSource }
      if ($mount.Type -ne 'volume' -or !$mount.RW -or $mount.Name -ne $wanted) { throw "Deployed storage mismatch: $service" }
    }
  }
  $retentionAfter = (Docker @('inspect','ai-gateway-harness-retention') | ConvertFrom-Json -DateKind String)[0]
  if ($retentionAfter.Image -ne $pins.candidate_images['harness-retention'].id -or !$retentionAfter.State.Running) { throw 'Retention image or running state changed unexpectedly.' }
  if ((Docker @('inspect','--format','{{.Id}} {{.Image}} {{.State.StartedAt}}','ai-gateway-postgres')) -cne $protected) { throw 'Protected Postgres service changed.' }
  # Public admission is open now; new user work is not a deployment failure.
  WaitHealthy
  WriteJson (Join-Path $backup 'deployment-result.json') @{ release = $release; deployed = $true; images = $pins.candidate_images; source_volume = $newSource }
  Write-Host "Deployed pinned Harness image-name release; app image unchanged. Backup and retained source: $backup"
} catch {
  $failure = $_
  try {
    if ($candidateStarted) {
      # Never stop unknown/busy candidates or discard work admitted after deployment.
      AssertIdle
      $null = Docker (@('compose','--project-directory',$root,'stop','-t','60') + $services)
      AssertStoppedIdle
    }
    if ($changed) {
      if (!$writtenComposeHash -or (Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash -ne $writtenComposeHash) { throw 'Compose changed or write was incomplete; manual recovery required to avoid overwriting another operator.' }
      $restore = Get-Content -Raw -LiteralPath (Join-Path $backup 'docker-compose.override.yml') | ConvertFrom-Json -AsHashtable -DateKind String
      foreach ($service in $candidateServices) { $restore.services[$service].image = $pins.baseline_images[$service].id }
      RemapSnapshots $restore $snapshots
      WriteJson $file $restore
      $null = Docker (@('compose','--project-directory',$root,'up','-d','--no-deps') + $services)
      WaitHealthy
    } elseif ($stopped) {
      $null = Docker (@('compose','--project-directory',$root,'up','-d','--no-deps') + $services)
      WaitHealthy
    }
  } catch { Write-Warning "Automatic recovery stopped safely: $($_.Exception.Message). Preserve all volumes; use backup $backup after confirming idle." }
  throw $failure
}

