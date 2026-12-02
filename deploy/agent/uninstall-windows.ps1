$ErrorActionPreference = "Stop"
Stop-ScheduledTask -TaskName "HeadlessKnightIPAgent" -ErrorAction SilentlyContinue
Unregister-ScheduledTask -TaskName "HeadlessKnightIPAgent" -Confirm:$false
Write-Host "Removed scheduled task HeadlessKnightIPAgent."
