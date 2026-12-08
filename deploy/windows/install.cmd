@echo off
rem Click-to-run one-time setup of the remotesupport:// launcher.
powershell -NoProfile -ExecutionPolicy Bypass -Command ^
 "iwr https://support.example.com/download/install.ps1 -UseBasicParsing | iex" ^
 & echo. & pause
