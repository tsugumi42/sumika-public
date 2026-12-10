using System.Net;
using System.Text.Json;
using Sumika.Contracts;
using Sumika.LinkReader;
using Sumika.QQ.OneBot;
using Sumika.QQ.Plugins;
using Sumika.QQ.Services;

int port = ResolvePort(args);
bool disableWs = HasFlag(args, "--no-ws");
string dataDir = ResolveDataDir(args);
string baseUrl = $"http://127.0.0.1:{port}";

var store = new QqStore(dataDir);
var initialCfg = store.GetConfig();
if (TryGetArg(args, "--ws-url", out string? cliWs) && !string.IsNullOrWhiteSpace(cliWs))
{
    initialCfg = store.SaveConfig(initialCfg with { OneBotWsUrl = cliWs });
}

var guard = new OneBotGuard();
var linkReader = new LinkReaderService(new LinkReaderOptions
{
    CacheTtl = TimeSpan.FromSeconds(Math.Max(5, initialCfg.LinkCacheTtlSec)),
    ProxyUrl = string.IsNullOrWhiteSpace(initialCfg.ProxyUrl) ? null : initialCfg.ProxyUrl,
});

var pluginHost = new OneBotPluginHost();
pluginHost.Register(new LinkReaderOneBotPlugin(linkReader, store));

OneBotWsClient? wsClient = null;
wsClient = new OneBotWsClient(
    configProvider: () => store.GetConfig(),
    onMessage: async (ev, ct) =>
    {
        store.AppendMessage(ev);
        if (guard.ShouldProcessInbound(ev, out _))
        {
            var ctx = new OneBotPluginContext(store.GetConfig(), guard, wsClient!);
            await pluginHost.DispatchMessageAsync(ev, ctx, ct);
        }
    });

var builder = WebApplication.CreateBuilder(args);
builder.WebHost.UseUrls(baseUrl);
builder.Logging.SetMinimumLevel(LogLevel.Warning);
if (!disableWs)
{
    builder.Services.AddHostedService(_ => wsClient);
}

var app = builder.Build();

app.Use(async (ctx, next) =>
{
    ctx.Response.Headers["X-Content-Type-Options"] = "nosniff";
    if (!IsLoopbackHost(ctx.Request.Host.Host))
    {
        ctx.Response.StatusCode = StatusCodes.Status403Forbidden;
        await ctx.Response.WriteAsJsonAsync(new { ok = false, error = "forbidden host" }, SumikaJson.Options);
        return;
    }
    await next();
});

app.MapGet("/api/status", () =>
{
    var cfg = store.GetConfig();
    return Results.Json(new
    {
        ok = true,
        name = "Sumika.QQ",
        url = baseUrl,
        dataDir = store.DataDir,
        oneBot = new
        {
            wsUrl = cfg.OneBotWsUrl,
            connected = wsClient.IsConnected,
            selfId = wsClient.SelfId,
            lastError = wsClient.LastError,
            lastEventAtMs = wsClient.LastEventAtMs,
            hasToken = !string.IsNullOrWhiteSpace(cfg.AccessToken),
        },
        safety = new
        {
            sendEnabled = cfg.SendEnabled,
            allowedGroups = cfg.AllowedGroups,
            ownerProtected = !string.IsNullOrWhiteSpace(cfg.OwnerUin),
        },
        plugins = pluginHost.PluginNames,
    }, SumikaJson.Options);
});

app.MapGet("/api/config", () =>
{
    var cfg = store.GetConfig();
    return Results.Json(new
    {
        ok = true,
        config = cfg with { AccessToken = string.IsNullOrWhiteSpace(cfg.AccessToken) ? "" : "***" },
    }, SumikaJson.Options);
});

app.MapPost("/api/config", async (HttpRequest req, CancellationToken ct) =>
{
    try
    {
        var incoming = await JsonSerializer.DeserializeAsync<QqHostConfig>(req.Body, SumikaJson.Options, ct);
        if (incoming is null) return Results.BadRequest(new { ok = false, error = "empty config" });
        var cur = store.GetConfig();
        if (incoming.AccessToken == "***")
        {
            incoming = incoming with { AccessToken = cur.AccessToken };
        }
        var saved = store.SaveConfig(incoming);
        return Results.Json(new
        {
            ok = true,
            config = saved with { AccessToken = string.IsNullOrWhiteSpace(saved.AccessToken) ? "" : "***" },
        }, SumikaJson.Options);
    }
    catch (Exception ex)
    {
        return Results.BadRequest(new { ok = false, error = ex.Message });
    }
});

app.MapGet("/api/history/recent", (int? limit) => Results.Json(new
{
    ok = true,
    items = store.GetRecentMessages(limit ?? 50),
}, SumikaJson.Options));

app.MapGet("/api/links/recent", (int? limit) => Results.Json(new
{
    ok = true,
    items = store.GetRecentLinks(limit ?? 50),
}, SumikaJson.Options));

app.MapPost("/api/links/preview", async (HttpRequest req, CancellationToken ct) =>
{
    try
    {
        using var doc = await JsonDocument.ParseAsync(req.Body, cancellationToken: ct);
        string url = doc.RootElement.TryGetProperty("url", out var u) ? (u.GetString() ?? "") : "";
        if (string.IsNullOrWhiteSpace(url))
        {
            return Results.BadRequest(new { ok = false, error = "missing url" });
        }
        var parsed = await linkReader.ParseAsync(url, ct);
        return Results.Json(new
        {
            ok = parsed.Ok,
            result = parsed,
            formatted = parsed.FormatPlainText(),
        }, SumikaJson.Options);
    }
    catch (Exception ex)
    {
        return Results.BadRequest(new { ok = false, error = ex.Message });
    }
});

Console.WriteLine($"Sumika.QQ listening on {baseUrl} (data: {store.DataDir}, plugins: {string.Join(", ", pluginHost.PluginNames)})");
try
{
    await app.RunAsync();
}
finally
{
    linkReader.Dispose();
}

static int ResolvePort(string[] cliArgs)
{
    if (TryGetArg(cliArgs, "--port", out string? v) && int.TryParse(v, out int p) && p is > 0 and <= 65535)
    {
        return p;
    }
    if (int.TryParse(Environment.GetEnvironmentVariable("SUMIKA_QQ_PORT"), out int ep) && ep is > 0 and <= 65535)
    {
        return ep;
    }
    return 7725;
}

static string ResolveDataDir(string[] cliArgs)
{
    if (TryGetArg(cliArgs, "--data-dir", out string? v) && !string.IsNullOrWhiteSpace(v))
    {
        return Path.GetFullPath(v);
    }
    string? envDir = Environment.GetEnvironmentVariable("SUMIKA_QQ_DATA_DIR");
    if (!string.IsNullOrWhiteSpace(envDir))
    {
        return Path.GetFullPath(envDir);
    }
    var cur = new DirectoryInfo(Directory.GetCurrentDirectory());
    while (cur is not null)
    {
        if (File.Exists(Path.Combine(cur.FullName, "dotnet", "Sumika.slnx")))
        {
            return Path.Combine(cur.FullName, "data", "qq-cs");
        }
        cur = cur.Parent;
    }
    return Path.Combine(AppContext.BaseDirectory, "data", "qq-cs");
}

static bool HasFlag(string[] cliArgs, string flag) =>
    cliArgs.Any(a => string.Equals(a, flag, StringComparison.OrdinalIgnoreCase));

static bool TryGetArg(string[] cliArgs, string name, out string? value)
{
    for (int i = 0; i < cliArgs.Length - 1; i++)
    {
        if (string.Equals(cliArgs[i], name, StringComparison.OrdinalIgnoreCase))
        {
            value = cliArgs[i + 1];
            return true;
        }
    }
    value = null;
    return false;
}

static bool IsLoopbackHost(string host)
{
    if (string.IsNullOrWhiteSpace(host)) return false;
    string clean = host.Trim().Trim('[', ']');
    if (string.Equals(clean, "localhost", StringComparison.OrdinalIgnoreCase)) return true;
    return IPAddress.TryParse(clean, out var ip) && IPAddress.IsLoopback(ip);
}
