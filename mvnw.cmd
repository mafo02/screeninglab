@echo off
setlocal
set "REPOSITORY_ROOT=%~dp0"
call "%REPOSITORY_ROOT%screening-nodes\java\mvnw.cmd" %*
exit /b %ERRORLEVEL%
