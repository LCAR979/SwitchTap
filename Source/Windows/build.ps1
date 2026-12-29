$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot
# No C macros or includes in the resource file. Use type instead of requiring GCC.
$env:GO111MODULE = "off"
$env:GOTOOLCHAIN = "local"
windres --preprocessor=cmd.exe --preprocessor-arg=/c --preprocessor-arg=type --target=pe-x86-64 -i SwitchTap.rc -o display_windows_amd64.syso -O coff
if ($LASTEXITCODE) {exit $LASTEXITCODE}
go test .
if ($LASTEXITCODE) {exit $LASTEXITCODE}
go build -buildvcs=false -trimpath -ldflags "-s -w -H windowsgui" -o SwitchTap.exe .
exit $LASTEXITCODE
