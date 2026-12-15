using AiGrader.Core;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;

namespace AiGrader.App;

internal sealed partial class MainWindow
{
    readonly TextBlock adjustmentSummary = Label("");
    Button? adjustPoints;

    void UpdateAdjustment(Row row, Snapshot session)
    {
        if (adjustPoints == null)
            return;
        var record = review.Record(row);
        adjustmentSummary.Visibility = adjustPoints.Visibility =
            record == null || row.Kind == "group" ? Visibility.Collapsed : Visibility.Visible;
        adjustPoints.IsEnabled = session.Running + session.Queued == 0;
        if (record == null)
            return;
        adjustmentSummary.Text = $"Final score {record.Final} / {session.Homework.TotalPoints}";
        if (record.Adjustment != 0)
            adjustmentSummary.Text +=
                $"\nAdjustment {record.Adjustment:+0.##;-0.##}  {record.AdjustmentReason}";
    }

    async Task AdjustPoints()
    {
        if (
            review.Session is not { } session
            || review.Current is not { } current
            || review.Record(current) is not { } record
        )
            return;
        var epoch = navigation;
        var panel = Stack();
        var kind = Options(
            panel,
            "Adjustment",
            ["Deduct", "Bonus", "Clear"],
            record.Adjustment > 0 ? 1 : 0
        );
        var amount = new NumberBox
        {
            Header = "Points",
            Minimum = 0,
            Value = Math.Abs(record.Adjustment),
        };
        panel.Children.Add(amount);
        var reason = Field(panel, "Reason (optional)", record.AdjustmentReason);
        kind.SelectionChanged += (_, _) =>
            amount.IsEnabled = reason.IsEnabled = kind.SelectedIndex != 2;
        panel.Children.Add(
            Label(
                "Replaces the current adjustment for each selected student. Bonuses may exceed full marks. Deductions stop at zero."
            )
        );
        var searchStudents = Field(panel, "Search by name or student ID");
        var choices = new Dictionary<string, CheckBox>();
        foreach (var row in session.Rows)
        {
            if (row.Kind == "group" || review.Record(row) is not { } saved)
                continue;
            var id = row.RosterStudent?.StudentId ?? row.DisplayId;
            var choice = new CheckBox
            {
                Content = $"{row.Name} · {id} · {saved.Final} pts",
                IsChecked = row.Id == current.Id,
            };
            choices.Add(row.Id, choice);
            panel.Children.Add(choice);
        }
        searchStudents.TextChanged += (_, _) =>
        {
            foreach (var choice in choices.Values)
                choice.Visibility = ((string)choice.Content).Contains(
                    searchStudents.Text,
                    StringComparison.CurrentCultureIgnoreCase
                )
                    ? Visibility.Visible
                    : Visibility.Collapsed;
        };
        await Form(
            "Adjust Points",
            panel,
            "Apply",
            () =>
            {
                if (navigation != epoch || review.Session?.Generation != session.Generation)
                    throw new InvalidOperationException(
                        "The homework changed. Reopen Adjust Points."
                    );
                var studentIds = choices
                    .Where(c => c.Value.IsChecked == true)
                    .Select(c => c.Key)
                    .ToArray();
                if (studentIds.Length == 0)
                    throw new InvalidOperationException("Select at least one student.");
                var clear = kind.SelectedIndex == 2;
                if (!clear && (!double.IsFinite(amount.Value) || amount.Value <= 0))
                    throw new InvalidOperationException("Enter a positive point amount.");
                var points =
                    clear ? 0
                    : kind.SelectedIndex == 0 ? -amount.Value
                    : amount.Value;
                return Action(
                    route + "/adjustments",
                    new
                    {
                        studentIds,
                        points,
                        reason = clear ? "" : reason.Text,
                    }
                );
            }
        );
    }
}
