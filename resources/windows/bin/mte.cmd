@echo off
setlocal
"%~dp0..\MTE.exe" --mte-cli %*
exit /b %ERRORLEVEL%
