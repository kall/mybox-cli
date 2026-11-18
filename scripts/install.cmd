@echo off
rem mybox-cli install entry point for Windows.
rem Runs install.ps1 even when the PowerShell execution policy blocks scripts.
rem Usage: install.cmd [-Dir <directory>] [-NoSkill] [-NoPath]
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0install.ps1" %*
set rc=%ERRORLEVEL%
exit /b %rc%
