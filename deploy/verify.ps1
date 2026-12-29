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
foreach ($name in @('SUBKITE_MODE','SUBKITE_DB_DRIVER','SUBKITE_TEST_DATABASE_URL','SUBKITE_DATABASE_URL','SUBKITE_ADMIN_EMAIL','SUBKITE_ADMIN_PASSWORD',
    'SUBKITE_TEST_ADMIN_EMAIL','SUBKITE_TEST_ADMIN_PASSWORD','SUBKITE_PAYMENT_KEY','SUBKITE_TEST_URL','SUBKITE_ADDR','SUBKITE_PUBLIC_URL','SUBKITE_DEMO_OFFLINE')) {
    $varsToRestore[$name]=[Environment]::GetEnvironmentVariable($name,'Process')
}
try {
    if (Get-NetTCPConnection -LocalPort 18090 -State Listen -ErrorAction SilentlyContinue) {
        throw 'Port 18090 is already in use. Stop the development API before running this test.'
    }
    if ($SQLite) {
        $testDir = [IO.Directory]::CreateTempSubdirectory('subkite-test-')
        $env:SUBKITE_DB_DRIVER='sqlite'
        $env:SUBKITE_DATABASE_URL=Join-Path $testDir.FullName 'subkite_test.db'
        # This variable is for PostgreSQL-only test suites.
        $env:SUBKITE_TEST_DATABASE_URL=$null
    } else {
        $password = (Get-Content -LiteralPath .env | Where-Object {$_ -match '^SUBKITE_DB_PASSWORD=[A-Fa-f0-9]+$'}) -replace '^SUBKITE_DB_PASSWORD=',''
        if (!$password) {throw 'Expected a local .env with a generated database password'}
        $exists=docker compose exec -T postgres psql -U subkite -d subkite_dev -Atc "SELECT 1 FROM pg_database WHERE datname='subkite_test'"
        if ($LASTEXITCODE -ne 0) {throw 'Start the local Compose database first'}
        if ($exists -ne '1') {
            docker compose exec -T postgres createdb -U subkite subkite_test
            if ($LASTEXITCODE -ne 0) {throw 'Failed to initialize test database'}
        }
        $env:SUBKITE_DB_DRIVER='postgres'
        $env:SUBKITE_DATABASE_URL="postgres://subkite:$password@127.0.0.1:15438/subkite_test?sslmode=disable"
        $env:SUBKITE_TEST_DATABASE_URL=$env:SUBKITE_DATABASE_URL
    }
    $env:SUBKITE_MODE='demo'
    $env:SUBKITE_DEMO_OFFLINE=''
    $env:SUBKITE_ADMIN_EMAIL="admin-$([guid]::NewGuid().ToString('N'))@example.test"
    $env:SUBKITE_ADMIN_PASSWORD=[Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(20))
    $env:SUBKITE_TEST_ADMIN_EMAIL=$env:SUBKITE_ADMIN_EMAIL
    $env:SUBKITE_TEST_ADMIN_PASSWORD=$env:SUBKITE_ADMIN_PASSWORD
    $env:SUBKITE_PAYMENT_KEY=[Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
    $env:SUBKITE_ADDR='127.0.0.1:18090'
    $env:SUBKITE_PUBLIC_URL='http://127.0.0.1:18090'
    $env:SUBKITE_TEST_URL=$env:SUBKITE_PUBLIC_URL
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
            if($r.StatusCode -eq 200){$ready=$true;break}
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
    foreach ($key in $varsToRestore.Keys) {[Environment]::SetEnvironmentVariable($key, $varsToRestore[$key], 'Process')}
    Pop-Location
    if ($testDir) {
        foreach ($suffix in '', '-shm', '-wal', '-journal', '-migrate.lock') {
            $path = Join-Path $testDir.FullName "subkite_test.db$suffix"
            if (Test-Path -LiteralPath $path -PathType Leaf) { Remove-Item -LiteralPath $path }
        }
        $testDir.Delete()
    }
}
