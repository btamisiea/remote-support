# Per-user install of the remotesupport:// protocol handler.
# No administrator rights: everything lives under %LOCALAPPDATA% and HKCU.
$ErrorActionPreference = 'Stop'
$base = 'https://support.bebt-tech.com'
$dir  = Join-Path $env:LOCALAPPDATA 'RemoteSupport'
New-Item -ItemType Directory -Force -Path $dir | Out-Null

$script = Join-Path $dir 'start-agent.ps1'
$body = @'
param([string]$url)
$ErrorActionPreference = 'Stop'
$base = 'https://support.bebt-tech.com'
$dir  = Split-Path -Parent $MyInvocation.MyCommand.Path
$agent = Join-Path $dir 'RemoteSupport-Agent.exe'

# Re-fetch when missing; always verify against the published checksum.
if (-not (Test-Path $agent)) {
  Invoke-WebRequest "$base/download/agent.exe" -OutFile $agent -UseBasicParsing
}
$expected = ((Invoke-WebRequest "$base/download/agent.exe.sha256" -UseBasicParsing).Content -split '\s+')[0]
if ((Get-FileHash $agent -Algorithm SHA256).Hash -ne $expected) {
  Remove-Item $agent -Force
  throw 'checksum mismatch'
}
Start-Process $agent
'@
Set-Content -Path $script -Value $body -Encoding UTF8

$key = 'HKCU:\Software\Classes\remotesupport'
New-Item -Path $key -Force | Out-Null
Set-ItemProperty -Path $key -Name '(Default)' -Value 'URL:Remote Support Protocol'
New-ItemProperty -Path $key -Name 'URL Protocol' -Value '' -PropertyType String -Force | Out-Null
$cmd = "$key\shell\open\command"
New-Item -Path $cmd -Force | Out-Null
$run = 'powershell.exe -NoProfile -WindowStyle Hidden -ExecutionPolicy Bypass -File "' + $script + '" "%1"'
Set-ItemProperty -Path $cmd -Name '(Default)' -Value $run

Write-Host ''
Write-Host 'Installed. Clicking "Launch support agent" on the support page now starts the agent.' -ForegroundColor Green
Write-Host 'Remove it any time with: iwr https://support.bebt-tech.com/download/uninstall.ps1 | iex'
