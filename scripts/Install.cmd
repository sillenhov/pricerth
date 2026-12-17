@echo off
setlocal DisableDelayedExpansion
"%~dp0pricerth.exe" install
if errorlevel 1 (
  pause
  exit /b 1
)
if not defined PRICERTH_SETUP_NO_LAUNCH start "" "%LOCALAPPDATA%\Programs\Pricerth\pricerth.exe"
