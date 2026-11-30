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
}
