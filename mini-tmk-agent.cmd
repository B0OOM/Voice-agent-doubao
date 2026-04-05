@echo off
setlocal
set "MINI_TMK_AGENT_CALLER_CWD=%CD%"
pushd "%~dp0backend" >nul
go run ./cmd/mini-tmk-agent %*
set "EXIT_CODE=%ERRORLEVEL%"
popd >nul
exit /b %EXIT_CODE%
