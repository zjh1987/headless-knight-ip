param(
    [Parameter(Mandatory = $true)][string]$Server,
    [Parameter(Mandatory = $true)][string]$Token,
    [string]$Interval = "10s"
)

$ErrorActionPreference = "Stop"
$exe = Join-Path $PSScriptRoot "headless-ip-agent.exe"
if (-not (Test-Path $exe)) {
    throw "未找到 $exe，请先把编译好的 agent 放到本脚本同目录"
}

$dataDir = Join-Path $env:ProgramData "headless-ip"
New-Item -ItemType Directory -Force -Path $dataDir | Out-Null

$arguments = "-server `"$Server`" -token `"$Token`" -interval $Interval -data-dir `"$dataDir`""
$action = New-ScheduledTaskAction -Execute $exe -Argument $arguments
$trigger = New-ScheduledTaskTrigger -AtStartup
$principal = New-ScheduledTaskPrincipal -UserId "SYSTEM" -LogonType ServiceAccount -RunLevel Highest

Register-ScheduledTask -TaskName "HeadlessKnightIPAgent" -Action $action -Trigger $trigger -Principal $principal -Force | Out-Null
Start-ScheduledTask -TaskName "HeadlessKnightIPAgent"

Write-Host "已安装并启动计划任务 HeadlessKnightIPAgent"
Write-Host "日志: $dataDir\agent.log"
