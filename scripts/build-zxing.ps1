<#
    Builds zxing-cpp as a static library for the `zxingcpp` Go build tag
    (scripts\build.ps1 calls this by default; CI does the same before it builds).

    WHY A SUBMODULE AND A LOCAL BUILD INSTEAD OF A PACKAGED LIBRARY: there is no vcpkg port
    for zxing-cpp, and a prebuilt .a would have to match this machine's GCC minor version or
    the link fails on C++ ABI symbols. Building from the pinned submodule takes ~10s and can
    never drift from the version the cgo shim was written against.

    WHY THESE FLAGS:
      -DBUILD_SHARED_LIBS=OFF  one .a, so the exe stays a single file (no libZXing.dll).
      -DZXING_C_API=ON         the C entry points the shim calls (ZXingC.h). Default ON,
                               stated anyway because the shim stops working without it.
      -DZXING_WRITERS=OFF      we only read barcodes; drops the encoder backends.
      -DZXING_EXAMPLES=OFF etc.  nothing but the core library gets compiled.
      -DCOMPILER_KNOWS_Os=OFF  zxing-cpp recompiles ~20 of its translation units with -Os in
                               Release to save a few tens of kB. With WinLibs GCC 16.1 that is
                               fatal: -Os emits an out-of-line call to
                               std::string::basic_string(std::string&&)'s "C4" constructor
                               variant, and libstdc++.a in that package ships no C4 symbol, so
                               the link dies with "undefined reference". Measured here: without
                               the -Os pass the library is 2,487,634 bytes instead of 2,273,870
                               and the QR decode time on a 3840x2160 frame stayed at 18ms.
                               The cache variable is the flag zxing-cpp's own CMakeLists checks
                               (core/CMakeLists.txt, "if(COMPILER_KNOWS_Os)"), so this disables
                               that pass without touching the submodule.

    Usage (from anywhere):
        powershell -ExecutionPolicy Bypass -File scripts\build-zxing.ps1
        powershell -ExecutionPolicy Bypass -File scripts\build-zxing.ps1 -Clean

    Output: external\zxing-build\core\libZXing.a. The build directory sits next to the
    submodule checkout, never inside it, so `git submodule update` cannot wipe it and the
    submodule stays clean. It is gitignored (.gitignore).
#>

param(
    [switch]$Clean
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$src = Join-Path $root "external\zxing-cpp"
$out = Join-Path $root "external\zxing-build"
$lib = Join-Path $out "core\libZXing.a"

if (-not (Test-Path -LiteralPath (Join-Path $src "CMakeLists.txt"))) {
    Write-Host "Missing the zxing-cpp checkout in external\zxing-cpp."
    Write-Host "Run: git submodule update --init --depth 1 external/zxing-cpp"
    exit 1
}

foreach ($tool in "cmake", "ninja", "g++") {
    if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) {
        Write-Host "No '$tool' on PATH. The native QR library needs a MinGW-w64 / CMake / Ninja toolchain."
        Write-Host "Skip this path by building with scripts\build.ps1 -NoZxing."
        exit 1
    }
}

if ($Clean -and (Test-Path -LiteralPath $out)) {
    Remove-Item -LiteralPath $out -Recurse -Force
    Write-Host "Removed $out"
}

New-Item -ItemType Directory -Force -Path $out | Out-Null

$configure = @(
    "-S", $src, "-B", $out, "-G", "Ninja",
    "-DCMAKE_BUILD_TYPE=Release",
    "-DBUILD_SHARED_LIBS=OFF",
    "-DZXING_READERS=ON",
    "-DZXING_WRITERS=OFF",
    "-DZXING_C_API=ON",
    "-DZXING_EXAMPLES=OFF",
    "-DZXING_UNIT_TESTS=OFF",
    "-DZXING_BLACKBOX_TESTS=OFF",
    "-DZXING_DOXYGEN=OFF",
    "-DCOMPILER_KNOWS_Os=OFF"
)

# cgo needs the generated Version.h (core/src/BarcodeFormat.h includes it), which only exists
# after a configure step, so the build below is always run against a configured tree.
$ErrorActionPreference = "Continue"
& cmake @configure
$rc = $LASTEXITCODE
if ($rc -ne 0) {
    Write-Host "cmake configure failed (exit code $rc)."
    exit $rc
}
& cmake --build $out --target ZXing
$rc = $LASTEXITCODE
$ErrorActionPreference = "Stop"
if ($rc -ne 0) {
    Write-Host "cmake --build failed (exit code $rc)."
    exit $rc
}

if (-not (Test-Path -LiteralPath $lib)) {
    Write-Host "Build reported success but $lib is not there."
    exit 1
}
$info = Get-Item $lib
Write-Host ("Static library: {0}  {1:N0} bytes" -f $info.FullName, $info.Length)
