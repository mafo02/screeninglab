@echo off
setlocal
set "REPOSITORY_ROOT=%~dp0"
pushd "%REPOSITORY_ROOT%screening-nodes\java"
call "%REPOSITORY_ROOT%screening-nodes\java\mvnw.cmd" %*
set "MAVEN_EXIT_CODE=%ERRORLEVEL%"
popd
exit /b %MAVEN_EXIT_CODE%
