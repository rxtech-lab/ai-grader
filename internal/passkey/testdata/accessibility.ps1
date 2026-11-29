param([int]$AppPid, [string]$Action, [string]$Control, [string]$Value, [string]$Length)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes, System.Windows.Forms
$window = [System.Windows.Automation.AutomationElement]::RootElement.FindFirst(
    [System.Windows.Automation.TreeScope]::Children,
    [System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::ProcessIdProperty, $AppPid))
if (!$window) { 'false'; return }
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
        $range = $e.GetCurrentPattern([System.Windows.Automation.TextPattern]::Pattern).DocumentRange.FindText('answer',$false,$false)
        $range.Select()
    }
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
