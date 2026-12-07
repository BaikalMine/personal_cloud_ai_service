param([string]$Container = 'harness-diff-ui-fixture', [int]$Width = 1440)
$ErrorActionPreference = 'Stop'
$env:HARNESS_CONTAINER = $Container
$env:PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH = 'C:\Program Files\Google\Chrome\Application\chrome.exe'
$env:TEST_VIEWPORT_WIDTH = "$Width"
$env:DIFF_SCREENSHOT_PATH = Join-Path $PWD "artifacts/diff-preview-$Width.png"
& node --test integrations/harness/write-diff-ui.test.cjs
if ($LASTEXITCODE -ne 0) { throw 'Harness diff UI tests failed.' }
