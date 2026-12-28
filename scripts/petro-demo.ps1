<#
  Petroleum (Fuel station) client walkthrough on an isolated, synthetic demo database (Duet D3,
  demo branch). It uses its own database (spj_petro_demo) on the dev cluster from dev-db.ps1, its
  own settings file (backend\.env.petrodemo) and its own ports, on this computer only (API
  127.0.0.1:8091, web 127.0.0.1:3091), so the normal spj_group_duet database, backend\.env and
  ports 8080/3000 are never touched. Before reset, release, api and web it checks the effective
  settings (petrodemo preflight) and stops without writing if anything points elsewhere: another
  host, another database, or an environment variable that would override the file.
  Handoff with every step and expected result: docs\handoffs\PETROLEUM-DEMO.md

  Usage (from the repository folder; run the API and the web in their own windows):
    .\scripts\petro-demo.ps1 init      # write backend\.env.petrodemo from the dev cluster's own password file (keeps an existing one)
    .\scripts\petro-demo.ps1 reset     # empty spj_petro_demo (type RESET), Common schema + demo seed, fuel company staged
    .\scripts\petro-demo.ps1 api       # start the demo API on http://localhost:8091 (Ctrl+C stops it)
    .\scripts\petro-demo.ps1 web       # start the demo web on http://localhost:3091
    .\scripts\petro-demo.ps1 release   # with the API stopped: apply an install asked for on the Business modules screen
    .\scripts\petro-demo.ps1 masters   # after flow 1: products, opening stock, tanks, nozzles, rates, parties, accounts
    .\scripts\petro-demo.ps1 play      # optional: plays flows 2 and 3 through the API and checks every expected result
    .\scripts\petro-demo.ps1 check     # where the walkthrough stands
#>
param(
  [Parameter(Position = 0)][ValidateSet('init', 'reset', 'api', 'web', 'release', 'masters', 'play', 'check')][string]$Command = 'check',
  # The dev cluster made by dev-db.ps1: its folder (with pg-password.txt) and port. By default the
  # .dev folder of the main checkout, also when this script runs from a git worktree.
  [string]$DevDir = '',
  [int]$Port = 5433,
  # pg_dump and pg_restore for the Database Backup screen, as dev-db.ps1 finds them.
  [string]$PgBin = $(if ($env:PG_BIN) { $env:PG_BIN } else { 'D:\PostgreSQL-17\pgsql\bin' })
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

function Find-DevDir {
  if ($DevDir) { return $DevDir }
  Push-Location $root
  try { $common = (& git rev-parse --path-format=absolute --git-common-dir).Trim() } finally { Pop-Location }
  return Join-Path (Split-Path -Parent $common) '.dev'
}

function Write-DemoEnv {
  if (Test-Path $demoEnv) { Write-Host "backend\.env.petrodemo already exists; kept."; return }
  $pwFile = Join-Path (Find-DevDir) 'pg-password.txt'
  if (-not (Test-Path $pwFile)) { throw "The dev cluster's password file is not at $pwFile. Run .\scripts\dev-db.ps1 init in the main checkout first, or pass -DevDir." }
  $pw = [uri]::EscapeDataString((Get-Content $pwFile -Raw).Trim())
  $lines = @(
    '# Petroleum demo instance (synthetic data only), on this computer only. Made by scripts\petro-demo.ps1 init; never commit it.',
    'APP_ENV=development',
    'HTTP_ADDR=127.0.0.1:8091',
    "DATABASE_URL=postgres://postgres:$pw@localhost:$Port/${DemoDb}?sslmode=disable",
    "PG_BIN=$PgBin",
    'BACKUP_DIR=backups-petrodemo',
    "JWT_SECRET=$(New-Secret)",
    '# Demo only: the super admin signs in without two-step sign-in.',
    'MFA_FOR_ADMINS=false',
    'APP_BASE_URL=http://127.0.0.1:3091',
    'COOKIE_SECURE=false',
    'SEED_DEMO=true'
  )
  Set-Content -Path $demoEnv -Value ($lines -join "`n") -Encoding utf8
  Write-Host "backend\.env.petrodemo written: database $DemoDb on localhost:$Port, API 127.0.0.1:8091, web 127.0.0.1:3091."
}

function Test-DemoSettings {
  if (-not (Test-Path $demoEnv)) { throw "backend\.env.petrodemo is missing: run .\scripts\petro-demo.ps1 init first." }
  Invoke-Go @('run', './cmd/petrodemo', '-env', '.env.petrodemo', 'preflight')
}

switch ($Command) {
  'init' { Write-DemoEnv }
  'reset' {
    Write-DemoEnv
    Test-DemoSettings
    Invoke-Go @('run', './cmd/petrodemo', '-env', '.env.petrodemo', 'reset')
    Invoke-Go @('run', './cmd/api', '-env', '.env.petrodemo', '-release')
    Invoke-Go @('run', './cmd/petrodemo', '-env', '.env.petrodemo', 'stage')
    Write-Host "Ready for flow 1. Start the API (.\scripts\petro-demo.ps1 api) and the web (.\scripts\petro-demo.ps1 web) in two windows."
  }
  'api'     { Test-DemoSettings; Invoke-Go @('run', './cmd/api', '-env', '.env.petrodemo') }
  'release' { Test-DemoSettings; Invoke-Go @('run', './cmd/api', '-env', '.env.petrodemo', '-release') }
  'masters' { Invoke-Go @('run', './cmd/petrodemo', '-env', '.env.petrodemo', 'masters') }
  'play'    { Invoke-Go @('run', './cmd/petrodemo', '-env', '.env.petrodemo', 'play') }
  'check'   { Invoke-Go @('run', './cmd/petrodemo', '-env', '.env.petrodemo', 'check') }
  'web' {
    Test-DemoSettings
    Push-Location $frontend
    try {
      $env:API_URL = 'http://127.0.0.1:8091'
      & npx next dev -H 127.0.0.1 -p 3091
    } finally { Pop-Location }
  }
}
