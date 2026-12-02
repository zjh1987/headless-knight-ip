param(
    [string]$Server = $env:HK_SERVER,
    [string]$Token = $env:HK_TOKEN,
    [string]$Interval = "10s",
    [string]$InstallDir = (Join-Path $env:ProgramData "headless-ip"),
    [string]$DownloadBase = ""
)

$ErrorActionPreference = "Stop"

if ([string]::IsNullOrWhiteSpace($Server) -or [string]::IsNullOrWhiteSpace($Token)) {
    throw "Missing Server or Token. Use -Server/-Token or set HK_SERVER/HK_TOKEN."
}

$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$currentPrincipal = New-Object Security.Principal.WindowsPrincipal($identity)
if (-not $currentPrincipal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw "Run PowerShell as Administrator."
}

$servers = @($Server.Split(",") | ForEach-Object { $_.Trim().TrimEnd("/") } | Where-Object { $_ -ne "" })
if ($servers.Count -eq 0) {
    throw "Server address is empty."
}

$arch = "amd64"
if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") {
    $arch = "arm64"
}

if ([string]::IsNullOrWhiteSpace($DownloadBase)) {
    $bases = @($servers | ForEach-Object { "$_/downloads" })
} else {
    $bases = @($DownloadBase.TrimEnd("/"))
}

$exe = Join-Path $InstallDir "headless-ip-agent.exe"
New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null

# Stop the running agent first, otherwise the exe file is locked and cannot be replaced.
Stop-ScheduledTask -TaskName "HeadlessKnightIPAgent" -ErrorAction SilentlyContinue
Get-Process -Name "headless-ip-agent" -ErrorAction SilentlyContinue | Stop-Process -Force
Start-Sleep -Milliseconds 500

$downloaded = $false
foreach ($base in $bases) {
    $url = "$base/headless-ip-agent-windows-$arch.exe"
    try {
        Write-Host "Downloading agent: $url"
        Invoke-WebRequest -Uri $url -OutFile $exe -UseBasicParsing
        $downloaded = $true
        break
    } catch {
        Write-Warning "Download failed: $url ($($_.Exception.Message))"
    }
}
if (-not $downloaded) {
    throw "Failed to download agent from all configured addresses."
}

$serverList = $servers -join ","
$arguments = "-server `"$serverList`" -token `"$Token`" -interval $Interval -data-dir `"$InstallDir`""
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

Write-Host "Installed. Scheduled task HeadlessKnightIPAgent started."
Write-Host "Servers (failover order): $serverList"
Write-Host "Log: $(Join-Path $InstallDir 'agent.log')"
