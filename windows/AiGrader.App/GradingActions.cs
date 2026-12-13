using System.Text.Json;
using AiGrader.Core;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;

namespace AiGrader.App;

internal sealed partial class MainWindow
{
    bool CommitCurrent()
    {
        foreach (
            var key in drafts
                .Keys.Where(k =>
                    k.Gradebook == Book && k.Homework == route && k.Row == review.Selected
                )
                .ToArray()
        )
            if (!Submit(key))
            {
                fields[key.Criterion].Box.Focus(FocusState.Keyboard);
                return false;
            }
        return true;
    }

    bool Submit(EditKey key)
    {
        if (!drafts.TryGetValue(key, out var draft))
            return true;
        double max = review.Session!.Homework.Questions[key.Criterion].TotalPoints;
        if (!Review.TryScore(draft.Raw, max, out var score))
        {
            var message = $"Enter a score from 0 to {max}.";
            drafts[key] = draft with { Error = message };
            fields[key.Criterion].Error.Text = message;
            Announce(message);
            return false;
        }
        if (saving.Add(key))
            _ = SaveScore(key, draft, score, api!, Gen, navigation);
        return true;
    }

    async Task SaveScore(
        EditKey key,
        Draft sent,
        double score,
        GraderClient client,
        string gen,
        int epoch
    )
    {
        try
        {
            await client.SendAsync<JsonElement>(
                key.Homework + "/score",
                new
                {
                    studentId = key.Row,
                    index = key.Criterion,
                    score,
                },
                gen
            );
            if (epoch == navigation)
            {
                var snapshot = await client.SendAsync<Snapshot>(key.Homework, generation: gen);
                if (epoch == navigation)
                    review.Apply(snapshot, true);
            }
            if (ReferenceEquals(drafts.GetValueOrDefault(key), sent))
                drafts.Remove(key);
            saving.Remove(key);
            if (epoch == navigation && drafts.ContainsKey(key))
                Submit(key);
        }
        catch (Exception e)
        {
            saving.Remove(key);
            if (ReferenceEquals(drafts.GetValueOrDefault(key), sent))
                drafts[key] = sent with { Error = e.Message };
            Announce($"Score for {key.Row}, criterion {key.Criterion + 1}: {e.Message}");
        }
        if (epoch == navigation)
            Refresh();
    }

    async Task GradingQuestions()
    {
        if (review.Session is not { } session || activeDialog != null)
            return;
        var pending = review.Jobs.Values.Where(j => j.Issue != null).ToArray();
        if (pending.Length == 0)
        {
            await Dialog("Grading Questions", "No questions are waiting for an answer.")
                .ShowAsync();
            return;
        }
        string path = route;
        var form = Stack();
        var selected = Array.FindIndex(pending, j => j.Index == review.Current?.Queue);
        var picker = Options(
            form,
            "Submission",
            pending
                .Select(j =>
                    session.Rows.FirstOrDefault(r => r.Queue == j.Index)?.Name ?? "Submission"
                )
                .ToArray(),
            Math.Max(0, selected)
        );
        var prompt = Label(pending[picker.SelectedIndex].Issue!);
        form.Children.Add(prompt);
        var answer = Field(form, "Your answer");
        answer.AcceptsReturn = true;
        answer.MinHeight = 96;
        var drafts = new Dictionary<int, string>();
        answer.TextChanged += (_, _) => drafts[picker.SelectedIndex] = answer.Text;
        picker.SelectionChanged += (_, _) =>
        {
            if (picker.SelectedIndex < 0)
                return;
            prompt.Text = pending[picker.SelectedIndex].Issue!;
            answer.Text = drafts.GetValueOrDefault(picker.SelectedIndex, "");
        };
        await Form(
            "Grading Questions",
            form,
            "Send Answer",
            () =>
            {
                var job = pending[picker.SelectedIndex];
                return Action(
                    path + "/answer-group-question",
                    new
                    {
                        homeworkGeneration = session.Generation,
                        index = job.Index,
                        issue = job.Issue,
                        questionId = job.QuestionId,
                        answer = answer.Text,
                    }
                );
            }
        );
    }

    async Task BatchGrade()
    {
        if (review.Session is not { Prepared: true } session)
        {
            await SourceDialog();
            return;
        }
        var form = Stack();
        var path = route;
        var list = new ListView
        {
            SelectionMode = ListViewSelectionMode.Multiple,
            IsMultiSelectCheckBoxEnabled = true,
            ItemsSource = session.Rows.Where(r => r.Queue >= 0).DistinctBy(r => r.Queue).ToArray(),
            DisplayMemberPath = "Name",
            MaxHeight = 300,
        };
        AutomationProperties.SetName(list, "Submissions to grade");
        form.Children.Add(list);
        var instructions = Field(form, "Grading instructions (optional)");
        await Form(
            "Grade Selected Submissions",
            form,
            "Grade",
            async () =>
            {
                if (review.Session?.Generation != session.Generation || route != path)
                    throw new InvalidOperationException(
                        "The submissions changed. Reopen the selection."
                    );
                var indices = list.SelectedItems.Cast<Row>().Select(r => r.Queue).ToArray();
                if (indices.Length == 0)
                    throw new InvalidOperationException("Choose a submission to grade.");
                await Action(
                    path + "/grade",
                    new { indices, regradeInstruction = instructions.Text }
                );
            }
        );
    }

    async Task Grade(bool all)
    {
        if (review.Session?.Prepared != true)
        {
            await SourceDialog();
            return;
        }
        string path = route;
        if (all)
        {
            await Action(path + "/grade", new { skipCompleted = true });
            return;
        }
        if (review.Current is not { Queue: >= 0 } row)
            return;
        var form = Stack();
        form.Children.Add(Label(row.Name));
        var instructions = Field(form, "Grading instructions (optional)");
        await Form(
            "Grade / Regrade",
            form,
            "Grade",
            () =>
                Action(
                    path + "/grade",
                    new { indices = new[] { row.Queue }, regradeInstruction = instructions.Text }
                )
        );
    }
}
