using System.ComponentModel;
using System.Diagnostics;
using System.Runtime.InteropServices;
using System.Runtime.Versioning;
using System.Security.AccessControl;
using System.Security.Cryptography;
using System.Security.Principal;
using Microsoft.Win32.SafeHandles;

namespace AiGrader.Core;

[SupportedOSPlatform("windows")]
public sealed class ServiceHost : IDisposable
{
    private readonly Process process = new();
    private SafeFileHandle? job;
    private bool closing;
    public event Action<int>? Exited;

    public async Task<GraderClient> StartAsync(
        string executable,
        string dataDirectory,
        string address,
        CancellationToken cancel
    )
    {
        var workspace = Path.Combine(dataDirectory, "Desktop Workspace");
        if (!Directory.Exists(dataDirectory))
        {
            var security = new DirectorySecurity();
            var user =
                WindowsIdentity.GetCurrent().User
                ?? throw new InvalidOperationException("Missing Windows account identity.");
            security.SetOwner(user);
            security.SetAccessRuleProtection(true, false);
            security.AddAccessRule(
                new FileSystemAccessRule(
                    user,
                    FileSystemRights.FullControl,
                    InheritanceFlags.ContainerInherit | InheritanceFlags.ObjectInherit,
                    PropagationFlags.None,
                    AccessControlType.Allow
                )
            );
            Directory.CreateDirectory(Path.GetDirectoryName(dataDirectory)!);
            new DirectoryInfo(dataDirectory).Create(security);
        }
        Directory.CreateDirectory(workspace);
        var secret = Convert.ToHexString(RandomNumberGenerator.GetBytes(32));
        var start = new ProcessStartInfo(executable)
        {
            WorkingDirectory = workspace,
            UseShellExecute = false,
            CreateNoWindow = true,
            RedirectStandardInput = true,
            RedirectStandardOutput = true,
        };
        foreach (
            var argument in new[] { "--no-open", "--addr", address, "--data-dir", dataDirectory }
        )
            start.ArgumentList.Add(argument);
        var directories = new List<string>();
        foreach (
            var value in new[]
            {
                Environment.GetEnvironmentVariable("Path"),
                Environment.GetEnvironmentVariable("Path", EnvironmentVariableTarget.Machine),
                Environment.GetEnvironmentVariable("Path", EnvironmentVariableTarget.User),
            }
        )
            if (value != null)
                directories.AddRange(
                    Environment
                        .ExpandEnvironmentVariables(value)
                        .Split(Path.PathSeparator, StringSplitOptions.RemoveEmptyEntries)
                );
        directories.Add(
            Path.Combine(
                Environment.GetFolderPath(Environment.SpecialFolder.ApplicationData),
                "npm"
            )
        );
        directories.Add(
            Path.Combine(
                Environment.GetFolderPath(Environment.SpecialFolder.UserProfile),
                ".local",
                "bin"
            )
        );
        start.Environment["Path"] = string.Join(
            Path.PathSeparator,
            directories.Distinct(StringComparer.OrdinalIgnoreCase)
        );
        start.Environment["GRADER_DESKTOP_LAUNCH_TOKEN"] = secret;
        process.StartInfo = start;
        process.EnableRaisingEvents = true;
        process.Exited += (_, _) =>
        {
            if (!closing)
                Exited?.Invoke(process.ExitCode);
        };
        try
        {
            job = ProcessJob.Create();
            process.Start();
            ProcessJob.Attach(job, process.SafeHandle);
            using var timeout = CancellationTokenSource.CreateLinkedTokenSource(cancel);
            timeout.CancelAfter(TimeSpan.FromSeconds(15));
            var line = await process.StandardOutput.ReadLineAsync(timeout.Token);
            var origin = GraderClient.ParseAnnouncement(line, secret);
            var client = new GraderClient(origin, secret);
            try
            {
                await client.ConnectAsync(timeout.Token);
            }
            catch
            {
                client.Dispose();
                throw;
            }
            return client;
        }
        catch (OperationCanceledException) when (!cancel.IsCancellationRequested)
        {
            Dispose();
            throw new TimeoutException("The grading service did not start within 15 seconds.");
        }
        catch
        {
            Dispose();
            throw;
        }
    }

    public void Dispose()
    {
        if (closing)
            return;
        closing = true;
        try
        {
            if (!process.HasExited)
            {
                process.StandardInput.Close();
                if (!process.WaitForExit(3500))
                    process.Kill(true);
            }
        }
        catch (InvalidOperationException) { }
        finally
        {
            job?.Dispose();
            process.Dispose();
        }
    }
}

internal static class ProcessJob
{
    [StructLayout(LayoutKind.Sequential)]
    private struct BasicLimits
    {
        internal long ProcessTime,
            JobTime;
        internal uint Flags;
        internal UIntPtr MinWorkingSet,
            MaxWorkingSet;
        internal uint ActiveProcesses;
        internal UIntPtr Affinity;
        internal uint Priority,
            Scheduling;
    }

    [StructLayout(LayoutKind.Sequential)]
    private struct Limits
    {
        internal BasicLimits Basic;
        internal ulong Reads,
            Writes,
            Other,
            ReadBytes,
            WriteBytes,
            OtherBytes;
        internal UIntPtr ProcessMemory,
            JobMemory,
            PeakProcessMemory,
            PeakJobMemory;
    }

    [DllImport("kernel32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
    private static extern SafeFileHandle CreateJobObject(IntPtr attributes, string? name);

    [DllImport("kernel32.dll", SetLastError = true)]
    private static extern bool SetInformationJobObject(
        SafeFileHandle job,
        int infoClass,
        ref Limits info,
        int length
    );

    [DllImport("kernel32.dll", SetLastError = true)]
    private static extern bool AssignProcessToJobObject(
        SafeFileHandle job,
        SafeProcessHandle process
    );

    internal static SafeFileHandle Create()
    {
        var job = CreateJobObject(IntPtr.Zero, null);
        if (job.IsInvalid)
            throw new Win32Exception();
        var info = new Limits { Basic = new BasicLimits { Flags = 0x2000 } }; // JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
        if (!SetInformationJobObject(job, 9, ref info, Marshal.SizeOf<Limits>()))
        {
            var error = new Win32Exception();
            job.Dispose();
            throw error;
        }
        return job;
    }

    internal static void Attach(SafeFileHandle job, SafeProcessHandle process)
    {
        if (!AssignProcessToJobObject(job, process))
            throw new Win32Exception();
    }
}
