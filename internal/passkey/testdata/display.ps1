param([ValidateSet('scale','dpi','getContrast','contrast','getTheme','theme','startReader','stopReader','resolution','setResolution')][string]$Action, [int]$AppPid, [string]$Value)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName UIAutomationClient,UIAutomationTypes
Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class GraderDisplay {
    [StructLayout(LayoutKind.Sequential)]
    public struct Contrast { public uint Size, Flags; public IntPtr Name; }
    [DllImport("user32.dll",SetLastError=true)] public static extern bool SystemParametersInfo(uint action,uint size,ref Contrast value,uint flags);
    [DllImport("user32.dll")] public static extern uint GetDpiForWindow(IntPtr hwnd);
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] public static extern IntPtr SendMessageTimeout(IntPtr hwnd,uint message,UIntPtr wParam,string lParam,uint flags,uint timeout,out UIntPtr result);
}
'@
$personalize = 'HKCU:/Software/Microsoft/Windows/CurrentVersion/Themes/Personalize'
if ($Action -in 'resolution','setResolution') {
    Add-Type -Path (Join-Path $PSScriptRoot 'DisplayScale.cs')
    if ($Action -eq 'resolution') { [GraderDisplayScale]::Resolution() } else { [GraderDisplayScale]::SetResolution($Value) }
    return
}
function Dpi {
    $window = [System.Diagnostics.Process]::GetProcessById($AppPid).MainWindowHandle
    return [int]([GraderDisplay]::GetDpiForWindow($window)*100/96)
}
if ($Action -eq 'startReader') {
    $prior = Get-Process Narrator -ErrorAction SilentlyContinue
    if ($prior) { 'existing'; return }
    $reader = Start-Process "$env:SystemRoot/System32/Narrator.exe" -PassThru
    Start-Sleep -Milliseconds 1200
    $running = Get-Process Narrator -ErrorAction SilentlyContinue | Select-Object -First 1
    if (!$running) { throw 'Narrator did not start in the test desktop.' }
    $running.Id; return
}
if ($Action -eq 'stopReader') {
    if ($Value -match '^\d+$') {
        $reader = Get-Process -Id ([int]$Value) -ErrorAction SilentlyContinue
        if ($reader -and $reader.Name -eq 'Narrator') { Stop-Process -InputObject $reader }
    }
    return
}
if ($Action -eq 'dpi') { Dpi; return }
if ($Action -in 'getContrast','contrast') {
    $setting = New-Object GraderDisplay+Contrast
    $setting.Size = [Runtime.InteropServices.Marshal]::SizeOf($setting)
    if (![GraderDisplay]::SystemParametersInfo(0x42,$setting.Size,[ref]$setting,0)) { throw 'Could not read the Windows contrast setting' }
    if ($Action -eq 'getContrast') { [int]($setting.Flags -band 1); return }
    $setting.Flags = if ($Value -eq '1') { $setting.Flags -bor 1 } else { $setting.Flags -band 0xfffffffeL }
    if (![GraderDisplay]::SystemParametersInfo(0x43,$setting.Size,[ref]$setting,2)) { throw 'Could not apply the Windows contrast setting' }
    return
}
if ($Action -eq 'getTheme') {
    $existing = Get-ItemPropertyValue $personalize AppsUseLightTheme -ErrorAction SilentlyContinue
    if ($null -eq $existing) { 'unset' } else { $existing }
    return
}
if ($Action -eq 'theme') {
    if ($Value -eq 'unset') { Remove-ItemProperty $personalize AppsUseLightTheme -ErrorAction SilentlyContinue }
    else {
        if (!(Test-Path $personalize)) { New-Item $personalize -Force | Out-Null }
        New-ItemProperty $personalize -Name AppsUseLightTheme -Value ([int]$Value) -PropertyType DWord -Force | Out-Null
    }
    $result = [UIntPtr]::Zero
    [void][GraderDisplay]::SendMessageTimeout([IntPtr]65535,0x1a,[UIntPtr]::Zero,'ImmersiveColorSet',2,400,[ref]$result)
    return
}
if ((Dpi) -eq [int]$Value) { 'true'; return }
function Apply-DisplayScale {
    Add-Type -Path (Join-Path $PSScriptRoot 'DisplayScale.cs')
    if ([GraderDisplayScale]::TrySet([int]$Value)) {
        for ($i=0; $i -lt 15; $i++) {
            if ((Dpi) -eq [int]$Value) { 'true'; return }
            Start-Sleep -Milliseconds 200
        }
    }
    'unavailable'
}
try { Start-Process 'ms-settings:display' -ErrorAction Stop } catch { Apply-DisplayScale; return }
$settings = $null
try {
    $root = [System.Windows.Automation.AutomationElement]::RootElement
    $scope = [System.Windows.Automation.TreeScope]
    $any = [System.Windows.Automation.Condition]::TrueCondition
    for($i=0; $i -lt 12; $i++) {
        $settings = $root.FindAll($scope::Children,$any) | Where-Object { $_.Current.Name -eq 'Settings' } | Select-Object -First 1
        if ($settings) {
            $selector = $settings.FindAll($scope::Descendants,$any) | Where-Object {
                $_.Current.ControlType -eq [System.Windows.Automation.ControlType]::ComboBox -and
                ($_.Current.Name -match 'scal|size of text' -or $_.Current.AutomationId -match 'Dpi|Scaling|ScaleFactor')
            } | Select-Object -First 1
            if ($selector) { break }
        }
        Start-Sleep -Milliseconds 400
    }
    if (!$selector) { Apply-DisplayScale; return }
    $selector.GetCurrentPattern([System.Windows.Automation.ExpandCollapsePattern]::Pattern).Expand()
    Start-Sleep -Milliseconds 300
    $sameProcess = [System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::ProcessIdProperty,$selector.Current.ProcessId)
    $surfaces = @($settings) + @($root.FindAll($scope::Children,$sameProcess))
    foreach ($surface in $surfaces) {
        $option = $surface.FindAll($scope::Descendants,$any) | Where-Object {
            $_.Current.ControlType -eq [System.Windows.Automation.ControlType]::ListItem -and $_.Current.Name -match "^$Value\s*%"
        } | Select-Object -First 1
        if ($option) { break }
    }
    if (!$option) { Apply-DisplayScale; return }
    $option.GetCurrentPattern([System.Windows.Automation.SelectionItemPattern]::Pattern).Select()
    for($i=0; $i -lt 12; $i++) {
        if ((Dpi) -eq [int]$Value) { 'true'; return }
        Start-Sleep -Milliseconds 300
    }
    Apply-DisplayScale
} finally {
    if ($settings) {
        $pattern = $null
        if ($settings.TryGetCurrentPattern([System.Windows.Automation.WindowPattern]::Pattern,[ref]$pattern)) { $pattern.Close() }
    }
}
