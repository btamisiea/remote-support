@echo off
rem Click-to-run launcher: fetches the agent, verifies its SHA-256, starts it.
rem No console is left behind. Keep this file; it always picks up new builds.
powershell -NoProfile -WindowStyle Hidden -ExecutionPolicy Bypass -Command ^
 "$ErrorActionPreference='Stop';" ^
 "$b='https://support.bebt-tech.com';" ^
 "$h=((Invoke-WebRequest ($b+'/download/agent.exe.sha256') -UseBasicParsing).Content -split '\s+')[0];" ^
 "$p=Join-Path $env:TEMP 'RemoteSupport-Agent.exe';" ^
 "try { Invoke-WebRequest ($b+'/download/agent.exe') -OutFile $p -UseBasicParsing } catch {};" ^
 "if ((Get-FileHash $p -Algorithm SHA256).Hash -ne $h) { Remove-Item $p -Force; exit 1 };" ^
 "Start-Process $p"
