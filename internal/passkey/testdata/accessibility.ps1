param([int]$AppPid, [string]$Action, [string]$Control, [string]$Value, [string]$Length)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes, System.Windows.Forms
$window = [System.Windows.Automation.AutomationElement]::RootElement.FindFirst(
    [System.Windows.Automation.TreeScope]::Children,
    [System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::ProcessIdProperty, $AppPid))
if (!$window) { 'false'; return }
if ($Action -eq 'resize') {
    Add-Type -TypeDefinition 'using System; using System.Runtime.InteropServices; public static class GraderWindow { [DllImport("user32")] public static extern uint GetDpiForWindow(IntPtr hwnd); [DllImport("user32")] public static extern bool SetWindowPos(IntPtr hwnd, IntPtr top, int x, int y, int w, int h, uint flags); }'
    $null = [GraderWindow]::SetThreadDpiAwarenessContext([IntPtr](-4))
    $handle = [IntPtr]$window.Current.NativeWindowHandle
    $scale = [GraderWindow]::GetDpiForWindow($handle) / 96.0
    if (![GraderWindow]::SetWindowPos($handle,[IntPtr]::Zero,0,0,[int]([double]$Control*$scale),[int](730*$scale),6)) { throw 'Window resize failed' }
    "scale=$scale";return
}
if ($Action -in 'key','selectedText') {
    Add-Type -TypeDefinition @'
using System;
using System.ComponentModel;
using System.Runtime.InteropServices;
using System.Threading;
public static class GraderKeyboard {
    [DllImport("user32.dll")] static extern IntPtr GetForegroundWindow();
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr hwnd, IntPtr pid);
    [DllImport("kernel32.dll")] static extern uint GetCurrentThreadId();
    [DllImport("user32.dll")] static extern bool AttachThreadInput(uint from, uint to, bool attach);
    [DllImport("user32.dll")] static extern bool SetForegroundWindow(IntPtr hwnd);
    [DllImport("user32.dll")] static extern bool BringWindowToTop(IntPtr hwnd);
    [DllImport("user32.dll")] static extern uint MapVirtualKey(uint vk,uint mode);
    [DllImport("user32.dll")] static extern void keybd_event(byte vk, byte scan, uint flags, UIntPtr extra);
    public static bool Send(IntPtr hwnd, byte[] keys) {
        uint here = GetCurrentThreadId(), foreground = GetWindowThreadProcessId(GetForegroundWindow(),IntPtr.Zero);
        bool attached = foreground != 0 && foreground != here && AttachThreadInput(here, foreground, true);
        try { BringWindowToTop(hwnd); SetForegroundWindow(hwnd); }
        finally { if (attached) AttachThreadInput(here,foreground,false); }
        Thread.Sleep(70);
        if (GetForegroundWindow() != hwnd) return false;
        foreach (byte k in keys) { keybd_event(k, (byte)MapVirtualKey(k,0), k>=37 && k<=40 ? 1u : 0u, UIntPtr.Zero); Thread.Sleep(25); }
        for(int i=keys.Length-1;i>=0;i--) {
            byte k=keys[i];
            keybd_event(k, (byte)MapVirtualKey(k,0), k>=37 && k<=40 ? 3u : 2u, UIntPtr.Zero);
        }
        return true;
    }
}
'@
    if ($Action -eq 'selectedText') {
        $previous = [Windows.Forms.Clipboard]::GetDataObject()
        try {
            [Windows.Forms.Clipboard]::Clear()
            if (![GraderKeyboard]::Send([IntPtr]$window.Current.NativeWindowHandle,[byte[]]@(17,67))) { return }
            for ($i=0; $i -lt 12; $i++) {
                if ([Windows.Forms.Clipboard]::ContainsText()) { [Windows.Forms.Clipboard]::GetText(); return }
                Start-Sleep -Milliseconds 50
            }
        } finally {
            if ($previous) { [Windows.Forms.Clipboard]::SetDataObject($previous,$true) }
            else { [Windows.Forms.Clipboard]::Clear() }
        }
        return
    }
    $keys = @{next=@(17,18,40);previous=@(17,18,38);return=@(13);grades=@(17,71);escape=@(27);back=@(18,37);search=@(17,70);quit=@(18,115)}
    if (![GraderKeyboard]::Send([IntPtr]$window.Current.NativeWindowHandle,[byte[]]$keys[$Control])) { 'false'; return }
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
    'focus' {
        if (!$e.Current.IsKeyboardFocusable) {
            $child = $e.FindFirst([System.Windows.Automation.TreeScope]::Descendants,[System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::IsKeyboardFocusableProperty,$true))
            if (!$child) { 'false'; return }
            $child.SetFocus()
        } else { $e.SetFocus() }
    }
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
            $range.MoveEndpointByRange([System.Windows.Automation.Text.TextPatternRangeEndpoint]::End,$range,[System.Windows.Automation.Text.TextPatternRangeEndpoint]::Start)
            $null = $range.Move([System.Windows.Automation.Text.TextUnit]::Character,[int]$Value)
            $null = $range.MoveEndpointByUnit([System.Windows.Automation.Text.TextPatternRangeEndpoint]::End,[System.Windows.Automation.Text.TextUnit]::Character,[int]$Length)
        }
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
