param(
    [switch]$NoShortcut,
    [switch]$SilentShortcut,
    [string]$Configuration = "Release"
)

$ErrorActionPreference = "Stop"

# Ensure stale MSBuildSDKsPath from outer shells does not break dotnet SDK resolution.
Remove-Item Env:MSBuildSDKsPath -ErrorAction SilentlyContinue

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..\..")).Path
$hubProj = Join-Path $repoRoot "dotnet\src\Sumika.Hub\Sumika.Hub.csproj"
$publishDir = Join-Path $repoRoot "dotnet\publish\Sumika.Hub"
$exePath = Join-Path $publishDir "Sumika.Hub.exe"

Write-Host "[1/2] Publishing Sumika.Hub ($Configuration) -> $publishDir"
dotnet publish $hubProj -c $Configuration -o $publishDir -v:m
if ($LASTEXITCODE -ne 0) {
    throw "dotnet publish failed with exit code $LASTEXITCODE"
}

if (-not (Test-Path $exePath)) {
    throw "Expected executable not found: $exePath"
}

if (-not $NoShortcut) {
    $desktop = [Environment]::GetFolderPath("Desktop")
    $lnkPath = Join-Path $desktop "Sumika Hub.lnk"
    Write-Host "[2/2] Creating desktop shortcut -> $lnkPath"

    $wsh = New-Object -ComObject WScript.Shell
    $shortcut = $wsh.CreateShortcut($lnkPath)
    $shortcut.TargetPath = $exePath
    $shortcut.WorkingDirectory = $repoRoot
    $shortcut.Arguments = $(if ($SilentShortcut) { "--silent" } else { "" })
    $shortcut.Description = "Sumika Hub"
    $shortcut.IconLocation = "$exePath,0"
    $shortcut.Save()
    [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($shortcut)
    [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($wsh)
    Write-Host "Shortcut created: $lnkPath"
} else {
    Write-Host "[2/2] Skipped desktop shortcut creation (-NoShortcut)."
}

Write-Host "Done: $exePath"
