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
        if (course is not long classId)
            return;
        string path = $"/api/classes/{classId}";
        while (course == classId)
        {
            var people = await api!.SendAsync<JsonObject[]>(path + "/students", generation: Gen);
            var list = new ListView
            {
                ItemsSource = people.Select(s => s["name"] + " · " + s["displayId"]).ToArray(),
            };
            var d = Dialog("Class Roster", list);
            RosterStudent? removal = null;
            list.ContainerContentChanging += (_, e) =>
            {
                e.ItemContainer.ContextFlyout = null;
                if (e.InRecycleQueue || e.ItemIndex >= people.Length)
                    return;
                var person = people[e.ItemIndex];
                if (string.IsNullOrEmpty(person["displayId"]?.ToString()))
                    return;
                var menu = new MenuFlyout();
                var remove = new MenuFlyoutItem { Text = "Remove Student from Class…" };
                remove.Click += (_, _) =>
                {
                    removal = new RosterStudent(
                        person["studentId"]!.ToString(),
                        person["name"]!.ToString()
                    );
                    d.Hide();
                };
                menu.Items.Add(remove);
                e.ItemContainer.ContextFlyout = menu;
            };
            d.PrimaryButtonText = "Edit Student";
            d.IsPrimaryButtonEnabled = false;
            list.SelectionChanged += (_, _) =>
                d.IsPrimaryButtonEnabled =
                    list.SelectedIndex >= 0
                    && !string.IsNullOrEmpty(people[list.SelectedIndex]["displayId"]?.ToString());
            d.SecondaryButtonText = "Import CSV…";
            var answer = await d.ShowAsync();
            if (removal != null)
                await RemoveClassStudent(classId, removal);
            else if (answer == ContentDialogResult.Secondary)
            {
                if (await Pick() is { } f)
                    await Action(path + "/roster", new { path = f });
            }
            else if (answer == ContentDialogResult.Primary && list.SelectedIndex >= 0)
                await StudentDialog(people[list.SelectedIndex], classId);
            else
                return;
        }
    }

    async Task RenameGroup(string rowId)
    {
        var snapshot = review.Session;
        var group = snapshot?.Groups?.FirstOrDefault(g => g.RowIds.Contains(rowId));
        if (group == null || snapshot == null)
            return;
        var path = route;
        var generation = Gen;
        var p = Stack();
        var name = Field(p, "Group name", group.Name);
        await Form(
            "Rename Group",
            p,
            "Save",
            async () =>
            {
                if (Gen != generation || path != route)
                    throw new InvalidOperationException(
                        "The homework changed. Reopen the group menu."
                    );
                await Action(
                    path + "/group-name",
                    new
                    {
                        homeworkGeneration = snapshot.Generation,
                        groupId = group.Id,
                        original = group.Name,
                        name = name.Text.Trim(),
                    },
                    HttpMethod.Put
                );
            }
        );
    }

    async Task RemoveClassStudent(long classId, RosterStudent student)
    {
        var generation = Gen;
        if (
            await Confirm(
                "Remove Student from Class?",
                $"Hide {student.Name}’s enrollment, submissions and grades in this class? Other classes are unaffected. Restore the enrollment from the Recycle Bin.",
                "Remove from Class"
            )
            && generation == Gen
        )
            await Action(
                $"/api/classes/{classId}/students/{Uri.EscapeDataString(student.StudentId)}/delete",
                new { name = student.Name },
                delete: true
            );
    }

    async Task StudentDialog(JsonObject original, long? classId = null)
    {
        var p = Stack();
        if (classId != null)
            p.Children.Add(Label("Changes apply only to this class."));
        var fields = new Dictionary<string, TextBox>();
        foreach (
            var (key, label) in new[]
            {
                ("studentId", "Student ID"),
                ("name", "Display name"),
                ("firstName", "First name"),
                ("lastName", "Last name"),
                ("email", "Email"),
            }
        )
            fields[key] = Field(p, label, original[key]?.ToString());
        fields["studentId"].IsReadOnly = classId != null;
        string id = Uri.EscapeDataString(original["studentId"]!.ToString());
        string path = "/api/students/" + id;
        var history = await api!.SendAsync<JsonElement[]>(path + "/history", generation: Gen);
        foreach (var row in history)
        {
            var hw = row.GetProperty("homework");
            if (classId != null && hw.GetProperty("classId").GetInt64() != classId)
                continue;
            p.Children.Add(
                Label(
                    $"{hw.GetProperty("name")} · {row.GetProperty("record").GetProperty("final")} / {hw.GetProperty("totalPoints")}"
                )
            );
        }
        var d = PrepareForm(
            "Edit Student",
            p,
            "Save",
            () =>
                Action(
                    classId == null ? path : $"/api/classes/{classId}/students/{id}",
                    new { original, student = fields.ToDictionary(k => k.Key, k => k.Value.Text) },
                    HttpMethod.Put
                )
        );
        if (classId == null)
            d.SecondaryButtonText = "Delete…";
        var choice = await d.ShowAsync();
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

    async Task ChatDialog(bool export)
    {
        string gen = Gen;
        var p = Stack();
        var dialog = Dialog(
            export ? "Export Assistant" : "Assistant",
            new ScrollViewer { Content = p }
        );
        JsonElement? preview = null;
        var agentChoices = new List<string> { "codex", "claude" };
        try
        {
            var cfg = await api!.SendAsync<JsonElement>("/api/settings", generation: gen);
            if (
                cfg.TryGetProperty("acpClients", out var acp)
                && acp.ValueKind == JsonValueKind.Array
            )
            {
                foreach (var c in acp.EnumerateArray())
                {
                    if (
                        c.TryGetProperty("agentKey", out var k)
                        && k.GetString() is { Length: > 0 } key
                    )
                        agentChoices.Add(key);
                }
            }
        }
        catch { }
        var agent = Options(p, "Agent", [.. agentChoices]);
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
