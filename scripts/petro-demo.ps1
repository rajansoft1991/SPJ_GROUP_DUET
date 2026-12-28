<#
  Petroleum (Fuel station) client walkthrough on an isolated, synthetic demo database (Duet D3,
  demo branch). It uses its own database (spj_petro_demo) on the dev cluster from dev-db.ps1, its
  own settings file (backend\.env.petrodemo) and its own ports (API 8091, web 3091), so the normal
  spj_group_duet database, backend\.env and ports 8080/3000 are never touched.
  Handoff with every step and expected result: docs\handoffs\PETROLEUM-DEMO.md

  Usage (from the repository folder; run the API and the web in their own windows):
    .\scripts\petro-demo.ps1 init      # write backend\.env.petrodemo (safe to re-run; keeps an existing one)
    .\scripts\petro-demo.ps1 reset     # empty spj_petro_demo (type RESET), Common schema + demo seed, fuel company staged
    .\scripts\petro-demo.ps1 api       # start the demo API on http://localhost:8091 (Ctrl+C stops it)
    .\scripts\petro-demo.ps1 web       # start the demo web on http://localhost:3091
    .\scripts\petro-demo.ps1 release   # with the API stopped: apply an install asked for on the Business modules screen
    .\scripts\petro-demo.ps1 masters   # after flow 1: products, opening stock, tanks, nozzles, rates, parties, accounts
    .\scripts\petro-demo.ps1 play      # optional: plays flows 2 and 3 through the API and checks every expected result
    .\scripts\petro-demo.ps1 check     # where the walkthrough stands
#>
param(
  [Parameter(Position = 0)][ValidateSet('init', 'reset', 'api', 'web', 'release', 'masters', 'play', 'check')][string]$Command = 'check'
)

$ErrorActionPreference = 'Stop'
$root     = Split-Path -Parent $PSScriptRoot
$backend  = Join-Path $root 'backend'
$frontend = Join-Path $root 'frontend'
$demoEnv  = Join-Path $backend '.env.petrodemo'
$mainEnv  = Join-Path $backend '.env'
$DemoDb   = 'spj_petro_demo'

function Invoke-Go([string[]]$goArgs) {
  Push-Location $backend
  try {
    & go @goArgs
    if ($LASTEXITCODE -ne 0) { throw "go $($goArgs -join ' ') failed with exit code $LASTEXITCODE" }
  } finally { Pop-Location }
}

function New-Secret([int]$bytes = 32) {
  $b = New-Object byte[] $bytes
  [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b)
  return ([Convert]::ToBase64String($b) -replace '[+/=]', '')
}

function Write-DemoEnv {
  if (Test-Path $demoEnv) { Write-Host "backend\.env.petrodemo already exists; kept."; return }
  if (-not (Test-Path $mainEnv)) { throw "backend\.env is missing: run .\scripts\dev-db.ps1 init first (it makes the dev cluster on port 5433)." }
  $main = Get-Content $mainEnv -Raw
  $m = [regex]::Match($main, '(?m)^DATABASE_URL=(.*/)[^/?\s]+(\?[^\s]*)?\s*$')
  if (-not $m.Success) { throw "DATABASE_URL in backend\.env is not in the expected form." }
  $url = $m.Groups[1].Value + $DemoDb + $m.Groups[2].Value
  $pg = [regex]::Match($main, '(?m)^PG_BIN=(.*)$').Groups[1].Value.Trim()
  $lines = @(
    '# Petroleum demo instance (synthetic data only). Made by scripts\petro-demo.ps1 init; never commit it.',
    'APP_ENV=development',
    'HTTP_ADDR=:8091',
    "DATABASE_URL=$url",
    "PG_BIN=$pg",
    'BACKUP_DIR=backups-petrodemo',
    "JWT_SECRET=$(New-Secret)",
    '# Demo only: the super admin signs in without two-step sign-in.',
    'MFA_FOR_ADMINS=false',
    'APP_BASE_URL=http://localhost:3091',
    'COOKIE_SECURE=false',
    'SEED_DEMO=true'
  )
  Set-Content -Path $demoEnv -Value ($lines -join "`n") -Encoding utf8
  Write-Host "backend\.env.petrodemo written: database $DemoDb, API port 8091, web port 3091."
}

switch ($Command) {
  'init' { Write-DemoEnv }
  'reset' {
    Write-DemoEnv
    Invoke-Go @('run', './cmd/petrodemo', '-env', '.env.petrodemo', 'reset')
    Invoke-Go @('run', './cmd/api', '-env', '.env.petrodemo', '-release')
    Invoke-Go @('run', './cmd/petrodemo', '-env', '.env.petrodemo', 'stage')
    Write-Host "Ready for flow 1. Start the API (.\scripts\petro-demo.ps1 api) and the web (.\scripts\petro-demo.ps1 web) in two windows."
  }
  'api'     { Invoke-Go @('run', './cmd/api', '-env', '.env.petrodemo') }
  'release' { Invoke-Go @('run', './cmd/api', '-env', '.env.petrodemo', '-release') }
  'masters' { Invoke-Go @('run', './cmd/petrodemo', '-env', '.env.petrodemo', 'masters') }
  'play'    { Invoke-Go @('run', './cmd/petrodemo', '-env', '.env.petrodemo', 'play') }
  'check'   { Invoke-Go @('run', './cmd/petrodemo', '-env', '.env.petrodemo', 'check') }
  'web' {
    Push-Location $frontend
    try {
      $env:API_URL = 'http://localhost:8091'
      & npx next dev -p 3091
    } finally { Pop-Location }
  }
}
