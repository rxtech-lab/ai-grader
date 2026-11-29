[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
Import-Module Appx -UseWindowsPowerShell
$root = Split-Path $PSScriptRoot
$work = Join-Path ([IO.Path]::GetTempPath()) ("grader-native-proof-" + [guid]::NewGuid())
New-Item $work -ItemType Directory | Out-Null
try {
    if (!(Get-AppxPackage RxLab.AIGrader)) { throw 'Install the production x64 test package first.' }
    $installed = Get-AppxPackage RxLab.AIGrader
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $zip=[IO.Compression.ZipFile]::OpenRead((Get-ChildItem "$root/dist/windows" -Filter '*.msix').FullName)
    try { [IO.Compression.ZipFileExtensions]::ExtractToFile($zip.GetEntry('grader-service.exe'),(Join-Path $work 'original-service.exe')) } finally { $zip.Dispose() }
    $upgraded = Join-Path $work 'package'
    & "$PSScriptRoot/build-windows.ps1" -RecoveryTest -Output $upgraded
    Add-AppxPackage (Get-ChildItem $upgraded -Filter '*.msix').FullName
    $current = Get-AppxPackage RxLab.AIGrader
    if ([Version]$current.Version -le [Version]$installed.Version) { throw 'The recovery test package failed to upgrade the installed version.' }
    $browser = Join-Path $work 'browser'
    npm install --prefix $browser --no-save playwright@1.60.0 esbuild
    if ($LASTEXITCODE) { throw 'Could not install browser verification tools.' }
    & "$browser/node_modules/.bin/esbuild.cmd" "$root/web/src/api/passkeys.ts" --bundle --format=esm "--outfile=$work/client.js"
    if ($LASTEXITCODE) { throw 'Could not build verification client.' }
    $env:PLAYWRIGHT_MODULE = Join-Path $browser 'node_modules/playwright'
    node "$root/internal/passkey/testdata/packaged.cjs" $work "$($current.PackageFamilyName)!Grader" (Join-Path $work 'original-service.exe')
    if ($LASTEXITCODE) { throw 'Installed Windows recovery test failed.' }
} finally { Remove-Item $work -Recurse -Force }
