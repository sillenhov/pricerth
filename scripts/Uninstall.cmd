@echo off
setlocal DisableDelayedExpansion
"%~dp0pricerth.exe" uninstall
if errorlevel 1 (
  pause
  exit /b 1
)
