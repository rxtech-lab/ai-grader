[CmdletBinding()]
param([switch]$ApplyUpgrade, [string]$Package)
$ErrorActionPreference = 'Stop'
Import-Module Appx -UseWindowsPowerShell
if ($ApplyUpgrade) {
    $before = Get-AppxPackage RxLab.AIGrader
    Add-AppxPackage -Path $Package
    $after = Get-AppxPackage RxLab.AIGrader
    if (!$before -or [Version]$after.Version -le [Version]$before.Version) { throw 'The signed package did not upgrade the populated prior installation.' }
    Write-Output "Upgraded the populated Windows installation from $($before.Version) to $($after.Version)."
    return
}
$root = Split-Path $PSScriptRoot
$work = Join-Path ([IO.Path]::GetTempPath()) ("grader-native-proof-" + [guid]::NewGuid())
New-Item $work -ItemType Directory | Out-Null
try {
    if (!(Get-AppxPackage RxLab.AIGrader)) { throw 'Install the production x64 test package first.' }
    $installed = Get-AppxPackage RxLab.AIGrader
    $upgraded = Join-Path $work 'package'
    & "$PSScriptRoot/build-windows.ps1" -RecoveryTest -Output $upgraded
    $env:GRADER_WINDOWS_UPGRADE = (Get-ChildItem $upgraded -Filter '*.msix').FullName
    $browser = Join-Path $work 'browser'
    npm install --prefix $browser --no-save playwright@1.60.0 esbuild
    if ($LASTEXITCODE) { throw 'Could not install browser verification tools.' }
    & "$browser/node_modules/.bin/esbuild.cmd" "$root/web/src/api/passkeys.ts" --bundle --format=esm "--outfile=$work/client.js"
    if ($LASTEXITCODE) { throw 'Could not build verification client.' }
    $env:PLAYWRIGHT_MODULE = Join-Path $browser 'node_modules/playwright'
    node "$root/internal/passkey/testdata/packaged.cjs" $work "$($installed.PackageFamilyName)!Grader"
    if ($LASTEXITCODE) { throw 'Installed Windows recovery test failed.' }
} finally { Remove-Item $work -Recurse -Force }
