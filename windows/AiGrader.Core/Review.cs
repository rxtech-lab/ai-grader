namespace AiGrader.Core;

public sealed record Question(
    string Title,
    string Description,
    double TotalPoints,
    string[]? Options,
    string? Answer,
    Question[]? Questions
);

public sealed record Homework(
    string Id,
    string Title,
    string Name,
    string Description,
    double TotalPoints,
    Question[] Questions,
    long ClassId,
    bool GroupWork
);

public sealed record SubmissionGroup(string Id, string Name, string[] RowIds);

public sealed record RosterStudent(string StudentId, string Name);

public sealed record Row(
    string Id,
    string Name,
    string DisplayId,
    int Submission,
    int Queue,
    int Record,
    string Kind,
    RosterStudent? RosterStudent = null,
    string? GroupName = null,
    SubmissionAttempt[]? ReviewAttempts = null
)
{
    public string Label =>
        GroupName == null ? Name
        : Kind == "group" ? GroupName
        : $"{Name} · {GroupName}";
}

public sealed record Bounds(double Left, double Top, double Right, double Bottom);

public sealed record Mark(
    string File,
    int Page,
    string? Note,
    string? Part,
    string? Quote,
    int? TextStart,
    Bounds? Bounds,
    double? Deducted
);

public sealed record Grade(int Index, double Score, string Feedback, Mark[]? Annotations);

public sealed record SavedRecord(
    bool Complete,
    Grade[] Grades,
    string Feedback,
    string? GroupFile,
    string? MemberEvidence,
    double Final = 0,
    double Adjustment = 0,
    string? AdjustmentReason = null
);

public sealed record LogLine(string Kind, string Text);

public sealed record Job(
    int Index,
    string Status,
    string? Error,
    Grade[]? Grades,
    LogLine[]? Log,
    Dictionary<int, Mark[]>? Drawings,
    string? Issue = null,
    bool IdentifyOnly = false,
    ulong? QuestionId = null
);

public sealed record SubmissionAttempt(
    int Index,
    int Number,
    long ModifiedAt,
    bool Late,
    string? Label = null
);

public sealed record Handin(int Index, SubmissionAttempt[]? Attempts);

public sealed record SubmissionFile(int Id, string Key, string Name, string Kind, int Submission);

public sealed record Snapshot(
    Homework Homework,
    long Generation,
    Row[] Rows,
    SavedRecord[] Records,
    SubmissionFile[] Files,
    Job[]? Jobs,
    string? Notice,
    int Running,
    int Queued,
    bool Prepared = false,
    string Source = "",
    string Reference = "",
    Handin[]? Submissions = null,
    SubmissionGroup[]? Groups = null
);

public enum QueueFilter
{
    All,
    ToGrade,
    Graded,
    Issues,
}

public sealed record EditKey(
    string Gradebook,
    long ClassId,
    string Homework,
    string Row,
    int Criterion
);

public sealed record Draft(string Raw, string? Error = null);

public sealed class Review
{
    public Snapshot? Session { get; private set; }
    public Dictionary<int, Job> Jobs { get; } = new();
    public string? Selected { get; set; }
    public string Search { get; set; } = "";
    public QueueFilter Filter { get; set; }
    public Row? Current => Session?.Rows.FirstOrDefault(r => r.Id == Selected);

    public void Apply(Snapshot next, bool reconnect = false)
    {
        if (reconnect || Session?.Generation != next.Generation || next.Jobs != null)
            Jobs.Clear();
        if (next.Homework.GroupWork && next.Submissions is { } submissions)
        {
            var visible = submissions.Select(s => s.Index).ToHashSet();
            foreach (var index in Jobs.Keys.Where(i => !visible.Contains(i)).ToArray())
                Jobs.Remove(index);
        }
        foreach (var job in next.Jobs ?? [])
            Jobs[job.Index] = job;
        if (next.Groups is { Length: > 0 } groups)
        {
            var names = new Dictionary<string, string>();
            foreach (var group in groups)
            foreach (var id in group.RowIds)
                names[id] = group.Name;
            next = next with
            {
                Rows = next
                    .Rows.Select(r => r with { GroupName = names.GetValueOrDefault(r.Id) })
                    .ToArray(),
            };
        }
        Session = next;
        if (Current == null)
            Selected = Visible().FirstOrDefault()?.Id;
    }

    public SavedRecord? Record(Row r) =>
        r.Record >= 0 && r.Record < Session!.Records.Length ? Session.Records[r.Record] : null;

    public Grade[] Grades(Row row)
    {
        var grades = (Record(row)?.Grades ?? []).ToDictionary(g => g.Index);
        if (
            Jobs.TryGetValue(row.Queue, out var j)
            && j.Status is ("grading" or "canceling")
            && (!Session!.Homework.GroupWork || row.Kind == "group")
        )
            foreach (var g in j.Grades ?? [])
                grades[g.Index] = g;
        return grades.Values.OrderBy(g => g.Index).ToArray();
    }

    public bool Matches(Row r) =>
        Filter switch
        {
            QueueFilter.ToGrade => r.Queue >= 0 && Record(r)?.Complete != true,
            QueueFilter.Graded => Record(r)?.Complete == true,
            QueueFilter.Issues => Jobs.GetValueOrDefault(r.Queue)?.Status == "error"
                || (Record(r) is { Complete: false } && Grades(r).Length > 0),
            _ => true,
        };

    public Row[] Visible() =>
        (Session?.Rows ?? [])
            .Where(r =>
                r.Id == Selected
                || (
                    Matches(r)
                    && (r.Label + " " + r.DisplayId).Contains(
                        Search.Trim(),
                        StringComparison.CurrentCultureIgnoreCase
                    )
                )
            )
            .ToArray();

    public string? Neighbor(int delta)
    {
        var visible = Visible();
        var i = Array.FindIndex(visible, r => r.Id == Selected);
        return i >= 0 && i + delta >= 0 && i + delta < visible.Length
            ? visible[i + delta].Id
            : null;
    }

    public static bool TryScore(string raw, double maximum, out double score) =>
        double.TryParse(
            raw,
            System.Globalization.NumberStyles.Float,
            System.Globalization.CultureInfo.CurrentCulture,
            out score
        )
        && double.IsFinite(score)
        && score >= 0
        && score <= maximum;
}
