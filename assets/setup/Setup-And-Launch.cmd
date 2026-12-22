@echo off
setlocal
set "SETUP_PS1=%~dp0app\setup\install_runtime.ps1"
if not exist "%SETUP_PS1%" set "SETUP_PS1=%~dp0setup\install_runtime.ps1"
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%SETUP_PS1%" %*
set "EXIT_CODE=%ERRORLEVEL%"
if not "%EXIT_CODE%"=="0" (
    echo.
    echo [MaaSilverPalace] Setup failed with exit code %EXIT_CODE%.
    if "%~1"=="" (
        pause
    ) else (
        echo %* | findstr /i "NoLaunch" >nul || pause
    )
)
exit /b %EXIT_CODE%
