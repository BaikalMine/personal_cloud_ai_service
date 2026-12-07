$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$base = Join-Path $repo 'artifacts/candidate-20261118-quick-relay-only/source'
$release = Join-Path $repo 'artifacts/candidate-20261119-realix-design'
$candidate = Join-Path $release 'source'
if (!(Test-Path -LiteralPath "$base/go.mod") -or (Test-Path -LiteralPath $candidate)) {
    throw 'Expected the installed source baseline and a fresh candidate directory.'
}
New-Item -Path $release -ItemType Directory -Force | Out-Null
Copy-Item -LiteralPath $base -Destination $candidate -Recurse
$files = @(
    'internal/gateway/generation.go', 'internal/gateway/generation_models.go',
    'internal/gateway/generation_companion.go', 'internal/gateway/workflows.go',
    'internal/gateway/workflow_krea_realix.go', 'internal/gateway/workflow_krea_realix_test.go',
    'internal/gateway/workflow_manifest.go', 'internal/gateway/workflow_manifest_test.go',
    'internal/gateway/testdata/object_info/krea2-realix.json',
    'internal/gateway/prompt_assistant.go', 'internal/promptassistant/guidance.go',
    'internal/gateway/static/generate.js', 'internal/gateway/static/generation-assistant.js',
    'internal/gateway/static/generation-studio.js', 'internal/gateway/static/studio.css',
    'internal/gateway/templates/_generation_options.html', 'internal/gateway/templates/_generation_sections.html',
    'internal/gateway/templates/generate.html',
    'internal/gateway/admin_resources.go', 'internal/gateway/admin_resources_test.go',
    'internal/gateway/admin_operations_api.go', 'internal/gateway/admin_gpu_owner.go',
    'internal/gateway/admin_gpu_owner_test.go', 'internal/store/admin_gpu_owner.go',
    'internal/store/admin_gpu_owner_test.go', 'internal/domain/gpu_executor_permit.go', 'internal/gateway/host_windows_resources.go',
    'internal/gateway/host_windows_resources_test.go', 'internal/gateway/host_wsl_memory.go',
    'internal/gateway/host_wsl_memory_test.go', 'internal/gateway/system_monitoring.go',
    'internal/mining/client.go', 'internal/mining/system_resources.go',
    'cmd/system-monitor/main_windows.go', 'internal/miningagent/system_resources_windows.go',
    'internal/miningagent/system_resource_parse_windows.go', 'internal/miningagent/system_resources_windows_test.go',
    'internal/gateway/static/admin-resources.css', 'internal/gateway/static/admin-resources.js',
    'internal/gateway/static/operations.js', 'internal/gateway/static/app.js',
    'internal/gateway/templates/admin_dashboard.html', 'internal/gateway/templates/admin_mining.html',
    'internal/gateway/templates/_admin_host_details.html',
    'internal/gateway/static/account-pages.css', 'internal/gateway/static/admin-content.css',
    'internal/gateway/static/admin-metrics.css', 'internal/gateway/static/admin-security.css',
    'internal/gateway/static/admin-ultra.css', 'internal/gateway/static/gallery.css',
    'internal/gateway/static/lora-library.css', 'internal/gateway/static/lora-training-workspace.css',
    'internal/gateway/static/model-library.css', 'internal/gateway/static/shell.css',
    'internal/gateway/static/style.css', 'internal/gateway/static/task-filters.css',
    'internal/gateway/templates/admin_job_trace.html', 'internal/gateway/templates/admin_media_viewer.html',
    'internal/gateway/templates/admin_suggestions.html', 'internal/gateway/templates/admin_ultra.html',
    'internal/gateway/templates/app.html', 'internal/gateway/templates/lora_library.html',
    'internal/gateway/templates/recovery_page.html', 'internal/gateway/templates/tasks.html',
    'internal/gateway/templates/_layout.html', 'internal/gateway/templates/_shell.html'
)
foreach ($file in $files) {
    Copy-Item -LiteralPath (Join-Path $repo $file) -Destination (Join-Path $candidate $file)
}
Write-Output "Staged $($files.Count) files on the immutable production source baseline."
