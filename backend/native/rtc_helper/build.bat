@echo off
setlocal EnableExtensions

set "SCRIPT_DIR=%~dp0"
set "REPO_ROOT=%SCRIPT_DIR%..\..\..\"
set "SDK_ROOT="

for /d %%D in ("%REPO_ROOT%VolcEngineRTC_Windows_*") do (
    if exist "%%~fD\VolcEngineRTC\include\bytertc_engine.h" (
        set "SDK_ROOT=%%~fD\VolcEngineRTC"
        goto sdk_found
    )
)

echo VolcEngineRTC Windows SDK not found under %REPO_ROOT%
exit /b 1

:sdk_found
set "VCVARS="
if exist "C:\PROGRA~2\MICROS~3\2022\BuildTools\VC\Auxiliary\Build\vcvars64.bat" set "VCVARS=C:\PROGRA~2\MICROS~3\2022\BuildTools\VC\Auxiliary\Build\vcvars64.bat"
if not defined VCVARS if exist "C:\Program Files (x86)\Microsoft Visual Studio\2022\BuildTools\VC\Auxiliary\Build\vcvars64.bat" set "VCVARS=C:\Program Files (x86)\Microsoft Visual Studio\2022\BuildTools\VC\Auxiliary\Build\vcvars64.bat"
if not defined VCVARS if exist "C:\Program Files\Microsoft Visual Studio\2022\Community\VC\Auxiliary\Build\vcvars64.bat" set "VCVARS=C:\Program Files\Microsoft Visual Studio\2022\Community\VC\Auxiliary\Build\vcvars64.bat"

if not defined VCVARS (
    echo vcvars64.bat not found from Visual Studio Build Tools
    exit /b 1
)

call "%VCVARS%" || exit /b 1

cl /nologo /DWIN32 /std:c++17 /EHsc /I"%SDK_ROOT%\include" "%SCRIPT_DIR%rtc_helper.cpp" /link /LIBPATH:"%SDK_ROOT%\lib\x64" VolcEngineRTC.lib /OUT:"%SCRIPT_DIR%rtc_helper.exe"
if errorlevel 1 exit /b %errorlevel%

echo Built %SCRIPT_DIR%rtc_helper.exe
