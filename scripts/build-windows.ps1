[CmdletBinding()]
param([string]$Output, [string]$BuildRecord, [string]$CertificateThumbprint, [switch]$RecoveryTest)
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot
if (!$Output) { $Output = Join-Path $root 'dist/windows' }
$Output = [IO.Path]::GetFullPath($Output)
New-Item $Output -ItemType Directory -Force | Out-Null
$scratch = Join-Path ([IO.Path]::GetTempPath()) ("grader-msix-" + [guid]::NewGuid())
New-Item $scratch -ItemType Directory | Out-Null
function Check([string]$action) { if ($LASTEXITCODE -ne 0) { throw "$action failed ($LASTEXITCODE)" } }
Push-Location $root
try {
    Push-Location web
    try { npm ci; Check 'Install browser dependencies'; npm run build; Check 'Build browser' }
    finally { Pop-Location }
    if (!$BuildRecord) {
        $BuildRecord = Join-Path $scratch 'record.json'
        python scripts/local-build-record.py | Set-Content $BuildRecord -Encoding utf8NoBOM
        Check 'Read build record'
    }
    $build = [long](Get-Content $BuildRecord -Raw | ConvertFrom-Json).build
    if ($RecoveryTest) { $build++ }
    if ($build -lt 0 -or $build -ge 281474976710656) { throw 'Build counter exceeds the MSIX version range.' }
    $version = "1.$(($build -shr 32) -band 65535).$(($build -shr 16) -band 65535).$($build -band 65535)"
    $service = Join-Path $scratch 'grader-service.exe'
    $gitBash = Join-Path (Split-Path (Split-Path (Get-Command git).Source)) 'bin/bash.exe'
    if ($RecoveryTest) { go build -tags grader_fault_test -o $service ./internal/passkey/testdata/probe }
    else {
        $previous = $env:GRADER_WEB_BUILT
        try { $env:GRADER_WEB_BUILT = '1'; & $gitBash scripts/build-service.sh windows amd64 $service $BuildRecord }
        finally { $env:GRADER_WEB_BUILT = $previous }
    }
    Check 'Build Windows grading service'
    foreach ($name in 'AiGrader.App','AiGrader.Core') {
        $dest = Join-Path $scratch $name
        New-Item $dest -ItemType Directory | Out-Null
        Get-ChildItem (Join-Path windows $name) -Exclude 'bin','obj','AppPackages' | Copy-Item -Destination $dest -Recurse
    }
    if ($RecoveryTest) { Copy-Item 'internal/passkey/testdata/WindowVerification.cs' (Join-Path $scratch 'AiGrader.App') }
    $manifest = Join-Path $scratch 'AiGrader.App/Package.appxmanifest'
    [xml]$xml = Get-Content $manifest -Raw
    $xml.Package.Identity.Version = $version
    $xml.Save($manifest)
    $publisher = $xml.Package.Identity.Publisher
    if (!$CertificateThumbprint) {
        $cert = Get-ChildItem Cert:/CurrentUser/My -CodeSigningCert | Where-Object { $_.Subject -eq $publisher -and $_.HasPrivateKey -and $_.NotAfter -gt (Get-Date) } | Select-Object -First 1
        if (!$cert) { $cert = New-SelfSignedCertificate -Type CodeSigningCert -Subject $publisher -CertStoreLocation Cert:/CurrentUser/My -KeyUsage DigitalSignature -KeyExportPolicy NonExportable }
    } else { $cert = Get-Item "Cert:/CurrentUser/My/$CertificateThumbprint" }
    if ($cert.Subject -ne $publisher) { throw 'The certificate subject must match the prototype package publisher.' }
    $packageDir = Join-Path $scratch 'packages'
    $project = Join-Path $scratch 'AiGrader.App/AiGrader.App.csproj'
    msbuild $project /restore /m /p:Configuration=Release /p:Platform=x64 /p:AppxBundle=Never /p:GenerateAppxPackageOnBuild=true /p:UapAppxPackageBuildMode=SideloadOnly /p:AppxPackageSigningEnabled=true "/p:PackageCertificateThumbprint=$($cert.Thumbprint)" "/p:GraderServicePath=$service" "/p:AppxPackageDir=$packageDir/"
    Check 'Build and sign MSIX'
    $package = @(Get-ChildItem $packageDir -Filter '*.msix' -Recurse | Where-Object { $_.Name -notmatch 'Dependencies' })
    if ($package.Count -ne 1) { throw "Expected one x64 package, found $($package.Count)" }
    $artifact = Join-Path $Output "AI-Grader-$version-x64.msix"
    Copy-Item $package[0].FullName $artifact
    Export-Certificate -Cert $cert -FilePath (Join-Path $Output 'AI-Grader-Development.cer') | Out-Null
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $zip = [IO.Compression.ZipFile]::OpenRead($artifact)
    try {
        [xml]$built = [IO.StreamReader]::new($zip.GetEntry('AppxManifest.xml').Open()).ReadToEnd()
        if ($built.Package.Identity.Version -ne $version -or $built.Package.Identity.ProcessorArchitecture -ne 'x64' -or $built.Package.Dependencies.PackageDependency.Name -match 'WindowsAppRuntime') { throw 'Unexpected MSIX identity, version or runtime dependency.' }
        $entries = $zip.Entries.FullName
        foreach ($file in 'grader-service.exe','AiGrader.App.exe','Microsoft.UI.Xaml.dll','coreclr.dll','AppxSignature.p7x') {
            if ($entries -notcontains $file) { throw "Package is missing $file" }
        }
    } finally { $zip.Dispose() }
    Write-Output "Built $artifact"
} finally {
    Pop-Location
    Remove-Item $scratch -Recurse -Force
}
