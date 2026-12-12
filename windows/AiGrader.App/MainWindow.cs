using System.Text.Json;
using AiGrader.Core;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Automation.Peers;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Windows.Storage.Pickers;
using Windows.System;
using WinRT.Interop;

namespace AiGrader.App;

internal sealed partial class MainWindow : Window
{
    partial void AttachVerification();

    readonly NavigationView nav = new()
    {
        IsBackButtonVisible = NavigationViewBackButtonVisible.Visible,
        IsSettingsVisible = true,
    };
    readonly Grid root = new();
    readonly Grid page = new();
    readonly TextBlock status = new() { TextWrapping = TextWrapping.Wrap };
    readonly Border overlay = new()
    {
        HorizontalAlignment = HorizontalAlignment.Center,
        VerticalAlignment = VerticalAlignment.Center,
        Padding = new Thickness(18),
    };
    readonly TextBlock announcement = new();
    string support = "";
    ServiceHost? service;
    GraderClient? api;
    DatabaseState? db;
    string Gen => db?.Generation ?? "";
    string Book => db?.GradebookId ?? "";
    readonly CancellationTokenSource lifetime = new();
    CancellationTokenSource? handoff,
        homeworkTask;
    long? course;
    string route = "";
    Review review = new();
    bool inHomework,
        closing;
    int navigation;
    Journal Journal => new(support);

    public MainWindow()
    {
        Title = "AI Grader";
        nav.Content = page;
        root.Children.Add(nav);
        overlay.Child = status;
        if (
            Application.Current.Resources.TryGetValue(
                "SolidBackgroundFillColorBaseBrush",
                out var background
            )
        )
            overlay.Background = background as Microsoft.UI.Xaml.Media.Brush;
        overlay.Visibility = Visibility.Collapsed;
        root.Children.Add(overlay);
        announcement.IsHitTestVisible = false;
        announcement.Opacity = 0;
        AutomationProperties.SetLiveSetting(announcement, AutomationLiveSetting.Polite);
        root.Children.Add(announcement);
        Content = root;
        nav.BackRequested += (_, _) => Back();
        nav.ItemInvoked += async (_, e) =>
        {
            try
            {
                if (e.IsSettingsInvoked)
                    await SettingsDialog();
                else if (e.InvokedItemContainer is NavigationViewItem { Tag: long id })
                    await OpenClass(id);
                else if (e.InvokedItemContainer is NavigationViewItem { Tag: string key })
                    await Admin(key);
            }
            catch (Exception ex)
            {
                await Error(ex);
            }
        };
        root.Loaded += async (_, _) =>
        {
            SetupReview();
            AttachVerification();
            await Start();
        };
        Closed += (_, _) =>
        {
            closing = true;
            lifetime.Cancel();
            Stop();
        };
        AppWindow.Closing += async (_, e) =>
        {
            if (allowClose || api == null)
                return;
            e.Cancel = true;
            if (checkingClose)
                return;
            checkingClose = true;
            try
            {
                bool active = (await api.SendAsync<JsonElement>("/api/grading-active"))
                    .GetProperty("active")
                    .GetBoolean();
                if (
                    active
                    && !await Confirm(
                        "Stop grading and quit?",
                        "Completed scores are saved. Quitting stops the remaining grading jobs.",
                        "Stop and Quit"
                    )
                )
                    return;
            }
            catch (HttpRequestException)
            { /* The child has already disconnected. */
            }
            finally
            {
                checkingClose = false;
            }
            allowClose = true;
            Close();
        };
    }

    bool checkingClose,
        allowClose;

    static TextBlock Label(string text) => new() { Text = text, TextWrapping = TextWrapping.Wrap };

    Button Button(string name, Func<Task> action)
    {
        var b = new Button { Content = name };
        b.Click += async (_, _) =>
        {
            try
            {
                await action();
            }
            catch (Exception ex)
            {
                await Error(ex);
            }
        };
        return b;
    }

    static StackPanel Stack() => new() { Spacing = 10 };

    void Display(UIElement element)
    {
        page.Children.Clear();
        page.Children.Add(element);
    }

    void Progress(string? text)
    {
        status.Text = text ?? "";
        overlay.Visibility = text == null ? Visibility.Collapsed : Visibility.Visible;
    }

    void Announce(string text)
    {
        announcement.Text = text;
        var peer =
            FrameworkElementAutomationPeer.FromElement(announcement)
            ?? FrameworkElementAutomationPeer.CreatePeerForElement(announcement);
        peer?.RaiseAutomationEvent(AutomationEvents.LiveRegionChanged);
    }

    ContentDialog? activeDialog;

    ContentDialog Dialog(string title, object content, string close = "Close")
    {
        var dialog = new ContentDialog
        {
            Title = title,
            Content = content,
            CloseButtonText = close,
            XamlRoot = root.XamlRoot,
        };
        dialog.Opened += (_, _) => activeDialog = dialog;
        dialog.Closed += (_, _) =>
        {
            if (activeDialog == dialog)
                activeDialog = null;
        };
        return dialog;
    }

    async Task Error(Exception ex)
    {
        if (closing || ex is OperationCanceledException)
            return;
        Progress(null);
        await Dialog("AI Grader", ex.Message).ShowAsync();
    }

    void Stop()
    {
        LeaveHomework();
        handoff?.Cancel();
        activeDialog?.Hide();
        service?.Dispose();
        service = null;
        api?.Dispose();
        api = null;
    }

    void LeaveHomework()
    {
        FinishResize();
        gradesOverlayOpen = false;
        lastSelection = null;
        savedPosition = null;
        returnElement = null;
        homeworkTask?.Cancel();
        homeworkTask?.Dispose();
        homeworkTask = null;
        inHomework = false;
        route = "";
        navigation++;
    }

    async Task Start()
    {
        Stop();
        db = null;
        course = null;
        nav.MenuItems.Clear();
        nav.IsPaneVisible = false;
        var args = Environment.GetCommandLineArgs();
        string? Option(string key)
        {
            var i = Array.IndexOf(args, key);
            return i >= 0 && i + 1 < args.Length ? args[i + 1] : null;
        }
        support = Path.GetFullPath(
            Option("--data-dir")
                ?? Path.Combine(
                    Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                    "RxLab",
                    "AI Grader"
                )
        );
        var host = new ServiceHost();
        service = host;
        host.Exited += code =>
            DispatcherQueue.TryEnqueue(() =>
            {
                if (service == host && !closing)
                    Disconnected($"Grading service stopped (exit {code}).");
            });
        Progress("Starting grading service…");
        try
        {
            api = await host.StartAsync(
                Path.Combine(AppContext.BaseDirectory, "grader-service.exe"),
                support,
                Option("--addr") ?? "127.0.0.1:0",
                lifetime.Token
            );
            await DatabaseHome();
        }
        catch (Exception ex)
        {
            if (service == host)
                Disconnected(ex.Message);
        }
        finally
        {
            Progress(null);
        }
    }

    void Disconnected(string message)
    {
        Stop();
        db = null;
        nav.IsPaneVisible = false;
        Progress(null);
        var panel = Stack();
        panel.Children.Add(Label(message));
        panel.Children.Add(Button("Restart Service", Start));
        Display(panel);
    }

    async Task DatabaseHome()
    {
        var api = this.api!;
        db = await api.SendAsync<DatabaseState>("/api/database");
        if (db.State != "Ready")
        {
            var panel = Stack();
            panel.Margin = new Thickness(24);
            var unlock = Button("Continue with Passkey", Unlock);
            AutomationProperties.SetAutomationId(unlock, "unlock-gradebook");
            panel.Children.Add(Label(db.State));
            panel.Children.Add(unlock);
            panel.Children.Add(Button("Database Settings…", DatabaseDialog));
            Display(panel);
            return;
        }
        var catalog = await api.SendAsync<Catalog>("/api/classes", generation: Gen);
        nav.MenuItems.Clear();
        nav.IsPaneVisible = true;
        foreach (var c in catalog.Classes)
        {
            var item = new NavigationViewItem { Content = c.Label, Tag = c.Id };
            AutomationProperties.SetAutomationId(item, "class-" + c.Id);
            nav.MenuItems.Add(item);
        }
        if (catalog.Legacy.Length > 0)
            nav.MenuItems.Add(new NavigationViewItem { Content = "Unassigned", Tag = 0L });
        foreach (
            var name in new[]
            {
                "New Class",
                "Students",
                "Database",
                "Assistant",
                "Export Assistant",
                "Recycle Bin",
                "Containers",
            }
        )
            nav.MenuItems.Add(new NavigationViewItem { Content = name, Tag = name });
        if (catalog.Classes.Length > 0)
            await OpenClass(
                catalog.Classes.FirstOrDefault(c => c.Id == course)?.Id ?? catalog.Classes[0].Id
            );
        else if (catalog.Legacy.Length > 0)
            await OpenClass(0);
        else
            Display(Button("New Class…", () => ClassDialog(false)));
        foreach (var edit in Journal.Pending(Book))
        {
            try
            {
                await Deliver(edit);
            }
            catch (Exception e)
            {
                await Error(
                    new IOException($"Pending annotation for {edit.Edit.StudentId}: {e.Message}", e)
                );
            }
        }
    }

    async Task Unlock()
    {
        var client = api;
        if (handoff != null || client == null)
            return;
        using var cancel = CancellationTokenSource.CreateLinkedTokenSource(lifetime.Token);
        handoff = cancel;
        var dialog = Dialog(
            "Verify Passkey",
            "Use the passkey in your system browser. Return here when verification finishes.",
            "Cancel"
        );
        dialog.CloseButtonClick += (_, _) => cancel.Cancel();
        var visible = dialog.ShowAsync().AsTask();
        try
        {
            await client.UnlockAsync(u => Launcher.LaunchUriAsync(u).AsTask(), cancel.Token);
        }
        catch (Exception) when (cancel.IsCancellationRequested || client != api)
        {
            return;
        }
        finally
        {
            dialog.Hide();
            await visible;
            handoff = null;
        }
        if (client != api || cancel.IsCancellationRequested)
            return;
        db = await client.SendAsync<DatabaseState>("/api/database");
        if (db.Active != null)
            await client.SendAsync<JsonElement>(
                "/api/database/activate",
                new { generation = Gen, key = db.Active }
            );
        await DatabaseHome();
        if (db.State != "Ready")
            await DatabaseDialog();
    }

    async Task OpenClass(long id)
    {
        LeaveHomework();
        int epoch = navigation;
        course = id;
        nav.IsPaneVisible = true;
        nav.IsBackEnabled = false;
        var hws =
            id == 0
                ? (await api!.SendAsync<Catalog>("/api/classes", generation: Gen)).Legacy
                : (await api!.SendAsync<ClassDetail>($"/api/classes/{id}", generation: Gen))
                    .Homeworks.Select(h => h.Homework)
                    .ToArray();
        if (epoch != navigation)
            return;
        var panel = Stack();
        panel.Margin = new Thickness(16);
        var bar = new CommandBar();
        panel.Children.Add(bar);
        Command(bar, "Roster", RosterDialog);
        Command(bar, "Edit Class", () => ClassDialog(true));
        Command(bar, "New Homework", () => Rubric(null));
        Command(
            bar,
            "Import Homework",
            async () =>
            {
                var p = await Pick();
                if (p != null)
                {
                    await Action($"/api/classes/{id}/homeworks/import", new { path = p });
                    await OpenClass(id);
                }
            }
        );
        foreach (var hw in hws)
        {
            var item = Button(hw.Name, () => OpenHomework(hw));
            AutomationProperties.SetAutomationId(item, "homework-" + hw.Id);
            panel.Children.Add(item);
        }
        if (id > 0)
            Command(bar, "View Class Grades", () => ClassReport(id));
        if (id > 0)
            Command(
                bar,
                "Delete Class",
                async () =>
                {
                    if (
                        await Confirm(
                            "Delete Class?",
                            "Move this class and its homework to the recycle bin?",
                            "Delete"
                        )
                    )
                    {
                        await Action($"/api/classes/{id}", null, HttpMethod.Delete, true);
                        await DatabaseHome();
                    }
                }
            );
        Display(new ScrollViewer { Content = panel });
    }

    async Task OpenHomework(Homework hw)
    {
        LeaveHomework();
        inHomework = true;
        nav.IsPaneVisible = false;
        nav.IsBackEnabled = true;
        route = $"/api/classes/{hw.ClassId}/homeworks/{Uri.EscapeDataString(hw.Id)}";
        review = new Review();
        currentFields = null;
        documentKey = null;
        Display(workspace);
        Layout(root.ActualWidth);
        var cancel = CancellationTokenSource.CreateLinkedTokenSource(lifetime.Token);
        homeworkTask = cancel;
        await Subscribe(route, Gen, navigation, cancel.Token);
    }

    async Task Subscribe(string path, string gen, int epoch, CancellationToken ct)
    {
        var api = this.api!;
        while (!ct.IsCancellationRequested && epoch == navigation)
        {
            try
            {
                var snapshot = await api.SendAsync<Snapshot>(path, generation: gen, ct: ct);
                if (epoch != navigation)
                    return;
                review.Apply(snapshot, true);
                Refresh();
                connection.Text = "";
                await foreach (var e in api.Events(path, gen, ct))
                {
                    if (epoch != navigation)
                        return;
                    bool? before = review.Current is { } row ? review.Matches(row) : null;
                    if (e.Type == "session")
                        review.Apply(
                            JsonSerializer.Deserialize<Snapshot>(e.Json, GraderClient.Json)!
                        );
                    if (e.Type == "job")
                    {
                        var j = JsonSerializer.Deserialize<Job>(e.Json, GraderClient.Json)!;
                        bool ask =
                            j.Issue != null && !review.Jobs.Values.Any(job => job.Issue != null);
                        review.Jobs[j.Index] = j;
                        if (ask && activeDialog == null)
                            _ = GradingQuestions();
                    }
                    if (
                        review.Current is { } after
                        && before.HasValue
                        && before.Value != review.Matches(after)
                    )
                        Announce(after.Name + " changed status in " + review.Filter);
                    Refresh();
                }
            }
            catch (OperationCanceledException) when (ct.IsCancellationRequested)
            {
                return;
            }
            catch (Exception e)
            {
                if (epoch == navigation)
                    connection.Text = e.Message;
            }
            if (epoch != navigation)
                return;
            connection.Text = "Reconnecting to homework… " + connection.Text;
            try
            {
                await Task.Delay(1000, ct);
            }
            catch (OperationCanceledException)
            {
                return;
            }
        }
    }

    async Task Action(string path, object? payload, HttpMethod? method = null, bool delete = false)
    {
        var client = api!;
        string gen = Gen;
        Progress("Saving changes…");
        try
        {
            string? token = null;
            if (delete)
                token = (
                    await client.SendAsync<JsonElement>(
                        "/api/recycle-bin/confirm-delete",
                        new { path },
                        gen
                    )
                )
                    .GetProperty("confirmation")
                    .GetString();
            await client.SendAsync<JsonElement>(path, payload, gen, method, confirmation: token);
        }
        finally
        {
            Progress(null);
        }
    }

    async Task Deliver(PendingMark item)
    {
        if (item.Edit.GradebookId != Book)
            throw new InvalidOperationException(
                "Open the original gradebook to recover this annotation."
            );
        await Action(item.Route + "/annotation", item.Edit, delete: item.Edit.Annotation == null);
        Journal.Finish(item);
    }

    async Task<string?> Pick(bool folder = false, string? save = null)
    {
        var handle = WindowNative.GetWindowHandle(this);
        if (save != null)
        {
            var picker = new FileSavePicker
            {
                SuggestedFileName = Path.GetFileNameWithoutExtension(save),
            };
            picker.FileTypeChoices.Add(
                Path.GetExtension(save),
                new List<string> { Path.GetExtension(save) }
            );
            InitializeWithWindow.Initialize(picker, handle);
            return (await picker.PickSaveFileAsync())?.Path;
        }
        if (folder)
        {
            var picker = new FolderPicker();
            picker.FileTypeFilter.Add("*");
            InitializeWithWindow.Initialize(picker, handle);
            return (await picker.PickSingleFolderAsync())?.Path;
        }
        var open = new FileOpenPicker();
        open.FileTypeFilter.Add("*");
        InitializeWithWindow.Initialize(open, handle);
        return (await open.PickSingleFileAsync())?.Path;
    }
}
