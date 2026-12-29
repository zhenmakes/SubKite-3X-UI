# SubKite  Copyright (C) 2026  zhenmakes
# Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
# LicenseRef-PerryLink-AGPLNC-1.0).
# See LICENSE and NOTICE for the full terms.  No license is granted to
# Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

# Local demo operator. Never send the credential to a public panel.
[CmdletBinding()]
param([switch] $Show, [switch] $SQLite)
$ErrorActionPreference='Stop'
Push-Location (Split-Path -Parent $PSScriptRoot)
try {
    $file = if ($SQLite) { '.local\demo-admin-sqlite.xml' } else { '.local\demo-admin.xml' }
    $base = if ($SQLite) { 'compose.sqlite.yaml' } else { 'compose.yaml' }
    $origin = if ($SQLite) { 'http://localhost:18092' } else { 'http://127.0.0.1:18091' }
    if ($Show) {
        if (!(Test-Path -LiteralPath $file)) { throw 'Run demo-admin.ps1 once to initialize the local operator.' }
        $account = Import-Clixml -LiteralPath $file
        Write-Host "Local demo only   $origin/admin"
        Write-Host "Email     $($account.UserName)"
        Write-Host "Password  $($account.GetNetworkCredential().Password)"
        return
    }
    if ($env:OS -ne 'Windows_NT') {throw 'Use Windows DPAPI to save the local credential.'}
    New-Item -ItemType Directory -Force -Path .local | Out-Null
    if (Test-Path -LiteralPath $file) {
        $account = Import-Clixml -LiteralPath $file
    } else {
        $bytes = [byte[]]::new(20)
        $rng=[Security.Cryptography.RandomNumberGenerator]::Create()
        try {$rng.GetBytes($bytes)} finally {$rng.Dispose()}
        $pass=ConvertTo-SecureString -String ([Convert]::ToBase64String($bytes)) -AsPlainText -Force
        $account=[PSCredential]::new('admin@subkite.test',$pass)
        $account | Export-Clixml -LiteralPath $file -NoClobber
    }
    $previous = $env:SUBKITE_ADMIN_EMAIL,$env:SUBKITE_ADMIN_PASSWORD
    try {
        $env:SUBKITE_ADMIN_EMAIL=$account.UserName
        $env:SUBKITE_ADMIN_PASSWORD=$account.GetNetworkCredential().Password
        docker compose -f $base --profile app exec -T -e SUBKITE_ADMIN_EMAIL -e SUBKITE_ADMIN_PASSWORD app /app/subkite admin
        if ($LASTEXITCODE -ne 0) { throw 'Could not initialize demo operator. Existing accounts are never promoted.' }
    } finally {
        $env:SUBKITE_ADMIN_EMAIL,$env:SUBKITE_ADMIN_PASSWORD=$previous
    }
    $showCommand = if ($SQLite) { 'deploy/demo-admin.ps1 -SQLite -Show' } else { 'deploy/demo-admin.ps1 -Show' }
    Write-Host "Local administrator verified. Run $showCommand privately to view."
} finally { Pop-Location }
