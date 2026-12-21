@echo off
setlocal
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0setup\install_runtime.ps1" %*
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
