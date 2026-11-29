param([int]$AppPid, [string]$Action, [string]$Control, [string]$Value, [string]$Length)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes, System.Windows.Forms
$window = [System.Windows.Automation.AutomationElement]::RootElement.FindFirst(
    [System.Windows.Automation.TreeScope]::Children,
    [System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::ProcessIdProperty, $AppPid))
if (!$window) { 'false'; return }
if ($Action -eq 'resize') {
    Add-Type -TypeDefinition 'using System; using System.Runtime.InteropServices; public static class GraderWindow { [DllImport("user32")] public static extern uint GetDpiForWindow(IntPtr hwnd); [DllImport("user32")] public static extern bool SetWindowPos(IntPtr hwnd, IntPtr top, int x, int y, int w, int h, uint flags); }'
    $handle = [IntPtr]$window.Current.NativeWindowHandle
    $scale = [GraderWindow]::GetDpiForWindow($handle) / 96.0
    if (![GraderWindow]::SetWindowPos($handle,[IntPtr]::Zero,0,0,[int]([double]$Control*$scale),[int](730*$scale),6)) { throw 'Window resize failed' }
    "scale=$scale";return
}
if ($Action -eq 'key') {
    $null = (New-Object -ComObject WScript.Shell).AppActivate($AppPid)
    $keys = @{next='^%{DOWN}';previous='^%{UP}';return='{ENTER}';grades='^g';escape='{ESC}';back='%{LEFT}';search='^f'}
    [System.Windows.Forms.SendKeys]::SendWait($keys[$Control])
    'true'; return
}
$all = $window.FindAll([System.Windows.Automation.TreeScope]::Descendants,
    [System.Windows.Automation.Condition]::TrueCondition)
if ($Action -eq 'dump') { $all | ForEach-Object { "$($_.Current.AutomationId) $($_.Current.Name)" }; return }
$e = $all | Where-Object { $_.Current.AutomationId -eq $Control -or $_.Current.Name -eq $Control } | Select-Object -First 1
if (!$e) { 'false'; return }
switch ($Action) {
    'focused' { $e.Current.HasKeyboardFocus.ToString().ToLowerInvariant(); return }
    'value' { $e.GetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern).Current.Value;return }
    'focus' { $e.SetFocus() }
    'set' {
        $pattern = $null
        if ($e.TryGetCurrentPattern([System.Windows.Automation.RangeValuePattern]::Pattern,[ref]$pattern)) { $pattern.SetValue([double]$Value) }
        else { $e.GetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern).SetValue($Value) }
    }
    'range' {
        $pattern = $e.GetCurrentPattern([System.Windows.Automation.TextPattern]::Pattern)
        if ($Control -eq 'submission-passage') { $range = $pattern.DocumentRange.FindText('answer',$false,$false) }
        else {
            $range = $pattern.DocumentRange.Clone()
            $range.MoveEndpointByRange([System.Windows.Automation.TextPatternRangeEndpoint]::End,$range,[System.Windows.Automation.TextPatternRangeEndpoint]::Start)
            $null = $range.Move([System.Windows.Automation.TextUnit]::Character,[int]$Value)
            $null = $range.MoveEndpointByUnit([System.Windows.Automation.TextPatternRangeEndpoint]::End,[System.Windows.Automation.TextUnit]::Character,[int]$Length)
        }
        $range.Select()
    }
    'selectedText' { $e.GetCurrentPattern([System.Windows.Automation.TextPattern]::Pattern).GetSelection()[0].GetText(-1);return }
    'press' {
        $pattern = $null
        if ($e.TryGetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern,[ref]$pattern)) { $pattern.Invoke() }
        elseif ($e.TryGetCurrentPattern([System.Windows.Automation.TogglePattern]::Pattern,[ref]$pattern)) { $pattern.Toggle() }
        elseif ($e.TryGetCurrentPattern([System.Windows.Automation.ExpandCollapsePattern]::Pattern,[ref]$pattern)) { $pattern.Expand() }
        else { $e.GetCurrentPattern([System.Windows.Automation.SelectionItemPattern]::Pattern).Select() }
    }
    'select' { $e.GetCurrentPattern([System.Windows.Automation.SelectionItemPattern]::Pattern).Select() }
}
'true'
