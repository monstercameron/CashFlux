# CashFlux development entry point.
#
# Use full-page live reload: a hot WASM swap starts a second Go runtime without
# stopping the first, leaving both CashFlux autosave loops writing the same data.

$ErrorActionPreference = "Stop"
$projectRoot = Split-Path -Parent $PSScriptRoot
$binDir = Join-Path $projectRoot "web\bin"
New-Item -ItemType Directory -Force -Path $binDir | Out-Null

Set-Location -LiteralPath $projectRoot
& (Join-Path $projectRoot ".tools\gwc.exe") dev `
    -app ".\cmd\cashflux-web\main.go" `
    -root ".\web" `
    -html ".\web\index.html" `
    -wasm "web\bin\main.wasm" `
    -hot=false
