<#
    Checks a built exe's import table: it must not need anything except Windows itself.

    WHY THIS IS A STEP AND NOT AN ASSUMPTION: the whole point of building zxing-cpp statically
    is that the release stays one double-clickable file. A link flag left out (libstdc++,
    libwinpthread) does not fail the build - it produces an exe that starts on the build machine,
    where those DLLs are on PATH, and dies with "code execution lost"/"missing DLL" on a user's
    machine. This is the only thing that tells those two builds apart.

    -ExpectNative adds the other direction: proof the native reader is in there at all. A build
    tag that quietly resolved to the stub package would otherwise ship as a "zxing build".

    Usage (from anywhere):
        powershell -ExecutionPolicy Bypass -File scripts\check-imports.ps1
        powershell -ExecutionPolicy Bypass -File scripts\check-imports.ps1 -Exe build\bin\download2.exe -ExpectNative
#>

param(
    [string]$Exe = "",
    [switch]$ExpectNative
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
if ($Exe -eq "") { $Exe = Join-Path $root "build\bin\download2.exe" }

if (-not (Test-Path -LiteralPath $Exe)) {
    Write-Host "No exe to check at: $Exe"
    exit 1
}
if (-not (Get-Command objdump -ErrorAction SilentlyContinue)) {
    Write-Host "No objdump on PATH, so the import table cannot be read."
    Write-Host "Install binutils (ships with WinLibs/MSYS2) or run this check on the CI windows image."
    exit 1
}

$ErrorActionPreference = "Continue"
$raw = & objdump -p $Exe 2>$null
$rc = $LASTEXITCODE
$ErrorActionPreference = "Stop"
if ($rc -ne 0) {
    Write-Host "objdump failed on $Exe (exit code $rc)."
    exit $rc
}

$dlls = @()
foreach ($line in $raw) {
    if ($line -match '^\s*DLL Name:\s*(.+?)\s*$') { $dlls += $matches[1].ToLower() }
}
$dlls = $dlls | Sort-Object -Unique
if ($dlls.Count -eq 0) {
    Write-Host "Read no DLL imports from $Exe - a Windows GUI binary always has at least kernel32."
    exit 1
}

Write-Host "Imports of $(Split-Path -Leaf $Exe):"
$dlls | ForEach-Object { Write-Host "  $_" }

# kernel32 is what the pure-Go build needs; the api-ms-win-crt-* set is the UCRT, part of
# Windows 10/11 (and of the WebView2 Runtime this app already requires). Anything else would
# have to be shipped next to the exe, which is what static linking was supposed to avoid.
$bad = $dlls | Where-Object { $_ -notmatch '^kernel32\.dll$' -and $_ -notmatch '^api-ms-win-crt(-[a-z0-9]+)*\.dll$' }
if ($bad) {
    Write-Host "These are not system DLLs - the exe would need them next to it:"
    $bad | ForEach-Object { Write-Host "  $_" }
    exit 1
}

if ($ExpectNative) {
    # cgo + the static C++ runtime always pulls the UCRT shims in; a kernel32-only exe is the
    # stub build that -NoZxing produces, so this is what catches a tag silently falling back.
    if (-not ($dlls | Where-Object { $_ -match '^api-ms-win-crt-heap' })) {
        Write-Host "-ExpectNative, but no UCRT imports: the native zxing-cpp reader is not linked in."
        exit 1
    }
}

Write-Host "Import check passed ($($dlls.Count) DLLs, all part of Windows)."
