using System.Text.Json;
using System.Text.Json.Nodes;
using AiGrader.Core;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;

namespace AiGrader.App;

internal sealed partial class MainWindow
{
    static TextBox Field(StackPanel panel, string title, string? value = null)
    {
        var field = new TextBox { Header = title, Text = value ?? "" };
        panel.Children.Add(field);
        return field;
    }

    static ComboBox Options(StackPanel panel, string title, string[] items, int selected = 0)
    {
        var box = new ComboBox
        {
            Header = title,
            ItemsSource = items,
            SelectedIndex = selected,
            HorizontalAlignment = HorizontalAlignment.Stretch,
        };
        panel.Children.Add(box);
        return box;
    }

    async Task<bool> Confirm(string title, string description, string confirm)
    {
        var d = Dialog(title, description, "Cancel");
        d.PrimaryButtonText = confirm;
        return await d.ShowAsync() == ContentDialogResult.Primary;
    }

    // Keep invalid drafts in their original dialog and surface progress above the fields.
    async Task Form(string title, StackPanel panel, string submit, Func<Task> save) =>
        await PrepareForm(title, panel, submit, save).ShowAsync();

    ContentDialog PrepareForm(string title, StackPanel panel, string submit, Func<Task> save)
    {
        var message = Label("");
        panel.Children.Add(message);
        var work = new ProgressRing { IsActive = false, Visibility = Visibility.Collapsed };
        var g = new Grid();
        g.Children.Add(new ScrollViewer { Content = panel, MaxHeight = 540 });
        g.Children.Add(work);
        var d = Dialog(title, g, "Cancel");
        d.PrimaryButtonText = submit;
        d.PrimaryButtonClick += async (_, e) =>
        {
            var def = e.GetDeferral();
            d.IsPrimaryButtonEnabled = false;
            panel.IsHitTestVisible = false;
            work.IsActive = true;
            work.Visibility = Visibility.Visible;
            try
            {
                await save();
            }
            catch (Exception ex)
            {
                e.Cancel = true;
                message.Text = ex.Message;
                Announce(ex.Message);
            }
            finally
            {
                work.Visibility = Visibility.Collapsed;
                work.IsActive = false;
                panel.IsHitTestVisible = true;
                d.IsPrimaryButtonEnabled = true;
                def.Complete();
            }
        };
        return d;
    }

    async Task Admin(string key)
    {
        switch (key)
        {
            case "New Class":
                await ClassDialog(false);
                break;
            case "Database":
                await DatabaseDialog();
                break;
            case "Students":
                await StudentDirectory();
                break;
            case "Assistant":
            case "Export Assistant":
                await ChatDialog(key == "Export Assistant");
                break;
            case "Recycle Bin":
                await Recycle();
                break;
            case "Containers":
                await Containers();
                break;
        }
    }

    async Task DatabaseDialog()
    {
        if (api == null)
            return;
        db = await api.SendAsync<DatabaseState>("/api/database");
        var gen = Gen;
        var p = Stack();
        var choices = Options(p, "Connection", ["New or edited connection", .. db.Profiles ?? []]);
        var type = Options(p, "Database type", ["sqlite", "turso", "postgres"]);
        var location = Field(p, "Database path or Turso URL", db.Detected);
        var password = new PasswordBox
        {
            Header = "PostgreSQL connection string",
            Visibility = Visibility.Collapsed,
        };
        p.Children.Add(password);
        var token = new PasswordBox { Header = "Turso token", Visibility = Visibility.Collapsed };
        p.Children.Add(token);
        var create = new CheckBox { Content = "Create a gradebook at an empty destination" };
        p.Children.Add(create);
        var result = Label("");
        p.Children.Add(result);
        object Profile() =>
            new
            {
                kind = (string)type.SelectedItem,
                location = type.SelectedIndex == 2 ? password.Password : location.Text,
                token = token.Password,
            };
        void Apply(JsonElement profile)
        {
            choices.SelectedIndex = 0;
            type.SelectedItem = profile.GetProperty("kind").GetString();
            if (type.SelectedIndex == 2)
                password.Password = profile.GetProperty("location").GetString()!;
            else
                location.Text = profile.GetProperty("location").GetString()!;
            token.Password = profile.TryGetProperty("token", out var t) ? t.GetString()! : "";
        }
        type.SelectionChanged += (_, _) =>
        {
            location.Visibility =
                type.SelectedIndex == 2 ? Visibility.Collapsed : Visibility.Visible;
            password.Visibility =
                type.SelectedIndex == 2 ? Visibility.Visible : Visibility.Collapsed;
            token.Visibility = type.SelectedIndex == 1 ? Visibility.Visible : Visibility.Collapsed;
        };
        p.Children.Add(
            Button(
                "Open SQLite File…",
                async () =>
                {
                    if (await Pick() is { } f)
                        location.Text = f;
                }
            )
        );
        p.Children.Add(
            Button(
                "New SQLite File…",
                async () =>
                {
                    if (await Pick(save: "grader.db") is { } f)
                    {
                        location.Text = f;
                        create.IsChecked = true;
                    }
                }
            )
        );
        p.Children.Add(
            Button(
                "Test Connection",
                async () =>
                {
                    try
                    {
                        var r = await api.SendAsync<JsonElement>(
                            "/api/database/probe",
                            new { profile = Profile() }
                        );
                        result.Text = r.GetProperty("kind").GetString();
                    }
                    catch (Exception ex)
                    {
                        result.Text = ex.Message;
                    }
                }
            )
        );
        p.Children.Add(
            Button(
                "Edit Saved Connection",
                async () =>
                {
                    if (choices.SelectedIndex > 0)
                        Apply(
                            await api.SendAsync<JsonElement>(
                                "/api/database/edit",
                                new { key = choices.SelectedItem }
                            )
                        );
                }
            )
        );
        p.Children.Add(
            Button(
                "Import Legacy Connection",
                async () => Apply(await api.SendAsync<JsonElement>("/api/database/import", new { }))
            )
        );
        bool reset = false,
            unlock = false,
            activated = false;
        var d = Dialog("Database", new ScrollViewer { Content = p }, "Cancel");
        d.PrimaryButtonText = db.Unlocked ? "Save and Use" : "Unlock…";
        d.SecondaryButtonText = "Reset…";
        d.SecondaryButtonClick += (_, _) => reset = true;
        d.PrimaryButtonClick += async (_, e) =>
        {
            if (!db.Unlocked)
            {
                unlock = true;
                return;
            }
            var hold = e.GetDeferral();
            d.IsPrimaryButtonEnabled = false;
            try
            {
                if (choices.SelectedIndex > 0)
                    await api.SendAsync<JsonElement>(
                        "/api/database/activate",
                        new { generation = gen, key = choices.SelectedItem }
                    );
                else
                {
                    var profile = Profile();
                    var probe = await api.SendAsync<JsonElement>(
                        "/api/database/probe",
                        new { profile }
                    );
                    string? kind = probe.GetProperty("kind").GetString();
                    if (kind != "recognized" && !(kind == "empty" && create.IsChecked == true))
                        throw new IOException(
                            "Choose a recognized database or confirm creation at this destination."
                        );
                    await api.SendAsync<JsonElement>(
                        "/api/database/activate",
                        new
                        {
                            generation = gen,
                            profile,
                            create = create.IsChecked == true,
                        }
                    );
                }
                activated = true;
            }
            catch (Exception ex)
            {
                result.Text = ex.Message;
                e.Cancel = true;
            }
            finally
            {
                d.IsPrimaryButtonEnabled = true;
                hold.Complete();
            }
        };
        await d.ShowAsync();
        if (unlock)
        {
            await Unlock();
            return;
        }
        if (
            reset
            && await Confirm(
                "Reset saved connections?",
                "Remove the encrypted connection vault from this installation?",
                "Reset"
            )
        )
        {
            await api.SendAsync<JsonElement>("/api/database/reset", new { generation = gen });
            activated = true;
        }
        if (activated)
        {
            LeaveHomework();
            await DatabaseHome();
        }
    }

    async Task ClassDialog(bool existing)
    {
        long? id = course;
        var p = Stack();
        JsonElement details = default;
        if (existing)
            details = (
                await api!.SendAsync<JsonElement>($"/api/classes/{id}", generation: Gen)
            ).GetProperty("class");
        string Value(string k) =>
            existing && details.TryGetProperty(k, out var v) ? v.ToString() : "";
        var name = Field(p, "Class name", Value("name"));
        var number = Field(p, "Course number", Value("courseNumber"));
        var term = Options(p, "Term", ["Fall", "Spring", "Summer", "Winter"]);
        if (existing)
            term.SelectedItem = Value("term");
        var year = new NumberBox
        {
            Header = "Year",
            Value = existing && int.TryParse(Value("year"), out var y) ? y : DateTime.Now.Year,
        };
        p.Children.Add(year);
        var roster = Field(p, "Roster CSV");
        p.Children.Add(
            Button(
                "Choose CSV…",
                async () =>
                {
                    if (await Pick() is { } f)
                        roster.Text = f;
                }
            )
        );
        bool saved = false;
        await Form(
            existing ? "Edit Class" : "New Class",
            p,
            "Save",
            async () =>
            {
                await Action(
                    existing ? $"/api/classes/{id}" : "/api/classes",
                    new
                    {
                        name = name.Text,
                        courseNumber = number.Text,
                        term = term.SelectedItem,
                        year = (int)year.Value,
                        rosterPath = roster.Text,
                    },
                    existing ? HttpMethod.Put : null
                );
                saved = true;
            }
        );
        if (saved)
            await DatabaseHome();
    }

    async Task RosterDialog()
    {
        string path = $"/api/classes/{course}";
        var people = await api!.SendAsync<JsonObject[]>(path + "/students", generation: Gen);
        var p = Stack();
        var list = new ListView
        {
            ItemsSource = people.Select(s => s["name"] + " · " + s["displayId"]).ToArray(),
        };
        p.Children.Add(list);
        var d = Dialog("Class Roster", p);
        d.PrimaryButtonText = "Edit Student";
        d.SecondaryButtonText = "Import CSV…";
        var answer = await d.ShowAsync();
        if (answer == ContentDialogResult.Secondary)
        {
            if (await Pick() is { } f)
                await Action(path + "/roster", new { path = f });
            await RosterDialog();
        }
        else if (answer == ContentDialogResult.Primary && list.SelectedIndex >= 0)
            await StudentDialog(people[list.SelectedIndex]);
    }

    async Task StudentDialog(JsonObject original)
    {
        var p = Stack();
        var fields = new Dictionary<string, TextBox>();
        foreach (
            var (key, label) in new[]
            {
                ("studentId", "Student ID"),
                ("name", "Name"),
                ("firstName", "First name"),
                ("lastName", "Last name"),
                ("email", "Email"),
            }
        )
            fields[key] = Field(p, label, original[key]?.ToString());
        string path = "/api/students/" + Uri.EscapeDataString(original["studentId"]!.ToString());
        var history = await api!.SendAsync<JsonElement[]>(path + "/history", generation: Gen);
        foreach (var row in history)
        {
            var hw = row.GetProperty("homework");
            p.Children.Add(
                Label(
                    $"{hw.GetProperty("name")} · {row.GetProperty("record").GetProperty("final")} / {hw.GetProperty("totalPoints")}"
                )
            );
        }
        var d = Dialog("Edit Student", new ScrollViewer { Content = p }, "Cancel");
        d.PrimaryButtonText = "Save";
        d.SecondaryButtonText = "Delete…";
        var choice = await d.ShowAsync();
        if (choice == ContentDialogResult.Primary)
            await Action(
                path,
                new { original, student = fields.ToDictionary(k => k.Key, k => k.Value.Text) },
                HttpMethod.Put
            );
        if (choice == ContentDialogResult.Secondary)
        {
            var impact = await api!.SendAsync<JsonElement>(path + "/impact", generation: Gen);
            if (
                await Confirm(
                    "Delete Student?",
                    $"Affects {impact.GetProperty("classes")} classes and {impact.GetProperty("grades")} grades.",
                    "Delete"
                )
            )
                await Action(path + "/delete", impact, delete: true);
        }
    }

    async Task StudentDirectory()
    {
        var people = await api!.SendAsync<JsonObject[]>("/api/students", generation: Gen);
        var list = new ListView
        {
            ItemsSource = people.Select(p => p["name"] + " · " + p["displayId"]).ToArray(),
        };
        var d = Dialog("Students", list);
        d.PrimaryButtonText = "Open Student";
        if (await d.ShowAsync() == ContentDialogResult.Primary && list.SelectedIndex >= 0)
            await StudentDialog(people[list.SelectedIndex]);
    }

    async Task ClassReport(long id)
    {
        var report = await api!.SendAsync<JsonElement>(
            $"/api/classes/{id}/report",
            generation: Gen
        );
        var d = Dialog("Class Grades", ReportRows(report));
        d.PrimaryButtonText = "Export…";
        if (
            await d.ShowAsync() == ContentDialogResult.Primary
            && await Pick(save: "Class Grades.xlsx") is { } file
        )
            await Action(
                "/api/export/write",
                new
                {
                    path = file,
                    overwrite = true,
                    plan = new { classIds = new[] { id } },
                }
            );
    }

    ListView ReportRows(JsonElement report)
    {
        var rows = report
            .GetProperty("rows")
            .EnumerateArray()
            .Select(row =>
            {
                var student = row.GetProperty("student");
                string text = $"{student.GetProperty("displayId")} · {student.GetProperty("name")}";
                if (row.TryGetProperty("homework", out var hw))
                {
                    var score = row.GetProperty("score");
                    text +=
                        $" · {hw.GetProperty("title")}  {(score.ValueKind == JsonValueKind.Null ? "—" : score.ToString())} / {row.GetProperty("max")}";
                }
                return text;
            })
            .ToArray();
        return new ListView
        {
            ItemsSource = rows.Length == 0 ? new[] { "No matching students" } : rows,
        };
    }

    async Task Rubric(Homework? hw)
    {
        string path = route;
        var p = Stack();
        var id = Field(p, "Homework ID", hw?.Id);
        id.IsReadOnly = hw != null;
        var title = Field(p, "Title", hw?.Title);
        var prompt = Field(p, "Description", hw?.Description);
        var total = new NumberBox { Header = "Final points", Value = hw?.TotalPoints ?? 10 };
        p.Children.Add(total);
        var group = new CheckBox { Content = "Group work", IsChecked = hw?.GroupWork ?? false };
        p.Children.Add(group);
        var questions = new List<Question>(hw?.Questions ?? []);
        var items = Stack();
        p.Children.Add(items);
        var mode = Options(p, "Save mode", ["update", "replace", "copy"]);
        var copy = Field(p, "ID for a copy");
        if (hw == null)
        {
            copy.Visibility = mode.Visibility = Visibility.Collapsed;
        }
        var dialog = PrepareForm(
            hw == null ? "New Homework" : "Edit Rubric",
            p,
            "Save",
            async () =>
            {
                var homework = new
                {
                    id = id.Text,
                    title = title.Text,
                    description = prompt.Text,
                    totalPoints = total.Value,
                    groupWork = group.IsChecked == true,
                    questions = questions.ToArray(),
                };
                await Action(
                    hw == null ? $"/api/classes/{course}/homeworks" : path + "/rubric",
                    new
                    {
                        homework,
                        mode = mode.SelectedItem,
                        newId = copy.Text,
                    },
                    hw == null ? null : HttpMethod.Put
                );
            }
        );
        await WithQuestionEditors(dialog, items, questions);
        if (!inHomework && course.HasValue)
            await OpenClass(course.Value);
    }

    void ListActions(StackPanel panel, int index, int count, Action<int> move, Action remove)
    {
        var row = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 5 };
        void Add(string label, Action invoke, bool enabled = true)
        {
            var button = new Button { Content = label, IsEnabled = enabled };
            button.Click += (_, _) => invoke();
            row.Children.Add(button);
        }
        Add("Move up", () => move(-1), index > 0);
        Add("Move down", () => move(1), index + 1 < count);
        Add("Remove", remove);
        panel.Children.Add(row);
    }

    async Task<ContentDialogResult> WithQuestionEditors(
        ContentDialog dialog,
        StackPanel panel,
        List<Question> questions
    )
    {
        int? selected = null;
        void Open(int i)
        {
            selected = i;
            dialog.Hide();
        }
        void Draw()
        {
            panel.Children.Clear();
            for (int i = 0; i < questions.Count; i++)
            {
                int index = i;
                var q = questions[i];
                var button = new Button
                {
                    Content = string.IsNullOrWhiteSpace(q.Title) ? "Untitled criterion" : q.Title,
                };
                button.Click += (_, _) => Open(index);
                panel.Children.Add(button);
                ListActions(
                    panel,
                    index,
                    questions.Count,
                    delta =>
                    {
                        (questions[index], questions[index + delta]) = (
                            questions[index + delta],
                            questions[index]
                        );
                        Draw();
                    },
                    () =>
                    {
                        questions.RemoveAt(index);
                        Draw();
                    }
                );
            }
            var add = new Button { Content = "Add Criterion…" };
            add.Click += (_, _) => Open(questions.Count);
            panel.Children.Add(add);
        }
        while (true)
        {
            Draw();
            selected = null;
            var result = await dialog.ShowAsync();
            if (selected is not int index)
                return result;
            var edit = await EditCriterion(index < questions.Count ? questions[index] : null);
            if (edit == null)
                continue;
            if (index == questions.Count)
                questions.Add(edit);
            else
                questions[index] = edit;
        }
    }

    async Task<Question?> EditCriterion(Question? original)
    {
        var p = Stack();
        var title = Field(p, "Criterion title", original?.Title);
        var prompt = Field(p, "Prompt", original?.Description);
        prompt.AcceptsReturn = true;
        var points = new NumberBox
        {
            Header = "Points",
            Value = original?.TotalPoints ?? 10,
            Minimum = 0,
        };
        p.Children.Add(points);
        var answer = Field(p, "Answer", original?.Answer);
        answer.AcceptsReturn = true;
        var options = new List<string>(original?.Options ?? []);
        var choices = Stack();
        p.Children.Add(choices);
        void DrawOptions()
        {
            choices.Children.Clear();
            for (int i = 0; i < options.Count; i++)
            {
                int index = i;
                var text = Field(choices, $"Option {i + 1}", options[i]);
                text.AcceptsReturn = true;
                text.TextChanging += (_, _) => options[index] = text.Text;
                ListActions(
                    choices,
                    index,
                    options.Count,
                    delta =>
                    {
                        (options[index], options[index + delta]) = (
                            options[index + delta],
                            options[index]
                        );
                        DrawOptions();
                    },
                    () =>
                    {
                        options.RemoveAt(index);
                        DrawOptions();
                    }
                );
            }
        }
        DrawOptions();
        p.Children.Add(
            Button(
                "Add Option",
                () =>
                {
                    options.Add("");
                    DrawOptions();
                    return Task.CompletedTask;
                }
            )
        );
        p.Children.Add(Label("Subquestions"));
        var children = new List<Question>(original?.Questions ?? []);
        var nested = Stack();
        p.Children.Add(nested);
        Question? edited = null;
        var dialog = PrepareForm(
            "Edit Criterion",
            p,
            "Done",
            () =>
            {
                if (!double.IsFinite(points.Value) || points.Value < 0)
                    throw new InvalidDataException("Enter valid criterion points.");
                edited = new Question(
                    title.Text,
                    prompt.Text,
                    points.Value,
                    options.ToArray(),
                    answer.Text,
                    children.ToArray()
                );
                return Task.CompletedTask;
            }
        );
        await WithQuestionEditors(dialog, nested, children);
        return edited;
    }

    async Task RenameHomework()
    {
        var p = Stack();
        var name = Field(p, "Name", review.Session?.Homework.Name);
        await Form(
            "Rename Homework",
            p,
            "Save",
            () => Action(route + "/name", new { name = name.Text }, HttpMethod.Put)
        );
    }

    async Task DeleteHomework()
    {
        if (
            await Confirm(
                "Delete Homework?",
                review.Session?.Homework.Name ?? "Move homework to the recycle bin?",
                "Delete"
            )
        )
        {
            await Action(route, null, HttpMethod.Delete, true);
            await OpenClass(course!.Value);
        }
    }

    async Task SourceDialog()
    {
        var p = Stack();
        var source = Field(p, "Submission path", review.Session?.Source);
        var reference = Field(p, "Reference (optional)", review.Session?.Reference);
        p.Children.Add(
            Button(
                "Choose Folder…",
                async () =>
                {
                    if (await Pick(folder: true) is { } f)
                        source.Text = f;
                }
            )
        );
        p.Children.Add(
            Button(
                "Choose Archive or File…",
                async () =>
                {
                    if (await Pick() is { } f)
                        source.Text = f;
                }
            )
        );
        bool match = false;
        await Form(
            "Import Submissions",
            p,
            "Import",
            async () =>
            {
                var result = await api!.SendAsync<JsonElement>(
                    route + "/source",
                    new { path = source.Text, reference = reference.Text },
                    Gen
                );
                match = result.GetProperty("needsMatch").GetBoolean();
            }
        );
        if (!match)
            return;
        var data = (await api!.SendAsync<JsonElement>(route, generation: Gen)).GetProperty("match");
        var members = data.GetProperty("members")
            .EnumerateArray()
            .Select(m => m.GetProperty("name").GetString()!)
            .ToArray();
        p = Stack();
        var picks = new Dictionary<string, ComboBox>();
        foreach (var s in data.GetProperty("unresolved").EnumerateArray())
            picks[s.GetProperty("studentId").GetString()!] = Options(
                p,
                s.GetProperty("name").GetString()!,
                ["Unmatched", .. members]
            );
        var matches =
            data.TryGetProperty("matches", out var value) && value.ValueKind == JsonValueKind.Object
                ? value.Deserialize<Dictionary<string, int>>()!
                : new();
        await Form(
            "Match Submissions",
            p,
            "Save",
            () =>
            {
                foreach (var (k, box) in picks)
                    if (box.SelectedIndex > 0)
                        matches[k] = box.SelectedIndex - 1;
                return Action(route + "/source/confirm", new { matches });
            }
        );
    }

    async Task ExportGrades()
    {
        var p = Stack();
        var format = Options(p, "Format", ["csv", "xlsx"]);
        var graded = new CheckBox { Content = "Graded only" };
        p.Children.Add(graded);
        await Form(
            "Export Grades",
            p,
            "Choose Destination…",
            async () =>
            {
                if (await Pick(save: "Grades." + format.SelectedItem) is { } path)
                    await Action(
                        route + "/export",
                        new
                        {
                            path,
                            overwrite = true,
                            gradedOnly = graded.IsChecked == true,
                        }
                    );
            }
        );
    }

    async Task ExportPdf()
    {
        if (viewer.File is not { } f || review.Current is not { } row)
            return;
        if (await Pick(save: "Annotated.pdf") is not { } dest)
            return;
        Progress("Exporting PDF…");
        try
        {
            await File.WriteAllBytesAsync(
                dest,
                await api!.BytesAsync(
                    $"{route}/files/{f.Id}/annotated?student={Uri.EscapeDataString(row.Id)}&homeworkGeneration={review.Session!.Generation}",
                    Gen,
                    lifetime.Token
                )
            );
        }
        finally
        {
            Progress(null);
        }
    }

    async Task EditMark(Mark mark, int criterion, int position)
    {
        try
        {
            if (review.Current is not { } row || review.Session is not { } snap)
                return;
            if (position == -2)
            {
                var match = review
                    .Grades(row)
                    .SelectMany(g =>
                        (g.Annotations ?? []).Select(
                            (m, i) => (Mark: m, Criterion: g.Index, Position: i)
                        )
                    )
                    .FirstOrDefault(m => m.Mark == mark);
                if (match.Mark == null)
                    return;
                criterion = match.Criterion;
                position = match.Position;
            }
            string path = route,
                book = Book;
            var p = Stack();
            var q = Options(
                p,
                "Criterion",
                snap.Homework.Questions.Select(s => s.Title).ToArray(),
                Math.Clamp(criterion, 0, snap.Homework.Questions.Length - 1)
            );
            q.IsEnabled = position < 0;
            p.Children.Add(Label(mark.Quote ?? $"Page {mark.Page}"));
            var note = Field(p, "Comment", mark.Note);
            var points = new NumberBox { Header = "Deduction", Value = mark.Deducted ?? 0 };
            p.Children.Add(points);
            var adjust = new CheckBox { Content = "Adjust the saved score" };
            p.Children.Add(adjust);
            Microsoft.UI.Xaml.Automation.AutomationProperties.SetAutomationId(
                note,
                "annotation-comment"
            );
            Microsoft.UI.Xaml.Automation.AutomationProperties.SetAutomationId(
                points,
                "annotation-deduction"
            );
            Microsoft.UI.Xaml.Automation.AutomationProperties.SetAutomationId(
                adjust,
                "adjust-score"
            );
            var d = Dialog(position < 0 ? "Add Annotation" : "Edit Annotation", p, "Cancel");
            d.PrimaryButtonText = "Save";
            if (position >= 0)
                d.SecondaryButtonText = "Delete…";
            var answer = await d.ShowAsync();
            if (answer == ContentDialogResult.None)
                return;
            bool delete = answer == ContentDialogResult.Secondary;
            if (
                delete
                && !await Confirm(
                    "Delete Annotation?",
                    mark.Note ?? "Move this annotation to the recycle bin?",
                    "Delete"
                )
            )
                return;
            if (
                !double.IsFinite(points.Value)
                || points.Value < 0
                || points.Value > snap.Homework.Questions[q.SelectedIndex].TotalPoints
            )
                throw new InvalidDataException("Enter a deduction within the criterion maximum.");
            var edit = new MarkEdit(
                Guid.NewGuid().ToString(),
                book,
                row.Id,
                q.SelectedIndex,
                position,
                position >= 0 ? mark : null,
                delete ? null : mark with { Note = note.Text, Deducted = points.Value },
                adjust.IsChecked == true
            );
            var pending = new PendingMark(path, edit);
            Journal.Persist(pending);
            while (api != null && Book == book)
            {
                try
                {
                    await Deliver(pending);
                    break;
                }
                catch (HttpRequestException failure)
                    when ((int?)failure.StatusCode is 400 or 404 or 409 or 422)
                {
                    Journal.Finish(pending);
                    throw;
                }
                catch (Exception failure)
                    when (failure is HttpRequestException or TaskCanceledException)
                {
                    var client = api;
                    if (client == null || closing)
                        return;
                    try
                    {
                        await client.SendAsync<DatabaseState>("/api/database");
                    }
                    catch (Exception unavailable)
                        when (unavailable is HttpRequestException or OperationCanceledException or ObjectDisposedException)
                    {
                        if (!closing && api == client)
                            Disconnected("The grading service disconnected. Restart it to recover the pending annotation.");
                        return;
                    }
                    if (api != client || !await Confirm("Retry Annotation?", failure.Message, "Retry"))
                        return;
                }
            }
        }
        catch (Exception e)
        {
            await Error(e);
        }
    }

    async Task Recycle()
    {
        var items = await api!.SendAsync<JsonElement[]>("/api/recycle-bin", generation: Gen);
        var list = new ListView
        {
            ItemsSource = items.Select(i => i.GetProperty("name").GetString()).ToArray(),
        };
        var d = Dialog("Recycle Bin", list);
        d.PrimaryButtonText = "Restore";
        if (await d.ShowAsync() == ContentDialogResult.Primary && list.SelectedIndex >= 0)
        {
            var item = items[list.SelectedIndex];
            await Action(
                "/api/recycle-bin/restore",
                new { kind = item.GetProperty("kind"), id = item.GetProperty("id") }
            );
            await DatabaseHome();
        }
    }

    async Task SettingsDialog()
    {
        if (api == null || db?.State != "Ready")
            return;
        var config = await api.SendAsync<JsonElement>("/api/settings", generation: Gen);
        var p = Stack();
        var model = Field(p, "Grading model", config.GetProperty("model").GetString());
        var parallel = new NumberBox
        {
            Header = "Parallel submissions",
            Value = config.GetProperty("concurrency").GetInt32(),
            Minimum = 1,
            Maximum = 32,
        };
        p.Children.Add(parallel);
        var mcp = config.GetProperty("mcp");
        var enable = new CheckBox
        {
            Content = "Gradebook MCP server",
            IsChecked =
                mcp.ValueKind == JsonValueKind.Object && mcp.GetProperty("enabled").GetBoolean(),
        };
        p.Children.Add(enable);
        var port = new NumberBox
        {
            Header = "MCP port",
            Value =
                mcp.ValueKind == JsonValueKind.Object ? mcp.GetProperty("port").GetInt32() : 7421,
        };
        p.Children.Add(port);
        await Form(
            "Settings",
            p,
            "Save",
            async () =>
            {
                await Action(
                    "/api/settings",
                    new { model = model.Text, concurrency = (int)parallel.Value },
                    HttpMethod.Put
                );
                await Action(
                    "/api/mcp",
                    new { enabled = enable.IsChecked == true, port = (int)port.Value },
                    HttpMethod.Put
                );
            }
        );
    }

    async Task Containers()
    {
        var diag = await api!.SendAsync<JsonElement>("/api/containers");
        var p = Stack();
        p.Children.Add(Label(diag.GetProperty("phase").ToString()));
        var text = Label("");
        p.Children.Add(text);
        foreach (var item in diag.GetProperty("attempts").EnumerateArray())
        {
            var id = item.GetProperty("id").GetString()!;
            p.Children.Add(
                Button(
                    item.GetProperty("student") + " · " + item.GetProperty("status"),
                    async () =>
                    {
                        var log = await api.SendAsync<JsonElement>(
                            "/api/containers/attempts/" + Uri.EscapeDataString(id) + "/logs"
                        );
                        text.Text = string.Join(
                            "\n",
                            log.GetProperty("entries")
                                .EnumerateArray()
                                .Select(l => l.GetProperty("text").GetString())
                        );
                    }
                )
            );
        }
        var d = Dialog("Containers", new ScrollViewer { Content = p });
        d.PrimaryButtonText = "Configure…";
        d.SecondaryButtonText = "Retry Recovery";
        var choice = await d.ShowAsync();
        if (choice == ContentDialogResult.Secondary)
            await Action("/api/containers/retry", new { });
        if (choice == ContentDialogResult.Primary)
        {
            var settings = diag.GetProperty("settings");
            var form = Stack();
            var enabled = new CheckBox
            {
                Content = "Enable container execution",
                IsChecked = settings.GetProperty("enabled").GetBoolean(),
            };
            form.Children.Add(enabled);
            var image = Field(form, "Docker image", settings.GetProperty("image").GetString());
            var capacity = new NumberBox
            {
                Header = "Maximum containers",
                Minimum = 1,
                Maximum = 16,
                Value = settings.GetProperty("capacity").GetInt32(),
            };
            form.Children.Add(capacity);
            object Config() =>
                new
                {
                    enabled = enabled.IsChecked == true,
                    runtime = "docker",
                    image = image.Text,
                    capacity = (int)capacity.Value,
                };
            var result = Label("");
            form.Children.Add(result);
            form.Children.Add(
                Button(
                    "Test Runtime",
                    async () =>
                    {
                        try
                        {
                            result.Text = (
                                await api.SendAsync<JsonElement>(
                                    "/api/containers/test",
                                    Config(),
                                    Gen
                                )
                            )
                                .GetProperty("digest")
                                .ToString();
                        }
                        catch (Exception e)
                        {
                            result.Text = e.Message;
                        }
                    }
                )
            );
            await Form(
                "Container Settings",
                form,
                "Save",
                () =>
                    Action("/api/containers/settings", new { settings = Config() }, HttpMethod.Put)
            );
        }
    }

    async Task ChatDialog(bool export)
    {
        string gen = Gen;
        var p = Stack();
        var dialog = Dialog(
            export ? "Export Assistant" : "Assistant",
            new ScrollViewer { Content = p }
        );
        JsonElement? preview = null;
        var agent = Options(p, "Agent", ["codex", "claude"]);
        var model = Field(p, "Model (optional)");
        var transcript = Label("");
        p.Children.Add(transcript);
        var entry = Field(p, "Message");
        var messages = new List<Dictionary<string, string>>();
        JsonElement? plan = null;
        using var cts = CancellationTokenSource.CreateLinkedTokenSource(lifetime.Token);
        p.Children.Add(
            Button(
                "Send",
                async () =>
                {
                    messages.Add(new() { { "role", "user" }, { "text", entry.Text } });
                    transcript.Text += entry.Text + "\n";
                    entry.Text = "";
                    string reply = "";
                    try
                    {
                        if (export)
                        {
                            var r = await api!.SendAsync<JsonElement>(
                                "/api/export/chat",
                                new
                                {
                                    agent = agent.SelectedItem,
                                    model = model.Text,
                                    messages,
                                    draft = plan,
                                },
                                gen,
                                ct: cts.Token
                            );
                            reply = r.GetProperty("message").GetString()!;
                            if (r.TryGetProperty("plan", out var value))
                                plan = value;
                            transcript.Text += reply + "\n";
                        }
                        else
                        {
                            string before = transcript.Text;
                            await foreach (
                                var update in api!.Chat(
                                    new
                                    {
                                        agent = agent.SelectedItem,
                                        model = model.Text,
                                        messages,
                                        context = review.Session?.Homework.Name ?? "",
                                    },
                                    gen,
                                    cts.Token
                                )
                            )
                            {
                                reply = update.Type == "done" ? update.Json : reply + update.Json;
                                transcript.Text = before + reply + "\n";
                            }
                        }
                        messages.Add(new() { { "role", "assistant" }, { "text", reply } });
                    }
                    catch (Exception e)
                    {
                        transcript.Text += e.Message + "\n";
                    }
                }
            )
        );
        if (export)
        {
            var name = Field(p, "Report name");
            var saved = await api!.SendAsync<JsonElement[]>("/api/export/saved", generation: gen);
            foreach (var spec in saved)
                p.Children.Add(
                    Button(
                        spec.GetProperty("name").GetString()!,
                        () =>
                        {
                            plan = spec.GetProperty("plan");
                            name.Text = spec.GetProperty("name").GetString();
                            return Task.CompletedTask;
                        }
                    )
                );
            p.Children.Add(
                Button(
                    "Save Export",
                    async () =>
                    {
                        if (plan != null)
                            await Action("/api/export/saved", new { name = name.Text, plan });
                    }
                )
            );
            p.Children.Add(
                Button(
                    "Preview Report…",
                    async () =>
                    {
                        if (plan == null)
                            return;
                        preview = await api!.SendAsync<JsonElement>(
                            "/api/export/report",
                            new { plan },
                            gen
                        );
                        dialog.Hide();
                    }
                )
            );
            p.Children.Add(
                Button(
                    "Export Report…",
                    async () =>
                    {
                        if (plan != null && await Pick(save: "Report.xlsx") is { } path)
                            await Action(
                                "/api/export/write",
                                new
                                {
                                    path,
                                    overwrite = true,
                                    plan,
                                }
                            );
                    }
                )
            );
        }
        while (true)
        {
            await dialog.ShowAsync();
            if (preview is not JsonElement report)
                break;
            preview = null;
            await Dialog("Export Preview", ReportRows(report)).ShowAsync();
        }
        cts.Cancel();
    }
}
