param([int]$AppPid, [string]$Action, [string]$Control, [string]$Value, [string]$Length)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
$handle = (Get-Process -Id $AppPid).MainWindowHandle
if ($handle -eq [IntPtr]::Zero) { 'false'; return }
$window = [System.Windows.Automation.AutomationElement]::FromHandle($handle)
if (!$window) { 'false'; return }
if ($Action -eq 'resize') {
    Add-Type -TypeDefinition 'using System; using System.Runtime.InteropServices; public static class GraderWindow { [DllImport("user32")] public static extern IntPtr SetThreadDpiAwarenessContext(IntPtr value); [StructLayout(LayoutKind.Sequential)] public struct Rect { public int Left,Top,Right,Bottom; } [DllImport("user32")] public static extern bool GetClientRect(IntPtr hwnd,out Rect rect); [DllImport("user32")] public static extern uint GetDpiForWindow(IntPtr hwnd); [DllImport("user32")] public static extern bool SetWindowPos(IntPtr hwnd, IntPtr top, int x, int y, int w, int h, uint flags); }'
    $null = [GraderWindow]::SetThreadDpiAwarenessContext([IntPtr](-4))
    $scale = [GraderWindow]::GetDpiForWindow($handle) / 96.0
    # Keep the top-left origin and request the actual client transition even on a small virtual monitor.
    if (![GraderWindow]::SetWindowPos($handle,[IntPtr]::Zero,0,0,[int]([double]$Control*$scale),[int](730*$scale),1046)) { throw 'Window resize failed' }
    $client = New-Object GraderWindow+Rect
    [void][GraderWindow]::GetClientRect($handle,[ref]$client)
    "scale=$scale width=$([Math]::Round($client.Right/$scale))";return
}
if ($Action -in 'key','mouse','saveFile' -or ($Action -eq 'range' -and $Control -like 'score-*')) {
    Add-Type -TypeDefinition @'
using System;
using System.ComponentModel;
using System.Runtime.InteropServices;
using System.Text;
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
    delegate bool VisitWindow(IntPtr hwnd, IntPtr value);
    [DllImport("user32")] static extern bool EnumWindows(VisitWindow visit, IntPtr value);
    [DllImport("user32")] static extern bool EnumChildWindows(IntPtr parent, VisitWindow visit, IntPtr value);
    [DllImport("user32")] static extern bool IsWindowVisible(IntPtr hwnd);
    [DllImport("user32")] static extern IntPtr GetWindow(IntPtr hwnd,uint command);
    [DllImport("user32")] static extern IntPtr GetAncestor(IntPtr hwnd,uint relation);
    [DllImport("user32",CharSet=CharSet.Unicode)] static extern int GetWindowText(IntPtr hwnd,StringBuilder text,int length);
    [DllImport("user32",CharSet=CharSet.Unicode)] static extern int GetClassName(IntPtr hwnd,StringBuilder text,int length);
    [DllImport("user32")] static extern int GetDlgCtrlID(IntPtr hwnd);
    [DllImport("user32",CharSet=CharSet.Unicode)] static extern IntPtr SendMessageTimeout(IntPtr hwnd,uint message,IntPtr length,StringBuilder text,uint flags,uint timeout,out IntPtr result);
    [DllImport("user32")] static extern bool PostMessage(IntPtr hwnd,uint message,IntPtr wParam,IntPtr lParam);
    [DllImport("user32")] static extern uint GetWindowThreadProcessId(IntPtr hwnd,out uint pid);
    [StructLayout(LayoutKind.Explicit, Size=40)] struct Input {
        [FieldOffset(0)] public uint Type;
        [FieldOffset(10)] public ushort Scan;
        [FieldOffset(12)] public uint Flags;
    }
    [DllImport("user32")] static extern uint SendInput(uint count, Input[] inputs, int size);
    static string Title(IntPtr hwnd) {
        var text=new StringBuilder(256);
        GetWindowText(hwnd,text,text.Capacity);
        return text.ToString();
    }
    static string EditText(IntPtr hwnd) {
        var text=new StringBuilder(1024);
        IntPtr read;
        SendMessageTimeout(hwnd,13,new IntPtr(text.Capacity),text,2,800,out read);
        return text.ToString();
    }
    public static string SaveFile(IntPtr main,uint appPid,IntPtr picker,string path) {
        IntPtr dialog=picker, unique=IntPtr.Zero;
        int matches=0;
        VisitWindow locate=delegate(IntPtr hwnd,IntPtr unused) {
            if (!IsWindowVisible(hwnd) || !String.Equals(Title(hwnd),"Save As",StringComparison.OrdinalIgnoreCase)) return true;
            matches++;
            unique=hwnd;
            for (var owner=hwnd;owner!=IntPtr.Zero;owner=GetWindow(owner,4)) {
                uint pid;
                GetWindowThreadProcessId(owner,out pid);
                if (pid==appPid) { dialog=hwnd;return false; }
            }
            return true;
        };
        if (dialog==IntPtr.Zero) EnumWindows(locate,IntPtr.Zero);
        if (dialog==IntPtr.Zero) EnumChildWindows(main,locate,IntPtr.Zero);
        if (dialog==IntPtr.Zero && matches==1) dialog=unique;
        if (dialog==IntPtr.Zero) return "Save As windows="+matches+" foreground="+Title(GetForegroundWindow());
        // The shell filename edit and the breadcrumb address edit can share ID 1001.
        IntPtr edit=IntPtr.Zero,save=IntPtr.Zero;
        EnumChildWindows(dialog,delegate(IntPtr hwnd,IntPtr unused) {
            var kind=new StringBuilder(128);
            GetClassName(hwnd,kind,kind.Capacity);
            if (!IsWindowVisible(hwnd)) return true;
            if (kind.ToString()=="Edit" && GetDlgCtrlID(hwnd)==1001) {
                var name=EditText(hwnd);
                if (name=="Grades" || name=="Grades.csv" || name==path) edit=hwnd;
            }
            if (kind.ToString()=="Button" && GetDlgCtrlID(hwnd)==1) save=hwnd;
            return true;
        },IntPtr.Zero);
        if (edit!=IntPtr.Zero) {
            IntPtr written;
            SendMessageTimeout(edit,12,IntPtr.Zero,new StringBuilder(path),2,1000,out written);
            if (EditText(edit)==path) {
                if (save!=IntPtr.Zero && PostMessage(save,245,IntPtr.Zero,IntPtr.Zero)) return "true";
                if (PostMessage(dialog,273,new IntPtr(1),IntPtr.Zero)) return "true";
            }
        }
        var root=GetAncestor(dialog,2);
        if (!Send(root,new byte[]{18,78}) || !Send(root,new byte[]{17,65}))
            return "Could not focus picker "+Title(root)+"; foreground="+Title(GetForegroundWindow());
        var input=new Input[path.Length*2];
        for (int i=0;i<path.Length;i++) {
            input[2*i]=new Input{Type=1,Scan=path[i],Flags=4};
            input[2*i+1]=new Input{Type=1,Scan=path[i],Flags=6};
        }
        if (SendInput((uint)input.Length,input,Marshal.SizeOf(typeof(Input)))!=input.Length) return "The picker did not receive the filename";
        Thread.Sleep(120);
        return Send(root,new byte[]{13}) ? "true" : "The picker lost focus before Enter";
    }
    [StructLayout(LayoutKind.Sequential)] public struct Point { public int X,Y; }
    [StructLayout(LayoutKind.Sequential)] public struct Rect { public int Left,Top,Right,Bottom; }
    [DllImport("user32")] static extern IntPtr SetThreadDpiAwarenessContext(IntPtr value);
    [DllImport("user32")] static extern bool GetCursorPos(out Point point);
    [DllImport("user32")] static extern bool SetCursorPos(int x,int y);
    [DllImport("user32")] static extern bool GetWindowRect(IntPtr hwnd,out Rect rect);
    [DllImport("user32")] static extern int GetSystemMetrics(int index);
    [DllImport("user32")] static extern bool SetWindowPos(IntPtr hwnd, IntPtr top, int x, int y, int w, int h, uint flags);
    [DllImport("user32")] static extern void mouse_event(uint flags,uint dx,uint dy,uint data,UIntPtr extra);
    public static bool Mouse(IntPtr hwnd, bool back) {
        if (!Send(hwnd,new byte[0])) return false;
        SetThreadDpiAwarenessContext(new IntPtr(-4));
        Point old;
        Rect rect;
        if (!GetCursorPos(out old) || !GetWindowRect(hwnd,out rect)) return false;
        int x=rect.Left+(int)((rect.Right-rect.Left)*(back ? 0.75 : 0.35));
        int y=rect.Top+(int)((rect.Bottom-rect.Top)*0.55);
        int screenX=GetSystemMetrics(76), screenY=GetSystemMetrics(77);
        int visibleX=Math.Max(screenX+8,Math.Min(x,screenX+GetSystemMetrics(78)-8));
        int visibleY=Math.Max(screenY+8,Math.Min(y,screenY+GetSystemMetrics(79)-8));
        if (visibleX!=x || visibleY!=y) {
            if (!SetWindowPos(hwnd,IntPtr.Zero,rect.Left+visibleX-x,rect.Top+visibleY-y,0,0,1045)) return false;
            x=visibleX; y=visibleY;
        }
        if (!SetCursorPos(x,y)) return false;
        try {
            Thread.Sleep(50);
            mouse_event(back ? 128u : 2u,0,0,back ? 1u : 0u,UIntPtr.Zero);
            mouse_event(back ? 256u : 4u,0,0,back ? 1u : 0u,UIntPtr.Zero);
            Thread.Sleep(100);
        } finally { SetCursorPos(old.X,old.Y); }
        return true;
    }
    public static bool Send(IntPtr hwnd, byte[] keys) {
        uint here = GetCurrentThreadId(), foreground = GetWindowThreadProcessId(GetForegroundWindow(),IntPtr.Zero);
        bool attached = foreground != 0 && foreground != here && AttachThreadInput(here, foreground, true);
        try { BringWindowToTop(hwnd); SetForegroundWindow(hwnd); }
        finally { if (attached) AttachThreadInput(here,foreground,false); }
        Thread.Sleep(70);
        if (GetForegroundWindow() != hwnd) return false;
        foreach (byte k in keys) { keybd_event(k, (byte)MapVirtualKey(k,0), (k>=33 && k<=40) || k==45 ? 1u : 0u, UIntPtr.Zero); Thread.Sleep(25); }
        for(int i=keys.Length-1;i>=0;i--) {
            byte k=keys[i];
            keybd_event(k, (byte)MapVirtualKey(k,0), (k>=33 && k<=40) || k==45 ? 3u : 2u, UIntPtr.Zero);
        }
        return true;
    }
}
'@
    if ($Action -eq 'saveFile') {
        $picker = [IntPtr]::Zero
        $namedDialog = [System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::NameProperty,'Save As')
        $dialogElement = $window.FindFirst([System.Windows.Automation.TreeScope]::Subtree,$namedDialog)
        if ($dialogElement) { $picker = [IntPtr]$dialogElement.Current.NativeWindowHandle }
        [GraderKeyboard]::SaveFile($handle,[uint32]$AppPid,$picker,$Control)
        return
    }
    if ($Action -eq 'mouse') { [GraderKeyboard]::Mouse($handle,$Control -eq 'back').ToString().ToLowerInvariant(); return }
    if ($Action -eq 'range') {
        if (![GraderKeyboard]::Send($handle,[byte[]]@(36))) { 'false'; return }
        for ($i=0; $i -lt [int]$Value; $i++) { if (![GraderKeyboard]::Send($handle,[byte[]]@(39))) { 'false'; return } }
        for ($i=0; $i -lt [int]$Length; $i++) { if (![GraderKeyboard]::Send($handle,[byte[]]@(16,39))) { 'false'; return } }
        'true'; return
    }
    $keys = @{next=@(17,18,40);previous=@(17,18,38);return=@(13);grades=@(17,71);escape=@(27);back=@(18,37);search=@(17,70);quit=@(18,115);tab=@(9);shiftTab=@(16,9);narratorPass=@(45,51);narratorRead=@(45,9)}
    if (![GraderKeyboard]::Send([IntPtr]$handle,[byte[]]$keys[$Control])) { 'false'; return }
    'true'; return
}
$all = $window.FindAll([System.Windows.Automation.TreeScope]::Descendants,
    [System.Windows.Automation.Condition]::TrueCondition)
if ($Action -eq 'dump') { $all | ForEach-Object { "$($_.Current.AutomationId) $($_.Current.Name)" }; return }
$e = $all | Where-Object { $_.Current.AutomationId -eq $Control -or $_.Current.Name -eq $Control } | Select-Object -First 1
if (!$e) {
    $sameProcess = [System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::ProcessIdProperty, $AppPid)
    foreach ($popup in [System.Windows.Automation.AutomationElement]::RootElement.FindAll([System.Windows.Automation.TreeScope]::Children,$sameProcess)) {
        if ($popup.Current.NativeWindowHandle -eq $window.Current.NativeWindowHandle) { continue }
        $e = $popup.FindAll([System.Windows.Automation.TreeScope]::Descendants,[System.Windows.Automation.Condition]::TrueCondition) |
             Where-Object { $_.Current.AutomationId -eq $Control -or $_.Current.Name -eq $Control } | Select-Object -First 1
        if ($e) { break }
    }
}
if (!$e) { 'false'; return }
switch ($Action) {
    'focusedInside' {
        $focus = [System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::HasKeyboardFocusProperty,$true)
        ($null -ne $e.FindFirst([System.Windows.Automation.TreeScope]::Subtree,$focus)).ToString().ToLowerInvariant()
        return
    }
    'focused' { $e.Current.HasKeyboardFocus.ToString().ToLowerInvariant(); return }
    'value' { $e.GetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern).Current.Value;return }
    'focus' {
        $inputBox = $e.FindFirst([System.Windows.Automation.TreeScope]::Descendants,[System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::AutomationIdProperty,'InputBox'))
        if ($inputBox) { $inputBox.SetFocus() }
        elseif (!$e.Current.IsKeyboardFocusable) {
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
