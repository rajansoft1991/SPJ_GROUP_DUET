<#
  Local development PostgreSQL for SPJ GROUP ERP.

  Runs a separate PostgreSQL cluster in .dev\pgdata on port 5433, using an
  existing PostgreSQL 17 install. It never touches any other server.

  Usage:
    .\scripts\dev-db.ps1 init     # create cluster + database + backend\.env (safe to re-run)
    .\scripts\dev-db.ps1 start
    .\scripts\dev-db.ps1 stop
    .\scripts\dev-db.ps1 status
    .\scripts\dev-db.ps1 reset    # empty the spj_group_duet database (asks you to type RESET) and turn demo data off

  The database is spj_group_duet. Older copies used spj_erp, a name another project on the
  same machine also points at. reset deletes spj_erp, and init and reset move backend\.env
  over to spj_group_duet.
#>
param(
  [Parameter(Position = 0)][ValidateSet('init', 'start', 'stop', 'status', 'reset')][string]$Command = 'status',
  [string]$PgBin = $(if ($env:PG_BIN) { $env:PG_BIN } else { 'D:\PostgreSQL-17\pgsql\bin' }),
  [int]$Port = 5433
)

$ErrorActionPreference = 'Stop'
$root      = Split-Path -Parent $PSScriptRoot
$devDir    = Join-Path $root '.dev'
$dataDir   = Join-Path $devDir 'pgdata'
$logFile   = Join-Path $devDir 'postgres.log'
$pwFile    = Join-Path $devDir 'pg-password.txt'
$envFile   = Join-Path $root 'backend\.env'
$DbName    = 'spj_group_duet'
$OldDbName = 'spj_erp'

function Invoke-Pg([string]$exe, [string[]]$pgArgs) {
  & (Join-Path $PgBin $exe) @pgArgs
  if ($LASTEXITCODE -ne 0) { throw "$exe failed with exit code $LASTEXITCODE" }
}

function New-Secret([int]$bytes = 24) {
  $b = New-Object byte[] $bytes
  [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b)
  return ([Convert]::ToBase64String($b) -replace '[+/=]', '')
}

# Points backend\.env at $DbName when it still names the old database. Never prints the URL,
# because it holds the password.
function Update-EnvDatabase {
  if (-not (Test-Path $envFile)) { return }
  $envText = Get-Content $envFile -Raw
  $newText = $envText -replace "(?m)^(DATABASE_URL=.*/)$OldDbName(\?|\s*$)", "`${1}$DbName`${2}"
  if ($newText -cne $envText) {
    Set-Content -Path $envFile -Value $newText -NoNewline -Encoding utf8
    Write-Host "backend\.env now uses the $DbName database."
  }
}

# Tells the API where pg_dump, pg_restore and psql are, for the Database Backup screen.
# Leaves a PG_BIN that already has a value alone.
function Update-EnvPgBin {
  if (-not (Test-Path $envFile)) { return }
  $envText = Get-Content $envFile -Raw
  if ($envText -match '(?m)^PG_BIN=\S') { return }
  if ($envText -match '(?m)^PG_BIN=') { $envText = $envText -replace '(?m)^PG_BIN=.*$', "PG_BIN=$PgBin" }
  else { $envText = $envText.TrimEnd() + "`r`nPG_BIN=$PgBin`r`n" }
  Set-Content -Path $envFile -Value $envText -NoNewline -Encoding utf8
  Write-Host "backend\.env now has PG_BIN=$PgBin (used by Database Backup)."
}

function Test-Running {
  & (Join-Path $PgBin 'pg_ctl.exe') -D $dataDir status *> $null
  return ($LASTEXITCODE -eq 0)
}

# pg_ctl's server process inherits console handles, which keeps a calling
# shell waiting forever. Start it hidden and detached, and wait for pg_ctl only.
function Start-Cluster {
  if (Test-Running) { Write-Host "Already running on port $Port"; return }
  $p = Start-Process -FilePath (Join-Path $PgBin 'pg_ctl.exe') `
        -ArgumentList @('-D', "`"$dataDir`"", '-l', "`"$logFile`"", '-w', 'start') `
        -WindowStyle Hidden -PassThru
  $p.WaitForExit()
  if (-not (Test-Running)) { throw "PostgreSQL did not start; see $logFile" }
  Write-Host "Dev database running on localhost:$Port"
}

switch ($Command) {
  'init' {
    New-Item -ItemType Directory -Force $devDir | Out-Null
    if (-not (Test-Path (Join-Path $dataDir 'PG_VERSION'))) {
      Set-Content -Path $pwFile -Value (New-Secret) -NoNewline -Encoding ascii
      Invoke-Pg 'initdb.exe' @('-D', $dataDir, '-U', 'postgres', '--auth=scram-sha-256', "--pwfile=$pwFile", '-E', 'UTF8', '--locale=C')
      Add-Content -Path (Join-Path $dataDir 'postgresql.conf') -Value "`nport = $Port`nlisten_addresses = 'localhost'`n"
    }
    $pw = (Get-Content $pwFile -Raw).Trim()
    Start-Cluster

    $env:PGPASSWORD = $pw
    $exists = & (Join-Path $PgBin 'psql.exe') -h localhost -p $Port -U postgres -tAc "SELECT 1 FROM pg_database WHERE datname = '$DbName'"
    if ($exists -ne '1') { Invoke-Pg 'psql.exe' @('-h', 'localhost', '-p', "$Port", '-U', 'postgres', '-c', "CREATE DATABASE $DbName;") }
    Remove-Item Env:\PGPASSWORD

    if (-not (Test-Path $envFile)) {
      $example = Get-Content (Join-Path $root 'backend\.env.example') -Raw
      $example = $example -replace 'DATABASE_URL=.*', "DATABASE_URL=postgres://postgres:$pw@localhost:$Port/${DbName}?sslmode=disable"
      $example = $example -replace 'JWT_SECRET=.*', "JWT_SECRET=$(New-Secret 48)"
      $mfa = New-Object byte[] 32
      [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($mfa)
      $example = $example -replace 'MFA_ENCRYPTION_KEY=.*', "MFA_ENCRYPTION_KEY=$(($mfa | ForEach-Object { $_.ToString('x2') }) -join '')"
      Set-Content -Path $envFile -Value $example -Encoding utf8
      Write-Host "Wrote backend\.env"
    }
    Update-EnvDatabase
    Update-EnvPgBin
    Write-Host "Dev database ready: localhost:$Port, database $DbName."
  }
  'reset' {
    # Removes every company, branch, user and document in the local database, so the first company
    # can be made again from scratch. Also deletes the old spj_erp database. Stop the API first.
    $answer = Read-Host "This deletes ALL data in the local $DbName database and the old $OldDbName database. Type RESET to continue"
    if ($answer -cne 'RESET') { Write-Host 'Nothing changed.'; return }
    Start-Cluster
    $env:PGPASSWORD = (Get-Content $pwFile -Raw).Trim()
    Invoke-Pg 'psql.exe' @('-h', 'localhost', '-p', "$Port", '-U', 'postgres', '-c', "DROP DATABASE IF EXISTS $OldDbName WITH (FORCE);")
    Invoke-Pg 'psql.exe' @('-h', 'localhost', '-p', "$Port", '-U', 'postgres', '-c', "DROP DATABASE IF EXISTS $DbName WITH (FORCE);")
    Invoke-Pg 'psql.exe' @('-h', 'localhost', '-p', "$Port", '-U', 'postgres', '-c', "CREATE DATABASE $DbName;")
    Remove-Item Env:\PGPASSWORD
    if (Test-Path $envFile) {
      $envText = Get-Content $envFile -Raw
      if ($envText -match '(?m)^SEED_DEMO=') { $envText = $envText -replace '(?m)^SEED_DEMO=.*$', 'SEED_DEMO=false' }
      else { $envText = $envText.TrimEnd() + "`r`nSEED_DEMO=false`r`n" }
      Set-Content -Path $envFile -Value $envText -NoNewline -Encoding utf8
    }
    Update-EnvDatabase
    Write-Host "The $DbName database is empty, the old $OldDbName database is deleted, and demo data is off (SEED_DEMO=false)."
    Write-Host 'Next: cd backend, go build -o bin\api.exe .\cmd\api, then .\bin\api.exe -setup to create your company (it prepares the database too).'
  }
  'start'  { Start-Cluster }
  'stop'   { Invoke-Pg 'pg_ctl.exe' @('-D', $dataDir, '-m', 'fast', 'stop') }
  'status' { & (Join-Path $PgBin 'pg_ctl.exe') -D $dataDir status }
}
