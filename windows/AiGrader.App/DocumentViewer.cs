using System.Text;
using AiGrader.Core;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Markup;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Media.Imaging;
using Windows.Data.Pdf;
using Windows.Foundation;
using Windows.Storage.Streams;

namespace AiGrader.App;

internal sealed record DocumentPosition(
    int File,
    int Page,
    int Offset,
    int Length,
    double Zoom,
    double Scroll
);

internal sealed class DocumentViewer : Grid
{
    readonly ComboBox attempts = new() { Visibility = Visibility.Collapsed };
    SubmissionFile[] related = [];
    SubmissionAttempt[] allAttempts = [];
    int latest;
    bool canMark;
    int SelectedAttempt =>
        attempts.SelectedIndex >= 0 && attempts.SelectedIndex < allAttempts.Length
            ? allAttempts[attempts.SelectedIndex].Index
            : latest;
    readonly ComboBox files = new() { DisplayMemberPath = "Name" };
    readonly CheckBox passages = new() { Content = "Passages" };
    readonly Button add = new() { Content = "Mark Selection" };
    readonly NumberBox zoom = new()
    {
        Minimum = 0.5,
        Maximum = 3,
        Value = 1,
        SmallChange = 0.25,
        SpinButtonPlacementMode = NumberBoxSpinButtonPlacementMode.Compact,
    };
    readonly TextBox text = new()
    {
        AcceptsReturn = true,
        IsReadOnly = true,
        TextWrapping = TextWrapping.Wrap,
        HorizontalAlignment = HorizontalAlignment.Stretch,
    };
    readonly ListView pages = new() { SelectionMode = ListViewSelectionMode.Single };
    readonly ContentControl preview = new()
    {
        HorizontalContentAlignment = HorizontalAlignment.Stretch,
        VerticalContentAlignment = VerticalAlignment.Stretch,
    };
    readonly Func<Mark, int, int, Task> edit;
    readonly Func<int> criterion;
    GraderClient? client;
    string route = "",
        gen = "",
        sourceText = "";
    int epoch;
    long generation;
    CancellationTokenSource? reading;
    PdfDocument? pdf;
    InMemoryRandomAccessStream? source;
    Mark[] marks = [];
    internal SubmissionFile? File => files.SelectedItem as SubmissionFile;

    public DocumentViewer(Func<Mark, int, int, Task> edit, Func<int> criterion)
    {
        this.edit = edit;
        this.criterion = criterion;
        RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        RowDefinitions.Add(new RowDefinition());
        Children.Add(attempts);
        AutomationProperties.SetName(attempts, "Submission attempt");
        attempts.SelectionChanged += (_, _) => ChooseAttempt();
        var bar = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6 };
        files.MaxWidth = 225;
        bar.Children.Add(files);
        bar.Children.Add(passages);
        bar.Children.Add(add);
        bar.Children.Add(zoom);
        SetRow(bar, 1);
        Children.Add(bar);
        SetRow(preview, 2);
        Children.Add(preview);
        AutomationProperties.SetName(files, "Submission file");
        AutomationProperties.SetName(zoom, "Zoom");
        AutomationProperties.SetName(text, "Submission passage");
        AutomationProperties.SetName(pages, "Submission pages");
        AutomationProperties.SetAutomationId(text, "submission-passage");
        AutomationProperties.SetAutomationId(add, "mark-selection");
        files.SelectionChanged += async (_, _) => await Load();
        passages.Checked += async (_, _) => await Load();
        passages.Unchecked += async (_, _) => await Load();
        add.Click += async (_, _) =>
        {
            if (File == null)
                return;
            if (ReferenceEquals(preview.Content, text))
            {
                int start = TextAnchor.Map(text.Text, sourceText, text.SelectionStart),
                    end = TextAnchor.Map(
                        text.Text,
                        sourceText,
                        text.SelectionStart + text.SelectionLength
                    );
                if (end > start)
                    await edit(
                        new(File.Key, 1, null, null, sourceText[start..end], start, null, null),
                        criterion(),
                        -1
                    );
            }
            else if (pdf != null)
            {
                await edit(
                    new(
                        File.Key,
                        Math.Max(0, pages.SelectedIndex) + 1,
                        null,
                        null,
                        null,
                        null,
                        null,
                        null
                    ),
                    criterion(),
                    -1
                );
            }
        };
        pages.ItemTemplate = (DataTemplate)
            XamlReader.Load(
                """<DataTemplate xmlns="http://schemas.microsoft.com/winfx/2006/xaml/presentation"><Grid Margin="4"><Image Stretch="Fill"/><Canvas/></Grid></DataTemplate>"""
            );
        pages.ContainerContentChanging += (list, e) =>
        {
            if (
                e.InRecycleQueue
                || e.ItemContainer.ContentTemplateRoot is not Grid g
                || e.Item is not int n
            )
                return;
            _ = Render(g, n);
        };
        zoom.ValueChanged += (_, _) =>
        {
            if (double.IsFinite(zoom.Value))
            {
                text.FontSize = 16 * zoom.Value;
                Rerender();
            }
        };
        pages.SizeChanged += (_, e) =>
        {
            if (Math.Abs(e.PreviousSize.Width - e.NewSize.Width) > 1)
                Rerender();
        };
    }

    public void Open(
        SubmissionFile[] choices,
        int current,
        SubmissionAttempt[] handins,
        bool editable,
        GraderClient api,
        string path,
        string generation,
        long homeworkGeneration
    )
    {
        client = api;
        route = path;
        gen = generation;
        this.generation = homeworkGeneration;
        latest = current;
        related = choices;
        allAttempts = handins;
        canMark = editable;
        attempts.ItemsSource = handins
            .Select(a =>
            {
                string title =
                    a.Label
                    ?? (
                        a.Index == latest ? "Latest submission"
                        : a.Number > 0 ? $"Attempt {a.Number}"
                        : "Earlier submission"
                    );
                if (a.Late)
                    title += " · Late";
                if (a.ModifiedAt > 0)
                    title +=
                        " · "
                        + DateTimeOffset
                            .FromUnixTimeMilliseconds(a.ModifiedAt)
                            .ToLocalTime()
                            .ToString("g");
                return title;
            })
            .ToArray();
        attempts.Visibility =
            handins.Length > 1 || handins.FirstOrDefault()?.Late == true
                ? Visibility.Visible
                : Visibility.Collapsed;
        attempts.SelectedIndex = Array.FindIndex(handins, a => a.Index == latest);
        ChooseAttempt();
    }

    void ChooseAttempt()
    {
        var choices = related.Where(f => f.Submission == SelectedAttempt).ToArray();
        files.ItemsSource = choices;
        files.SelectedIndex = choices.Length > 0 ? 0 : -1;
        add.IsEnabled = canMark && SelectedAttempt == latest;
        if (choices.Length == 0)
            _ = Load();
    }

    async Task Load()
    {
        int revision = ++epoch;
        reading?.Cancel();
        reading?.Dispose();
        reading = new();
        var ct = reading.Token;
        pdf = null;
        pages.ItemsSource = null;
        source?.Dispose();
        source = null;
        var file = File;
        if (file == null || client == null)
        {
            preview.Content = new TextBlock { Text = "No submission files" };
            return;
        }
        passages.Visibility = file.Kind == "document" ? Visibility.Visible : Visibility.Collapsed;
        bool useText =
            file.Kind == "text" || (file.Kind == "document" && passages.IsChecked == true);
        string suffix =
            useText ? "/text"
            : file.Kind is "pdf" or "document" ? "/pdf"
            : "";
        preview.Content = new ProgressRing { IsActive = true };
        try
        {
            var data = await client.BytesAsync(
                $"{route}/files/{file.Id}{suffix}?homeworkGeneration={generation}",
                gen,
                ct
            );
            if (revision != epoch)
                return;
            if (useText)
            {
                sourceText = Encoding.UTF8.GetString(data);
                text.Text = sourceText;
                preview.Content = text;
                return;
            }
            var memory = new InMemoryRandomAccessStream();
            using (var writer = new DataWriter(memory))
            {
                writer.WriteBytes(data);
                await writer.StoreAsync();
                writer.DetachStream();
            }
            memory.Seek(0);
            if (file.Kind is "pdf" or "document")
            {
                var loaded = await PdfDocument.LoadFromStreamAsync(memory);
                if (revision != epoch)
                {
                    memory.Dispose();
                    return;
                }
                source = memory;
                pdf = loaded;
                preview.Content = pages;
                pages.ItemsSource = Enumerable.Range(1, (int)loaded.PageCount).ToArray();
                pages.SelectedIndex = loaded.PageCount > 0 ? 0 : -1;
            }
            else if (file.Kind == "image")
            {
                var image = new BitmapImage();
                await image.SetSourceAsync(memory);
                memory.Dispose();
                if (revision == epoch)
                    preview.Content = new Image { Source = image };
            }
            else
            {
                memory.Dispose();
                preview.Content = new TextBlock { Text = "Preview unavailable for this file." };
            }
        }
        catch (Exception ex)
        {
            if (revision == epoch)
                preview.Content = new TextBlock
                {
                    Text = ex.Message,
                    TextWrapping = TextWrapping.Wrap,
                };
        }
    }

    void Rerender()
    {
        if (pdf == null)
            return;
        if (pages.ItemsPanelRoot is not ItemsStackPanel panel)
            return;
        for (int i = Math.Max(0, panel.FirstCacheIndex); i <= panel.LastCacheIndex; i++)
            if (pages.ContainerFromIndex(i) is ListViewItem { ContentTemplateRoot: Grid g })
                _ = Render(g, i + 1);
    }

    async Task Render(Grid grid, int pageNumber)
    {
        var doc = pdf;
        if (doc == null || pageNumber < 1 || pageNumber > doc.PageCount)
            return;
        var tag = new object();
        grid.Tag = tag;
        var pageImage = (Image)grid.Children[0];
        var canvas = (Canvas)grid.Children[1];
        canvas.Children.Clear();
        pageImage.Source = null;
        try
        {
            using var page = doc.GetPage((uint)(pageNumber - 1));
            var size = page.Size;
            var width = Math.Clamp((pages.ActualWidth - 32) * zoom.Value, 120, 2400);
            grid.Width = width;
            grid.Height = width * size.Height / size.Width;
            using var stream = new InMemoryRandomAccessStream();
            await page.RenderToStreamAsync(
                stream,
                new PdfPageRenderOptions
                {
                    DestinationWidth = (uint)
                        Math.Ceiling(width * (XamlRoot?.RasterizationScale ?? 1)),
                }
            );
            if (grid.Tag != tag || doc != pdf)
                return;
            stream.Seek(0);
            var bitmap = new BitmapImage();
            await bitmap.SetSourceAsync(stream);
            if (grid.Tag != tag || doc != pdf)
                return;
            pageImage.Source = bitmap;
            Draw(canvas, pageNumber, grid.Width, grid.Height);
        }
        catch (Exception e)
        {
            if (grid.Tag == tag)
                canvas.Children.Add(new TextBlock { Text = e.Message });
        }
    }

    void Draw(Canvas canvas, int page, double width, double height)
    {
        canvas.Children.Clear();
        foreach (
            var m in marks.Where(m => m.File == File?.Key && m.Page == page && m.TextStart == null)
        )
        {
            if (SelectedAttempt != latest && related.Count(f => f.Key == m.File) != 1)
                continue;
            var b = m.Bounds ?? new Bounds(.88, .01, .98, .08);
            var button = new Button
            {
                Content = m.Deducted > 0 ? $"−{m.Deducted}" : "✎",
                Width = Math.Max(10, (b.Right - b.Left) * width),
                Height = Math.Max(10, (b.Bottom - b.Top) * height),
                Padding = new Thickness(0),
                Opacity = .8,
            };
            AutomationProperties.SetName(button, m.Note ?? $"Annotation on page {page}");
            ToolTipService.SetToolTip(button, m.Note);
            if (SelectedAttempt == latest && canMark)
                button.Click += async (_, _) => await edit(m, -1, -2);
            Canvas.SetLeft(button, b.Left * width);
            Canvas.SetTop(button, b.Top * height);
            canvas.Children.Add(button);
        }
        canvas.Background = new SolidColorBrush(Microsoft.UI.Colors.Transparent);
        Point start = default;
        bool dragging = false;
        // Replace the selection surface with each render. Annotation buttons stay above it.
        if (!canMark || SelectedAttempt != latest)
            return;
        var surface = new Border
        {
            Width = width,
            Height = height,
            Background = new SolidColorBrush(Microsoft.UI.Colors.Transparent),
        };
        surface.PointerPressed += (_, e) =>
        {
            if (!e.GetCurrentPoint(surface).Properties.IsLeftButtonPressed)
                return;
            dragging = true;
            start = e.GetCurrentPoint(surface).Position;
            surface.CapturePointer(e.Pointer);
            pages.SelectedIndex = page - 1;
        };
        surface.PointerReleased += async (_, e) =>
        {
            if (!dragging || File == null)
                return;
            dragging = false;
            surface.ReleasePointerCapture(e.Pointer);
            var end = e.GetCurrentPoint(surface).Position;
            if (Math.Abs(end.X - start.X) < 4 || Math.Abs(end.Y - start.Y) < 4)
                return;
            var b = new Bounds(
                Math.Clamp(Math.Min(start.X, end.X) / width, 0, 1),
                Math.Clamp(Math.Min(start.Y, end.Y) / height, 0, 1),
                Math.Clamp(Math.Max(start.X, end.X) / width, 0, 1),
                Math.Clamp(Math.Max(start.Y, end.Y) / height, 0, 1)
            );
            await edit(new(File.Key, page, null, null, null, null, b, null), criterion(), -1);
        };
        canvas.Children.Insert(0, surface);
    }

    public void SetMarks(Mark[] next)
    {
        if (marks.SequenceEqual(next))
            return;
        marks = next;
        if (pages.ItemsPanelRoot is not ItemsStackPanel panel)
            return;
        for (int i = Math.Max(0, panel.FirstCacheIndex); i <= panel.LastCacheIndex; i++)
            if (
                pages.ContainerFromIndex(i) is ListViewItem { ContentTemplateRoot: Grid g }
                && g.Children[1] is Canvas c
                && g.ActualWidth > 0
            )
                Draw(c, i + 1, g.ActualWidth, g.ActualHeight);
    }

    static ScrollViewer? Scroller(DependencyObject root)
    {
        if (root is ScrollViewer s)
            return s;
        for (int i = 0; i < VisualTreeHelper.GetChildrenCount(root); i++)
            if (Scroller(VisualTreeHelper.GetChild(root, i)) is { } found)
                return found;
        return null;
    }

    public DocumentPosition Position() =>
        new(
            File?.Id ?? -1,
            pages.SelectedIndex,
            text.SelectionStart,
            text.SelectionLength,
            zoom.Value,
            Scroller(preview)?.VerticalOffset ?? 0
        );

    public void Restore(DocumentPosition p, Control? invoker)
    {
        if (File?.Id != p.File)
        {
            FocusPassage();
            return;
        }
        zoom.Value = p.Zoom;
        if (preview.Content is Control control)
            control.Focus(FocusState.Keyboard);
        else
            invoker?.Focus(FocusState.Keyboard);
        if (ReferenceEquals(preview.Content, text))
            text.Select(
                Math.Min(p.Offset, text.Text.Length),
                Math.Min(p.Length, text.Text.Length - Math.Min(p.Offset, text.Text.Length))
            );
        if (ReferenceEquals(preview.Content, pages) && p.Page >= 0 && p.Page < pages.Items.Count)
        {
            pages.SelectedIndex = p.Page;
            pages.ScrollIntoView(pages.Items[p.Page]);
        }
        Scroller(preview)?.ChangeView(null, p.Scroll, null, true);
    }

    public void FocusPassage()
    {
        if (preview.Content is Control c)
            c.Focus(FocusState.Keyboard);
    }

    public async Task Locate(Mark mark)
    {
        var matches = related.Where(f => f.Key == mark.File).ToArray();
        var file =
            matches.FirstOrDefault(f => f.Submission == latest)
            ?? (matches.Length == 1 ? matches[0] : null);
        if (file == null)
            return;
        attempts.SelectedIndex = Array.FindIndex(allAttempts, a => a.Index == file.Submission);
        files.SelectedItem = file;
        passages.IsChecked = mark.TextStart.HasValue;
        await Load();
        if (mark.TextStart is int start)
        {
            int a = TextAnchor.Map(sourceText, text.Text, start);
            int b = TextAnchor.Map(sourceText, text.Text, start + (mark.Quote?.Length ?? 0));
            text.Select(a, b - a);
        }
        else if (mark.Page > 0 && mark.Page <= pages.Items.Count)
        {
            pages.SelectedIndex = mark.Page - 1;
            pages.ScrollIntoView(pages.SelectedItem);
        }
        FocusPassage();
    }
}
