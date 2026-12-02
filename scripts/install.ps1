param(
    [string]$Server = $env:HK_SERVER,
    [string]$Token = $env:HK_TOKEN,
    [string]$Interval = "10s",
    [string]$InstallDir = (Join-Path $env:ProgramData "headless-ip"),
    [string]$DownloadBase = ""
)

$ErrorActionPreference = "Stop"

if ([string]::IsNullOrWhiteSpace($Server) -or [string]::IsNullOrWhiteSpace($Token)) {
    throw '缺少 Server 或 Token：请用 -Server/-Token 参数，或先设置环境变量 HK_SERVER/HK_TOKEN'
}

$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$currentPrincipal = New-Object Security.Principal.WindowsPrincipal($identity)
if (-not $currentPrincipal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw "请以管理员身份运行 PowerShell"
}

$Server = $Server.TrimEnd("/")
if ([string]::IsNullOrWhiteSpace($DownloadBase)) {
    $DownloadBase = "$Server/downloads"
} else {
    $DownloadBase = $DownloadBase.TrimEnd("/")
}

$arch = "amd64"
if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") {
    $arch = "arm64"
}
$url = "$DownloadBase/headless-ip-agent-windows-$arch.exe"
$exe = Join-Path $InstallDir "headless-ip-agent.exe"

New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
Write-Host "下载 agent: $url"
Invoke-WebRequest -Uri $url -OutFile $exe -UseBasicParsing

$arguments = "-server `"$Server`" -token `"$Token`" -interval $Interval -data-dir `"$InstallDir`""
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

Write-Host "安装完成，计划任务 HeadlessKnightIPAgent 已启动"
Write-Host "日志: $(Join-Path $InstallDir 'agent.log')"
