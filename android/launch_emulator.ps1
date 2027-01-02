param(
    [string]$AvdName = "gbf_pixel_api34",
    [int]$ProxyPort = 7897,
    [string]$SdkRoot = "C:\Android\Sdk"
)

$emulator = Join-Path $SdkRoot "emulator\emulator.exe"
$adb = Join-Path $SdkRoot "platform-tools\adb.exe"
$env:ANDROID_HOME = $SdkRoot
$env:ANDROID_SDK_ROOT = $SdkRoot

$args = @("-avd", $AvdName, "-gpu", "host", "-no-boot-anim")
Start-Process -FilePath $emulator -ArgumentList $args
Write-Host "Launched Android Emulator AVD: $AvdName" -ForegroundColor Green

if ($ProxyPort -gt 0) {
    Write-Host "Waiting for emulator to apply ADB reverse proxy (127.0.0.1:$ProxyPort)..." -ForegroundColor Cyan
    & $adb wait-for-device
    & $adb -e reverse "tcp:$ProxyPort" "tcp:$ProxyPort"
    & $adb -e shell settings put global http_proxy "127.0.0.1:$ProxyPort"
    & $adb -e shell settings put global global_http_proxy_exclusion_list "127.0.0.1,localhost"
    Write-Host "Proxy active inside emulator (local Tarou 127.0.0.1 excluded)." -ForegroundColor Green
}
