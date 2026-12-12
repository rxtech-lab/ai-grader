using System.Text.Json;
using Microsoft.UI.Xaml.Controls;

namespace AiGrader.App;

internal sealed partial class MainWindow
{
    async Task Recycle()
    {
        var items = await api!.SendAsync<JsonElement[]>("/api/recycle-bin", generation: Gen);
        var list = new ListView
        {
            ItemsSource = items
                .Select(i =>
                    i.GetProperty("kind").GetString() == "enrollment"
                        ? $"{i.GetProperty("name")} · Enrollment · {i.GetProperty("parent")}"
                        : i.GetProperty("name").GetString()
                )
                .ToArray(),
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
        var agentKeys = new List<string> { "codex" };
        if (
            config.TryGetProperty("acpClients", out var acpList)
            && acpList.ValueKind == JsonValueKind.Array
        )
        {
            foreach (var c in acpList.EnumerateArray())
            {
                if (c.TryGetProperty("agentKey", out var k) && k.GetString() is { Length: > 0 } key)
                    agentKeys.Add(key);
            }
        }
        var currentAgent = config.TryGetProperty("gradingAgent", out var ga)
            ? ga.GetString() ?? "codex"
            : "codex";
        if (!agentKeys.Contains(currentAgent))
            agentKeys.Add(currentAgent);
        var gradingAgent = Options(
            p,
            "Grading agent",
            [.. agentKeys],
            Math.Max(0, agentKeys.IndexOf(currentAgent))
        );
        var model = Field(p, "Grading model", config.GetProperty("model").GetString());
        var parallel = new NumberBox
        {
            Header = "Parallel submissions",
            Value = config.GetProperty("concurrency").GetInt32(),
            Minimum = 1,
            Maximum = 16,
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
        var openRuntimes = false;
        var openACP = false;
        var d = PrepareForm(
            "Settings",
            p,
            "Save",
            async () =>
            {
                await Action(
                    "/api/settings",
                    new
                    {
                        gradingAgent = (string)gradingAgent.SelectedItem,
                        model = model.Text,
                        concurrency = (int)parallel.Value,
                    },
                    HttpMethod.Put
                );
                await Action(
                    "/api/mcp",
                    new { enabled = enable.IsChecked == true, port = (int)port.Value },
                    HttpMethod.Put
                );
            }
        );
        p.Children.Add(
            Button(
                "Agent Runtimes & Updates…",
                () =>
                {
                    openRuntimes = true;
                    d.Hide();
                    return Task.CompletedTask;
                }
            )
        );
        p.Children.Add(
            Button(
                "ACP Clients (Google Antigravity & Registry)…",
                () =>
                {
                    openACP = true;
                    d.Hide();
                    return Task.CompletedTask;
                }
            )
        );
        await d.ShowAsync();
        if (openRuntimes)
            await AgentRuntimesDialog();
        else if (openACP)
            await ACPClientsDialog();
    }

    async Task AgentRuntimesDialog()
    {
        if (api == null)
            return;
        var runtimes = await api.SendAsync<JsonElement[]>("/api/agents/runtimes?refresh=1");
        var p = Stack();
        var status = Label("");
        p.Children.Add(status);
        foreach (var rt in runtimes)
        {
            var id = rt.GetProperty("id").GetString()!;
            var name = rt.GetProperty("name").GetString()!;
            var installed = rt.GetProperty("installed").GetBoolean();
            var version = rt.TryGetProperty("version", out var v) ? v.GetString() : "";
            var latest = rt.TryGetProperty("latestVersion", out var lv) ? lv.GetString() : "";
            var updateAvail = rt.TryGetProperty("updateAvailable", out var ua) && ua.GetBoolean();
            var label = installed
                ? $"{name} · v{version}"
                    + (updateAvail && !string.IsNullOrEmpty(latest) ? $" (Update v{latest})" : "")
                : $"{name} · Not installed";
            p.Children.Add(Label(label));
            if (installed && rt.TryGetProperty("canUpdate", out var cu) && cu.GetBoolean())
            {
                p.Children.Add(
                    Button(
                        $"Update {name}",
                        async () =>
                        {
                            status.Text = $"Updating {name}…";
                            var res = await api.SendAsync<JsonElement>(
                                $"/api/agents/runtimes/{Uri.EscapeDataString(id)}/update",
                                new { }
                            );
                            status.Text = res.TryGetProperty("message", out var msg)
                                ? msg.GetString()
                                : $"Updated {name}";
                        }
                    )
                );
            }
            else if (!installed && rt.TryGetProperty("canInstall", out var ci) && ci.GetBoolean())
            {
                p.Children.Add(
                    Button(
                        $"Install {name}",
                        async () =>
                        {
                            status.Text = $"Installing {name}…";
                            var res = await api.SendAsync<JsonElement>(
                                $"/api/agents/runtimes/{Uri.EscapeDataString(id)}/install",
                                new { }
                            );
                            status.Text = res.TryGetProperty("message", out var msg)
                                ? msg.GetString()
                                : $"Installed {name}";
                        }
                    )
                );
            }
        }
        await Dialog("Agent Runtimes & Updates", new ScrollViewer { Content = p }).ShowAsync();
    }

    async Task ACPClientsDialog()
    {
        if (api == null)
            return;
        var snap = await api.SendAsync<JsonElement>("/api/acp/clients");
        var p = Stack();
        var status = Label("");
        p.Children.Add(status);
        JsonElement? signInClient = null;
        var d = Dialog("ACP Clients", new ScrollViewer { Content = p });
        foreach (var client in snap.GetProperty("clients").EnumerateArray())
        {
            var id = client.GetProperty("id").GetString()!;
            var name = client.GetProperty("name").GetString()!;
            var installed = client.GetProperty("installed").GetBoolean();
            var firstClass = client.TryGetProperty("firstClass", out var fc) && fc.GetBoolean();
            var authed =
                client.TryGetProperty("authenticated", out var au)
                && au.ValueKind == JsonValueKind.True;
            var header =
                name
                + (firstClass ? " (First-class)" : "")
                + (installed ? (authed ? " · Signed in" : " · Not signed in") : " · Not installed");
            p.Children.Add(Label(header));
            if (
                !installed
                && client.TryGetProperty("installable", out var inst)
                && inst.GetBoolean()
            )
            {
                p.Children.Add(
                    Button(
                        $"Download {name}",
                        async () =>
                        {
                            status.Text = $"Downloading {name}…";
                            await api.SendAsync<JsonElement>(
                                $"/api/acp/clients/{Uri.EscapeDataString(id)}/install",
                                new { }
                            );
                            status.Text = $"Downloaded {name}.";
                        }
                    )
                );
            }
            else if (installed)
            {
                var captured = client.Clone();
                p.Children.Add(
                    Button(
                        authed ? $"Switch Account ({name})…" : $"Sign In ({name})…",
                        () =>
                        {
                            signInClient = captured;
                            d.Hide();
                            return Task.CompletedTask;
                        }
                    )
                );
                if (authed)
                {
                    p.Children.Add(
                        Button(
                            $"Sign Out ({name})",
                            async () =>
                            {
                                status.Text = $"Signing out of {name}…";
                                await api.SendAsync<JsonElement>(
                                    $"/api/acp/clients/{Uri.EscapeDataString(id)}/signout",
                                    new { }
                                );
                                status.Text = $"Signed out of {name}.";
                            }
                        )
                    );
                }
                p.Children.Add(
                    Button(
                        $"Update {name}",
                        async () =>
                        {
                            status.Text = $"Updating {name}…";
                            await api.SendAsync<JsonElement>(
                                $"/api/acp/clients/{Uri.EscapeDataString(id)}/update",
                                new { }
                            );
                            status.Text = $"Updated {name}.";
                        }
                    )
                );
            }
        }
        await d.ShowAsync();
        if (signInClient is { } target)
        {
            await ACPSignInDialog(target);
            await ACPClientsDialog();
        }
    }

    async Task ACPSignInDialog(JsonElement client)
    {
        if (api == null)
            return;
        var id = client.GetProperty("id").GetString()!;
        var name = client.GetProperty("name").GetString()!;
        var fresh = await api.SendAsync<JsonElement>(
            $"/api/acp/clients/{Uri.EscapeDataString(id)}/auth"
        );
        var methods = new List<(string Id, string Label, string Kind, string EnvVar)>();
        if (
            fresh.TryGetProperty("authMethods", out var list)
            && list.ValueKind == JsonValueKind.Array
        )
        {
            foreach (var m in list.EnumerateArray())
            {
                var mid = m.GetProperty("id").GetString() ?? "";
                var mname = m.TryGetProperty("name", out var n) ? n.GetString() ?? mid : mid;
                var kind = m.TryGetProperty("kind", out var k) ? k.GetString() ?? "" : "";
                var env = m.TryGetProperty("envVar", out var e) ? e.GetString() ?? "" : "";
                methods.Add((mid, mname, kind, env));
            }
        }
        var p = Stack();
        var methodPicker = Options(
            p,
            "Authentication method",
            methods.Count > 0 ? methods.Select(m => m.Label).ToArray() : ["Default"]
        );
        var apiKey = new PasswordBox { Header = "API key (when required)" };
        p.Children.Add(apiKey);
        await Form(
            $"Sign In to {name}",
            p,
            "Sign In",
            async () =>
            {
                var idx = Math.Max(0, methodPicker.SelectedIndex);
                var chosen = idx < methods.Count ? methods[idx] : ("", "", "", "");
                await api.SendAsync<JsonElement>(
                    $"/api/acp/clients/{Uri.EscapeDataString(id)}/signin",
                    new
                    {
                        methodId = chosen.Item1,
                        apiKey = string.IsNullOrWhiteSpace(apiKey.Password)
                            ? null
                            : apiKey.Password.Trim(),
                        envVar = string.IsNullOrEmpty(chosen.Item4) ? null : chosen.Item4,
                    }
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
}
