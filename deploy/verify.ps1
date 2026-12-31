# SubKite  Copyright (C) 2026  zhenmakes
# Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
# LicenseRef-PerryLink-AGPLNC-1.0).
# See LICENSE and NOTICE for the full terms.  No license is granted to
# Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

# Run in a child pwsh process. The test service never uses the demonstration DB.
[CmdletBinding()]
param([switch] $SQLite)
$ErrorActionPreference='Stop'
Push-Location (Split-Path -Parent $PSScriptRoot)
$server=$null
$testDir=$null
$varsToRestore=@{}
foreach ($name in @('DB_DRIVER','DB_NAME','DB_USER','DB_HOST','APP_URL','APP_PORT','WEB_URL','WEB_PORT','ADMIN_URL','ADMIN_PORT','SUBKITE_ADMIN_ADDR','SUBKITE_TEST_ADMIN_URL','SQLITE_PATH','APP_SECRET','SETUP_TOKEN','SUBKITE_LOCAL_PROXY','SUBKITE_MODE','SUBKITE_DB_DRIVER','SUBKITE_TEST_DATABASE_URL','SUBKITE_DATABASE_URL','SUBKITE_ADMIN_EMAIL','SUBKITE_ADMIN_PASSWORD',
    'SUBKITE_TEST_ADMIN_EMAIL','SUBKITE_TEST_ADMIN_PASSWORD','SUBKITE_PAYMENT_KEY','SUBKITE_TEST_URL','SUBKITE_ADDR','SUBKITE_PUBLIC_URL','SUBKITE_XUI_TEST_PANEL_ID','SUBKITE_XUI_DELIVERY_PANEL_ID','SUBKITE_DEMO_OFFLINE')) {
    $varsToRestore[$name]=[Environment]::GetEnvironmentVariable($name,'Process')
}
try {
    if (Get-NetTCPConnection -LocalPort 18090,18093,18192,18193 -State Listen -ErrorAction SilentlyContinue) {
        throw 'A test port (18090, 18093, 18192 or 18193) is already in use.'
    }
    # An empty process variable would override a value supplied by .env.
    foreach ($name in $varsToRestore.Keys) { Remove-Item -LiteralPath "Env:$name" -ErrorAction SilentlyContinue }
    if ($SQLite) {
        $testDir = [IO.Directory]::CreateTempSubdirectory('subkite-test-')
        $env:SUBKITE_DB_DRIVER='sqlite'
        $env:SUBKITE_DATABASE_URL=Join-Path $testDir.FullName 'subkite_test.db'
        # This variable is for PostgreSQL-only test suites.
        $env:SUBKITE_TEST_DATABASE_URL=$null
    } else {
        # Only the loopback port of the bundled postgres service is eligible.
        $cfg = docker compose --profile postgres config --format json | ConvertFrom-Json
        if ($LASTEXITCODE -ne 0) {throw 'Compose configuration failed'}
        $pg = $cfg.services.postgres.environment
        if (!$pg.POSTGRES_PASSWORD -or $pg.POSTGRES_DB -eq 'subkite_test') {
            throw 'Use a dedicated development database and a separate subkite_test database.'
        }
        $mapping = docker compose --profile postgres port postgres 5432
        if ($LASTEXITCODE -ne 0 -or $mapping -notmatch '^127[.]0[.]0[.]1:([0-9]+)$') {
            throw 'Start the local bundled PostgreSQL service first'
        }
        $pgPort = $Matches[1]
        $exists=docker compose --profile postgres exec -T postgres psql -U $pg.POSTGRES_USER -d $pg.POSTGRES_DB -Atc "SELECT 1 FROM pg_database WHERE datname='subkite_test'"
        if ($LASTEXITCODE -ne 0) {throw 'Could not verify test database'}
        if ($exists -ne '1') {
            docker compose --profile postgres exec -T postgres createdb -U $pg.POSTGRES_USER subkite_test
            if ($LASTEXITCODE -ne 0) {throw 'Failed to initialize test database'}
        }
        $env:SUBKITE_DB_DRIVER='postgres'
        $user = [Uri]::EscapeDataString($pg.POSTGRES_USER)
        $password = [Uri]::EscapeDataString($pg.POSTGRES_PASSWORD)
        $env:SUBKITE_DATABASE_URL="postgres://${user}:$password@127.0.0.1:${pgPort}/subkite_test?sslmode=disable"
        $env:SUBKITE_TEST_DATABASE_URL=$env:SUBKITE_DATABASE_URL
    }
    $env:SUBKITE_MODE='demo'
    $env:SUBKITE_XUI_TEST_PANEL_ID=''
    $env:SUBKITE_XUI_DELIVERY_PANEL_ID=''
    $env:SUBKITE_DEMO_OFFLINE=''
    $env:SUBKITE_ADMIN_EMAIL="admin-$([guid]::NewGuid().ToString('N'))@example.test"
    $env:SUBKITE_ADMIN_PASSWORD=[Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(20))
    $env:SUBKITE_TEST_ADMIN_EMAIL=$env:SUBKITE_ADMIN_EMAIL
    $env:SUBKITE_TEST_ADMIN_PASSWORD=$env:SUBKITE_ADMIN_PASSWORD
    $env:APP_SECRET=[Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
    $env:SUBKITE_ADDR='127.0.0.1:18090'
    $env:SUBKITE_PUBLIC_URL='http://127.0.0.1:18090'
    $env:SUBKITE_TEST_URL=$env:SUBKITE_PUBLIC_URL
    $env:SUBKITE_ADMIN_ADDR='127.0.0.1:18093'
    $env:ADMIN_URL='http://127.0.0.1:18093'
    $env:SUBKITE_TEST_ADMIN_URL=$env:ADMIN_URL
    New-Item -ItemType Directory -Force .local | Out-Null
    $exe=Join-Path (Get-Location).Path '.local\subkite-verify.exe'
    go build -buildvcs=false -mod=readonly -o $exe ./cmd/subkite
    if ($LASTEXITCODE -ne 0) {throw 'Build failed'}
    $server=Start-Process -FilePath $exe -ArgumentList 'all' -PassThru -WindowStyle Hidden -RedirectStandardError .local/verify.log
    $ready=$false
    for ($i=0; $i -lt 20; $i++){
        Start-Sleep -Milliseconds 400
        if ($server.HasExited) {throw 'Test server exited. See .local/verify.log.'}
        try {
            $r=Invoke-WebRequest -NoProxy -TimeoutSec 2 -Uri "$env:SUBKITE_TEST_URL/healthz"
            $admin=Invoke-WebRequest -NoProxy -TimeoutSec 2 -Uri "$env:SUBKITE_TEST_ADMIN_URL/healthz"
            if($r.StatusCode -eq 200 -and $admin.StatusCode -eq 200){$ready=$true;break}
        } catch {continue}
    }
    if (!$ready) {throw 'Test server unavailable'}
    # The app must initialize both schemas before it reports healthy.
    & $exe admin
    if ($LASTEXITCODE -ne 0) {throw 'Test admin initialization failed'}
    go vet -buildvcs=false ./...
    if ($LASTEXITCODE -ne 0) {throw 'go vet failed'}
    go test -buildvcs=false -count=1 ./...
    if ($LASTEXITCODE -ne 0) {throw 'Go tests failed'}
    foreach ($action in 'lint','test','build','e2e') {
        pnpm.cmd --dir web run $action
        if ($LASTEXITCODE -ne 0) {throw "Frontend step failed: $action"}
    }
} finally {
    if ($server -and !$server.HasExited -and $server.Path -eq $exe) {
        Stop-Process -InputObject $server
        $server.WaitForExit()
    }
    foreach ($key in $varsToRestore.Keys) {
        if ($null -eq $varsToRestore[$key]) { Remove-Item -LiteralPath "Env:$key" -ErrorAction SilentlyContinue }
        else { [Environment]::SetEnvironmentVariable($key,$varsToRestore[$key],'Process') }
    }
    Pop-Location
    if ($testDir) {
        foreach ($suffix in '', '-shm', '-wal', '-journal', '-migrate.lock') {
            $path = Join-Path $testDir.FullName "subkite_test.db$suffix"
            if (Test-Path -LiteralPath $path -PathType Leaf) { Remove-Item -LiteralPath $path }
        }
        $testDir.Delete()
    }
}
