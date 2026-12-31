# SubKite  Copyright (C) 2026  zhenmakes
# Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
# LicenseRef-PerryLink-AGPLNC-1.0).
# See LICENSE and NOTICE for the full terms.  No license is granted to
# Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

# Reuse compose.yaml for normal deployments, offline builds and the original
# two side-by-side demo projects. Restore the caller's environment afterwards.
function Invoke-SubKiteCompose {
    param(
        [switch] $SQLite, [switch] $Postgres, [switch] $LocalBuild,
        [Parameter(Mandatory)] [string[]] $DockerArgs
    )
    if ($SQLite -and $Postgres) { throw 'Choose one database.' }
    $settings = @{}
    if ($LocalBuild) {
        $settings.SUBKITE_BUILD_CONTEXT = './.local/images'
        $settings.SUBKITE_DOCKERFILE = '../../deploy/Dockerfile.local'
    }
    if ($SQLite) {
        $settings.COMPOSE_PROJECT_NAME = 'subkite-sqlite'
        $settings.COMPOSE_PROFILES = 'sqlite'
        $settings.DB_DRIVER = 'sqlite'
        $settings.SQLITE_PATH = '/data/subkite.db'
        $settings.APP_PORT = '18092'
        $settings.APP_URL = 'http://localhost:18092'
        $settings.ADMIN_PORT = '19092'
        $settings.ADMIN_URL = 'http://localhost:19092'
    } elseif ($Postgres) {
        $settings.COMPOSE_PROJECT_NAME = 'subkite'
        $settings.COMPOSE_PROFILES = 'postgres'
        $settings.DB_DRIVER = 'postgres'
        $settings.DB_HOST = 'postgres'
        $settings.DB_PORT = '5432'
        $settings.DB_NAME = 'subkite_dev'
        $settings.DB_USER = 'subkite'
        $settings.DB_SSLMODE = 'disable'
        $settings.APP_PORT = '18091'
        $settings.APP_URL = 'http://127.0.0.1:18091'
        $settings.ADMIN_PORT = '19091'
        $settings.ADMIN_URL = 'http://127.0.0.1:19091'
    }
    if ($SQLite -or $Postgres) {
        $settings.WEB_PORT = $settings.APP_PORT
        $settings.WEB_URL = $settings.APP_URL
        # The two demo projects must not inherit automatic delivery from .env.
        $settings.SUBKITE_XUI_DELIVERY_PANEL_ID = ''
    }
    $previous = @{}
    try {
        foreach ($name in $settings.Keys) {
            $previous[$name] = [Environment]::GetEnvironmentVariable($name,'Process')
            [Environment]::SetEnvironmentVariable($name,$settings[$name],'Process')
        }
        docker compose -f compose.yaml @DockerArgs
        if ($LASTEXITCODE -ne 0) {throw 'SubKite Compose operation failed.'}
    } finally {
        foreach ($name in $previous.Keys) {
            if ($null -eq $previous[$name]) { Remove-Item -LiteralPath "Env:$name" -ErrorAction SilentlyContinue }
            else { [Environment]::SetEnvironmentVariable($name,$previous[$name],'Process') }
        }
    }
}
