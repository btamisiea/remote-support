# Remove the remotesupport:// handler and cached agent (per-user).
Remove-Item -Path 'HKCU:\Software\Classes\remotesupport' -Recurse -Force -ErrorAction SilentlyContinue
$dir = Join-Path $env:LOCALAPPDATA 'RemoteSupport'
if (Test-Path $dir) { Remove-Item $dir -Recurse -Force -ErrorAction SilentlyContinue }
Write-Host 'Remote support launcher removed.' -ForegroundColor Green
