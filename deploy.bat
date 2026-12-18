@echo off
setlocal EnableExtensions
title Nineyin Deploy

rem ============================================================
rem  Nine Yin Go server deploy script.
rem
rem  Steps:
rem    [1] Load NINEYIN_SERVER_ROOT from env.server
rem        (an already-defined environment variable takes priority)
rem    [2] Copy build\* into the target bin\, overwriting existing files
rem        (2026-11-18: target runs the bin\ layout - start-server.bat
rem        expects bin\game_solo.exe / bin\game_lister.exe, inis already
rem        live there; exes no longer land in the target root)
rem    [3] Copy server-cmd\* into the target root only when missing,
rem        so local edits on the target side survive redeploys
rem    [4] Mirror the scripts\ tree (host + module\{combat,neigong,...})
rem        into the target, overwriting - Lua logic ships with the exe
rem        (2026-11-08: F: deploy was missing scripts\module\combat\
rem        formula.lua and the combat engine silently fell back)
rem        Then copy testdata\ini\Skill\*.xml into the target
rem        Res\ini\skill\, overwriting - the hit-control tables
rem        (ControlKind / HitEffect_Override / Skill_HitEffect) are read
rem        from there; loose files win over the packed .rep layers
rem        Then copy testdata\ini\Faculty\*.xml into the target
rem        Res\ini\faculty\ the same way (PlaceSpeedAdd.xml - fengshui
rem        place speed bonus table; internal/placedata reads it)
rem        Then mirror testdata\ini\rule\* (subdirs included) into the
rem        target Res\ini\rule\, overwrite - the rule tables
rem        (RoleSpeed / FightAttribute / pk / chat / post + per-system
rem        files; internal/rule reads them, tools/rulegen keeps them in sync)
rem    [5] Create env.server in the target root with default values
rem        when missing (existing file is never touched)
rem    [6] Run sql-replay.exe from the target root against MySQL to apply
rem        pending migrations idempotently (embedded migration set,
rem        sql_replay_ledger guarded; a failed replay stops the deploy)
rem
rem  Usage: deploy.bat
rem    Run build.bat first; this script ships what is in build\ and scripts\.
rem ============================================================

cd /d "%~dp0"

rem ---------- [1/6] Load NINEYIN_SERVER_ROOT from env.server ----------
if defined NINEYIN_SERVER_ROOT goto root_loaded
if not exist "env.server" (
    echo [ERROR] NINEYIN_SERVER_ROOT is not defined and env.server was not found.
    echo         Copy env.server.default to env.server and fill in the target path.
    call :close_countdown
    exit /b 1
)
rem Execute only the lines that start with "set " so comments (::) are skipped.
for /f "usebackq delims=" %%L in (`findstr /b /l /c:"set " "env.server"`) do call %%L
:root_loaded
if not defined NINEYIN_SERVER_ROOT (
    echo [ERROR] NINEYIN_SERVER_ROOT is not set in env.server.
    call :close_countdown
    exit /b 1
)
if not exist "%NINEYIN_SERVER_ROOT%" (
    echo [ERROR] Target folder does not exist: %NINEYIN_SERVER_ROOT%
    echo         Check NINEYIN_SERVER_ROOT in env.server.
    call :close_countdown
    exit /b 1
)

echo ==========================================
echo   Nine Yin Go server deploy
echo ==========================================
echo   Target : %NINEYIN_SERVER_ROOT%
echo ==========================================
echo.

rem ---------- [2/6] build\* -> target bin\, overwrite ----------
echo [2/6] Deploying build\* to bin\ (overwrite)...
if not exist "build\*" (
    echo [ERROR] build\ is empty. Run build.bat first.
    call :close_countdown
    exit /b 1
)
if not exist "%NINEYIN_SERVER_ROOT%\bin" mkdir "%NINEYIN_SERVER_ROOT%\bin"
set /a BUILD_N=0
for %%f in ("%~dp0build\*") do (
    call :deploy_build_file "%%~ff" "%%~nxf"
    if errorlevel 1 goto deploy_fail
    set /a BUILD_N+=1
)

rem ---------- [3/6] server-cmd\* -> target, only if missing ----------
echo [3/6] Deploying server-cmd\* (skip existing)...
set /a CMD_NEW=0
set /a CMD_SKIP=0
for %%f in ("%~dp0server-cmd\*") do (
    call :deploy_cmd_file "%%~ff" "%%~nxf"
    if errorlevel 1 goto deploy_fail
)

rem ---------- [4/6] scripts\ tree -> target, overwrite ----------
echo [4/6] Deploying scripts\ tree (overwrite)...
set /a SCRIPT_N=0
if exist "%~dp0scripts" (
    for /f "delims=" %%f in ('dir /s /b /a:-d "%~dp0scripts" 2^>nul') do set /a SCRIPT_N+=1
    rem /h: hidden/system files must ship too, /e: all subdirs, /y: overwrite, /i: dest is a dir
    xcopy /e /h /y /i "%~dp0scripts\*" "%NINEYIN_SERVER_ROOT%\scripts\" >nul
    if errorlevel 2 (
        echo [ERROR] Failed to mirror scripts\ into the target.
        goto deploy_fail
    )
    echo   [scripts] tree mirrored ^(existing overwritten^)
) else (
    echo   [scripts] repo has no scripts\ tree - skipped
)

rem   hit-control tables: testdata\ini\Skill\*.xml -> target Res\ini\skill\, overwrite
rem   (read from the data root at run time; loose files win over packed .rep layers)
set /a TABLE_N=0
if exist "%~dp0testdata\ini\Skill\" (
    if not exist "%NINEYIN_SERVER_ROOT%\Res\ini\skill" mkdir "%NINEYIN_SERVER_ROOT%\Res\ini\skill"
    for %%f in ("%~dp0testdata\ini\Skill\*.xml") do (
        copy /y "%%~ff" "%NINEYIN_SERVER_ROOT%\Res\ini\skill\" >nul
        if errorlevel 1 (
            echo [ERROR] Failed to copy hit-control table %%~nxf.
            goto deploy_fail
        )
        set /a TABLE_N+=1
        echo   [tables] %%~nxf ^(overwrite^)
    )
) else (
    echo   [tables] repo has no testdata\ini\Skill - skipped
)
rem   faculty tables: testdata\ini\Faculty\*.xml -> target Res\ini\faculty\, overwrite
rem   (PlaceSpeedAdd.xml: fengshui place speed bonus; same loose-file-wins rule)
set /a FACULTY_N=0
if exist "%~dp0testdata\ini\Faculty\" (
    if not exist "%NINEYIN_SERVER_ROOT%\Res\ini\faculty" mkdir "%NINEYIN_SERVER_ROOT%\Res\ini\faculty"
    for %%f in ("%~dp0testdata\ini\Faculty\*.xml") do (
        copy /y "%%~ff" "%NINEYIN_SERVER_ROOT%\Res\ini\faculty\" >nul
        if errorlevel 1 (
            echo [ERROR] Failed to copy faculty table %%~nxf.
            goto deploy_fail
        )
        set /a FACULTY_N+=1
        echo   [tables] %%~nxf ^(overwrite^)
    )
) else (
    echo   [tables] repo has no testdata\ini\Faculty - skipped
)
rem   rule tables: testdata\ini\rule\* -> target Res\ini\rule\, overwrite, subdirs included
rem   (RoleSpeed / FightAttribute / pk / chat / post + per-system files; internal/rule reads them)
set /a RULE_N=0
if exist "%~dp0testdata\ini\rule\" (
    if not exist "%NINEYIN_SERVER_ROOT%\Res\ini\rule" mkdir "%NINEYIN_SERVER_ROOT%\Res\ini\rule"
    xcopy /e /i /y /q "%~dp0testdata\ini\rule\*" "%NINEYIN_SERVER_ROOT%\Res\ini\rule\" >nul
    if errorlevel 2 (
        echo [ERROR] Failed to mirror ini\rule into the target.
        goto deploy_fail
    )
    for /f %%c in ('dir /s /b /a:-d "%~dp0testdata\ini\rule" 2^>nul ^| %SystemRoot%\System32\find.exe /c /v ""') do set /a RULE_N=%%c
    echo   [tables] ini\rule mirrored - overwrite
) else (
    echo   [tables] repo has no testdata\ini\rule - skipped
)
if defined NINEYIN_DATA_ROOT echo   [tables] NOTE NINEYIN_DATA_ROOT=%NINEYIN_DATA_ROOT% - tables must sit under that root

rem ---------- [5/6] env.server -> create with defaults if missing ----------
echo [5/6] Checking env.server...
if exist "%NINEYIN_SERVER_ROOT%\env.server" (
    echo   [env.server] exists, left untouched
    goto env_server_done
)
>"%NINEYIN_SERVER_ROOT%\env.server" echo :: Local config generated by deploy.bat - edit freely, deploys never overwrite.
>>"%NINEYIN_SERVER_ROOT%\env.server" echo set "NINEYIN_SERVER_ROOT=%NINEYIN_SERVER_ROOT%"
>>"%NINEYIN_SERVER_ROOT%\env.server" echo set "NINEYIN_MYSQL_DSN=nineyin:nineyin123@tcp(127.0.0.1:3306)/nineyin"
echo   [env.server] created with defaults ^(loaded by start-9yin.bat^)
:env_server_done

rem ---------- [6/6] sql-replay: roll pending SQL migrations into MySQL ----------
echo [6/6] Running sql-replay against MySQL...
if not exist "%NINEYIN_SERVER_ROOT%\sql-replay.exe" (
    echo   [WARN] sql-replay.exe missing in target - run build.bat again. Migrations were NOT applied.
    goto sql_done
)
rem -embedded: use the migration set compiled into the exe - the target root
rem has no migrations dir. DSN priority inside the tool: NINEYIN_MYSQL_DSN
rem env var, then the -env file passed below.
"%NINEYIN_SERVER_ROOT%\sql-replay.exe" -embedded -env "%NINEYIN_SERVER_ROOT%\env.server" -timeout 10m
if errorlevel 1 (
    echo [ERROR] SQL migration replay failed. Files were deployed, but fix MySQL
    echo         or the DSN before starting the server - see sql-replay output above.
    call :close_countdown
    exit /b 1
)
:sql_done

echo.
echo ==========================================
echo Deploy finished.
echo   build     : %BUILD_N% file(s) copied to bin\ (existing overwritten)
echo   server-cmd: %CMD_NEW% added, %CMD_SKIP% skipped (already present)
echo   scripts   : %SCRIPT_N% file(s) mirrored (existing overwritten)
echo   tables    : %TABLE_N% file(s) copied to Res\ini\skill\ (existing overwritten)
echo   rule      : %RULE_N% file(s) mirrored to Res\ini\rule\ (existing overwritten)
echo   Target    : %NINEYIN_SERVER_ROOT%
echo   Start with: %NINEYIN_SERVER_ROOT%\start-9yin.bat
echo ==========================================

endlocal
exit /b 0

:deploy_fail
echo.
echo [ERROR] Deploy aborted.
call :close_countdown
exit /b 1

rem ================= helpers =================

rem Wait 15s so the error above can be read, then return so the caller can
rem exit. timeout shows a live countdown; any keypress skips the wait.
rem (The window itself auto-closes only when the bat was double-clicked.)
:close_countdown
echo Closing in 15 seconds - press any key to close now...
timeout /t 15
exit /b 0

rem Copy one build artifact into the target bin\, overwriting.
:deploy_build_file
rem .ini configs are NOT deployed - bin side is the single source
rem of truth (embedded snapshots release only when missing).
if not exist "%~1" exit /b 0
if /i "%~x1"==".ini" (
    echo   [build] %~2 - config, not synced
    exit /b 0
)
if exist "%NINEYIN_SERVER_ROOT%\bin\%~2" (set "TAG=overwrite") else set "TAG=new"
copy /y "%~1" "%NINEYIN_SERVER_ROOT%\bin\" >nul
if errorlevel 1 (
    echo [ERROR] Failed to copy %~2. If the server exe is running, close it first.
    exit /b 1
)
echo   [build] %~2 (%TAG%)
exit /b 0

rem Copy one launcher script into the target root only when missing.
:deploy_cmd_file
if not exist "%~1" exit /b 0
if exist "%NINEYIN_SERVER_ROOT%\%~2" (
    echo   [server-cmd] %~2 - exists, skipped
    set /a CMD_SKIP+=1
    exit /b 0
)
copy /y "%~1" "%NINEYIN_SERVER_ROOT%\" >nul
if errorlevel 1 (
    echo [ERROR] Failed to copy %~2.
    exit /b 1
)
echo   [server-cmd] %~2 - copied
set /a CMD_NEW+=1
exit /b 0
