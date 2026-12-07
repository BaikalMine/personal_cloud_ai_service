$ErrorActionPreference = 'Stop'
$docker = 'C:/Program Files/Docker/Docker/resources/bin/docker.exe'
$logPath = 'C:/ProgramData/AI-Update-Agent/docker-autostart.log'
$context = 'desktop-linux'

function Write-StartupLog([string]$message) {
  Add-Content -LiteralPath $logPath -Encoding UTF8 -Value ('{0:u} {1}' -f [DateTime]::UtcNow, $message)
}

if (!(Test-Path -LiteralPath $docker -PathType Leaf)) { throw 'Docker Desktop CLI is missing.' }
Write-StartupLog 'Waiting for Docker Desktop.'
$ready = $false
$deadline = [DateTimeOffset]::UtcNow.AddMinutes(5)
do {
  & $docker --context $context info --format '{{.ServerVersion}}' *> $null
  if ($LASTEXITCODE -eq 0) { $ready = $true; break }
  Start-Sleep -Seconds 5
} while ([DateTimeOffset]::UtcNow -lt $deadline)
if (!$ready) {
  Write-StartupLog 'Docker Desktop did not become ready within five minutes.'
  throw 'Docker Desktop did not become ready.'
}

$projects = @(
  @{ directory = 'C:/ai-access-gateway'; name = 'Gateway'; requireOverride = $true;
     services = @('postgres','content-moderator','harness-egress','harness','harness-users','harness-retention','krea-ultra','app') },
  @{ directory = 'C:/comfyui-proxy'; name = 'ComfyUI proxy'; requireOverride = $false; services = @('nginx') }
)

foreach ($project in $projects) {
  $directory = $project.directory
  $services = $project.services
  if (!(Test-Path -LiteralPath (Join-Path $directory 'docker-compose.yml') -PathType Leaf) -or
      $project.requireOverride -and !(Test-Path -LiteralPath (Join-Path $directory 'docker-compose.override.yml') -PathType Leaf)) {
    throw "The installed Compose configuration for $($project.name) is incomplete."
  }
  Write-StartupLog "Starting existing $($project.name) containers."
  # Do not recreate or pull services, and leave retired or test containers stopped.
  & $docker --context $context compose --project-directory $directory start --wait --wait-timeout 150 @services
  if ($LASTEXITCODE -ne 0) {
    Write-StartupLog "$($project.name) did not confirm readiness."
    throw "Compose startup failed for $($project.name)."
  }
}

Write-StartupLog 'Production Docker Compose stacks are ready.'
