# install.ps1 — Nexo Agent installer for Windows
# Copies the binary, runs setup, stores the certificate, and registers
# the agent as a Task Scheduler task that starts at logon.
#
# Usage (as the target user — no admin required):
#   .\install.ps1 -OrgId 1 -NexoUrl https://backendnexo.shop -Token "your-token"
#
# To also store the TaxCore certificate at install time:
#   .\install.ps1 -OrgId 1 -NexoUrl https://backendnexo.shop -Token "..." `
#                 -PfxPath "C:\cert.pfx" -PfxPassword "pass" -Pac "ABCDEF"

param(
    [Parameter(Mandatory)] [string] $OrgId,
    [Parameter(Mandatory)] [string] $NexoUrl,
    [Parameter(Mandatory)] [string] $Token,

    [string] $PfxPath     = "",
    [string] $PfxPassword = "",
    [string] $Pac         = ""
)

$ErrorActionPreference = "Stop"

$scriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$srcExe    = Join-Path $scriptDir "nexo-agent.exe"

if (-not (Test-Path $srcExe)) {
    Write-Error "nexo-agent.exe not found next to install.ps1 ($srcExe)"
    exit 1
}

$installDir = Join-Path $env:LOCALAPPDATA "NexoAgent\bin"
New-Item -ItemType Directory -Force -Path $installDir | Out-Null
Copy-Item -Path $srcExe -Destination $installDir -Force
$exePath = Join-Path $installDir "nexo-agent.exe"
Write-Host "Binary installed to: $exePath" -ForegroundColor Cyan

Write-Host "Running setup..." -ForegroundColor Cyan
& $exePath setup -org-id $OrgId -nexo-url $NexoUrl -token $Token
if ($LASTEXITCODE -ne 0) {
    Write-Error "Setup failed. Check -OrgId, -NexoUrl, and -Token."
    exit 1
}
Write-Host "Setup complete." -ForegroundColor Green

if ($PfxPath -ne "") {
    if (-not (Test-Path $PfxPath)) {
        Write-Error "PFX file not found: $PfxPath"
        exit 1
    }
    Write-Host "Storing TaxCore certificate..." -ForegroundColor Cyan
    & $exePath cert -pfx $PfxPath -password $PfxPassword -pac $Pac
    if ($LASTEXITCODE -ne 0) {
        Write-Error "Certificate storage failed. Check -PfxPath, -PfxPassword, and -Pac."
        exit 1
    }
    Write-Host "Certificate stored." -ForegroundColor Green
}

$taskName = "NexoAgent"
Unregister-ScheduledTask -TaskName $taskName -Confirm:$false -ErrorAction SilentlyContinue

$action   = New-ScheduledTaskAction -Execute $exePath
$trigger  = New-ScheduledTaskTrigger -AtLogOn
$settings = New-ScheduledTaskSettingsSet `
    -ExecutionTimeLimit 0 `
    -RestartCount 10 `
    -RestartInterval (New-TimeSpan -Minutes 1) `
    -StartWhenAvailable

$userSid = ([System.Security.Principal.WindowsIdentity]::GetCurrent().User).Value
$principal = New-ScheduledTaskPrincipal `
    -UserId    $userSid `
    -LogonType Interactive `
    -RunLevel  Limited

Register-ScheduledTask `
    -TaskName    $taskName `
    -Action      $action `
    -Trigger     $trigger `
    -Settings    $settings `
    -Principal   $principal `
    -Description "Nexo fiscal agent - WebSocket connection to Nexo server for TaxCore fiscalization" `
    -Force | Out-Null

Write-Host "Task '$taskName' registered - agent starts at next logon." -ForegroundColor Green

Start-ScheduledTask -TaskName $taskName
Write-Host ""
Write-Host "=====================================" -ForegroundColor Green
Write-Host " Nexo Agent installed successfully!" -ForegroundColor Green
Write-Host "=====================================" -ForegroundColor Green
Write-Host "Log: $env:APPDATA\NexoAgent\agent.log"
if ($PfxPath -eq "") {
    Write-Host ""
    Write-Host "Next step: store the TaxCore certificate:" -ForegroundColor Yellow
    Write-Host "  $exePath cert -pfx cert.pfx -password PASS -pac PAC" -ForegroundColor Yellow
}
