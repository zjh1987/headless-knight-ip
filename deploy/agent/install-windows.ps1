param(
    [Parameter(Mandatory = $true)][string]$Server,
    [Parameter(Mandatory = $true)][string]$Token,
    [string]$Interval = "10s"
)

$ErrorActionPreference = "Stop"
$exe = Join-Path $PSScriptRoot "headless-ip-agent.exe"
if (-not (Test-Path $exe)) {
    throw "Agent binary not found: $exe. Put headless-ip-agent.exe next to this script."
}

$dataDir = Join-Path $env:ProgramData "headless-ip"
New-Item -ItemType Directory -Force -Path $dataDir | Out-Null

$arguments = "-server `"$Server`" -token `"$Token`" -interval $Interval -data-dir `"$dataDir`""
$action = New-ScheduledTaskAction -Execute $exe -Argument $arguments
$trigger = New-ScheduledTaskTrigger -AtStartup
$taskPrincipal = New-ScheduledTaskPrincipal -UserId "SYSTEM" -LogonType ServiceAccount -RunLevel Highest
$settings = New-ScheduledTaskSettingsSet `
    -ExecutionTimeLimit (New-TimeSpan -Seconds 0) `
    -AllowStartIfOnBatteries `
    -DontStopIfGoingOnBatteries `
    -RestartCount 3 `
    -RestartInterval (New-TimeSpan -Minutes 1)

Register-ScheduledTask -TaskName "HeadlessKnightIPAgent" -Action $action -Trigger $trigger -Principal $taskPrincipal -Settings $settings -Force | Out-Null
Start-ScheduledTask -TaskName "HeadlessKnightIPAgent"

Write-Host "Installed and started scheduled task HeadlessKnightIPAgent."
Write-Host "Log: $dataDir\agent.log"
