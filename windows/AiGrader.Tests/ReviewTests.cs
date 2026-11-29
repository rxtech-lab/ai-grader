using AiGrader.Core;
using Xunit;

namespace AiGrader.Tests;

public class ReviewTests
{
    [Theory]
    [InlineData("http://localhost:4321/?x")]
    [InlineData("http://localhost:4321@different.example")]
    [InlineData("https://localhost:4321")]
    [InlineData("http://127.0.0.1:4321")]
    public void CredentialsRequireCanonicalAnnouncement(string origin) =>
        Assert.Throws<InvalidDataException>(
            () => GraderClient.ParseAnnouncement("GRADER_DESKTOP token " + origin, "token")
        );

    [Fact]
    public void TicketIsLimitedToOriginAndRoute()
    {
        var local = GraderClient.ParseAnnouncement(
            "GRADER_DESKTOP token http://localhost:4321",
            "token"
        );
        const string ticket = "0123456789abcdefghijkl";
        Assert.Equal(
            "localhost",
            GraderClient.Handoff(local, "http://localhost:4321/passkey#" + ticket).Host
        );
        foreach (
            var wrong in new[]
            {
                "http://localhost:4322/passkey#",
                "http://localhost:4321/classes#",
                "http://localhost:4321/passkey?q#",
            }
        )
            Assert.Throws<InvalidDataException>(() => GraderClient.Handoff(local, wrong + ticket));
    }

    [Fact]
    public void CompletedSelectedRowStaysInOrderUntilAdvance()
    {
        var hw = new Homework(
            "proof",
            "Proof",
            "Proof",
            "",
            10,
            [new("Reasoning", "", 10, null, null, null)],
            1,
            false
        );
        var rows = new[] { "A", "B", "C" }
            .Select((id, i) => new Row(id, id, id, i, i, i, "student"))
            .ToArray();
        SavedRecord Record(bool complete) =>
            new(complete, complete ? [new(0, 10, "", null)] : [], "", null, null);
        var snapshot = new Snapshot(
            hw,
            1,
            rows,
            [Record(false), Record(true), Record(false)],
            [],
            null,
            "",
            0,
            0
        );
        var review = new Review { Filter = QueueFilter.ToGrade };
        review.Apply(snapshot);
        review.Jobs[1] = new(1, "grading", null, [new(0, 7, "live", null)], null, null);
        Assert.Equal(7, review.Grades(rows[1]).Single().Score);
        review.Apply(snapshot with { Records = [Record(true), Record(true), Record(false)] });
        Assert.Equal(new[] { "A", "C" }, review.Visible().Select(r => r.Id));
        review.Selected = review.Neighbor(1);
        Assert.Equal("C", review.Current?.Id);
        Assert.Single(review.Visible());
        review.Apply(snapshot with { Generation = 2 });
        Assert.Empty(review.Jobs);
        Assert.False(Review.TryScore("10x", 10, out _));
        Assert.False(Review.TryScore("NaN", 10, out _));
    }

    [Fact]
    public void MixedLineEndingsKeepDuplicateQuoteAndEmojiOffset()
    {
        string source = "🙂\r\nanswer\ranswer",
            display = "🙂\ranswer\ranswer";
        int start = TextAnchor.Map(
            display,
            source,
            display.LastIndexOf("answer", StringComparison.Ordinal)
        );
        Assert.Equal(source.LastIndexOf("answer", StringComparison.Ordinal), start);
        Assert.Equal(
            display.LastIndexOf("answer", StringComparison.Ordinal),
            TextAnchor.Map(source, display, start)
        );
    }

    [Fact]
    public void PendingOperationsReopenOnlyInOriginalBook()
    {
        string dir = Directory.CreateTempSubdirectory().FullName;
        try
        {
            var pending = new PendingMark(
                "/api/classes/1/homeworks/proof",
                new(
                    Guid.NewGuid().ToString(),
                    "book",
                    "A",
                    0,
                    -1,
                    null,
                    new("file", 1, "note", null, "🙂", 0, null, 2),
                    true
                )
            );
            new Journal(dir).Persist(pending);
            var fresh = new Journal(dir);
            Assert.Empty(fresh.Pending("another"));
            Assert.Equal(pending, Assert.Single(fresh.Pending("book")));
            fresh.Finish(pending);
            Assert.Empty(fresh.Pending("book"));
        }
        finally
        {
            Directory.Delete(dir, true);
        }
    }
}
