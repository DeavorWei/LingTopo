@echo off
setlocal EnableExtensions DisableDelayedExpansion

pushd "%~dp0" || exit /b 1

echo ==^> [1/3] Building Vue 3 + TypeScript + AntV X6 Frontend...
pushd web || goto :fail
call npm run build
if errorlevel 1 (
    popd
    goto :fail
)
popd

if not exist "web\dist\.gitkeep" (
    if not exist "web\dist" mkdir "web\dist"
    type nul > "web\dist\.gitkeep" || goto :fail
)

echo ==^> [2/3] Running Go static analysis ^(go vet^)...
set "CGO_ENABLED=0"
go vet ./...
if errorlevel 1 goto :fail

echo ==^> [3/3] Compiling single-binary lingtopo.exe ^(CGO_ENABLED=0^)...
go build -trimpath -ldflags="-s -w" -o "lingtopo.exe" ./cmd/lingtopo
if errorlevel 1 goto :fail

for %%F in ("lingtopo.exe") do set "sizeBytes=%%~zF"
set /a whole=sizeBytes/1048576
set /a frac=((sizeBytes %% 1048576)*100 + 524288)/1048576
if %frac% GEQ 100 (
    set /a whole+=1
    set /a frac=0
)
if %frac% LSS 10 set "frac=0%frac%"
echo ==^> Build succeeded: lingtopo.exe (%whole%.%frac% MB)

popd
endlocal
exit /b 0

:fail
echo ==^> Build failed.
popd
endlocal
exit /b 1
