# SubKite  Copyright (C) 2026  zhenmakes
# Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
# LicenseRef-PerryLink-AGPLNC-1.0).
# See LICENSE and NOTICE for the full terms.  No license is granted to
# Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

# Build Linux/amd64 images without pulling Docker Hub base images.
# Requires Docker Desktop, Go, pnpm and tar. PG also needs postgres:18-alpine.
[CmdletBinding()]
param([switch] $BuildOnly, [switch] $SQLite, [switch] $Postgres)
$ErrorActionPreference = 'Stop'
Push-Location (Split-Path -Parent $PSScriptRoot)
try {
    . ./deploy/compose.ps1
    if ($Postgres -and $SQLite) {throw 'Choose one database.'}
    if ($Postgres) { & ./deploy/init-env.ps1 }
    $options = @{SQLite=$SQLite; Postgres=$Postgres; LocalBuild=$true}
    New-Item -ItemType Directory -Force -Path .local/images | Out-Null
    Copy-Item -LiteralPath LICENSE,NOTICE -Destination .local/images
    # The scratch image has no OS trust store. Use only Node's bundled public roots.
    node -e "const roots = require('node:tls').rootCertificates; if (!roots.length) process.exit(1); require('node:fs').writeFileSync('.local/images/ca-certificates.crt', roots.join('\n')+'\n')"
    if ($LASTEXITCODE -ne 0) {throw 'Public CA bundle creation failed'}
    $archive = '.local/caddy-linux-amd64.tgz'
    $digest = '5b8cb7faf8726a2028ad96a66e54e6e81e8f361bc6175e5d22bbd997cc5177fb'
    if (!(Test-Path -LiteralPath $archive)) {
        $url = 'https://github.com/caddyserver/caddy/releases/download/v2.11.9/caddy_2.11.9_linux_amd64.tar.gz'
        curl.exe -fsSL --max-time 600 --retry 2 -o "$archive.partial" $url
        if ($LASTEXITCODE -ne 0) {throw 'Caddy download failed'}
        Move-Item -LiteralPath "$archive.partial" -Destination $archive
    }
    if ((Get-FileHash -Algorithm SHA256 -LiteralPath $archive).Hash -ne $digest) {
        throw 'Invalid Caddy archive. Inspect .local/caddy-linux-amd64.tgz before retrying.'
    }
    tar.exe -xzf $archive -C .local/images caddy
    if ($LASTEXITCODE -ne 0) {throw 'Caddy extraction failed'}
    $before = $env:GOOS,$env:GOARCH,$env:CGO_ENABLED
    try {
        $env:GOOS='linux'
        $env:GOARCH='amd64'
        $env:CGO_ENABLED='0'
        go build -buildvcs=false -mod=readonly -trimpath -o .local/images/subkite ./cmd/subkite
        if ($LASTEXITCODE -ne 0) {throw 'Go build failed'}
    } finally {
        $env:GOOS,$env:GOARCH,$env:CGO_ENABLED=$before
    }
    pnpm.cmd --dir web install --frozen-lockfile
    if ($LASTEXITCODE -ne 0) {throw 'Dependency install failed'}
    pnpm.cmd --dir web run build
    if ($LASTEXITCODE -ne 0) {throw 'Frontend build failed'}
    Copy-Item -LiteralPath deploy/Caddyfile -Destination .local/images/Caddyfile
    $dist = Join-Path (Get-Location).Path '.local\images\dist'
    if (Test-Path -LiteralPath $dist) {
        $existing = Get-Item -LiteralPath $dist -Force
        if ($existing.LinkType -or $existing.FullName -ne $dist -or !$existing.PSIsContainer) {throw 'Unexpected dist path'}
        # Vite hashes chunks. Keep old builds out of the new image.
        if ((Get-ChildItem -LiteralPath $dist -Force -Recurse | Where-Object LinkType)) {throw 'Unexpected link inside dist'}
        Remove-Item -LiteralPath $existing.FullName -Recurse -Force
    }
    Copy-Item -LiteralPath web/dist -Destination $dist -Recurse
    Invoke-SubKiteCompose @options -DockerArgs @('build','app','web')
    if ($BuildOnly) {return}
    Invoke-SubKiteCompose @options -DockerArgs @('up','-d','--wait')
    Invoke-SubKiteCompose @options -DockerArgs @('ps')
} finally {
    Pop-Location
}
