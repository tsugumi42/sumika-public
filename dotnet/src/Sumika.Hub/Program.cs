using System.Net;
using System.Text.Json;
using Microsoft.Extensions.FileProviders;
using Sumika.Contracts;
using Sumika.Hub.Services;

int port = ResolvePort(args);
string hubUrl = $"http://127.0.0.1:{port}";
bool noTray = HasFlag(args, "--no-tray")
    || string.Equals(Environment.GetEnvironmentVariable("SUMIKA_HUB_NO_TRAY"), "1", StringComparison.OrdinalIgnoreCase);
bool silent = HasFlag(args, "--silent") || HasFlag(args, "--minimized");
bool preferBrowser = HasFlag(args, "--browser");

Mutex? singleInstanceMutex = null;
if (!noTray && OperatingSystem.IsWindows())
{
    singleInstanceMutex = new Mutex(initiallyOwned: true, name: $@"Local\Sumika.Hub.{port}", out bool createdNew);
    if (!createdNew)
    {
        singleInstanceMutex.Dispose();
        WindowsTrayHost.OpenPrimary(hubUrl, preferBrowser);
        return;
    }
}

var builder = WebApplication.CreateBuilder(args);
builder.WebHost.UseUrls(hubUrl);
builder.Logging.SetMinimumLevel(LogLevel.Warning);

var configStore = new HubConfigStore(
    hubBaseUrl: hubUrl,
    dataDirOverride: Environment.GetEnvironmentVariable("SUMIKA_HUB_DATA_DIR"),
    repoRootOverride: Environment.GetEnvironmentVariable("SUMIKA_REPO_ROOT"));

var eventBus = new EventBus();
var supervisor = new NodeSupervisor(configStore, eventBus);
var reverseProxy = new NodeReverseProxy();

builder.Services.AddSingleton(configStore);
builder.Services.AddSingleton(eventBus);
builder.Services.AddSingleton(supervisor);
builder.Services.AddSingleton(reverseProxy);
builder.Services.AddHostedService(sp => sp.GetRequiredService<NodeSupervisor>());
builder.Services.AddHostedService<QqImageBridgeService>();

var app = builder.Build();

// Loopback-only security middleware (DNS rebinding + CSRF guard).
app.Use(async (ctx, next) =>
{
    ctx.Response.Headers["X-Content-Type-Options"] = "nosniff";
    ctx.Response.Headers["Referrer-Policy"] = "no-referrer";

    if (!IsLoopbackHost(ctx.Request.Host.Host))
    {
        ctx.Response.StatusCode = StatusCodes.Status403Forbidden;
        await ctx.Response.WriteAsJsonAsync(new { ok = false, error = "forbidden host" }, SumikaJson.Options);
        return;
    }

    if (ctx.Request.Path.StartsWithSegments("/api")
        && !HttpMethods.IsGet(ctx.Request.Method)
        && !HttpMethods.IsHead(ctx.Request.Method))
    {
        string origin = ctx.Request.Headers.Origin.ToString().Trim();
        if (origin.Length > 0 && !HubConfigStore.IsLoopbackUrl(origin))
        {
            ctx.Response.StatusCode = StatusCodes.Status403Forbidden;
            await ctx.Response.WriteAsJsonAsync(new { ok = false, error = "forbidden origin" }, SumikaJson.Options);
            return;
        }
        string client = ctx.Request.Headers["X-Sumika-Client"].ToString().Trim();
        if (client is not ("hub" or "worker"))
        {
            ctx.Response.StatusCode = StatusCodes.Status403Forbidden;
            await ctx.Response.WriteAsJsonAsync(new { ok = false, error = "missing X-Sumika-Client header" }, SumikaJson.Options);
            return;
        }
    }

    await next();
});

// Static UI with zero-rebuild dev override via SUMIKA_HUB_WEB_DIR or live repo wwwroot.
string webRoot = ResolveWebRoot(configStore.RepoRoot);
if (Directory.Exists(webRoot))
{
    var fp = new PhysicalFileProvider(webRoot);
    app.UseDefaultFiles(new DefaultFilesOptions { FileProvider = fp });
    app.UseStaticFiles(new StaticFileOptions
    {
        FileProvider = fp,
        OnPrepareResponse = r => r.Context.Response.Headers.CacheControl = "no-cache",
    });
}

// --- Hub Status & Nodes ---
app.MapGet("/api/status", () => Results.Json(new
{
    ok = true,
    name = "Sumika Hub",
    url = hubUrl,
    repoRoot = configStore.RepoRoot,
    dataDir = configStore.DataDir,
    webRoot,
    startedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
    nodes = supervisor.GetSnapshots(),
}, SumikaJson.Options));

app.MapGet("/api/nodes", () => Results.Json(new
{
    ok = true,
    nodes = supervisor.GetSnapshots(),
    specs = supervisor.GetSpecs(),
}, SumikaJson.Options));

app.MapPost("/api/nodes", async (HttpRequest req, CancellationToken ct) =>
{
    try
    {
        var doc = await JsonSerializer.DeserializeAsync<NodesDocument>(req.Body, SumikaJson.Options, ct);
        if (doc is null) return Results.BadRequest(new { ok = false, error = "请求体为空" });
        var saved = await supervisor.SaveAndReloadNodesAsync(doc, ct);
        return Results.Json(new { ok = true, specs = saved.Nodes, nodes = supervisor.GetSnapshots() }, SumikaJson.Options);
    }
    catch (Exception ex)
    {
        return Results.BadRequest(new { ok = false, error = ex.Message });
    }
});

app.MapPost("/api/nodes/{id}/start", async (string id, CancellationToken ct) =>
{
    try
    {
        var snap = await supervisor.StartNodeAsync(id, ct);
        return Results.Json(new { ok = true, node = snap }, SumikaJson.Options);
    }
    catch (Exception ex) { return Results.BadRequest(new { ok = false, error = ex.Message }); }
});

app.MapPost("/api/nodes/{id}/stop", async (string id, CancellationToken ct) =>
{
    try
    {
        var snap = await supervisor.StopNodeAsync(id, ct);
        return Results.Json(new { ok = true, node = snap }, SumikaJson.Options);
    }
    catch (Exception ex) { return Results.BadRequest(new { ok = false, error = ex.Message }); }
});

app.MapPost("/api/nodes/{id}/restart", async (string id, CancellationToken ct) =>
{
    try
    {
        var snap = await supervisor.RestartNodeAsync(id, ct);
        return Results.Json(new { ok = true, node = snap }, SumikaJson.Options);
    }
    catch (Exception ex) { return Results.BadRequest(new { ok = false, error = ex.Message }); }
});

app.MapPost("/api/nodes/{id}/rebuild", async (string id, CancellationToken ct) =>
{
    try
    {
        var res = await supervisor.RebuildAndRestartAsync(id, ct);
        return Results.Json(res, SumikaJson.Options);
    }
    catch (Exception ex) { return Results.BadRequest(new { ok = false, error = ex.Message }); }
});

app.MapGet("/api/nodes/logs", (string? nodeId, int? limit) => Results.Json(new
{
    ok = true,
    entries = supervisor.GetLogs(nodeId, limit ?? 200),
}, SumikaJson.Options));

app.MapGet("/api/nodes/logs/stream", async (HttpContext ctx, string? nodeId, CancellationToken ct) =>
{
    ConfigureSse(ctx);
    using var sub = supervisor.SubscribeLogs(nodeId, out var reader);
    await WriteSseAsync(ctx, "ready", new { ok = true }, ct);
    await foreach (var line in reader.ReadAllAsync(ct))
    {
        await WriteSseAsync(ctx, "log", line, ct);
    }
});

// --- Event Bus ---
app.MapGet("/api/bus/recent", (string? topic, int? limit) => Results.Json(new
{
    ok = true,
    events = eventBus.GetRecent(topic, limit ?? 100),
}, SumikaJson.Options));

app.MapPost("/api/bus/publish", async (HttpRequest req, CancellationToken ct) =>
{
    try
    {
        var pub = await JsonSerializer.DeserializeAsync<BusPublishRequest>(req.Body, SumikaJson.Options, ct);
        if (pub is null || string.IsNullOrWhiteSpace(pub.Topic))
        {
            return Results.BadRequest(new { ok = false, error = "缺少 topic" });
        }
        var ev = eventBus.PublishRaw(pub.Topic, pub.Source, pub.Payload);
        return Results.Json(new { ok = true, @event = ev }, SumikaJson.Options);
    }
    catch (Exception ex)
    {
        return Results.BadRequest(new { ok = false, error = ex.Message });
    }
});

app.MapGet("/api/bus/events", async (HttpContext ctx, string? topic, CancellationToken ct) =>
{
    ConfigureSse(ctx);
    using var sub = eventBus.Subscribe(topic, out var reader);
    await WriteSseAsync(ctx, "ready", new { ok = true, topic = topic ?? "*" }, ct);

    using var pingCts = CancellationTokenSource.CreateLinkedTokenSource(ct);
    var writeLock = new SemaphoreSlim(1, 1);
    var pingTask = Task.Run(async () =>
    {
        using var ticker = new PeriodicTimer(TimeSpan.FromSeconds(20));
        while (await ticker.WaitForNextTickAsync(pingCts.Token))
        {
            await writeLock.WaitAsync(pingCts.Token);
            try { await WriteSseAsync(ctx, "ping", new { ts = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds() }, pingCts.Token); }
            finally { writeLock.Release(); }
        }
    }, pingCts.Token);

    try
    {
        await foreach (var ev in reader.ReadAllAsync(ct))
        {
            await writeLock.WaitAsync(ct);
            try { await WriteSseAsync(ctx, "event", ev, ct); }
            finally { writeLock.Release(); }
        }
    }
    finally
    {
        await pingCts.CancelAsync();
        try { await pingTask; } catch { }
        writeLock.Dispose();
    }
});

// --- AutoSource Config & Results ---
app.MapGet("/api/autosource/config", () => Results.Json(new
{
    ok = true,
    config = configStore.LoadAutoSourceConfig(),
    results = eventBus.GetRecentAutoSourceResults(60),
}, SumikaJson.Options));

app.MapPost("/api/autosource/config", async (HttpRequest req, CancellationToken ct) =>
{
    try
    {
        var cfg = await JsonSerializer.DeserializeAsync<AutoSourceConfig>(req.Body, SumikaJson.Options, ct);
        if (cfg is null) return Results.BadRequest(new { ok = false, error = "配置体为空" });
        var saved = configStore.SaveAutoSourceConfig(cfg);
        return Results.Json(new { ok = true, config = saved }, SumikaJson.Options);
    }
    catch (Exception ex)
    {
        return Results.BadRequest(new { ok = false, error = ex.Message });
    }
});

// --- Loopback Reverse Proxy for Node Web UIs (/n/{nodeId}/{**rest}) ---
app.Map("/n/{nodeId}/{**rest}", async (HttpContext ctx, string nodeId, string? rest) =>
{
    var spec = supervisor.GetSpec(nodeId);
    if (spec is null || string.IsNullOrWhiteSpace(spec.WebUrl))
    {
        ctx.Response.StatusCode = StatusCodes.Status404NotFound;
        await ctx.Response.WriteAsJsonAsync(new { ok = false, error = $"节点 {nodeId} 未配置 WebUrl" }, SumikaJson.Options);
        return;
    }
    try
    {
        await reverseProxy.ForwardAsync(ctx, spec.WebUrl, rest);
    }
    catch (Exception ex) when (!ctx.Response.HasStarted)
    {
        ctx.Response.StatusCode = StatusCodes.Status502BadGateway;
        await ctx.Response.WriteAsJsonAsync(new { ok = false, error = $"节点离线或不可达：{ex.Message}" }, SumikaJson.Options);
    }
});

Console.WriteLine($"Sumika Hub listening on {hubUrl} (data: {configStore.DataDir})");

WindowsTrayHost? trayHost = null;
try
{
    await app.StartAsync();

    if (!noTray && OperatingSystem.IsWindows())
    {
        trayHost = new WindowsTrayHost(
            hubUrl: hubUrl,
            dataDir: configStore.DataDir,
            nodesFilePath: configStore.NodesFilePath,
            onExitRequested: () => app.Lifetime.StopApplication(),
            openOnStart: !silent,
            preferBrowser: preferBrowser);
        trayHost.Start();
    }

    await app.WaitForShutdownAsync();
}
finally
{
    trayHost?.Dispose();
    singleInstanceMutex?.Dispose();
}

static bool HasFlag(string[] cliArgs, string flag)
{
    foreach (string a in cliArgs)
    {
        if (string.Equals(a, flag, StringComparison.OrdinalIgnoreCase))
        {
            return true;
        }
    }
    return false;
}

static int ResolvePort(string[] cliArgs)
{
    for (int i = 0; i < cliArgs.Length - 1; i++)
    {
        if (cliArgs[i] is "--port" or "-p" && int.TryParse(cliArgs[i + 1], out int p) && p is > 0 and <= 65535)
        {
            return p;
        }
    }
    if (int.TryParse(Environment.GetEnvironmentVariable("SUMIKA_HUB_PORT"), out int envPort) && envPort is > 0 and <= 65535)
    {
        return envPort;
    }
    return 7730;
}

static string ResolveWebRoot(string repoRoot)
{
    string? envWeb = Environment.GetEnvironmentVariable("SUMIKA_HUB_WEB_DIR");
    if (!string.IsNullOrWhiteSpace(envWeb) && Directory.Exists(envWeb))
    {
        return Path.GetFullPath(envWeb);
    }
    string repoWww = Path.Combine(repoRoot, "dotnet", "src", "Sumika.Hub", "wwwroot");
    if (Directory.Exists(repoWww))
    {
        return repoWww;
    }
    return Path.Combine(AppContext.BaseDirectory, "wwwroot");
}

static bool IsLoopbackHost(string host)
{
    if (string.IsNullOrWhiteSpace(host)) return false;
    string clean = host.Trim().Trim('[', ']');
    if (string.Equals(clean, "localhost", StringComparison.OrdinalIgnoreCase)) return true;
    return IPAddress.TryParse(clean, out var ip) && IPAddress.IsLoopback(ip);
}

static void ConfigureSse(HttpContext ctx)
{
    ctx.Response.ContentType = "text/event-stream; charset=utf-8";
    ctx.Response.Headers.CacheControl = "no-cache";
    ctx.Response.Headers["X-Accel-Buffering"] = "no";
}

static async Task WriteSseAsync<T>(HttpContext ctx, string eventName, T payload, CancellationToken ct)
{
    string json = JsonSerializer.Serialize(payload, SumikaJson.Options);
    await ctx.Response.WriteAsync($"event: {eventName}\ndata: {json}\n\n", ct);
    await ctx.Response.Body.FlushAsync(ct);
}
