using System.Text.Json;
using AiGrader.Core;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;

namespace AiGrader.App;

internal sealed partial class MainWindow
{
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
                        when (unavailable
                                is HttpRequestException
                                    or OperationCanceledException
                                    or ObjectDisposedException
                        )
                    {
                        if (!closing && api == client)
                            Disconnected(
                                "The grading service disconnected. Restart it to recover the pending annotation."
                            );
                        return;
                    }
                    if (
                        api != client
                        || !await Confirm("Retry Annotation?", failure.Message, "Retry")
                    )
                        return;
                }
            }
        }
        catch (Exception e)
        {
            await Error(e);
        }
    }
}
