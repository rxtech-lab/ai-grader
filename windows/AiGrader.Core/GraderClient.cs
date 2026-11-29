using System.Net.Http.Json;
using System.Runtime.CompilerServices;
using System.Text;
using System.Text.Json;
using System.Text.RegularExpressions;

namespace AiGrader.Core;

public sealed record DatabaseState(
    string State,
    string Generation,
    bool Unlocked,
    string? Active,
    string[]? Profiles,
    string? Error,
    string? Detected,
    string? GradebookId
);

public sealed record ClassInfo(long Id, string Name, string Label);

public sealed record Catalog(ClassInfo[] Classes, Homework[] Legacy);

public sealed record HomeworkEntry(Homework Homework, int Graded);

public sealed record ClassDetail(HomeworkEntry[] Homeworks);

public sealed record ServerEvent(string Type, string Json);

public sealed class GraderClient : IDisposable
{
    private readonly Uri origin;
    private readonly string secret;
    private string session = "";
    private readonly HttpClient http = CreateHttp(TimeSpan.FromSeconds(30));
    private readonly HttpClient streams = CreateHttp(Timeout.InfiniteTimeSpan);
    public static readonly JsonSerializerOptions Json = new(JsonSerializerDefaults.Web);

    private static HttpClient CreateHttp(TimeSpan timeout) =>
        new(
            new HttpClientHandler
            {
                AllowAutoRedirect = false,
                UseCookies = false,
                UseProxy = false,
            }
        )
        {
            Timeout = timeout,
        };

    internal GraderClient(Uri address, string launchSecret)
    {
        origin = address;
        secret = launchSecret;
    }

    public static Uri ParseAnnouncement(string? line, string token)
    {
        var fields = line?.Split(' ');
        if (
            fields?.Length != 3
            || fields[0] != "GRADER_DESKTOP"
            || fields[1] != token
            || !Uri.TryCreate(fields[2], UriKind.Absolute, out var url)
            || url.Port <= 0
            || fields[2] != $"http://localhost:{url.Port}"
        )
            throw new InvalidDataException("Could not authenticate the local grading service.");
        return url;
    }

    public static Uri Handoff(Uri origin, string address)
    {
        var prefix = origin.GetLeftPart(UriPartial.Authority) + "/passkey#";
        if (
            !address.StartsWith(prefix, StringComparison.Ordinal)
            || !Regex.IsMatch(address[prefix.Length..], @"\A[A-Za-z0-9_-]{20,128}\z")
        )
            throw new InvalidDataException("Invalid browser passkey address.");
        return new Uri(address);
    }

    internal async Task ConnectAsync(CancellationToken ct)
    {
        var reply = await SendAsync<JsonElement>(
            "/api/passkey/session",
            new { desktop = secret },
            ct: ct
        );
        session =
            reply.GetProperty("session").GetString()
            ?? throw new InvalidDataException("Missing desktop session.");
    }

    private HttpRequestMessage Request(
        string path,
        object? body,
        string generation,
        HttpMethod? method,
        string? confirmation
    )
    {
        if (!path.StartsWith("/api/", StringComparison.Ordinal))
            throw new ArgumentException("Invalid service route.");
        var req = new HttpRequestMessage(
            method ?? (body == null ? HttpMethod.Get : HttpMethod.Post),
            new Uri(origin, path)
        );
        req.Headers.Add("Origin", origin.GetLeftPart(UriPartial.Authority));
        req.Headers.Add("X-Grader-Session", session);
        req.Headers.Add("X-Grader-Generation", generation);
        if (confirmation != null)
            req.Headers.Add("X-Grader-Delete-Token", confirmation);
        if (body != null)
            req.Content = JsonContent.Create(body, options: Json);
        return req;
    }

    private static async Task CheckAsync(HttpResponseMessage response, CancellationToken ct)
    {
        if (response.IsSuccessStatusCode)
            return;
        var message = await response.Content.ReadAsStringAsync(ct);
        try
        {
            message =
                JsonSerializer.Deserialize<JsonElement>(message).GetProperty("error").GetString()
                ?? message;
        }
        catch (JsonException) { }
        throw new HttpRequestException(message, null, response.StatusCode);
    }

    public async Task<T> SendAsync<T>(
        string path,
        object? body = null,
        string generation = "",
        HttpMethod? method = null,
        CancellationToken ct = default,
        string? confirmation = null
    )
    {
        using var request = Request(path, body, generation, method, confirmation);
        using var response = await http.SendAsync(request, ct);
        await CheckAsync(response, ct);
        return (await response.Content.ReadFromJsonAsync<T>(Json, ct))!;
    }

    public async Task<byte[]> BytesAsync(string path, string generation, CancellationToken ct)
    {
        using var req = Request(path, null, generation, null, null);
        using var res = await http.SendAsync(req, ct);
        await CheckAsync(res, ct);
        return await res.Content.ReadAsByteArrayAsync(ct);
    }

    public async Task UnlockAsync(Func<Uri, Task<bool>> open, CancellationToken ct)
    {
        using var timeout = CancellationTokenSource.CreateLinkedTokenSource(ct);
        timeout.CancelAfter(TimeSpan.FromMinutes(3));
        try
        {
            var address = await SendAsync<JsonElement>(
                "/api/passkey/handoff",
                new { },
                ct: timeout.Token
            );
            if (!await open(Handoff(origin, address.GetProperty("url").GetString()!)))
                throw new IOException("Could not open the system browser.");
            while (true)
            {
                var reply = await SendAsync<JsonElement>(
                    "/api/passkey/complete",
                    new { },
                    ct: timeout.Token
                );
                if (reply.GetProperty("action").GetString() == "unlocked")
                    return;
                await Task.Delay(400, timeout.Token);
            }
        }
        catch (OperationCanceledException)
            when (!ct.IsCancellationRequested && timeout.IsCancellationRequested)
        {
            throw new TimeoutException("Browser unlock expired. Start a new passkey request.");
        }
        finally
        {
            try
            {
                await SendAsync<JsonElement>("/api/passkey/cancel", new { });
            }
            catch (HttpRequestException) { }
        }
    }

    public async IAsyncEnumerable<ServerEvent> Chat(
        object payload,
        string generation,
        [EnumeratorCancellation] CancellationToken ct
    )
    {
        using var req = Request("/api/chat", payload, generation, HttpMethod.Post, null);
        using var res = await streams.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct);
        await CheckAsync(res, ct);
        using var reader = new StreamReader(await res.Content.ReadAsStreamAsync(ct));
        while (await reader.ReadLineAsync(ct) is string line)
        {
            var e = JsonSerializer.Deserialize<JsonElement>(line);
            var type = e.GetProperty("type").GetString();
            if (type == "error")
                throw new IOException(e.GetProperty("error").GetString());
            if (type is "done" or "delta")
                yield return new(type, e.GetProperty("text").GetString()!);
        }
    }

    public async IAsyncEnumerable<ServerEvent> Events(
        string path,
        string generation,
        [EnumeratorCancellation] CancellationToken ct
    )
    {
        using var req = Request(path + "/events", null, generation, null, null);
        using var res = await streams.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct);
        await CheckAsync(res, ct);
        using var reader = new StreamReader(await res.Content.ReadAsStreamAsync(ct));
        var type = "";
        var data = new List<string>();
        while (await reader.ReadLineAsync(ct) is string line)
        {
            if (line.Length == 0)
            {
                if (data.Count > 0)
                    yield return new(type, string.Join("\n", data));
                type = "";
                data.Clear();
            }
            else if (line.StartsWith("event: "))
                type = line[7..];
            else if (line.StartsWith("data: "))
                data.Add(line[6..]);
        }
    }

    public void Dispose()
    {
        streams.Dispose();
        http.Dispose();
    }
}
