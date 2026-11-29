using System.Text.Json;

namespace AiGrader.Core;

public sealed record MarkEdit(
    string OperationId,
    string GradebookId,
    string StudentId,
    int Index,
    int Position,
    Mark? Expected,
    Mark? Annotation,
    bool AdjustScore
);

public sealed record PendingMark(string Route, MarkEdit Edit);

public sealed class Journal(string support)
{
    readonly string directory = Path.Combine(support, "Pending Reviews");

    string Destination(PendingMark entry) =>
        Path.Combine(directory, Guid.Parse(entry.Edit.OperationId).ToString("D") + ".json");

    public void Persist(PendingMark entry)
    {
        Directory.CreateDirectory(directory);
        string temp = Path.Combine(directory, Guid.NewGuid() + ".tmp");
        try
        {
            using (
                var file = new FileStream(
                    temp,
                    FileMode.CreateNew,
                    FileAccess.Write,
                    FileShare.None,
                    4096,
                    FileOptions.WriteThrough
                )
            )
            {
                JsonSerializer.Serialize(file, entry, GraderClient.Json);
                file.Flush(true);
            }
            File.Move(temp, Destination(entry));
        }
        finally
        {
            File.Delete(temp);
        }
    }

    public IEnumerable<PendingMark> Pending(string book)
    {
        if (!Directory.Exists(directory))
            yield break;
        foreach (var file in Directory.GetFiles(directory, "*.json"))
        {
            var entry = JsonSerializer.Deserialize<PendingMark>(
                File.ReadAllBytes(file),
                GraderClient.Json
            )!;
            if (entry.Edit.GradebookId == book)
                yield return entry;
        }
    }

    public void Finish(PendingMark entry) => File.Delete(Destination(entry));
}

public static class TextAnchor
{
    // Convert a native TextBox UTF-16 offset across CRLF, LF and CR line boundaries.
    public static int Map(string from, string to, int offset)
    {
        int i = 0,
            j = 0;
        while (i < Math.Min(offset, from.Length) && j < to.Length)
        {
            if (from[i] is '\r' or '\n' && to[j] is '\r' or '\n')
            {
                if (from[i] == '\r' && i + 1 < from.Length && from[i + 1] == '\n')
                    i++;
                if (to[j] == '\r' && j + 1 < to.Length && to[j + 1] == '\n')
                    j++;
            }
            i++;
            j++;
        }
        return j;
    }
}
