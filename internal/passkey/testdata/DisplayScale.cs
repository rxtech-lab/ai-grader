using System;
using System.Runtime.InteropServices;

// Used only by the disposable single-display Windows acceptance runner.
public static class GraderDisplayScale
{
    [StructLayout(LayoutKind.Sequential)]
    struct Adapter { public uint Low; public int High; }
    [StructLayout(LayoutKind.Sequential)]
    struct Source { public Adapter Adapter; public uint Id, Mode, Status; }
    [StructLayout(LayoutKind.Sequential, Size = 48)]
    struct Target { public Adapter Adapter; public uint Id; }
    [StructLayout(LayoutKind.Sequential)]
    struct DisplayPath { public Source Source; public Target Target; public uint Flags; }
    [StructLayout(LayoutKind.Sequential, Size = 64)]
    struct Mode { public uint Type; }
    [StructLayout(LayoutKind.Sequential)]
    struct Header { public int Type, Size; public Adapter Adapter; public uint Id; }
    [StructLayout(LayoutKind.Sequential)]
    struct Range { public Header Header; public int Min, Current, Max; }
    [StructLayout(LayoutKind.Sequential)]
    struct Setting { public Header Header; public int RelativeScale; }

    [DllImport("user32")] static extern int GetDisplayConfigBufferSizes(uint flags, out uint paths, out uint modes);
    [DllImport("user32")] static extern int QueryDisplayConfig(uint flags, ref uint paths, [Out] DisplayPath[] pathData,
        ref uint modes, [Out] Mode[] modeData, IntPtr topology);
    [DllImport("user32")] static extern int DisplayConfigGetDeviceInfo(ref Range range);
    [DllImport("user32")] static extern int DisplayConfigSetDeviceInfo(ref Setting setting);

    public static bool TrySet(int percent)
    {
        uint paths, modes;
        const uint active = 2;
        if (GetDisplayConfigBufferSizes(active, out paths, out modes) != 0 || paths == 0)
            return false;
        var data = new DisplayPath[paths];
        if (QueryDisplayConfig(active, ref paths, data, ref modes, new Mode[modes], IntPtr.Zero) != 0 || paths != 1)
            return false;
        var header = new Header { Type = -3, Size = Marshal.SizeOf(typeof(Range)), Adapter = data[0].Source.Adapter, Id = data[0].Source.Id };
        var range = new Range { Header = header };
        if (DisplayConfigGetDeviceInfo(ref range) != 0)
            return false;
        int index = Array.IndexOf(new[] {100,125,150,175,200,225,250,300,350,400,450,500}, percent);
        int relative = index + range.Min;
        if (index < 0 || relative < range.Min || relative > range.Max)
            return false;
        header.Type = -4;
        header.Size = Marshal.SizeOf(typeof(Setting));
        var setting = new Setting { Header = header, RelativeScale = relative };
        return DisplayConfigSetDeviceInfo(ref setting) == 0;
    }
}
