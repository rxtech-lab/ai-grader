using Microsoft.UI.Xaml;

namespace AiGrader.App;

public partial class App : Application
{
    private MainWindow? main;

    public App()
    {
        UnhandledException += (_, e) => Record(e.Exception);
        try
        {
            InitializeComponent();
        }
        catch (Exception e)
        {
            Record(e);
            throw;
        }
    }

    protected override void OnLaunched(LaunchActivatedEventArgs args)
    {
        try
        {
            main = new MainWindow();
            main.Activate();
        }
        catch (Exception e)
        {
            Record(e);
            throw;
        }
    }

    private static void Record(Exception error)
    {
        var args = Environment.GetCommandLineArgs();
        int index = Array.IndexOf(args, "--startup-log");
        if (index < 0 || index + 1 >= args.Length)
            return;
        try
        {
            File.AppendAllText(args[index + 1], error + Environment.NewLine);
        }
        catch (IOException) { }
    }
}
