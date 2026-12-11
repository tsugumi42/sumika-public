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
    AuthProvider = () => store.GetConfig().ToPlatformAuth(),
});
string mediaCacheDir = Path.Combine(store.DataDir, "media-cache");
var mediaCache = new MediaCacheService(new MediaCacheOptions
{
    Ttl = TimeSpan.FromSeconds(Math.Max(15, initialCfg.MediaCacheTtlSec)),
    DiskCacheDir = mediaCacheDir,
    ProxyUrl = string.IsNullOrWhiteSpace(initialCfg.ProxyUrl) ? null : initialCfg.ProxyUrl,
});
var imageTracker = new RecentImageTracker(mediaCache, mediaCacheDir);
var extReplyDedupe = new System.Collections.Concurrent.ConcurrentDictionary<string, long>(StringComparer.Ordinal);
var twemojiCache = new TwemojiCache(
    cacheDir: Path.Combine(store.DataDir, "twemoji-cache"),
    proxyUrl: string.IsNullOrWhiteSpace(initialCfg.ProxyUrl) ? null : initialCfg.ProxyUrl);
var translator = new LinkTranslationService(
    proxyUrl: string.IsNullOrWhiteSpace(initialCfg.ProxyUrl) ? null : initialCfg.ProxyUrl);
var cardRenderer = new LinkCardRenderer(twemojiCache);

var pluginHost = new OneBotPluginHost();
pluginHost.Register(new LinkReaderOneBotPlugin(linkReader, mediaCache, cardRenderer, store, translator));
pluginHost.Register(new KeywordReplyOneBotPlugin());
pluginHost.Register(new RepeaterOneBotPlugin(store));

OneBotWsClient? wsClient = null;
async Task<List<BackfillReport>> RunBackfillAsync(long? targetGroupId, long? targetUserId, CancellationToken ct)
{
    var reports = new List<BackfillReport>();
    if (wsClient is null || !wsClient.IsConnected)
    {
        return reports;
    }

    if (targetUserId.HasValue && targetUserId.Value > 0)
    {
        var (msgs, err) = await wsClient.FetchFriendHistoryLatestAsync(targetUserId.Value, 50, ct);
        int inserted = msgs.Count > 0 ? store.AppendMessagesBatch(msgs) : 0;
        var rep = new BackfillReport
        {
            ConversationKey = $"private:{targetUserId.Value}",
            FetchedCount = msgs.Count,
            InsertedCount = inserted,
            ReachedLatest = err is null,
            Error = err,
            FinishedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };
        store.RecordBackfill(rep);
        reports.Add(rep);
        return reports;
    }

    var cfg = store.GetConfig();
    var groups = targetGroupId.HasValue && targetGroupId.Value > 0
        ? [targetGroupId.Value]
        : cfg.BackfillGroups.Concat(cfg.AllowedGroups).Concat(store.GetKnownGroupIds()).Where(g => g > 0).Distinct().ToList();

    foreach (long gid in groups)
    {
        string convKey = $"group:{gid}";
        long? anchor = store.GetLastMessageId(convKey);
        var (msgs, reachedLatest, err) = await wsClient.FetchGroupHistoryAfterAsync(gid, anchor, pageSize: 50, maxPages: 4, ct: ct);
        int inserted = msgs.Count > 0 ? store.AppendMessagesBatch(msgs) : 0;
        var rep = new BackfillReport
        {
            ConversationKey = convKey,
            AnchorMessageId = anchor,
            FetchedCount = msgs.Count,
            InsertedCount = inserted,
            ReachedLatest = reachedLatest,
            Error = err,
            FinishedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };
        store.RecordBackfill(rep);
        reports.Add(rep);
    }

    return reports;
}

wsClient = new OneBotWsClient(
    configProvider: () => store.GetConfig(),
    onMessage: async (ev, ct) =>
    {
        store.AppendMessage(ev);
        var curCfg = store.GetConfig();
        if (ev.ImageUrls.Count > 0 && !ev.IsBackfill && ev.UserId != ev.SelfId)
        {
            _ = Task.Run(() => imageTracker.IngestAsync(ev, ev.MessageId, curCfg.OwnerUin, CancellationToken.None));
        }
        if (guard.ShouldProcessInbound(ev, out _))
        {
            var ctx = new OneBotPluginContext(curCfg, guard, wsClient!);
            await pluginHost.DispatchMessageAsync(ev, ctx, ct);
        }
    },
    onConnected: async ct =>
    {
        if (store.GetConfig().BackfillOnConnect)
        {
            await RunBackfillAsync(null, null, ct);
        }
    },
    outboundTmpDir: Path.Combine(store.DataDir, "outbound-tmp"));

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
        dbPath = store.DbPath,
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
        storage = new
        {
            db = store.GetStorageStats(),
            mediaDisk = mediaCache.GetDiskCacheStats(),
        },
    }, SumikaJson.Options);
});

app.MapGet("/api/config", () =>
{
    var cfg = store.GetConfig();
    return Results.Json(new
    {
        ok = true,
        config = RedactSecrets(cfg),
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
        if (incoming.LinkTranslationAiApiKey == "***")
        {
            incoming = incoming with { LinkTranslationAiApiKey = cur.LinkTranslationAiApiKey };
        }
        if (incoming.LinkTranslationGoogleHtmlKey == "***")
        {
            incoming = incoming with { LinkTranslationGoogleHtmlKey = cur.LinkTranslationGoogleHtmlKey };
        }
        if (incoming.LinkXAuthToken == "***")
        {
            incoming = incoming with { LinkXAuthToken = cur.LinkXAuthToken };
        }
        if (incoming.LinkXCt0 == "***")
        {
            incoming = incoming with { LinkXCt0 = cur.LinkXCt0 };
        }
        if (incoming.LinkBilibiliCookie == "***")
        {
            incoming = incoming with { LinkBilibiliCookie = cur.LinkBilibiliCookie };
        }
        if (incoming.LinkPixivCookie == "***")
        {
            incoming = incoming with { LinkPixivCookie = cur.LinkPixivCookie };
        }
        var saved = store.SaveConfig(incoming);
        return Results.Json(new
        {
            ok = true,
            config = RedactSecrets(saved),
        }, SumikaJson.Options);
    }
    catch (Exception ex)
    {
        return Results.BadRequest(new { ok = false, error = ex.Message });
    }
});

app.MapGet("/api/history/conversations", () => Results.Json(new
{
    ok = true,
    items = store.ListConversations(),
}, SumikaJson.Options));

app.MapGet("/api/history/recent", (int? limit) => Results.Json(new
{
    ok = true,
    items = store.GetRecentMessages(limit ?? 50),
}, SumikaJson.Options));

app.MapGet("/api/history/messages", (string? conversation, string? q, long? beforeSeq, int? limit) => Results.Json(new
{
    ok = true,
    items = store.QueryMessages(conversation, q, beforeSeq, limit ?? 50),
}, SumikaJson.Options));

app.MapGet("/api/history/images/recent", (int? limit) => Results.Json(new
{
    ok = true,
    images = imageTracker.GetRecent(limit ?? 50),
}, SumikaJson.Options));

app.MapGet("/api/media/{hash}", (string hash) =>
{
    if (!imageTracker.TryResolveMedia(hash.ToLowerInvariant(), out byte[] bytes, out string contentType))
    {
        return Results.NotFound(new { ok = false, error = "media not found" });
    }
    return Results.File(bytes, contentType);
});

app.MapPost("/api/ext/reply", async (HttpRequest req, CancellationToken ct) =>
{
    ExtReplyRequest? body;
    try
    {
        body = await JsonSerializer.DeserializeAsync<ExtReplyRequest>(req.Body, SumikaJson.Options, ct);
    }
    catch
    {
        return Results.BadRequest(new ExtReplyResponse(false, "invalid json"));
    }

    if (body is null || string.IsNullOrWhiteSpace(body.Conversation) || string.IsNullOrWhiteSpace(body.Text))
    {
        return Results.BadRequest(new ExtReplyResponse(false, "missing conversation or text"));
    }

    if (!TryParseGroupId(body.Conversation, out long groupId))
    {
        return Results.Json(new ExtReplyResponse(false, "only group conversations are allowed"), SumikaJson.Options, statusCode: StatusCodes.Status403Forbidden);
    }

    var cfg = store.GetConfig();
    var syntheticEv = new OneBotMessageEvent
    {
        MessageType = "group",
        GroupId = groupId,
        UserId = 0,
        SelfId = wsClient.SelfId,
    };
    if (!guard.CanSendReply(syntheticEv, cfg, out string guardReason))
    {
        return Results.Json(new ExtReplyResponse(false, guardReason), SumikaJson.Options, statusCode: StatusCodes.Status403Forbidden);
    }

    if (!string.IsNullOrWhiteSpace(body.DedupeKey))
    {
        long nowMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds();
        if (extReplyDedupe.TryGetValue(body.DedupeKey, out long prevMs) && nowMs - prevMs < 600_000)
        {
            return Results.Json(new ExtReplyResponse(true, "deduped"), SumikaJson.Options);
        }
        extReplyDedupe[body.DedupeKey] = nowMs;
    }

    long? quoteMsgId = TryParseQuoteMessageId(body.QuoteEventId);
    bool sent = await wsClient.SendGroupTextAsync(groupId, quoteMsgId, body.Text.Trim(), ct);
    return sent
        ? Results.Json(new ExtReplyResponse(true), SumikaJson.Options)
        : Results.Json(new ExtReplyResponse(false, "onebot send failed"), SumikaJson.Options, statusCode: StatusCodes.Status502BadGateway);
});

app.MapPost("/api/history/backfill", async (HttpRequest req, CancellationToken ct) =>
{
    long? gid = null;
    long? uid = null;
    try
    {
        if (req.ContentLength is > 0)
        {
            using var doc = await JsonDocument.ParseAsync(req.Body, cancellationToken: ct);
            if (doc.RootElement.TryGetProperty("groupId", out var g) && g.TryGetInt64(out long gv)) gid = gv;
            if (doc.RootElement.TryGetProperty("userId", out var u) && u.TryGetInt64(out long uv)) uid = uv;
        }
    }
    catch { }

    var reports = await RunBackfillAsync(gid, uid, ct);
    return Results.Json(new { ok = true, reports }, SumikaJson.Options);
});

app.MapPost("/api/storage/compact", async (HttpRequest req, CancellationToken ct) =>
{
    bool fullVacuum = false;
    try
    {
        if (req.ContentLength is > 0)
        {
            using var doc = await JsonDocument.ParseAsync(req.Body, cancellationToken: ct);
            if (doc.RootElement.TryGetProperty("fullVacuum", out var fv) && fv.ValueKind == JsonValueKind.True)
            {
                fullVacuum = true;
            }
        }
    }
    catch { }

    int prunedMedia = mediaCache.PruneDiskCache();
    var dbStats = store.Compact(fullVacuum);
    return Results.Json(new
    {
        ok = true,
        prunedMedia,
        db = dbStats,
        mediaDisk = mediaCache.GetDiskCacheStats(),
    }, SumikaJson.Options);
});

app.MapPost("/api/storage/archive", async (HttpRequest req, CancellationToken ct) =>
{
    int keepDays = 90;
    try
    {
        if (req.ContentLength is > 0)
        {
            using var doc = await JsonDocument.ParseAsync(req.Body, cancellationToken: ct);
            if (doc.RootElement.TryGetProperty("keepDays", out var kd) && kd.TryGetInt32(out int v))
            {
                keepDays = v;
            }
        }
    }
    catch { }

    var report = store.ArchiveOldMessages(keepDays);
    return Results.Json(new
    {
        ok = true,
        archive = report,
        db = store.GetStorageStats(),
    }, SumikaJson.Options);
});

app.MapPost("/api/storage/import-legacy", async (HttpRequest req, CancellationToken ct) =>
{
    try
    {
        using var doc = await JsonDocument.ParseAsync(req.Body, cancellationToken: ct);
        string path = doc.RootElement.TryGetProperty("path", out var p) ? (p.GetString() ?? "") : "";
        if (string.IsNullOrWhiteSpace(path))
        {
            return Results.BadRequest(new { ok = false, error = "missing path" });
        }
        var report = store.ImportLegacyGoDb(path);
        return Results.Json(new
        {
            ok = true,
            import = report,
            db = store.GetStorageStats(),
        }, SumikaJson.Options);
    }
    catch (Exception ex)
    {
        return Results.BadRequest(new { ok = false, error = ex.Message });
    }
});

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

app.MapPost("/api/links/card", async (HttpRequest req, CancellationToken ct) =>
{
    try
    {
        using var doc = await JsonDocument.ParseAsync(req.Body, cancellationToken: ct);
        string url = doc.RootElement.TryGetProperty("url", out var u) ? (u.GetString() ?? "") : "";
        string theme = doc.RootElement.TryGetProperty("theme", out var th) ? (th.GetString() ?? "auto") : "auto";
        string brand = doc.RootElement.TryGetProperty("brand", out var br) && !string.IsNullOrWhiteSpace(br.GetString())
            ? br.GetString()!
            : store.GetConfig().LinkXBrandStyle;
        string transMode = doc.RootElement.TryGetProperty("translationMode", out var tm) && !string.IsNullOrWhiteSpace(tm.GetString())
            ? tm.GetString()!
            : store.GetConfig().LinkTranslationDisplayMode;
        string? transEngine = doc.RootElement.TryGetProperty("translationEngine", out var te) ? te.GetString() : null;
        bool autoTranslate = doc.RootElement.TryGetProperty("autoTranslate", out var at) && at.ValueKind == JsonValueKind.True;
        string? translatedSummary = doc.RootElement.TryGetProperty("translatedSummary", out var ts) ? ts.GetString() : null;
        string? translatedQuote = doc.RootElement.TryGetProperty("translatedQuote", out var tq) ? tq.GetString() : null;
        if (string.IsNullOrWhiteSpace(url))
        {
            return Results.BadRequest(new { ok = false, error = "missing url" });
        }
        var parsed = await linkReader.ParseAsync(url, ct);
        if (!parsed.Ok)
        {
            return Results.BadRequest(new { ok = false, error = parsed.Error ?? "parse failed" });
        }
        var cfg = store.GetConfig();
        Task<LinkParseResult> translateTask = (autoTranslate || cfg.LinkTranslateEnabled) && string.IsNullOrWhiteSpace(translatedSummary)
            ? translator.TranslateLinkResultAsync(parsed, cfg.ToTranslationConfig(forceEnabled: true, engineOverride: transEngine), ct)
            : Task.FromResult(parsed);

        async Task<byte[]?> TryFetchAsync(string? target)
        {
            if (string.IsNullOrWhiteSpace(target)) return null;
            try { return (await mediaCache.FetchOrGetAsync(target, ct)).Bytes; } catch { return null; }
        }

        var avTask = TryFetchAsync(parsed.AuthorAvatarUrl);
        var qAvTask = TryFetchAsync(parsed.QuotedPost?.AuthorAvatarUrl);
        var qThTask = TryFetchAsync(parsed.QuotedPost?.ThumbnailUrl);
        var lcImgTask = TryFetchAsync(parsed.LinkCard?.ImageUrl);
        var artCovTask = TryFetchAsync(parsed.Article?.CoverImageUrl);
        var imgTasks = parsed.ImageUrls.Take(4).Select(TryFetchAsync).ToArray();
        await Task.WhenAll(imgTasks.Cast<Task>().Concat([translateTask, avTask, qAvTask, qThTask, lcImgTask, artCovTask]));
        parsed = translateTask.Result;

        if (!string.IsNullOrWhiteSpace(translatedSummary))
        {
            parsed = parsed with
            {
                TranslatedSummary = translatedSummary.Trim(),
                TranslationEngine = string.IsNullOrWhiteSpace(transEngine) ? "DeepL" : transEngine.Trim(),
            };
        }
        if (!string.IsNullOrWhiteSpace(translatedQuote) && parsed.QuotedPost is not null)
        {
            parsed = parsed with
            {
                QuotedPost = parsed.QuotedPost with
                {
                    TranslatedText = translatedQuote.Trim(),
                    TranslationEngine = string.IsNullOrWhiteSpace(transEngine) ? "DeepL" : transEngine.Trim(),
                },
            };
        }

        var imgs = imgTasks.Select(t => t.Result).Where(b => b is { Length: > 0 }).Select(b => b!).ToList();
        byte[] png = cardRenderer.RenderPng(parsed, new CardRenderOptions
        {
            Theme = theme,
            XBrandStyle = brand,
            TranslationDisplayMode = transMode,
            AvatarBytes = avTask.Result,
            MediaImages = imgs,
            QuoteAvatarBytes = qAvTask.Result,
            QuoteThumbBytes = qThTask.Result,
            LinkCardImageBytes = lcImgTask.Result,
            ArticleCoverBytes = artCovTask.Result,
        });
        return Results.File(png, "image/png");
    }
    catch (Exception ex)
    {
        return Results.BadRequest(new { ok = false, error = ex.Message });
    }
});

Console.WriteLine($"Sumika.QQ listening on {baseUrl} (db: {store.DbPath}, plugins: {string.Join(", ", pluginHost.PluginNames)})");
try
{
    await app.RunAsync();
}
finally
{
    linkReader.Dispose();
    mediaCache.Dispose();
    twemojiCache.Dispose();
    translator.Dispose();
    store.Dispose();
}

static QqHostConfig RedactSecrets(QqHostConfig cfg) => cfg with
{
    AccessToken = string.IsNullOrWhiteSpace(cfg.AccessToken) ? "" : "***",
    LinkTranslationAiApiKey = string.IsNullOrWhiteSpace(cfg.LinkTranslationAiApiKey) ? "" : "***",
    LinkTranslationGoogleHtmlKey = string.IsNullOrWhiteSpace(cfg.LinkTranslationGoogleHtmlKey) ? "" : "***",
    LinkXAuthToken = string.IsNullOrWhiteSpace(cfg.LinkXAuthToken) ? "" : "***",
    LinkXCt0 = string.IsNullOrWhiteSpace(cfg.LinkXCt0) ? "" : "***",
    LinkBilibiliCookie = string.IsNullOrWhiteSpace(cfg.LinkBilibiliCookie) ? "" : "***",
    LinkPixivCookie = string.IsNullOrWhiteSpace(cfg.LinkPixivCookie) ? "" : "***",
};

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

static bool TryParseGroupId(string conversation, out long groupId)
{
    groupId = 0;
    string s = conversation.Trim();
    if (s.StartsWith("qq:group:", StringComparison.OrdinalIgnoreCase))
    {
        return long.TryParse(s["qq:group:".Length..], out groupId) && groupId > 0;
    }
    if (s.StartsWith("group:", StringComparison.OrdinalIgnoreCase))
    {
        return long.TryParse(s["group:".Length..], out groupId) && groupId > 0;
    }
    return false;
}

static long? TryParseQuoteMessageId(string? quoteEventId)
{
    if (string.IsNullOrWhiteSpace(quoteEventId)) return null;
    string s = quoteEventId.Trim();
    if (s.StartsWith("ob:", StringComparison.OrdinalIgnoreCase))
    {
        string rest = s[3..];
        int colon = rest.IndexOf(':');
        if (colon > 0) rest = rest[..colon];
        if (long.TryParse(rest, out long id) && id != 0) return id;
    }
    return long.TryParse(s, out long raw) && raw != 0 ? raw : null;
}

static bool IsLoopbackHost(string host)
{
    if (string.IsNullOrWhiteSpace(host)) return false;
    string clean = host.Trim().Trim('[', ']');
    if (string.Equals(clean, "localhost", StringComparison.OrdinalIgnoreCase)) return true;
    return IPAddress.TryParse(clean, out var ip) && IPAddress.IsLoopback(ip);
}
