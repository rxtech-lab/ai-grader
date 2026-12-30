using System.Text.Json;
using AiGrader.Core;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Automation.Peers;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media;
using Windows.System;

namespace AiGrader.App;

internal sealed partial class MainWindow
{
    readonly Grid workspace = new(),
        editorPane = new(),
        queuePane = new();
    readonly SplitView studentSplit = new()
    {
        PanePlacement = SplitViewPanePlacement.Left,
        OpenPaneLength = 248,
    };
    readonly SplitView gradesSplit = new()
    {
        PanePlacement = SplitViewPanePlacement.Right,
        OpenPaneLength = 300,
    };
    readonly StackPanel gradesPanel = Stack(),
        activity = Stack(),
        markList = Stack();
    readonly TextBlock connection = Label(""),
        selectedName = Label(""),
        feedback = Label("");
    readonly ListView students = new()
    {
        SelectionMode = ListViewSelectionMode.Single,
        DisplayMemberPath = "Label",
    };
    readonly ComboBox filter = new()
    {
        ItemsSource = new[] { "All", "To grade", "Graded", "Issues" },
        SelectedIndex = 0,
    };
    readonly TextBox search = new() { PlaceholderText = "Search students" };
    readonly Dictionary<int, (TextBox Box, TextBlock Error)> fields = new();
    readonly Dictionary<EditKey, Draft> drafts = new();
    readonly HashSet<EditKey> saving = new();
    string? currentFields;
    bool refreshing,
        compact,
        allowingClose;
    int activeCriterion;
    Control? returnElement;
    DocumentPosition? savedPosition;

    sealed record EditorSelection(EditKey Key, TextBox Box, int Start, int Length);

    EditorSelection? lastSelection,
        resizeSelection;
    bool keepGradesOnResize,
        gradesOverlayOpen;
    Control? resizeFocus;
    Microsoft.UI.Dispatching.DispatcherQueueTimer? resizeTimer;
    DocumentViewer viewer = null!;
    double queueWidth = 248,
        gradeWidth = 300;

    void Command(CommandBar bar, string name, Func<Task> action)
    {
        var b = new AppBarButton { Label = name, Icon = new SymbolIcon(Symbol.Go) };
        b.Click += async (_, _) =>
        {
            try
            {
                await action();
            }
            catch (Exception e)
            {
                await Error(e);
            }
        };
        bar.SecondaryCommands.Add(b);
    }

    void Shortcut(VirtualKey key, VirtualKeyModifiers modifiers, Action action)
    {
        var a = new KeyboardAccelerator { Key = key, Modifiers = modifiers };
        a.Invoked += (_, e) =>
        {
            if (inHomework)
            {
                e.Handled = true;
                action();
            }
        };
        root.KeyboardAccelerators.Add(a);
    }

    void SetupReview()
    {
        resizeTimer = DispatcherQueue.CreateTimer();
        resizeTimer.Interval = TimeSpan.FromMilliseconds(240);
        resizeTimer.IsRepeating = false;
        resizeTimer.Tick += (_, _) =>
        {
            var selection = resizeSelection;
            if (!inHomework || !compact || !keepGradesOnResize)
                return;
            gradesSplit.IsPaneOpen = true;
            if (selection != null && CurrentKey(activeCriterion) == selection.Key)
            {
                selection.Box.Focus(FocusState.Keyboard);
                selection.Box.Select(selection.Start, selection.Length);
            }
            else
                resizeFocus?.Focus(FocusState.Keyboard);
            FinishResize();
        };
        viewer = new DocumentViewer(EditMark, () => activeCriterion);
        workspace.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        workspace.RowDefinitions.Add(
            new RowDefinition { Height = new GridLength(1, GridUnitType.Star) }
        );
        workspace.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        var bar = new CommandBar { DefaultLabelPosition = CommandBarDefaultLabelPosition.Right };
        void Primary(string name, Symbol icon, Action fn)
        {
            var b = new AppBarButton { Label = name, Icon = new SymbolIcon(icon) };
            b.Click += (_, _) => fn();
            bar.PrimaryCommands.Add(b);
        }
        Primary("Students", Symbol.People, () => ShowStudents(false));
        Primary("Grades", Symbol.Edit, ToggleGrades);
        Command(bar, "Grading Questions…", GradingQuestions);
        Command(bar, "Grade / Regrade", () => Grade(false));
        Command(bar, "Grade Selected Submissions…", BatchGrade);
        Command(bar, "Grade All Pending", () => Grade(true));
        Command(bar, "Cancel Grading", () => Action(route + "/cancel", new { }));
        Command(
            bar,
            "Cancel Selected Submission",
            () =>
                review.Current is { Queue: >= 0 } r
                    ? Action(route + "/cancel", new { indices = new[] { r.Queue } })
                    : Task.CompletedTask
        );
        Command(bar, "Submission Files", SourceDialog);
        Command(bar, "Edit Rubric", () => Rubric(review.Session?.Homework));
        Command(bar, "Rename Homework", RenameHomework);
        Command(bar, "Export Grades", ExportGrades);
        Command(bar, "Save Annotated PDF", ExportPdf);
        Command(bar, "Delete Homework", DeleteHomework);
        workspace.Children.Add(bar);
        Grid.SetRow(studentSplit, 1);
        workspace.Children.Add(studentSplit);
        Grid.SetRow(connection, 2);
        workspace.Children.Add(connection);
        var queue = new Grid { Margin = new Thickness(8) };
        queue.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        queue.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        queue.RowDefinitions.Add(new RowDefinition());
        queue.Children.Add(search);
        Grid.SetRow(filter, 1);
        queue.Children.Add(filter);
        Grid.SetRow(students, 2);
        queue.Children.Add(students);
        queuePane.Children.Add(queue);
        studentSplit.Pane = queuePane;
        studentSplit.Content = gradesSplit;
        gradesSplit.Content = viewer;
        gradesSplit.Pane = editorPane;
        var editor = Stack();
        editor.Margin = new Thickness(12);
        var tabs = new SelectorBar();
        var gradesTab = new SelectorBarItem { Text = "Grades" };
        var activityTab = new SelectorBarItem { Text = "Activity" };
        tabs.Items.Add(gradesTab);
        tabs.Items.Add(activityTab);
        tabs.SelectedItem = gradesTab;
        activity.Visibility = Visibility.Collapsed;
        tabs.SelectionChanged += (_, _) =>
        {
            var grades = tabs.SelectedItem == gradesTab ? Visibility.Visible : Visibility.Collapsed;
            gradesPanel.Visibility = feedback.Visibility = markList.Visibility = grades;
            activity.Visibility =
                grades == Visibility.Collapsed ? Visibility.Visible : Visibility.Collapsed;
        };
        editor.Children.Add(tabs);
        editor.Children.Add(selectedName);
        editor.Children.Add(gradesPanel);
        editor.Children.Add(feedback);
        editor.Children.Add(markList);
        editor.Children.Add(activity);
        var editorScroll = new ScrollViewer { Content = editor };
        AutomationProperties.SetName(editorScroll, "Grade inspector");
        AutomationProperties.SetAutomationId(editorScroll, "grades-editor");
        editorPane.Children.Add(editorScroll);
        AddResizer(queuePane, false);
        AddResizer(editorPane, true);
        search.TextChanged += (_, _) =>
        {
            review.Search = search.Text;
            UpdateList();
        };
        filter.SelectionChanged += (_, _) =>
        {
            review.Filter = (QueueFilter)filter.SelectedIndex;
            UpdateList();
        };
        students.SelectionChanged += (_, _) =>
        {
            if (!refreshing && students.SelectedItem is Row r)
                Select(r.Id, false);
        };
        students.ContainerContentChanging += (_, e) =>
        {
            e.ItemContainer.ContextFlyout = null;
            if (e.InRecycleQueue || e.Item is not Row row)
                return;
            AutomationProperties.SetAutomationId(e.ItemContainer, "student-" + row.Id);
            var menu = new MenuFlyout();
            if (row.RosterStudent is { } student && review.Session is { } session)
            {
                var remove = new MenuFlyoutItem { Text = "Remove Student from Class…" };
                remove.Click += async (_, _) =>
                {
                    try
                    {
                        if (CommitCurrent())
                            await RemoveClassStudent(session.Homework.ClassId, student);
                    }
                    catch (Exception ex)
                    {
                        await Error(ex);
                    }
                };
                menu.Items.Add(remove);
            }
            if (row.GroupName != null)
            {
                var rename = new MenuFlyoutItem { Text = "Rename Group…" };
                rename.Click += async (_, _) =>
                {
                    try
                    {
                        await RenameGroup(row.Id);
                    }
                    catch (Exception ex)
                    {
                        await Error(ex);
                    }
                };
                menu.Items.Add(rename);
            }
            if (menu.Items.Count > 0)
                e.ItemContainer.ContextFlyout = menu;
        };
        root.SizeChanged += (_, e) =>
        {
            if (inHomework)
                Layout(e.NewSize.Width);
        };
        gradesSplit.PaneClosing += (_, e) =>
        {
            // SplitView also asks to close while its template changes. Only an explicit
            // dismissal should validate the draft or take focus out of this editor.
            if (inHomework && compact && gradesOverlayOpen && !allowingClose)
                e.Cancel = true;
        };
        gradesSplit.PaneClosed += (_, _) =>
        {
            if (inHomework && compact && gradesOverlayOpen)
            {
                DispatcherQueue.TryEnqueue(() =>
                {
                    if (inHomework && compact && gradesOverlayOpen)
                        gradesSplit.IsPaneOpen = true;
                });
                return;
            }
            if (inHomework && !gradesSplit.IsPaneOpen && savedPosition != null)
                DispatcherQueue.TryEnqueue(RestorePassage);
        };
        Shortcut(VirtualKey.F, VirtualKeyModifiers.Control, () => ShowStudents(true));
        Shortcut(VirtualKey.G, VirtualKeyModifiers.Control, ToggleGrades);
        root.AddHandler(
            UIElement.PointerPressedEvent,
            new PointerEventHandler(
                (_, e) =>
                {
                    if (keepGradesOnResize)
                        FinishResize();
                    var pointer = e.GetCurrentPoint(root).Properties;
                    if (pointer.IsXButton1Pressed && inHomework)
                    {
                        e.Handled = true;
                        Back();
                    }
                    else if (
                        compact
                        && gradesOverlayOpen
                        && pointer.IsLeftButtonPressed
                        && e.OriginalSource is DependencyObject target
                        && Within(gradesSplit, target)
                        && !Within(editorPane, target)
                    )
                    {
                        e.Handled = true;
                        CloseGrades();
                    }
                }
            ),
            true
        );
        root.PreviewKeyDown += (_, e) =>
        {
            if (!inHomework)
                return;
            if (keepGradesOnResize && gradesSplit.IsPaneOpen)
                FinishResize();
            bool Down(VirtualKey key) =>
                (
                    Microsoft.UI.Input.InputKeyboardSource.GetKeyStateForCurrentThread(key)
                    & Windows.UI.Core.CoreVirtualKeyStates.Down
                ) != 0;
            if (
                e.Key is (VirtualKey.Down or VirtualKey.Up)
                && Down(VirtualKey.Control)
                && Down(VirtualKey.Menu)
            )
            {
                e.Handled = true;
                Move(e.Key == VirtualKey.Down ? 1 : -1);
                return;
            }
            if (e.Key == VirtualKey.GoBack || (e.Key == VirtualKey.Left && Down(VirtualKey.Menu)))
            {
                e.Handled = true;
                Back();
                return;
            }
            if (e.Key != VirtualKey.Escape)
                return;
            if (
                CurrentKey(activeCriterion) is { } key
                && drafts.ContainsKey(key)
                && !saving.Contains(key)
            )
            {
                drafts.Remove(key);
                UpdateFields();
                e.Handled = true;
                return;
            }
            if (compact && gradesSplit.IsPaneOpen)
            {
                e.Handled = true;
                CloseGrades();
            }
        };
        AutomationProperties.SetName(search, "Search students");
        AutomationProperties.SetName(filter, "Queue filter");
    }

    void AddResizer(Grid pane, bool right)
    {
        var thumb = new Thumb
        {
            Width = 5,
            HorizontalAlignment = right ? HorizontalAlignment.Left : HorizontalAlignment.Right,
        };
        AutomationProperties.SetName(thumb, right ? "Grade pane width" : "Student pane width");
        thumb.DragDelta += (_, e) =>
        {
            if (right)
            {
                gradeWidth = Math.Clamp(gradeWidth - e.HorizontalChange, 200, 440);
                gradesSplit.OpenPaneLength = gradeWidth;
            }
            else
            {
                queueWidth = Math.Clamp(queueWidth + e.HorizontalChange, 175, 380);
                studentSplit.OpenPaneLength = queueWidth;
            }
        };
        pane.Children.Add(thumb);
    }

    void Layout(double width)
    {
        bool narrow = width < 840,
            queueOverlay = width < 1200;
        bool wasCompact = compact;
        bool wasQueueOverlay = studentSplit.DisplayMode == SplitViewDisplayMode.Overlay;
        var focused = FocusManager.GetFocusedElement(root.XamlRoot) as DependencyObject;
        bool insideGrades = Within(editorPane, focused);
        bool dirty = drafts.Keys.Any(k =>
            k.Gradebook == Book && k.Row == review.Selected && k.Homework == route
        );
        bool keepGrades = insideGrades || dirty;
        compact = narrow;
        if (narrow && (!wasCompact || gradesSplit.IsPaneOpen) && keepGrades && !keepGradesOnResize)
        {
            if (!wasCompact)
                SavePassage();
            keepGradesOnResize = true;
            resizeFocus = insideGrades ? focused as Control : null;
            if (
                lastSelection is { } last
                && CurrentKey(activeCriterion) == last.Key
                && (Within(last.Box, focused) || (dirty && focused == null))
            )
                resizeSelection = last;
        }
        if (!narrow)
        {
            gradesOverlayOpen = false;
            FinishResize();
        }
        else if (!wasCompact)
            gradesOverlayOpen = keepGrades;
        studentSplit.DisplayMode = queueOverlay
            ? SplitViewDisplayMode.Overlay
            : SplitViewDisplayMode.Inline;
        if (!queueOverlay || !wasQueueOverlay)
            studentSplit.IsPaneOpen = !queueOverlay;
        gradesSplit.DisplayMode = narrow
            ? SplitViewDisplayMode.Overlay
            : SplitViewDisplayMode.Inline;
        gradesSplit.IsPaneOpen = !narrow || gradesOverlayOpen;
        editorPane.TabFocusNavigation = compact
            ? KeyboardNavigationMode.Cycle
            : KeyboardNavigationMode.Local;
        if (keepGradesOnResize)
        {
            resizeTimer?.Stop();
            resizeTimer?.Start();
        }
    }

    static bool Within(DependencyObject ancestor, DependencyObject? element)
    {
        for (var view = element; view != null; view = VisualTreeHelper.GetParent(view))
            if (view == ancestor)
                return true;
        return false;
    }

    void SavePassage()
    {
        savedPosition = viewer.Position();
        returnElement = FocusManager.GetFocusedElement(root.XamlRoot) as Control;
    }

    void RestorePassage()
    {
        if (savedPosition != null)
            viewer.Restore(savedPosition, returnElement);
        savedPosition = null;
        returnElement = null;
    }

    void ToggleGrades()
    {
        if (gradesSplit.IsPaneOpen)
        {
            CloseGrades();
            return;
        }
        SavePassage();
        if (studentSplit.DisplayMode == SplitViewDisplayMode.Overlay)
            studentSplit.IsPaneOpen = false;
        gradesOverlayOpen = compact;
        gradesSplit.IsPaneOpen = true;
        if (fields.TryGetValue(activeCriterion, out var f))
            DispatcherQueue.TryEnqueue(() => f.Box.Focus(FocusState.Keyboard));
    }

    void FinishResize()
    {
        keepGradesOnResize = false;
        resizeFocus = null;
        resizeSelection = null;
        resizeTimer?.Stop();
    }

    bool CloseGrades()
    {
        FinishResize();
        if (!CommitCurrent())
            return false;
        gradesOverlayOpen = false;
        allowingClose = true;
        gradesSplit.IsPaneOpen = false;
        allowingClose = false;
        return true;
    }

    void ShowStudents(bool focusSearch)
    {
        bool open = focusSearch || !studentSplit.IsPaneOpen;
        if (open && compact && gradesOverlayOpen)
        {
            if (!CloseGrades())
                return;
            savedPosition = null;
            returnElement = null;
        }
        studentSplit.IsPaneOpen = open;
        if (focusSearch)
        {
            search.Focus(FocusState.Keyboard);
            search.SelectAll();
        }
    }

    void Back()
    {
        if (!inHomework)
            return;
        if (compact && gradesSplit.IsPaneOpen)
        {
            CloseGrades();
            return;
        }
        if (studentSplit.DisplayMode == SplitViewDisplayMode.Overlay && studentSplit.IsPaneOpen)
        {
            studentSplit.IsPaneOpen = false;
            return;
        }
        if (CommitCurrent() && course.HasValue)
            _ = NavigateBack();
    }

    async Task NavigateBack()
    {
        try
        {
            await OpenClass(course!.Value);
        }
        catch (Exception e)
        {
            await Error(e);
        }
    }

    void UpdateList()
    {
        refreshing = true;
        var visible = review.Visible();
        if (students.ItemsSource is not Row[] old || !old.SequenceEqual(visible))
            students.ItemsSource = visible;
        students.SelectedItem = visible.FirstOrDefault(r => r.Id == review.Selected);
        refreshing = false;
    }

    void Select(string id, bool focus)
    {
        if (id == review.Selected)
            return;
        if (!CommitCurrent())
        {
            UpdateList();
            return;
        }
        review.Selected = id;
        if (studentSplit.DisplayMode == SplitViewDisplayMode.Overlay)
            studentSplit.IsPaneOpen = false;
        Refresh();
        if (focus)
        {
            if (fields.TryGetValue(activeCriterion, out var f) && f.Box.IsEnabled)
            {
                if (!f.Box.Focus(FocusState.Keyboard))
                    DispatcherQueue.TryEnqueue(() =>
                    {
                        if (review.Selected == id)
                            f.Box.Focus(FocusState.Keyboard);
                    });
            }
            else
                viewer.FocusPassage();
        }
    }

    void Move(int delta)
    {
        if (review.Neighbor(delta) is { } next)
            Select(next, true);
    }

    EditKey? CurrentKey(int i) =>
        review.Current is { } r ? new(Book, course ?? 0, route, r.Id, i) : null;

    void Refresh()
    {
        UpdateList();
        UpdateFields();
        if (review.Current is not { } row || review.Session is not { } s)
            return;
        selectedName.Text = row.Name;
        feedback.Text = review.Record(row)?.Feedback ?? "";
        var job = review.Jobs.GetValueOrDefault(row.Queue);
        activity.Children.Clear();
        if (job != null)
        {
            activity.Children.Add(Label(job.Error ?? job.Status));
            if (job.Issue != null)
                activity.Children.Add(Button("Answer Question…", GradingQuestions));
            foreach (var l in job.Log ?? [])
                activity.Children.Add(Label(l.Text));
        }
        var identity = $"{Book}/{route}/{s.Generation}/{row.Id}";
        var grades = review.Grades(row);
        var byQuestion = grades.ToDictionary(g => g.Index, g => g.Annotations ?? []);
        if (job?.Status is "grading" or "canceling")
            foreach (var (q, marks) in job.Drawings ?? [])
                byQuestion[q] = marks;
        if (documentKey != identity)
        {
            documentKey = identity;
            var attempts =
                row.ReviewAttempts
                ?? s.Submissions?.FirstOrDefault(h => h.Index == row.Submission)?.Attempts
                ?? [];
            var ids = attempts.Select(a => a.Index).Append(row.Submission).ToHashSet();
            viewer.Open(
                s.Files.Where(f => ids.Contains(f.Submission)).ToArray(),
                row.Submission,
                attempts,
                row.Record >= 0,
                api!,
                route,
                Gen,
                s.Generation
            );
        }
        viewer.SetMarks(byQuestion.Values.SelectMany(m => m).ToArray());
        markList.Children.Clear();
        foreach (var grade in grades)
        foreach (var (mark, i) in (grade.Annotations ?? []).Select((m, i) => (m, i)))
            markList.Children.Add(
                Button(
                    mark.Note ?? mark.Quote ?? $"Page {mark.Page}",
                    async () =>
                    {
                        await viewer.Locate(mark);
                        await EditMark(mark, grade.Index, i);
                    }
                )
            );
    }

    string? documentKey;

    void UpdateFields()
    {
        if (review.Session is not { } session || review.Current is not { } row)
            return;
        var identity = JsonSerializer.Serialize(
            new
            {
                Book,
                route,
                row.Id,
                session.Homework.Questions,
            }
        );
        if (identity != currentFields)
        {
            currentFields = identity;
            fields.Clear();
            gradesPanel.Children.Clear();
            gradesPanel.Children.Add(adjustmentSummary);
            adjustPoints = Button("Adjust Points…", AdjustPoints);
            gradesPanel.Children.Add(adjustPoints);
            foreach (var (q, i) in session.Homework.Questions.Select((q, i) => (q, i)))
            {
                var box = new TextBox { Header = $"{q.Title} / {q.TotalPoints}" };
                AutomationProperties.SetAutomationId(box, $"score-{row.Id}-{i}");
                var error = Label("");
                AutomationProperties.SetLiveSetting(error, AutomationLiveSetting.Assertive);
                gradesPanel.Children.Add(box);
                gradesPanel.Children.Add(error);
                fields[i] = (box, error);
                var key = CurrentKey(i)!;
                void RememberSelection() =>
                    lastSelection = new(key, box, box.SelectionStart, box.SelectionLength);
                box.GotFocus += (_, _) =>
                {
                    activeCriterion = i;
                    RememberSelection();
                };
                box.SelectionChanged += (_, _) =>
                {
                    if (box.FocusState != FocusState.Unfocused)
                        RememberSelection();
                };
                box.TextChanging += (_, _) =>
                {
                    if (!refreshing)
                    {
                        drafts[key] = new(box.Text);
                        error.Text = "";
                    }
                };
                box.KeyDown += (_, e) =>
                {
                    if (e.Key == VirtualKey.Enter)
                    {
                        e.Handled = true;
                        Submit(key);
                    }
                };
            }
        }
        UpdateAdjustment(row, session);
        refreshing = true;
        var grades = review.Grades(row);
        foreach (var (i, f) in fields)
        {
            var draft = drafts.GetValueOrDefault(CurrentKey(i)!);
            var text =
                draft?.Raw ?? grades.FirstOrDefault(g => g.Index == i)?.Score.ToString() ?? "";
            if (f.Box.Text != text)
                f.Box.Text = text;
            f.Error.Text = draft?.Error ?? "";
            f.Box.IsEnabled =
                row.Record >= 0
                && (
                    draft != null
                    || review.Jobs.GetValueOrDefault(row.Queue)?.Status
                        is not ("grading" or "canceling")
                );
        }
        refreshing = false;
    }
}
