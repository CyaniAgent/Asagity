param(
    [ValidateSet('1', '2', '3', '4')]
    [string]$Choice = ''
)

$ErrorActionPreference = 'Stop'

$scriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$projectRoot = Split-Path -Parent (Split-Path -Parent $scriptDir)
$composeDir = Join-Path $projectRoot 'container\docker'
$envFile = Join-Path $projectRoot '.env'

function Get-EnvValue {
    param([string]$Key, [string]$Fallback)
    if (Test-Path $envFile) {
        $line = Get-Content $envFile | Where-Object { $_ -match "^$Key=" } | Select-Object -Last 1
        if ($null -ne $line -and $line.Length -gt 0) {
            return $line.Substring($Key.Length + 1)
        }
    }
    return $Fallback
}

function Write-Env {
    param(
        [string]$Tz, [string]$ServerPort, [string]$WebPort,
        [string]$DbHost, [string]$DbPort, [string]$DbUser, [string]$DbPassword, [string]$DbName,
        [string]$ValkeyHost, [string]$ValkeyPort, [string]$ValkeyPassword, [string]$ValkeyDb,
        [string]$JwtSecret, [string]$DriveStoragePath,
        [string]$CorsOrigins, [string]$WsOrigins
    )

    $content = @(
        "# Asagity Configuration",
        "TZ=$Tz",
        "",
        "# Server Ports",
        "SERVER_PORT=$ServerPort",
        "WEB_PORT=$WebPort",
        "",
        "# PostgreSQL",
        "DB_HOST=$DbHost",
        "DB_PORT=$DbPort",
        "DB_USER=$DbUser",
        "DB_PASSWORD=$DbPassword",
        "DB_NAME=$DbName",
        "",
        "POSTGRES_PORT=$DbPort",
        "POSTGRES_USER=$DbUser",
        "POSTGRES_PASSWORD=$DbPassword",
        "POSTGRES_DB=$DbName",
        "",
        "# Valkey",
        "VALKEY_HOST=$ValkeyHost",
        "VALKEY_ADDR=$ValkeyHost`:$ValkeyPort",
        "VALKEY_PASSWORD=$ValkeyPassword",
        "VALKEY_DB=$ValkeyDb",
        "VALKEY_PORT=$ValkeyPort",
        "",
        "# Security",
        "JWT_SECRET=$JwtSecret",
        "",
        "# Production requires explicit origin whitelists",
        "CORS_ALLOWED_ORIGINS=$CorsOrigins",
        "WS_ALLOWED_ORIGINS=$WsOrigins",
        "",
        "# Storage",
        "DRIVE_STORAGE_PATH=$DriveStoragePath"
    )
    Set-Content -Path $envFile -Value $content -Encoding UTF8
}

function Prompt-Value {
    param([string]$Label, [string]$Current)
    $value = Read-Host "$Label [$Current]"
    if ([string]::IsNullOrWhiteSpace($value)) { return $Current }
    return $value
}

function Show-Banner {
    Write-Host "===============================================" -ForegroundColor Cyan
    Write-Host "  Asagity Database Manager" -ForegroundColor Cyan
    Write-Host "===============================================" -ForegroundColor Cyan
    Write-Host ""
}

# ==============================================
# Function 1: Create Database
# ==============================================
function Create-Database {
    Write-Host "===============================================" -ForegroundColor Cyan
    Write-Host "  [Function 1] Create Database" -ForegroundColor Cyan
    Write-Host "===============================================" -ForegroundColor Cyan
    Write-Host ""

    $dbHost = '127.0.0.1'
    $dbPort = '5432'
    $dbUser = 'asagity'
    $dbPassword = 'example_password'
    $dbName = 'asagity_db'
    $valkeyHost = '127.0.0.1'
    $valkeyPort = '6379'
    $valkeyPassword = ''
    $valkeyDb = '0'
    $serverPort = '2048'
    $webPort = '2000'
    $tz = 'Asia/Shanghai'
    # Never ship a known secret: production config rejects weak values.
    $jwtSecret = -join (1..32 | ForEach-Object { '{0:x2}' -f (Get-Random -Max 256) })
    $corsOrigins = 'http://localhost:2000,http://127.0.0.1:2000'
    $wsOrigins = $corsOrigins
    $driveStoragePath = '/app/storage/drive'

    Write-Host "Default configuration:" -ForegroundColor Yellow
    Write-Host "  PostgreSQL: $dbHost`:$dbPort ($dbUser/$dbName)" -ForegroundColor White
    Write-Host "  Valkey:      $valkeyHost`:$valkeyPort" -ForegroundColor White
    Write-Host "  API Server: $serverPort" -ForegroundColor White
    Write-Host "  Web Front:  $webPort" -ForegroundColor White
    Write-Host ""

    $useDefault = Read-Host "Use default configuration? (Y/n)"
    if ($useDefault -ne 'n' -and $useDefault -ne 'N') {
        Write-Host "Using default configuration..." -ForegroundColor Gray
    } else {
        Write-Host ""
        Write-Host "Enter custom configuration:" -ForegroundColor Cyan

        $dbHost = Prompt-Value "PostgreSQL host" $dbHost
        $dbPort = Prompt-Value "PostgreSQL port" $dbPort
        $dbUser = Prompt-Value "PostgreSQL user" $dbUser
        $dbPassword = Prompt-Value "PostgreSQL password" $dbPassword
        $dbName = Prompt-Value "PostgreSQL database" $dbName
        $valkeyHost = Prompt-Value "Valkey host" $valkeyHost
        $valkeyPort = Prompt-Value "Valkey port" $valkeyPort
        $valkeyPassword = Prompt-Value "Valkey password (empty = none)" $valkeyPassword
        $valkeyDb = Prompt-Value "Valkey database index" $valkeyDb
        $serverPort = Prompt-Value "API server port" $serverPort
        $webPort = Prompt-Value "Web frontend port" $webPort
        $tz = Prompt-Value "Timezone" $tz
        $driveStoragePath = Prompt-Value "Storage path" $driveStoragePath
    }

    Write-Env $tz $serverPort $webPort $dbHost $dbPort $dbUser $dbPassword $dbName $valkeyHost $valkeyPort $valkeyPassword $valkeyDb $jwtSecret $driveStoragePath $corsOrigins $wsOrigins

    Write-Host ""
    Write-Host "[OK] Configuration written to $envFile" -ForegroundColor Green
    Write-Host ""

    # Compose interpolation reads the host environment, not the generated file.
    $env:POSTGRES_PASSWORD = $dbPassword
    $env:JWT_SECRET = $jwtSecret
    $env:CORS_ALLOWED_ORIGINS = $corsOrigins
    $env:WS_ALLOWED_ORIGINS = $wsOrigins

    Set-Location $composeDir

    if (Test-Path "docker-compose-only-db.yaml") {
        Write-Host "Validating compose configuration..." -ForegroundColor Yellow
        docker compose -f docker-compose-only-db.yaml config | Out-Null
        Write-Host "Starting PostgreSQL and Valkey containers..." -ForegroundColor Yellow
        docker compose -f docker-compose-only-db.yaml up -d
    } elseif (Test-Path "docker-compose.yaml") {
        Write-Host "Validating compose configuration..." -ForegroundColor Yellow
        docker compose config | Out-Null
        Write-Host "Starting with full stack..." -ForegroundColor Yellow
        docker compose up -d postgres valkey
    }

    Write-Host "Waiting for database to be ready..." -ForegroundColor Yellow
    Start-Sleep -Seconds 5

    Write-Host ""
    Write-Host "[OK] Database created successfully!" -ForegroundColor Green
}

# ==============================================
# Function 2: Verify Database
# ==============================================
function Verify-Database {
    Write-Host "===============================================" -ForegroundColor Cyan
    Write-Host "  [Function 2] Verify Database" -ForegroundColor Cyan
    Write-Host "===============================================" -ForegroundColor Cyan
    Write-Host ""

    $dbHost = Get-EnvValue 'DB_HOST' '127.0.0.1'
    $dbPort = Get-EnvValue 'DB_PORT' '5432'
    $dbUser = Get-EnvValue 'DB_USER' 'asagity'
    $dbPassword = Get-EnvValue 'DB_PASSWORD' 'example_password'
    $dbName = Get-EnvValue 'DB_NAME' 'asagity_db'
    $valkeyHost = Get-EnvValue 'VALKEY_HOST' '127.0.0.1'
    $valkeyPort = Get-EnvValue 'VALKEY_PORT' '6379'
    $valkeyPassword = Get-EnvValue 'VALKEY_PASSWORD' ''

    $postgresOk = $false
    $valkeyOk = $false

    Write-Host "Detecting container status..." -ForegroundColor Yellow
    Write-Host "-------------------------------------------" -ForegroundColor Gray

    if (Get-Command docker -ErrorAction SilentlyContinue) {
        $pgContainer = docker ps --format '{{.Names}}' | Where-Object { $_ -match 'postgres|asagity.*postgres' } | Select-Object -First 1
        $rdContainer = docker ps --format '{{.Names}}' | Where-Object { $_ -match 'valkey|asagity.*valkey' } | Select-Object -First 1

        if ($pgContainer) {
            Write-Host "Found PostgreSQL container: $pgContainer" -ForegroundColor Cyan
            if (docker exec $pgContainer pg_isready -U $dbUser -d $dbName 2>$null) {
                $postgresOk = $true
            }
        }

        if ($rdContainer) {
            Write-Host "Found Valkey container: $rdContainer" -ForegroundColor Cyan
            if ([string]::IsNullOrWhiteSpace($valkeyPassword)) {
                if (docker exec $rdContainer valkey-cli ping 2>$null -match "PONG") {
                    $valkeyOk = $true
                }
            } else {
                if (docker exec $rdContainer valkey-cli -a $valkeyPassword ping 2>$null -match "PONG") {
                    $valkeyOk = $true
                }
            }
        }
    }

    if (-not $postgresOk) {
        if (Get-Command pg_isready -ErrorAction SilentlyContinue) {
            $pgResult = pg_isready -h $dbHost -p $dbPort -U $dbUser -d $dbName 2>$null
            if ($LASTEXITCODE -eq 0) {
                Write-Host "[OK] PostgreSQL connection successful" -ForegroundColor Green
                $postgresOk = $true
            } else {
                Write-Host "[FAIL] PostgreSQL connection failed" -ForegroundColor Red
            }
        } else {
            Write-Host "[SKIP] pg_isready not available" -ForegroundColor Gray
        }
    }

    if (-not $valkeyOk) {
        if (Get-Command valkey-cli -ErrorAction SilentlyContinue) {
            if ([string]::IsNullOrWhiteSpace($valkeyPassword)) {
                $valkeyResult = valkey-cli -h $valkeyHost -p $valkeyPort ping 2>$null
            } else {
                $valkeyResult = valkey-cli -h $valkeyHost -p $valkeyPort -a $valkeyPassword ping 2>$null
            }
            if ($valkeyResult -match "PONG") {
                Write-Host "[OK] Valkey connection successful" -ForegroundColor Green
                $valkeyOk = $true
            } else {
                Write-Host "[FAIL] Valkey connection failed" -ForegroundColor Red
            }
        } else {
            Write-Host "[SKIP] valkey-cli not available" -ForegroundColor Gray
        }
    }

    Write-Host "-------------------------------------------" -ForegroundColor Gray

    if ($postgresOk -and $valkeyOk) {
        Write-Host ""
        Write-Host "[OK] All database services verified!" -ForegroundColor Green
        Write-Host ""
        Write-Host "===============================================" -ForegroundColor Green
        Write-Host "  Ready to start Asagity!" -ForegroundColor Green
        Write-Host "===============================================" -ForegroundColor Green
        Write-Host ""
        Write-Host "Run: cd $projectRoot\core\src\Verse.Engine; go run ./cmd/verse-engine" -ForegroundColor Yellow
        return $true
    } else {
        Write-Host ""
        Write-Host "[WARN] Some database services failed verification" -ForegroundColor Yellow
        Write-Host ""

        $createChoice = Read-Host "Run Create Database function? (Y/n)"
        if ($createChoice -ne 'n' -and $createChoice -ne 'N') {
            Create-Database
        } else {
            return $false
        }
    }
}

# ==============================================
# Main Menu
# ==============================================
Show-Banner

Write-Host "Select function:" -ForegroundColor Yellow
Write-Host "  1) Create Database    - Setup PostgreSQL + Valkey containers" -ForegroundColor White
Write-Host "  2) Verify Database    - Test connection and verify services" -ForegroundColor White
Write-Host "  3) Both              - Create then verify" -ForegroundColor White
Write-Host "  4) Exit" -ForegroundColor White
Write-Host ""

if ([string]::IsNullOrWhiteSpace($Choice)) {
    $Choice = Read-Host "Enter choice [1-4]"
}

$script:Result = 0

switch ($Choice) {
    '1' { Create-Database; $script:Result = $? }
    '2' { $result = Verify-Database; $script:Result = $(if ($result) { 0 } else { 1 }) }
    '3' { Create-Database; Write-Host ""; $result = Verify-Database; $script:Result = $(if ($result) { 0 } else { 1 }) }
    default { Write-Host "Exiting..." -ForegroundColor Gray }
}

if ($script:Result -eq 0) {
    Write-Host "ASAGITY_DB_READY=true" -ForegroundColor Green
    Write-Host "ASAGITY_DB_HOST=$dbHost" -ForegroundColor Green
    Write-Host "ASAGITY_DB_PORT=$dbPort" -ForegroundColor Green
    exit 0
} else {
    Write-Host "ASAGITY_DB_READY=false" -ForegroundColor Red
    exit 1
}