# Genera dist\NexoAgent-Windows-vX.X.X.zip listo para distribuir al cliente.
# Ejecutar desde desktop-agent/installer/windows despues de compilar nexo-agent.exe.
#
# El ZIP solo trae el binario + install.ps1. El cliente NO recibe su PFX
# (ese lo aporta el mismo al instalar) ni el OrgId/Token (eso se lo da soporte Nexo).

param(
    [string]$Version = "0.2.0"
)

$ErrorActionPreference = "Stop"
$root      = Split-Path -Parent $MyInvocation.MyCommand.Path
$distDir   = Join-Path $root "dist"
$zipName   = "NexoAgent-Windows-v$Version.zip"
$zipPath   = Join-Path $distDir $zipName
$stagingDir = Join-Path $env:TEMP "nexo-staging-$([System.IO.Path]::GetRandomFileName())"

# Compilar agente
Write-Host "Compilando nexo-agent.exe..."
$agentDir = Split-Path -Parent (Split-Path -Parent $root)
Push-Location $agentDir
try {
    $env:GOOS = "windows"; $env:GOARCH = "amd64"
    go build -ldflags "-s -w" -o (Join-Path $root "nexo-agent.exe") ./cmd/nexo-agent
    if ($LASTEXITCODE -ne 0) { throw "go build fallo" }
} finally {
    $env:GOOS = ""; $env:GOARCH = ""
    Pop-Location
}

# Armar carpeta temporal
New-Item -ItemType Directory -Force -Path $stagingDir | Out-Null
Copy-Item (Join-Path $root "nexo-agent.exe") $stagingDir
Copy-Item (Join-Path $root "install.ps1")    $stagingDir

# Crear ZIP
New-Item -ItemType Directory -Force -Path $distDir | Out-Null
if (Test-Path $zipPath) { Remove-Item $zipPath }
Compress-Archive -Path "$stagingDir\*" -DestinationPath $zipPath
Remove-Item $stagingDir -Recurse -Force

$size = [math]::Round((Get-Item $zipPath).Length / 1MB, 1)
Write-Host ""
Write-Host "Paquete listo: $zipPath ($size MB)"
Write-Host ""
Write-Host "El cliente descarga el ZIP, lo extrae y ejecuta en PowerShell:"
Write-Host '  .\install.ps1 -OrgId <id> -NexoUrl https://backendnexo.shop -Token "<token>" `'
Write-Host '                -PfxPath "C:\ruta\cert.pfx" -PfxPassword "<pass>" -Pac "<PAC>"'