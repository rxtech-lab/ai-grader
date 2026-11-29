using System.Text.Json;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Windows.UI.ViewManagement;

namespace AiGrader.App;

// Built only into the disposable recovery MSIX. Keyboard and pointer input still go through Windows.
internal sealed partial class MainWindow
{
    partial void AttachVerification()
    {
        string[] args = Environment.GetCommandLineArgs();
        int option = Array.IndexOf(args, "--data-dir");
        if (option < 0 || option + 1 >= args.Length)
            return;
        var directory = Directory.GetParent(Path.GetFullPath(args[option + 1]))?.FullName;
        if (directory == null || !File.Exists(Path.Combine(directory, "verification-run")))
            return;
        string request = Path.Combine(directory, "window-state.request");
        string response = Path.Combine(directory, "window-state.json");
        var timer = DispatcherQueue.CreateTimer();
        timer.Interval = TimeSpan.FromMilliseconds(100);
        timer.Tick += (_, _) =>
        {
            if (!File.Exists(request))
                return;
            var id = File.ReadAllText(request);
            File.Delete(request);
            var focused = FocusManager.GetFocusedElement(root.XamlRoot) as TextBox;
            var state = new
            {
                id,
                focus = focused == null ? null : AutomationProperties.GetAutomationId(focused),
                start = focused?.SelectionStart,
                length = focused?.SelectionLength,
                selected = focused?.SelectedText,
                width = root.ActualWidth,
                compact,
                gradesOpen = gradesSplit.IsPaneOpen,
                queueOpen = studentSplit.IsPaneOpen,
                row = review.Selected,
                scale = root.XamlRoot.RasterizationScale,
                theme = root.ActualTheme.ToString(),
                contrast = new AccessibilitySettings().HighContrast,
            };
            File.WriteAllText(response + ".tmp", JsonSerializer.Serialize(state));
            File.Move(response + ".tmp", response, true);
        };
        Closed += (_, _) => timer.Stop();
        timer.Start();
    }
}
