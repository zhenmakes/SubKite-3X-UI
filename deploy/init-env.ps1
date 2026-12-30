# SubKite  Copyright (C) 2026  zhenmakes
# Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
# LicenseRef-PerryLink-AGPLNC-1.0).
# See LICENSE and NOTICE for the full terms.  No license is granted to
# Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

# Local development only. Only generated secrets enter .env, never overwrite it.
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$target = Join-Path $root '.env'
if (Test-Path -LiteralPath $target) {
    Write-Host 'Existing .env retained.'
    return
}
function New-DemoSecretHex {
    $key = [byte[]]::new(32)
    $rng = [Security.Cryptography.RandomNumberGenerator]::Create()
    try { $rng.GetBytes($key) } finally { $rng.Dispose() }
    return [BitConverter]::ToString($key).Replace('-', '')
}
$lines = @(
    'COMPOSE_PROFILES=postgres', 'DB_DRIVER=postgres', 'DB_HOST=postgres',
    'DB_USER=subkite', 'DB_NAME=subkite_dev', 'APP_PORT=18091', 'ADMIN_PORT=19091', 'ADMIN_URL=http://127.0.0.1:19091',
    'APP_URL=http://127.0.0.1:18091', "DB_PASSWORD=$(New-DemoSecretHex)"
)
$targetFile = [IO.File]::Open($target, [IO.FileMode]::CreateNew)
try {
    $bytes = [Text.Encoding]::ASCII.GetBytes(($lines -join [Environment]::NewLine) + [Environment]::NewLine)
    $targetFile.Write($bytes,0,$bytes.Length)
} finally { $targetFile.Dispose() }
Write-Host 'Created .env for the bundled PostgreSQL demo.'
