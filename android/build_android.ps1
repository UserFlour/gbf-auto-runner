param(
    [ValidateSet("debug", "release")]
    [string]$BuildType = "debug",
    [string]$Targets = "android/arm64",
    [string]$SdkRoot = $(if ($env:ANDROID_HOME) { $env:ANDROID_HOME } else { "C:\Android\Sdk" })
)

$ErrorActionPreference = "Stop"

$repoRoot = Split-Path -Parent $PSScriptRoot
$androidDir = $PSScriptRoot
$libsDir = Join-Path $androidDir "app\libs"
New-Item -ItemType Directory -Force -Path $libsDir | Out-Null

# Locate JDK 17+
if (-not $env:JAVA_HOME) {
    $jdk = Get-ChildItem "C:\Program Files\Eclipse Adoptium", "C:\Program Files\Java" -Directory -ErrorAction SilentlyContinue |
        Where-Object { $_.Name -match "jdk-17|jdk-21" } | Select-Object -First 1
    if ($jdk) { $env:JAVA_HOME = $jdk.FullName }
}
if (-not $env:JAVA_HOME) { throw "JAVA_HOME not found. Install JDK 17+ first." }

$env:ANDROID_HOME = $SdkRoot
$env:ANDROID_SDK_ROOT = $SdkRoot
$ndkDir = Get-ChildItem (Join-Path $SdkRoot "ndk") -Directory -ErrorAction SilentlyContinue | Sort-Object Name -Descending | Select-Object -First 1
if (-not $ndkDir) { throw "Android NDK not found under $SdkRoot\ndk" }
$env:ANDROID_NDK_HOME = $ndkDir.FullName

$goPathBin = Join-Path (go env GOPATH) "bin"
$env:PATH = "$env:JAVA_HOME\bin;C:\Program Files\Go\bin;$goPathBin;$env:PATH"

Write-Host "==> 1/2 Building Go core AAR ($Targets)..." -ForegroundColor Cyan
Push-Location $repoRoot
try {
    gomobile bind -v -target=$Targets -androidapi 26 -ldflags="-s -w" -o (Join-Path $libsDir "gbfcore.aar") ./mobile
    if ($LASTEXITCODE -ne 0) { throw "gomobile bind failed with exit code $LASTEXITCODE" }
} finally {
    Pop-Location
}

Write-Host "==> 2/2 Building Android APK ($BuildType)..." -ForegroundColor Cyan
$task = if ($BuildType -eq "release") { "assembleRelease" } else { "assembleDebug" }
Push-Location $androidDir
try {
    $gradleCmd = if (Test-Path ".\gradlew.bat") { ".\gradlew.bat" } else { "gradle" }
    & $gradleCmd $task --no-daemon
    if ($LASTEXITCODE -ne 0) { throw "Gradle $task failed with exit code $LASTEXITCODE" }
} finally {
    Pop-Location
}

$apkDir = Join-Path $androidDir "app\build\outputs\apk\$BuildType"
Get-ChildItem $apkDir -Filter "*.apk" | Select-Object FullName, Length, LastWriteTime
