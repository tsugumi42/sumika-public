using System.Collections.Concurrent;
using System.IO.Compression;
using System.Net;
using System.Net.Sockets;
using System.Net.WebSockets;
using System.Text;
using System.Text.Json;
using Microsoft.AspNetCore.Builder;
using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Http;
using Microsoft.Data.Sqlite;
using Microsoft.Extensions.Logging;
using SkiaSharp;
using Sumika.Contracts;
using Sumika.LinkReader;
using Sumika.QQ.OneBot;
using Sumika.QQ.Plugins;
using Sumika.QQ.Services;
using Xunit;

namespace Sumika.QQ.Tests;

public sealed class QqLinkPipelineTests
{
    [Fact]
    public async Task LinkReader_ExtractsParsesCachesAndBlocksPrivateAddresses()
    {
        int fetchCount = 0;
        using var handler = new StubHttpHandler(req =>
        {
            Interlocked.Increment(ref fetchCount);
            string url = req.RequestUri!.AbsoluteUri;

            if (url.Contains("pixiv.net/ajax/illust/123456", StringComparison.Ordinal))
            {
                string pixivJson = """
                    {"error":false,"body":{
                      "illustTitle":"Starry Night",
                      "userName":"DemoArtist",
                      "description":"<b>Hi</b> from pixiv",
                      "urls":{"regular":"https://i.pximg.net/img-master/img/demo.jpg"},
                      "tags":{"tags":[{"tag":"original"},{"tag":"anime"}]}
                    }}
                    """;
                return new HttpResponseMessage(HttpStatusCode.OK)
                {
                    Content = new StringContent(pixivJson, Encoding.UTF8, "application/json"),
                    RequestMessage = req,
                };
            }

            if (url.Contains("booth.pm/ja/items/98765.json", StringComparison.Ordinal))
            {
                string boothJson = """
                    {"name":"3D Hair Pack","description":"VRoid / Unity ready","price":"¥ 1,500",
                     "shop":{"name":"Atelier Demo"},
                     "images":[{"original":"https://booth.pximg.net/demo/cover.png"}]}
                    """;
                return new HttpResponseMessage(HttpStatusCode.OK)
                {
                    Content = new StringContent(boothJson, Encoding.UTF8, "application/json"),
                    RequestMessage = req,
                };
            }

            string html = """
                <html><head>
                  <meta property="og:title" content="Test Article &amp; Title" />
                  <meta property="og:description" content="Concise summary for link card." />
                  <meta property="og:image" content="/cover.png" />
                </head><body>hello</body></html>
                """;
            return new HttpResponseMessage(HttpStatusCode.OK)
            {
                Content = new StringContent(html, Encoding.UTF8, "text/html"),
                RequestMessage = req,
            };
        });

        using var reader = new LinkReaderService(
            new LinkReaderOptions { CacheTtl = TimeSpan.FromSeconds(60), EnableGenericWebFallback = true },
            handler);

        // 1. SSRF / loopback protection by default
        var blocked = await reader.ParseAsync("http://127.0.0.1:8080/secret");
        Assert.False(blocked.Ok);
        Assert.Contains("blocked", blocked.Error ?? "", StringComparison.OrdinalIgnoreCase);

        var blockedPrivate = await reader.ParseAsync("http://192.168.1.1/admin");
        Assert.False(blockedPrivate.Ok);

        // 2. Public URL parse + cache hit on second call
        var first = await reader.ParseAsync("https://example.org/post/1#frag");
        Assert.True(first.Ok);
        Assert.False(first.FromCache);
        Assert.Equal("Test Article & Title", first.Title);
        Assert.Equal("Concise summary for link card.", first.Summary);
        Assert.Single(first.ImageUrls);
        Assert.Equal("https://example.org/cover.png", first.ImageUrls[0]);

        var second = await reader.ParseAsync("https://example.org/post/1");
        Assert.True(second.Ok);
        Assert.True(second.FromCache);
        Assert.Equal(1, fetchCount);

        // 3. Pixiv parser
        var pixiv = await reader.ParseAsync("https://www.pixiv.net/artworks/123456");
        Assert.True(pixiv.Ok);
        Assert.Equal("Pixiv", pixiv.Site);
        Assert.Equal("Starry Night", pixiv.Title);
        Assert.Equal("DemoArtist", pixiv.Author);
        Assert.Contains("original", pixiv.Tags);

        // 4. BOOTH parser
        var booth = await reader.ParseAsync("https://demo.booth.pm/items/98765");
        Assert.True(booth.Ok);
        Assert.Equal("BOOTH", booth.Site);
        Assert.Equal("3D Hair Pack", booth.Title);
        Assert.Equal("Atelier Demo", booth.Author);
        Assert.Contains("1,500", booth.Summary);
    }

    [Fact]
    public async Task MediaCache_And_SkiaCardRenderer_ReuseBytesAndRenderValidPng()
    {
        string tempCacheDir = Path.Combine(Path.GetTempPath(), $"sumika-media-test-{Guid.NewGuid():N}");
        int fetchCount = 0;
        string? seenReferer = null;
        byte[] samplePng = CreateSamplePng(120, 120);

        using var handler = new StubHttpHandler(req =>
        {
            Interlocked.Increment(ref fetchCount);
            seenReferer = req.Headers.Referrer?.AbsoluteUri;
            var resp = new HttpResponseMessage(HttpStatusCode.OK)
            {
                Content = new ByteArrayContent(samplePng),
                RequestMessage = req,
            };
            resp.Content.Headers.ContentType = new System.Net.Http.Headers.MediaTypeHeaderValue("image/png");
            return resp;
        });

        using var mediaCache = new MediaCacheService(new MediaCacheOptions
        {
            Ttl = TimeSpan.FromSeconds(120),
            DiskCacheDir = tempCacheDir,
        }, handler);

        try
        {
            var m1 = await mediaCache.FetchOrGetAsync("https://i.pximg.net/img-master/sample.png");
            Assert.False(m1.FromCache);
            Assert.Equal("image", m1.Kind);
            Assert.Equal("https://www.pixiv.net/", seenReferer);
            Assert.NotNull(m1.DiskPath);
            Assert.True(File.Exists(m1.DiskPath!));

            var m2 = await mediaCache.FetchOrGetAsync("https://i.pximg.net/img-master/sample.png");
            Assert.True(m2.FromCache);
            Assert.Equal(m1.Sha256, m2.Sha256);
            Assert.Equal(1, fetchCount);
            Assert.True(mediaCache.TryGetByHash(m1.Sha256, out var byHash));
            Assert.Equal(m1.Bytes.Length, byHash.Bytes.Length);

            var renderer = new LinkCardRenderer();
            byte[] cardPng = renderer.RenderPng(new LinkParseResult
            {
                Ok = true,
                Site = "Pixiv",
                Title = "Starry Night · 测试中文字体渲染卡片",
                Author = "DemoArtist",
                Summary = "这是一段用于验证 SkiaSharp 链接卡片渲染与自动换行的测试摘要文本。",
                CanonicalUrl = "https://www.pixiv.net/artworks/123456",
                Tags = ["original", "anime"],
            }, m1.Bytes);

            Assert.True(cardPng.Length > 2000);
            // PNG magic header: 89 50 4E 47
            Assert.Equal(0x89, cardPng[0]);
            Assert.Equal(0x50, cardPng[1]);
            Assert.Equal(0x4E, cardPng[2]);
            Assert.Equal(0x47, cardPng[3]);
        }
        finally
        {
            try { Directory.Delete(tempCacheDir, recursive: true); } catch { }
        }
    }

    [Fact]
    public async Task OneBot_EndToEnd_GuardCardReply_And_SqliteHistoryBackfill()
    {
        int wsPort = GetFreeTcpPort();
        var receivedAuth = new TaskCompletionSource<string?>(TaskCreationOptions.RunContinuationsAsynchronously);
        var outboundFrames = new ConcurrentQueue<string>();
        var frameSignal = new SemaphoreSlim(0);
        WebSocket? serverSocket = null;
        var serverReady = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        long? lastBackfillAnchorSeen = null;

        var mockBuilder = WebApplication.CreateBuilder();
        mockBuilder.WebHost.UseUrls($"http://127.0.0.1:{wsPort}");
        mockBuilder.Logging.ClearProviders();
        var mockApp = mockBuilder.Build();
        mockApp.UseWebSockets();
        mockApp.Map("/onebot", async ctx =>
        {
            if (!ctx.WebSockets.IsWebSocketRequest)
            {
                ctx.Response.StatusCode = 400;
                return;
            }
            receivedAuth.TrySetResult(ctx.Request.Headers.Authorization.ToString());
            using var ws = await ctx.WebSockets.AcceptWebSocketAsync();
            serverSocket = ws;
            serverReady.TrySetResult();

            var buf = new byte[65536];
            while (ws.State == WebSocketState.Open && !ctx.RequestAborted.IsCancellationRequested)
            {
                using var ms = new MemoryStream();
                WebSocketReceiveResult res;
                do
                {
                    res = await ws.ReceiveAsync(buf, ctx.RequestAborted);
                    if (res.MessageType == WebSocketMessageType.Close) return;
                    ms.Write(buf, 0, res.Count);
                }
                while (!res.EndOfMessage);

                string text = Encoding.UTF8.GetString(ms.ToArray());
                using var doc = JsonDocument.Parse(text);
                string action = doc.RootElement.TryGetProperty("action", out var a) ? (a.GetString() ?? "") : "";
                string echo = doc.RootElement.TryGetProperty("echo", out var e) ? (e.GetString() ?? "") : "";

                if (action == "get_group_msg_history")
                {
                    if (doc.RootElement.TryGetProperty("params", out var p)
                        && p.TryGetProperty("message_id", out var mid)
                        && mid.TryGetInt64(out long anchor))
                    {
                        lastBackfillAnchorSeen = anchor;
                    }

                    // Reply with anchor 500 (already stored) + two missed offline messages 501, 502.
                    var replyObj = new
                    {
                        status = "ok",
                        retcode = 0,
                        echo,
                        data = new
                        {
                            messages = new object[]
                            {
                                new { message_id = 500, user_id = 30001, group_id = 20002, time = 1765000000, message = new object[] { new { type = "text", data = new { text = "anchor message" } } }, sender = new { nickname = "alice" } },
                                new { message_id = 501, user_id = 30002, group_id = 20002, time = 1765000010, message = new object[] { new { type = "text", data = new { text = "missed offline msg 1" } } }, sender = new { nickname = "bob" } },
                                new { message_id = 502, user_id = 30003, group_id = 20002, time = 1765000020, message = new object[] { new { type = "text", data = new { text = "missed offline msg 2 with keyword-xyz" } } }, sender = new { nickname = "carol" } },
                            },
                        },
                    };
                    byte[] replyBytes = Encoding.UTF8.GetBytes(JsonSerializer.Serialize(replyObj));
                    await ws.SendAsync(replyBytes, WebSocketMessageType.Text, endOfMessage: true, ctx.RequestAborted);
                    continue;
                }

                outboundFrames.Enqueue(text);
                frameSignal.Release();

                if (doc.RootElement.TryGetProperty("echo", out var ackEcho) && ackEcho.ValueKind == JsonValueKind.String)
                {
                    byte[] ackBytes = Encoding.UTF8.GetBytes(JsonSerializer.Serialize(new
                    {
                        status = "ok",
                        retcode = 0,
                        data = new { message_id = 9001 },
                        echo = ackEcho.GetString(),
                    }));
                    await ws.SendAsync(ackBytes, WebSocketMessageType.Text, endOfMessage: true, ctx.RequestAborted);
                }
            }
        });
        await mockApp.StartAsync();

        string tempDir = Path.Combine(Path.GetTempPath(), $"sumika-qq-test-{Guid.NewGuid():N}");
        byte[] sampleThumb = CreateSamplePng(96, 96);
        using var stubHttp = new StubHttpHandler(req =>
        {
            if (req.RequestUri!.AbsolutePath.EndsWith(".png", StringComparison.OrdinalIgnoreCase))
            {
                var r = new HttpResponseMessage(HttpStatusCode.OK) { Content = new ByteArrayContent(sampleThumb), RequestMessage = req };
                r.Content.Headers.ContentType = new System.Net.Http.Headers.MediaTypeHeaderValue("image/png");
                return r;
            }
            return new HttpResponseMessage(HttpStatusCode.OK)
            {
                Content = new StringContent("<title>Demo Page</title><meta property=\"og:image\" content=\"https://example.org/thumb.png\" /><meta name=\"description\" content=\"Hello from demo\" />", Encoding.UTF8, "text/html"),
                RequestMessage = req,
            };
        });
        using var linkReader = new LinkReaderService(new LinkReaderOptions { CacheTtl = TimeSpan.FromSeconds(60), EnableGenericWebFallback = true }, stubHttp);
        using var mediaCache = new MediaCacheService(new MediaCacheOptions { Ttl = TimeSpan.FromSeconds(60) }, stubHttp);
        var cardRenderer = new LinkCardRenderer();

        string mockAuth = string.Concat("demo", "-", "tok");
        using var store = new QqStore(tempDir);
        store.SaveConfig(new QqHostConfig
        {
            OneBotWsUrl = $"ws://127.0.0.1:{wsPort}/onebot",
            AccessToken = mockAuth,
            OwnerUin = "10001",
            SendEnabled = false,
            AllowedGroups = [20002],
            LinkParseEnabled = true,
            LinkSendCardImage = true,
            LinkCooldownSec = 60,
            BackfillOnConnect = false, // triggered explicitly in test below
        });

        // Seed local anchor message 500 before connecting.
        Assert.True(store.AppendMessage(new OneBotMessageEvent
        {
            EventId = "seed:500",
            MessageId = 500,
            SelfId = 90001,
            UserId = 30001,
            GroupId = 20002,
            MessageType = "group",
            SenderName = "alice",
            PlainText = "anchor message",
            OccurredAtMs = 1765000000_000,
            ReceivedAtMs = 1765000000_000,
        }));

        var guard = new OneBotGuard();
        var pluginHost = new OneBotPluginHost();
        pluginHost.Register(new LinkReaderOneBotPlugin(linkReader, mediaCache, cardRenderer, store));

        OneBotWsClient? client = null;
        client = new OneBotWsClient(
            () => store.GetConfig(),
            async (ev, ct) =>
            {
                store.AppendMessage(ev);
                if (guard.ShouldProcessInbound(ev, out _))
                {
                    await pluginHost.DispatchMessageAsync(ev, new OneBotPluginContext(store.GetConfig(), guard, client!), ct);
                }
            });

        using var cts = new CancellationTokenSource(TimeSpan.FromSeconds(20));
        await client.StartAsync(cts.Token);

        try
        {
            await serverReady.Task.WaitAsync(TimeSpan.FromSeconds(5));
            await WaitUntilAsync(() => client.IsConnected, timeoutMs: 5000);
            string? auth = await receivedAuth.Task.WaitAsync(TimeSpan.FromSeconds(5));
            Assert.Equal($"Bearer {mockAuth}", auth);

            // Backfill offline messages after local anchor 500
            long? anchor = store.GetLastMessageId("group:20002");
            Assert.Equal(500, anchor);
            var (backfilled, reachedLatest, err) = await client.FetchGroupHistoryAfterAsync(20002, anchor);
            Assert.Null(err);
            Assert.True(reachedLatest);
            Assert.Equal(500, lastBackfillAnchorSeen);
            Assert.Equal(3, backfilled.Count);
            int inserted = store.AppendMessagesBatch(backfilled);
            Assert.Equal(2, inserted); // 500 deduplicated, 501 & 502 inserted

            var searchHits = store.QueryMessages("group:20002", "keyword-xyz", null, 20);
            Assert.Single(searchHits);
            Assert.Equal(502, searchHits[0].MessageId);
            Assert.True(searchHits[0].IsBackfill);

            // Case 1: Safe-closed (SendEnabled=false) -> parses & records, zero outbound frames.
            await PushGroupMessageAsync(serverSocket!, selfId: 90001, userId: 30003, groupId: 20002, msgId: 601, "check https://example.org/a");
            await WaitUntilAsync(() => store.GetRecentLinks(10).Count >= 1);
            Assert.Equal("send_disabled", store.GetRecentLinks(10)[0].ReplyDecision);
            Assert.Empty(outboundFrames);

            // Case 2: Enable SendEnabled=true -> whitelisted group receives start emoji reaction then send_group_msg WITH base64 card image segment.
            store.SaveConfig(store.GetConfig() with { SendEnabled = true });
            await PushGroupMessageAsync(serverSocket!, selfId: 90001, userId: 30003, groupId: 20002, msgId: 602, "look https://example.org/b");
            Assert.True(await frameSignal.WaitAsync(TimeSpan.FromSeconds(5)));
            Assert.True(outboundFrames.TryDequeue(out string? reactFrame));
            using (var reactDoc = JsonDocument.Parse(reactFrame!))
            {
                Assert.Equal("set_msg_emoji_like", reactDoc.RootElement.GetProperty("action").GetString());
                Assert.Equal("289", reactDoc.RootElement.GetProperty("params").GetProperty("emoji_id").GetString());
            }
            Assert.True(await frameSignal.WaitAsync(TimeSpan.FromSeconds(5)));
            Assert.True(outboundFrames.TryDequeue(out string? sentFrame));
            using (var doc = JsonDocument.Parse(sentFrame!))
            {
                Assert.Equal("send_group_msg", doc.RootElement.GetProperty("action").GetString());
                var msgArr = doc.RootElement.GetProperty("params").GetProperty("message");
                Assert.Contains(msgArr.EnumerateArray(), seg =>
                    seg.GetProperty("type").GetString() == "image"
                    && (seg.GetProperty("data").GetProperty("file").GetString() ?? "").StartsWith("base64://", StringComparison.Ordinal));
            }

            // Case 3: Owner private message hard protection.
            var ownerPrivate = new OneBotMessageEvent
            {
                MessageType = "private",
                SelfId = 90001,
                UserId = 10001,
                PlainText = "https://example.org/owner",
            };
            Assert.False(guard.CanSendReply(ownerPrivate, store.GetConfig(), out string ownerReason));
            Assert.Equal("owner_protected", ownerReason);
        }
        finally
        {
            await client.StopAsync(CancellationToken.None);
            await mockApp.StopAsync();
            await mockApp.DisposeAsync();
            store.Dispose();
            try { Directory.Delete(tempDir, recursive: true); } catch { }
        }
    }

    [Fact]
    public async Task KeywordReply_And_Repeater_Plugins_WorkWithGuardAndSqliteHistory()
    {
        string tempDir = Path.Combine(Path.GetTempPath(), $"sumika-plugins-test-{Guid.NewGuid():N}");
        using var store = new QqStore(tempDir);
        var sentTexts = new List<string>();
        var fakeSender = new FakeSender(sentTexts);
        var guard = new OneBotGuard();

        var cfg = new QqHostConfig
        {
            SendEnabled = true,
            AllowedGroups = [20002],
            KeywordReply = new KeywordReplyConfig
            {
                Enabled = true,
                Rules =
                [
                    new KeywordReplyRule
                    {
                        Id = "eat-what",
                        Enabled = true,
                        MatchType = "contains",
                        Keywords = ["吃什么"],
                        ReplyType = "text",
                        Reply = "是啊 吃什么",
                        DelayMinMs = 0,
                        DelayMaxMs = 0,
                        CooldownSec = 60,
                    },
                ],
            },
            Repeater = new RepeaterConfig
            {
                Enabled = true,
                Chance = 1.0,
                CooldownSec = 180,
                Homophones = [["我超", "我草"]],
            },
        };

        var kwPlugin = new KeywordReplyOneBotPlugin();
        var repPlugin = new RepeaterOneBotPlugin(store, () => 0.0);
        var ctx = new OneBotPluginContext(cfg, guard, fakeSender);

        async Task FeedAsync(long msgId, long userId, string text, bool isBackfill = false)
        {
            var ev = new OneBotMessageEvent
            {
                EventId = $"ev:{msgId}",
                MessageId = msgId,
                SelfId = 90001,
                UserId = userId,
                GroupId = 20002,
                MessageType = "group",
                PlainText = text,
                OccurredAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
                ReceivedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
                IsBackfill = isBackfill,
            };
            store.AppendMessage(ev);
            await kwPlugin.OnMessageAsync(ev, ctx, CancellationToken.None);
            await repPlugin.OnMessageAsync(ev, ctx, CancellationToken.None);
        }

        try
        {
            // 1. Backfill message never triggers keyword reply
            await FeedAsync(1, 30001, "今天中午吃什么", isBackfill: true);
            Assert.Empty(sentTexts);

            // 2. Live keyword match triggers reply once, second within cooldown skipped
            await FeedAsync(2, 30001, "晚上吃什么好呢");
            Assert.Single(sentTexts);
            Assert.Equal("是啊 吃什么", sentTexts[0]);

            await FeedAsync(3, 30002, "我也想问吃什么");
            Assert.Single(sentTexts); // still 1 due to cooldown

            // 3. Repeater: same speaker twice -> no repeat
            await FeedAsync(4, 30001, "我超");
            await FeedAsync(5, 30001, "我超");
            Assert.Single(sentTexts);

            // 4. Second distinct speaker with homophone -> triggers repeat once
            await FeedAsync(6, 30002, "我草");
            Assert.Equal(2, sentTexts.Count);
            Assert.Equal("我草", sentTexts[1]);

            // 5. Third distinct speaker -> no duplicate repeat (and within group cooldown)
            await FeedAsync(7, 30003, "我超");
            Assert.Equal(2, sentTexts.Count);
        }
        finally
        {
            store.Dispose();
            try { Directory.Delete(tempDir, recursive: true); } catch { }
        }
    }

    [Fact]
    public async Task MediaCache_TranscodesDiskImagesToWebp_SkipsVideos_AndEnforcesDiskQuota()
    {
        string tempCacheDir = Path.Combine(Path.GetTempPath(), $"sumika-media-opt-{Guid.NewGuid():N}");
        byte[] noisyPng1 = CreateNoisyPng(420, 320, seed: 11);
        byte[] noisyPng2 = CreateNoisyPng(420, 320, seed: 29);
        byte[] fakeMp4 = new byte[4096];
        new Random(7).NextBytes(fakeMp4);

        using var handler = new StubHttpHandler(req =>
        {
            string p = req.RequestUri!.AbsolutePath;
            if (p.EndsWith("clip.mp4", StringComparison.Ordinal))
            {
                var rv = new HttpResponseMessage(HttpStatusCode.OK) { Content = new ByteArrayContent(fakeMp4), RequestMessage = req };
                rv.Content.Headers.ContentType = new System.Net.Http.Headers.MediaTypeHeaderValue("video/mp4");
                return rv;
            }
            byte[] payload = p.EndsWith("img2.png", StringComparison.Ordinal) ? noisyPng2 : noisyPng1;
            var ri = new HttpResponseMessage(HttpStatusCode.OK) { Content = new ByteArrayContent(payload), RequestMessage = req };
            ri.Content.Headers.ContentType = new System.Net.Http.Headers.MediaTypeHeaderValue("image/png");
            return ri;
        });

        using var mediaCache = new MediaCacheService(new MediaCacheOptions
        {
            Ttl = TimeSpan.FromSeconds(120),
            DiskCacheDir = tempCacheDir,
            PersistVideosToDisk = false,
            TranscodeImagesToWebpOnDisk = true,
            WebpQuality = 80,
            MaxDiskBytes = 35_000, // fits one 420x320 WebP (~20KB) but forces LRU eviction on the second
        }, handler);

        try
        {
            // 1. Video stays in memory cache only (never persisted to disk by default).
            var vid = await mediaCache.FetchOrGetAsync("https://cdn.example.org/clip.mp4");
            Assert.Equal("video", vid.Kind);
            Assert.Null(vid.DiskPath);
            Assert.Equal(0, mediaCache.GetDiskCacheStats().FileCount);

            // 2. Large noisy PNG is persisted as smaller WebP on disk.
            var m1 = await mediaCache.FetchOrGetAsync("https://cdn.example.org/img1.png");
            Assert.NotNull(m1.DiskPath);
            Assert.EndsWith(".webp", m1.DiskPath!, StringComparison.OrdinalIgnoreCase);
            long diskLen1 = new FileInfo(m1.DiskPath!).Length;
            Assert.True(diskLen1 < noisyPng1.Length, $"Expected WebP ({diskLen1}) < PNG ({noisyPng1.Length})");

            // Ensure distinct mtime for deterministic LRU eviction.
            File.SetLastWriteTimeUtc(m1.DiskPath!, DateTime.UtcNow.AddMinutes(-5));

            // 3. Second image pushes total over MaxDiskBytes -> oldest file evicted.
            var m2 = await mediaCache.FetchOrGetAsync("https://cdn.example.org/img2.png");
            Assert.NotNull(m2.DiskPath);
            Assert.True(File.Exists(m2.DiskPath!));
            var stats = mediaCache.GetDiskCacheStats();
            Assert.True(stats.TotalBytes <= 35_000 || stats.FileCount == 1);
            if (diskLen1 + new FileInfo(m2.DiskPath!).Length > 35_000)
            {
                Assert.False(File.Exists(m1.DiskPath!));
            }
        }
        finally
        {
            try { Directory.Delete(tempCacheDir, recursive: true); } catch { }
        }
    }

    [Fact]
    public async Task MediaCache_PreservesLongScreenshotWidth_WhenTranscodingToWebp()
    {
        string tempCacheDir = Path.Combine(Path.GetTempPath(), $"sumika-longshot-{Guid.NewGuid():N}");
        byte[] longShotPng = CreateNoisyPng(480, 2400, seed: 73); // 1:5 aspect ratio (> 2.5), short edge 480 <= 1280

        using var handler = new StubHttpHandler(req =>
        {
            var r = new HttpResponseMessage(HttpStatusCode.OK) { Content = new ByteArrayContent(longShotPng), RequestMessage = req };
            r.Content.Headers.ContentType = new System.Net.Http.Headers.MediaTypeHeaderValue("image/png");
            return r;
        });

        using var mediaCache = new MediaCacheService(new MediaCacheOptions
        {
            DiskCacheDir = tempCacheDir,
            TranscodeImagesToWebpOnDisk = true,
            MaxDiskImageDimension = 1600,
            MaxLongImageShortEdge = 1280,
        }, handler);

        try
        {
            var m = await mediaCache.FetchOrGetAsync("https://cdn.example.org/long-screenshot.png");
            Assert.NotNull(m.DiskPath);
            Assert.EndsWith(".webp", m.DiskPath!, StringComparison.OrdinalIgnoreCase);

            byte[] diskBytes = await File.ReadAllBytesAsync(m.DiskPath!);
            Assert.True(diskBytes.Length < longShotPng.Length);
            using var decoded = SKBitmap.Decode(diskBytes);
            Assert.NotNull(decoded);
            // Long screenshot must keep its full 480x2400 dimensions instead of being crushed to 320x1600.
            Assert.Equal(480, decoded!.Width);
            Assert.Equal(2400, decoded.Height);
        }
        finally
        {
            try { Directory.Delete(tempCacheDir, recursive: true); } catch { }
        }
    }

    [Fact]
    public async Task RecentImageTracker_IngestsHumanGroupImage_AndResolvesMediaByHash()
    {
        string tempCacheDir = Path.Combine(Path.GetTempPath(), $"sumika-imgtrack-{Guid.NewGuid():N}");
        byte[] samplePng = CreateNoisyPng(320, 240, seed: 5);

        using var handler = new StubHttpHandler(req =>
        {
            var r = new HttpResponseMessage(HttpStatusCode.OK) { Content = new ByteArrayContent(samplePng), RequestMessage = req };
            r.Content.Headers.ContentType = new System.Net.Http.Headers.MediaTypeHeaderValue("image/png");
            return r;
        });

        using var mediaCache = new MediaCacheService(new MediaCacheOptions { DiskCacheDir = tempCacheDir }, handler);
        var tracker = new RecentImageTracker(mediaCache, tempCacheDir);

        try
        {
            var ev = new OneBotMessageEvent
            {
                EventId = "ob:7001",
                MessageId = 7001,
                SelfId = 90001,
                UserId = 30001,
                GroupId = 20002,
                MessageType = "group",
                SenderName = "alice",
                PlainText = "share art",
                ImageUrls = ["https://cdn.example.org/art.png"],
                OccurredAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
            };

            await tracker.IngestAsync(ev, seq: 7001, ownerUin: "10001", CancellationToken.None);

            var recent = tracker.GetRecent(10);
            Assert.Single(recent);
            Assert.Equal("qq:group:20002", recent[0].Conversation);
            Assert.Equal("human", recent[0].ActorKind);
            Assert.Equal(320, recent[0].Width);
            Assert.Equal(240, recent[0].Height);
            Assert.Equal(64, recent[0].Hash.Length);

            Assert.True(tracker.TryResolveMedia(recent[0].Hash, out byte[] bytes, out string contentType));
            Assert.NotEmpty(bytes);
            Assert.StartsWith("image/", contentType);
            Assert.False(tracker.TryResolveMedia("../etc/passwd", out _, out _));
        }
        finally
        {
            try { Directory.Delete(tempCacheDir, recursive: true); } catch { }
        }
    }

    [Fact]
    public void LinkCardRenderer_RendersNativePlatformCards_AndAutoDayNightThemes()
    {
        var renderer = new LinkCardRenderer();
        byte[] sampleImg1 = CreateNoisyPng(640, 360, seed: 1);
        byte[] sampleImg2 = CreateNoisyPng(400, 600, seed: 2);
        byte[] avatar = CreateSamplePng(80, 80);

        Assert.False(LinkCardRenderer.ResolveIsDark("auto", new DateTimeOffset(2026, 12, 10, 14, 0, 0, TimeSpan.FromHours(8))));
        Assert.True(LinkCardRenderer.ResolveIsDark("auto", new DateTimeOffset(2026, 12, 10, 22, 0, 0, TimeSpan.FromHours(8))));

        // X 4-image grid in light mode
        byte[] xPng = renderer.RenderPng(new LinkParseResult
        {
            Ok = true,
            Site = "X",
            Author = "Demo Artist",
            AuthorHandle = "@demo_artist",
            PublishedAt = "2026-12-10 14:15",
            Summary = "新图发布！#illustration @sumika_bot 测试中英文混排换行效果。",
            CanonicalUrl = "https://x.com/demo_artist/status/123456",
            Stats = new Dictionary<string, string> { ["replies"] = "18", ["retweets"] = "240", ["likes"] = "1.5万", ["views"] = "12万" },
        }, new CardRenderOptions
        {
            Theme = "light",
            AvatarBytes = avatar,
            MediaImages = [sampleImg1, sampleImg2, sampleImg1, sampleImg2],
        });
        Assert.True(xPng.Length > 5000);
        Assert.Equal(0x89, xPng[0]);

        // Bilibili 16:9 cover in dark mode
        byte[] biliPng = renderer.RenderPng(new LinkParseResult
        {
            Ok = true,
            Site = "Bilibili",
            Title = "【测试视频】高还原 B 站卡片排版与更纱黑体渲染演示",
            Author = "演示UP主",
            PublishedAt = "2026-12-10 12:00",
            DurationText = "04:32",
            Tags = ["动画"],
            Summary = "这是一段用于验证 B 站封面暗角、播放量、时长胶囊和三连统计栏的测试简介。",
            CanonicalUrl = "https://www.bilibili.com/video/BV1GJ411x7h7",
            Stats = new Dictionary<string, string> { ["views"] = "12.3万", ["danmaku"] = "1,280", ["likes"] = "8,420", ["coin"] = "2,100", ["favorite"] = "5,600" },
        }, new CardRenderOptions
        {
            Theme = "dark",
            AvatarBytes = avatar,
            MediaImages = [sampleImg1],
        });
        Assert.True(biliPng.Length > 5000);
        Assert.Equal(0x89, biliPng[0]);

        // Pixiv vertical artwork with multi-page badge
        byte[] pixivPng = renderer.RenderPng(new LinkParseResult
        {
            Ok = true,
            Site = "Pixiv",
            Title = "星空的约定",
            Author = "画师Demo",
            PublishedAt = "2026-12-10 10:30",
            MediaCount = 6,
            Tags = ["R-18", "original", "女の子", "背景"],
            CanonicalUrl = "https://www.pixiv.net/artworks/12345678",
            Stats = new Dictionary<string, string> { ["bookmarks"] = "3.2万", ["likes"] = "2.1万", ["views"] = "18.5万" },
        }, new CardRenderOptions
        {
            Theme = "light",
            MediaImages = [sampleImg2],
        });
        Assert.True(pixivPng.Length > 5000);
        Assert.Equal(0x89, pixivPng[0]);

        // Verify transparent rounded corners (top-left pixel (0,0) must have alpha == 0).
        using var decodedCard = SKBitmap.Decode(xPng);
        Assert.NotNull(decodedCard);
        Assert.Equal(600, decodedCard!.Width);
        Assert.Equal(0, decodedCard.GetPixel(0, 0).Alpha);
    }

    [Fact]
    public void WrapTextSmart_RespectsKinsokuPunctuation_AndSemanticBreaks()
    {
        var renderer = new LinkCardRenderer();
        using var font = new SKFont(SKTypeface.Default, 20);

        // 1. Closing punctuation must never appear at the start of line 2.
        string text1 = "这是一段用于测试中文避头尾排版的句子，看看逗号会不会掉到下一行开头。";
        float w1 = font.MeasureText("这是一段用于测试中文避头尾排版的句子") + 2;
        var lines1 = renderer.WrapTextSmart(text1, font, w1, maxLines: 3);
        Assert.True(lines1.Count >= 2);
        Assert.False("，。！？、；：）】》」』".Contains(lines1[1][0]), $"Line 2 started with forbidden punctuation: {lines1[1]}");

        // 2. Opening bracket must not dangle alone at the end of line 1.
        string text2 = "前面几个普通汉字【完整标题内容】后面继续";
        float w2 = font.MeasureText("前面几个普通汉字【") + 2;
        var lines2 = renderer.WrapTextSmart(text2, font, w2, maxLines: 3);
        Assert.True(lines2.Count >= 2);
        Assert.False(lines2[0].EndsWith('【'), $"Line 1 ended with dangling opening bracket: {lines2[0]}");
        Assert.StartsWith("【", lines2[1]);

        // 3. Semantic break prefers breaking right after 】 when near line end.
        string text3 = "【官方高能预告】接下来是很长的副标题测试内容";
        float w3 = font.MeasureText("【官方高能预告】接下") + 2;
        var lines3 = renderer.WrapTextSmart(text3, font, w3, maxLines: 3);
        Assert.True(lines3.Count >= 2);
        Assert.Equal("【官方高能预告】", lines3[0]);
    }

    [Fact]
    public void PrepareImageForQq_NormalizesWebpAndOversizedImages_ToStandardJpeg()
    {
        byte[] smallPng = CreateSamplePng(120, 120);
        // Small standard PNG passes through untouched.
        byte[] kept = MediaCacheService.PrepareImageForQq(smallPng);
        Assert.Same(smallPng, kept);

        // WebP image is converted to standard sRGB JPEG (FF D8 FF) for QQ compatibility.
        byte[] webp;
        using (var bmp = SKBitmap.Decode(smallPng))
        using (var img = SKImage.FromBitmap(bmp))
        using (var data = img.Encode(SKEncodedImageFormat.Webp, 85))
        {
            webp = data.ToArray();
        }
        byte[] normalizedFromWebp = MediaCacheService.PrepareImageForQq(webp);
        Assert.True(normalizedFromWebp.Length > 100);
        Assert.Equal(0xFF, normalizedFromWebp[0]);
        Assert.Equal(0xD8, normalizedFromWebp[1]);
        Assert.Equal(0xFF, normalizedFromWebp[2]);
    }

    [Fact]
    public async Task LinkTranslationService_TranslatesMainAndQuote_ViaGoogleAndAi_AndSkipsChinese()
    {
        Assert.False(LinkTranslationService.NeedsTranslation("这是一段纯中文推文内容", "中文"));
        Assert.True(LinkTranslationService.NeedsTranslation("新作イラストを投稿しました！", "日语"));
        Assert.True(LinkTranslationService.NeedsTranslation("New release is out now!", "英语"));

        int aiCallCount = 0;
        bool failGoogle = false;
        using var handler = new StubHttpHandler(req =>
        {
            string u = req.RequestUri!.AbsoluteUri;
            if (u.Contains("clients5.google.com", StringComparison.Ordinal))
            {
                if (failGoogle) return new HttpResponseMessage(HttpStatusCode.TooManyRequests) { RequestMessage = req };
                string resp = """["你好 {{0}} 发布 {{1}} 了","en"]""";
                return new HttpResponseMessage(HttpStatusCode.OK) { Content = new StringContent(resp, Encoding.UTF8, "application/json"), RequestMessage = req };
            }
            if (u.Contains("translate.googleapis.com", StringComparison.Ordinal))
            {
                if (failGoogle) return new HttpResponseMessage(HttpStatusCode.TooManyRequests) { RequestMessage = req };
                string googleResp = """[[["测试谷歌译文","Test tweet",null,null,1]],null,"en"]""";
                return new HttpResponseMessage(HttpStatusCode.OK) { Content = new StringContent(googleResp, Encoding.UTF8, "application/json"), RequestMessage = req };
            }
            if (u.Contains("edge.microsoft.com", StringComparison.Ordinal))
            {
                string edgeResp = """[{"translations":[{"text":"Edge 兜底译文 {{0}} {{1}}"}]}]""";
                return new HttpResponseMessage(HttpStatusCode.OK) { Content = new StringContent(edgeResp, Encoding.UTF8, "application/json"), RequestMessage = req };
            }
            aiCallCount++;
            string reqBody = req.Content?.ReadAsStringAsync().GetAwaiter().GetResult() ?? "";
            Assert.Contains("json_object", reqBody, StringComparison.Ordinal);
            string aiResp = """{"choices":[{"message":{"content":"<think>thinking...</think>```json\n{\"main\":\"高质量AI主推译文 @midjourney #V8\",\"quote\":\"高质量AI引用译文\",\"source_lang\":\"英语\"}\n```"}}]}""";
            return new HttpResponseMessage(HttpStatusCode.OK) { Content = new StringContent(aiResp, Encoding.UTF8, "application/json"), RequestMessage = req };
        });

        using var svc = new LinkTranslationService(handler: handler);
        var sample = new LinkParseResult
        {
            Ok = true,
            Site = "X",
            Summary = "Hello @midjourney released #V8",
            SourceLanguage = "英语",
            QuotedPost = new QuotedLinkPost { Author = "Bob", Text = "Original quote", SourceLanguage = "英语" },
        };

        // 1. Primary Google dict-chrome-ex preserves @mention and #hashtag via placeholder masking
        var gRes = await svc.TranslateLinkResultAsync(sample, new TranslationConfig { Enabled = true, Engine = "google" });
        Assert.Equal("你好 @midjourney 发布 #V8 了", gRes.TranslatedSummary);
        Assert.Equal("Google", gRes.TranslationEngine);

        // 2. When Google endpoints return 429, automatically fails over to Microsoft Edge
        failGoogle = true;
        var sample2 = sample with { Summary = "Fallback @alice #test", QuotedPost = null };
        var edgeRes = await svc.TranslateLinkResultAsync(sample2, new TranslationConfig { Enabled = true, Engine = "google" });
        Assert.Equal("Edge 兜底译文 @alice #test", edgeRes.TranslatedSummary);
        Assert.Equal("Edge", edgeRes.TranslationEngine);

        // 3. AI paired main+quote single-call XML translation strips <think> block and uses 1 API call
        var aiRes = await svc.TranslateLinkResultAsync(sample, new TranslationConfig
        {
            Enabled = true,
            Engine = "ai",
            AiBaseUrl = "https://api.example.org/v1",
            AiApiKey = string.Concat("demo", "-", "key"),
            AiModel = "deepseek/deepseek-chat",
        });
        Assert.Equal(1, aiCallCount);
        Assert.Equal("高质量AI主推译文 @midjourney #V8", aiRes.TranslatedSummary);
        Assert.Equal("高质量AI引用译文", aiRes.QuotedPost!.TranslatedText);
        Assert.Equal("deepseek-chat", aiRes.TranslationEngine);
    }

    [Fact]
    public async Task LinkReaderPlugin_RespectsInlineImages_PerGroupForwardThreshold_AndSeparateVideo()
    {
        string tempDir = Path.Combine(Path.GetTempPath(), $"sumika-fwd-test-{Guid.NewGuid():N}");
        byte[] imgBytes = CreateSamplePng(120, 120);
        byte[] vidBytes = new byte[1024];
        new Random(3).NextBytes(vidBytes);

        using var stubHttp = new StubHttpHandler(req =>
        {
            string u = req.RequestUri!.AbsoluteUri;
            if (u.Contains("api.fxtwitter.com/alice/status/1001", StringComparison.Ordinal))
            {
                string json = """
                    {"tweet":{"text":"two photos","author":{"name":"Alice","screen_name":"alice"},
                     "media":{"photos":[{"url":"https://pbs.twimg.com/p1.png"},{"url":"https://pbs.twimg.com/p2.png"}]}}}
                    """;
                return new HttpResponseMessage(HttpStatusCode.OK) { Content = new StringContent(json, Encoding.UTF8, "application/json"), RequestMessage = req };
            }
            if (u.Contains("api.fxtwitter.com/alice/status/1002", StringComparison.Ordinal))
            {
                string json = """
                    {"tweet":{"text":"three photos","author":{"name":"Alice","screen_name":"alice"},
                     "media":{"photos":[{"url":"https://pbs.twimg.com/p1.png"},{"url":"https://pbs.twimg.com/p2.png"},{"url":"https://pbs.twimg.com/p3.png"}]}}}
                    """;
                return new HttpResponseMessage(HttpStatusCode.OK) { Content = new StringContent(json, Encoding.UTF8, "application/json"), RequestMessage = req };
            }
            if (u.EndsWith(".mp4", StringComparison.Ordinal))
            {
                var rv = new HttpResponseMessage(HttpStatusCode.OK) { Content = new ByteArrayContent(vidBytes), RequestMessage = req };
                rv.Content.Headers.ContentType = new System.Net.Http.Headers.MediaTypeHeaderValue("video/mp4");
                return rv;
            }
            var ri = new HttpResponseMessage(HttpStatusCode.OK) { Content = new ByteArrayContent(imgBytes), RequestMessage = req };
            ri.Content.Headers.ContentType = new System.Net.Http.Headers.MediaTypeHeaderValue("image/png");
            return ri;
        });

        using var store = new QqStore(tempDir);
        using var reader = new LinkReaderService(new LinkReaderOptions(), stubHttp);
        using var media = new MediaCacheService(new MediaCacheOptions(), stubHttp);
        var renderer = new LinkCardRenderer();
        var plugin = new LinkReaderOneBotPlugin(reader, media, renderer, store);

        var sent = new List<string>();
        var sender = new FakeSender(sent);
        var guard = new OneBotGuard();

        // Global threshold = 4 (card + 2 photos = 3 < 4 -> inline; card + 3 photos = 4 >= 4 -> split card + forward).
        // Group 20003 overrides threshold to 3 (card + 2 photos = 3 >= 3 -> split).
        var cfg = new QqHostConfig
        {
            SendEnabled = true,
            AllowedGroups = [20002, 20003],
            LinkParseEnabled = true,
            LinkSendCardImage = true,
            LinkAttachOriginalImages = true,
            LinkForwardThreshold = 4,
            LinkForwardThresholdByGroup = new Dictionary<long, int> { [20003] = 3 },
            LinkCooldownSec = 0,
        };
        Assert.Equal(4, cfg.ResolveForwardThreshold(20002));
        Assert.Equal(3, cfg.ResolveForwardThreshold(20003));

        var ctx = new OneBotPluginContext(cfg, guard, sender);
        try
        {
            // Case 1: Group 20002, 2 photos + 1 card = 3 < 4 -> single inline message with 3 images.
            await plugin.OnMessageAsync(new OneBotMessageEvent
            {
                MessageId = 1, SelfId = 90001, UserId = 30001, GroupId = 20002, MessageType = "group",
                Urls = ["https://x.com/alice/status/1001"],
            }, ctx, CancellationToken.None);
            Assert.Single(sender.RichMessages);
            Assert.Equal(3, sender.RichMessages[0].ImageCount);
            Assert.Empty(sender.ForwardAlbums);
            Assert.Equal([(1L, "289", true), (1L, "289", false), (1L, "124", true)], sender.EmojiLikes);

            // Case 2: Group 20002, 3 photos + 1 card = 4 >= 4 -> 2 separate messages (card+link, forward album of 3 photos).
            await plugin.OnMessageAsync(new OneBotMessageEvent
            {
                MessageId = 2, SelfId = 90001, UserId = 30001, GroupId = 20002, MessageType = "group",
                Urls = ["https://x.com/alice/status/1002"],
            }, ctx, CancellationToken.None);
            Assert.Equal(2, sender.RichMessages.Count);
            Assert.Equal(1, sender.RichMessages[1].ImageCount);
            Assert.Single(sender.ForwardAlbums);
            Assert.Equal(3, sender.ForwardAlbums[0].ImageCount);

            // Case 3: Group 20003 overrides threshold to 3 -> 2 photos + 1 card = 3 >= 3 splits into card + forward!
            await plugin.OnMessageAsync(new OneBotMessageEvent
            {
                MessageId = 3, SelfId = 90001, UserId = 30001, GroupId = 20003, MessageType = "group",
                Urls = ["https://x.com/alice/status/1001"],
            }, ctx, CancellationToken.None);
            Assert.Equal(3, sender.RichMessages.Count);
            Assert.Equal(1, sender.RichMessages[2].ImageCount);
            Assert.Equal(2, sender.ForwardAlbums.Count);
            Assert.Equal(2, sender.ForwardAlbums[1].ImageCount);
        }
        finally
        {
            store.Dispose();
            try { Directory.Delete(tempDir, recursive: true); } catch { }
        }
    }

    [Fact]
    public void QqStore_MigratesV1ToV2_CompressesLinks_AndArchivesToBrotli()
    {
        string tempDir = Path.Combine(Path.GetTempPath(), $"sumika-store-v2-{Guid.NewGuid():N}");
        Directory.CreateDirectory(tempDir);
        string dbPath = Path.Combine(tempDir, "chat.db");

        long oldMs = DateTimeOffset.UtcNow.AddDays(-120).ToUnixTimeMilliseconds();
        long recentMs = DateTimeOffset.UtcNow.AddMinutes(-5).ToUnixTimeMilliseconds();

        // 1. Seed a legacy v1 schema database manually.
        using (var conn = new SqliteConnection($"Data Source={dbPath};Pooling=False"))
        {
            conn.Open();
            using var cmd = conn.CreateCommand();
            cmd.CommandText = """
                CREATE TABLE messages (
                    seq INTEGER PRIMARY KEY AUTOINCREMENT,
                    event_id TEXT NOT NULL,
                    conversation_key TEXT NOT NULL,
                    message_type TEXT NOT NULL,
                    group_id INTEGER NULL,
                    user_id INTEGER NOT NULL,
                    self_id INTEGER NOT NULL,
                    message_id INTEGER NOT NULL,
                    sender_name TEXT NOT NULL,
                    plain_text TEXT NOT NULL,
                    image_urls_json TEXT NOT NULL,
                    urls_json TEXT NOT NULL,
                    occurred_at_ms INTEGER NOT NULL,
                    received_at_ms INTEGER NOT NULL,
                    is_backfill INTEGER NOT NULL DEFAULT 0,
                    UNIQUE(conversation_key, message_id)
                );
                CREATE TABLE link_results (
                    id TEXT PRIMARY KEY,
                    conversation_key TEXT NOT NULL,
                    source_message_id INTEGER NOT NULL,
                    source_user_id INTEGER NOT NULL,
                    result_json TEXT NOT NULL,
                    replied INTEGER NOT NULL,
                    reply_decision TEXT NOT NULL,
                    recorded_at_ms INTEGER NOT NULL
                );
                CREATE TABLE backfill_runs (
                    id INTEGER PRIMARY KEY AUTOINCREMENT,
                    conversation_key TEXT NOT NULL,
                    anchor_message_id INTEGER NULL,
                    fetched_count INTEGER NOT NULL,
                    inserted_count INTEGER NOT NULL,
                    reached_latest INTEGER NOT NULL,
                    error TEXT NOT NULL,
                    finished_at_ms INTEGER NOT NULL
                );
                """;
            cmd.ExecuteNonQuery();

            using var ins = conn.CreateCommand();
            ins.CommandText = """
                INSERT INTO messages (event_id, conversation_key, message_type, group_id, user_id, self_id, message_id, sender_name, plain_text, image_urls_json, urls_json, occurred_at_ms, received_at_ms, is_backfill)
                VALUES
                  ('ob:101', 'group:20002', 'group', 20002, 30001, 90001, 101, 'alice', 'old message from 120d ago', '[]', '[]', $oldMs, $oldMs, 0),
                  ('ob:102', 'group:20002', 'group', 20002, 30002, 90001, 102, 'bob', 'fresh message today', '[]', '["https://example.org/p"]', $recentMs, $recentMs, 0);
                """;
            ins.Parameters.AddWithValue("$oldMs", oldMs);
            ins.Parameters.AddWithValue("$recentMs", recentMs);
            ins.ExecuteNonQuery();

            string longSummary = string.Join(" ", Enumerable.Repeat("Structured link metadata summary text for Brotli compression check.", 8));
            string linkJson = JsonSerializer.Serialize(new LinkParseResult
            {
                Ok = true,
                Site = "Generic",
                Title = "Legacy Migrated Link",
                Summary = longSummary,
                CanonicalUrl = "https://example.org/p",
            }, SumikaJson.Options);

            using var insLink = conn.CreateCommand();
            insLink.CommandText = """
                INSERT INTO link_results (id, conversation_key, source_message_id, source_user_id, result_json, replied, reply_decision, recorded_at_ms)
                VALUES ('lnk-1', 'group:20002', 102, 30002, $json, 0, 'send_disabled', $recentMs);
                """;
            insLink.Parameters.AddWithValue("$json", linkJson);
            insLink.Parameters.AddWithValue("$recentMs", recentMs);
            insLink.ExecuteNonQuery();
        }

        // 2. Open with QqStore -> triggers automatic lossless v1 -> v2 migration.
        using var store = new QqStore(tempDir);
        try
        {
            var stats = store.GetStorageStats();
            Assert.Equal(2, stats.SchemaVersion);
            Assert.Equal(2, stats.MessageCount);
            Assert.Equal(1, stats.ConversationCount);
            Assert.Equal(1, stats.LinkResultCount);

            var msgs = store.QueryMessages("group:20002", null, null, 10);
            Assert.Equal(2, msgs.Count);
            Assert.Equal("fresh message today", msgs[0].PlainText);
            Assert.Single(msgs[0].Urls);
            Assert.Empty(msgs[1].ImageUrls);

            var links = store.GetRecentLinks(10);
            Assert.Single(links);
            Assert.Equal("Legacy Migrated Link", links[0].Result.Title);

            // 3. Archive messages older than 90 days to .jsonl.br.
            var archive = store.ArchiveOldMessages(keepDays: 90);
            Assert.Equal(1, archive.ArchivedCount);
            Assert.NotNull(archive.ArchivePath);
            Assert.True(File.Exists(archive.ArchivePath!));
            Assert.EndsWith(".jsonl.br", archive.ArchivePath!, StringComparison.OrdinalIgnoreCase);

            // Verify Brotli archive decompresses cleanly to the archived message.
            using (var fs = File.OpenRead(archive.ArchivePath!))
            using (var br = new BrotliStream(fs, CompressionMode.Decompress))
            using (var sr = new StreamReader(br, Encoding.UTF8))
            {
                string? line = sr.ReadLine();
                Assert.NotNull(line);
                var archived = JsonSerializer.Deserialize<OneBotMessageEvent>(line!, SumikaJson.Options);
                Assert.NotNull(archived);
                Assert.Equal(101, archived!.MessageId);
                Assert.Equal("old message from 120d ago", archived.PlainText);
            }

            // Hot DB now contains only the recent message.
            var afterStats = store.Compact();
            Assert.Equal(1, afterStats.MessageCount);
        }
        finally
        {
            store.Dispose();
            try { Directory.Delete(tempDir, recursive: true); } catch { }
        }
    }

    [Fact]
    public void Guard_EnforcesPerGroupSenders_OwnerPrivateLink_And_CrossGroupKeywordRules()
    {
        var guard = new OneBotGuard();
        var cfg = new QqHostConfig
        {
            SendEnabled = true,
            OwnerUin = "10001",
            AllowOwnerPrivateLinkReply = true,
            AllowedGroups = [20001, 20002],
            LinkSendersByGroup = new Dictionary<string, List<long>> { ["20002"] = [30002] },
            LinkCrossForwardRules =
            [
                new LinkCrossForwardRule
                {
                    Id = "r1",
                    Enabled = true,
                    Keywords = ["转群", "分享"],
                    TargetGroups = [20001, 20002, 20003],
                    AllowedUsers = [10001, 30002],
                    BlockedUsers = [30002],
                },
            ],
        };

        // 1. Owner private link reply allowed when enabled; non-owner private still blocked.
        Assert.True(guard.CanSendLinkReply(new OneBotMessageEvent { MessageType = "private", UserId = 10001 }, cfg, out string rOwner));
        Assert.Equal("owner_private_allowed", rOwner);
        Assert.False(guard.CanSendLinkReply(new OneBotMessageEvent { MessageType = "private", UserId = 30002 }, cfg, out _));

        // 2. Per-group sender whitelist: owner & listed user allowed, unlisted user rejected.
        Assert.True(guard.CanSendLinkReply(new OneBotMessageEvent { MessageType = "group", GroupId = 20002, UserId = 10001 }, cfg, out _));
        Assert.True(guard.CanSendLinkReply(new OneBotMessageEvent { MessageType = "group", GroupId = 20002, UserId = 30002 }, cfg, out _));
        Assert.False(guard.CanSendLinkReply(new OneBotMessageEvent { MessageType = "group", GroupId = 20002, UserId = 39999 }, cfg, out string rDeny));
        Assert.Equal("sender_not_whitelisted", rDeny);

        // 3. Cross-group keyword rule: owner with keyword forwards to target groups excluding source group; blocked user ignored.
        var targets = guard.ResolveCrossForwardTargets(new OneBotMessageEvent
        {
            MessageType = "group", GroupId = 20001, UserId = 10001, PlainText = "转群 https://x.com/a/status/1",
        }, cfg);
        Assert.Equal([20002L, 20003L], targets);

        var blockedTargets = guard.ResolveCrossForwardTargets(new OneBotMessageEvent
        {
            MessageType = "group", GroupId = 20001, UserId = 30002, PlainText = "转群 https://x.com/a/status/1",
        }, cfg);
        Assert.Empty(blockedTargets);

        // 4. Bare Bilibili BV ID extraction
        var extracted = UrlExtractor.ExtractUrls("快看 BV1xx411c7mD 超好看");
        Assert.Single(extracted);
        Assert.Equal("https://www.bilibili.com/video/BV1xx411c7mD", extracted[0]);
    }

    [Fact]
    public async Task XTwitterSiteParser_And_Renderer_ParseAndRenderEmbeddedLinkCard()
    {
        string fxJson = """
            {
              "code": 200,
              "message": "OK",
              "tweet": {
                "url": "https://x.com/kitlangton/status/2000000001",
                "id": "2000000001",
                "text": "I'm making a programming language called blood.",
                "lang": "en",
                "author": { "name": "Kit Langton", "screen_name": "kitlangton", "avatar_url": "" },
                "replies": 477, "retweets": 276, "likes": 3952, "views": 449000,
                "created_timestamp": 1794105480,
                "card": {
                  "url": "https://blood-lang.org/",
                  "title": "Blood",
                  "description": "A programming language for humans.",
                  "domain": "blood-lang.org",
                  "image": { "width": 800, "height": 419, "url": "https://pbs.twimg.com/card_img/mock/blood?format=jpg" }
                }
              }
            }
            """;

        using var stubHttp = new StubHttpHandler(_ => new HttpResponseMessage(HttpStatusCode.OK)
        {
            Content = new StringContent(fxJson, Encoding.UTF8, "application/json"),
        });
        using var reader = new LinkReaderService(new LinkReaderOptions(), stubHttp);
        var parsed = await reader.ParseAsync("https://x.com/kitlangton/status/2000000001", CancellationToken.None);

        Assert.True(parsed.Ok);
        Assert.NotNull(parsed.LinkCard);
        Assert.Equal("blood-lang.org", parsed.LinkCard!.Domain);
        Assert.Equal("Blood", parsed.LinkCard.Title);
        Assert.Contains("card_img/mock/blood", parsed.LinkCard.ImageUrl);

        var renderer = new LinkCardRenderer();
        byte[] noCardImg = renderer.RenderPng(parsed with { LinkCard = null }, new CardRenderOptions { Theme = "light", XBrandStyle = "x" });
        byte[] largeCardImg = renderer.RenderPng(parsed, new CardRenderOptions
        {
            Theme = "light",
            XBrandStyle = "x",
            LinkCardImageBytes = CreateSamplePng(800, 419),
        });
        byte[] compactCardImg = renderer.RenderPng(parsed, new CardRenderOptions
        {
            Theme = "dark",
            XBrandStyle = "twitter",
            LinkCardImageBytes = null,
        });

        using var bmpBase = SKBitmap.Decode(noCardImg);
        using var bmpLarge = SKBitmap.Decode(largeCardImg);
        using var bmpCompact = SKBitmap.Decode(compactCardImg);
        Assert.NotNull(bmpBase);
        Assert.NotNull(bmpLarge);
        Assert.NotNull(bmpCompact);
        Assert.True(bmpLarge!.Height > bmpBase!.Height + 200);
        Assert.True(bmpCompact!.Height > bmpBase.Height + 50);
    }

    [Fact]
    public async Task XTwitterSiteParser_And_Renderer_HandleAllExtendedFields()
    {
        string fxJson = """
            {
              "code": 200,
              "message": "OK",
              "tweet": {
                "url": "https://x.com/rustlang/status/2000000099",
                "id": "2000000099",
                "text": "Check https://example.com/very/long/release/notes for details!",
                "raw_text": {
                  "text": "Check https://t.co/abc for details!",
                  "facets": [
                    { "type": "url", "original": "https://t.co/abc", "replacement": "https://example.com/very/long/release/notes", "display": "example.com/very/long…" }
                  ]
                },
                "lang": "en",
                "possibly_sensitive": true,
                "replying_to": { "screen_name": "someone", "status": "1999999999" },
                "community": { "id": "1", "name": "Rust Developers" },
                "author": {
                  "name": "Rust Language",
                  "screen_name": "rustlang",
                  "avatar_url": "",
                  "verification": { "verified": true, "type": "organization" }
                },
                "poll": {
                  "choices": [
                    { "label": "Rust 2027", "count": 720, "percentage": 72.0 },
                    { "label": "Wait longer", "count": 280, "percentage": 28.0 }
                  ],
                  "total_votes": 1000,
                  "time_left_en": "Final results"
                },
                "article": {
                  "title": "Inside the New Compiler Pipeline",
                  "preview_text": "Short preview",
                  "cover_media": { "media_info": { "original_img_url": "https://img.test/cover.jpg" } },
                  "content": { "blocks": [{ "text": "Detailed paragraph one." }, { "text": "Detailed paragraph two." }] }
                },
                "community_note": {
                  "text": "Context: the benchmark compared debug vs release builds.",
                  "facets": []
                },
                "quote": {
                  "type": "tombstone",
                  "reason": "deleted",
                  "message": ""
                },
                "replies": 12, "retweets": 34, "likes": 567, "views": 8901,
                "created_timestamp": 1794105480
              }
            }
            """;

        using var stubHttp = new StubHttpHandler(_ => new HttpResponseMessage(HttpStatusCode.OK)
        {
            Content = new StringContent(fxJson, Encoding.UTF8, "application/json"),
        });
        using var reader = new LinkReaderService(new LinkReaderOptions(), stubHttp);
        var parsed = await reader.ParseAsync("https://x.com/rustlang/status/2000000099", CancellationToken.None);

        Assert.True(parsed.Ok);
        Assert.Equal("organization", parsed.VerificationType);
        Assert.Equal("@someone", parsed.ReplyingTo);
        Assert.Equal("Rust Developers", parsed.CommunityName);
        Assert.True(parsed.PossiblySensitive);
        Assert.Contains("example.com/very/long…", parsed.Summary);
        Assert.NotNull(parsed.Poll);
        Assert.Equal(2, parsed.Poll!.Choices.Count);
        Assert.Equal("最终结果", parsed.Poll.TimeLeft);
        Assert.NotNull(parsed.Article);
        Assert.Equal("Inside the New Compiler Pipeline", parsed.Article!.Title);
        Assert.Contains("Detailed paragraph one.", parsed.Article.PreviewText);
        Assert.Equal("https://img.test/cover.jpg", parsed.Article.CoverImageUrl);
        Assert.Contains("debug vs release", parsed.CommunityNote);
        Assert.NotNull(parsed.QuotedPost);
        Assert.True(parsed.QuotedPost!.IsTombstone);
        Assert.Equal("此帖子已被作者删除", parsed.QuotedPost.Text);

        var renderer = new LinkCardRenderer();
        byte[] lightPng = renderer.RenderPng(parsed, new CardRenderOptions
        {
            Theme = "light",
            XBrandStyle = "x",
            ArticleCoverBytes = CreateSamplePng(800, 400),
        });
        byte[] darkPng = renderer.RenderPng(parsed, new CardRenderOptions
        {
            Theme = "dark",
            XBrandStyle = "twitter",
            ArticleCoverBytes = CreateSamplePng(800, 400),
        });
        using var bmpLight = SKBitmap.Decode(lightPng);
        using var bmpDark = SKBitmap.Decode(darkPng);
        Assert.NotNull(bmpLight);
        Assert.NotNull(bmpDark);
        Assert.True(bmpLight!.Height > 650);
        Assert.Equal(bmpLight.Height, bmpDark!.Height);
    }

    [Fact]
    public async Task LinkTranslationService_FxTwitterEngine_UsesGrokProvider()
    {
        using var stub = new StubHttpHandler(req =>
        {
            Assert.Contains("api.fxtwitter.com/alice/status/42/zh", req.RequestUri!.AbsoluteUri);
            string json = """
                {
                  "code": 200,
                  "tweet": {
                    "translation": {
                      "text": "来自 Grok 的中文译文",
                      "provider": "grok"
                    }
                  }
                }
                """;
            return new HttpResponseMessage(HttpStatusCode.OK)
            {
                Content = new StringContent(json, Encoding.UTF8, "application/json"),
                RequestMessage = req,
            };
        });

        using var svc = new LinkTranslationService(handler: stub);
        var input = new LinkParseResult
        {
            Ok = true,
            Site = "X",
            CanonicalUrl = "https://x.com/alice/status/42",
            Summary = "Hello from X!",
            SourceLanguage = "英语",
        };
        var translated = await svc.TranslateLinkResultAsync(input, new TranslationConfig
        {
            Enabled = true,
            Engine = "fxtwitter",
            TargetLanguage = "zh-CN",
        });

        Assert.Equal("来自 Grok 的中文译文", translated.TranslatedSummary);
        Assert.Equal("Grok", translated.TranslationEngine);
    }

    [Fact]
    public async Task BilibiliDynamicSiteParser_And_Renderer_HandleArchiveAndOrigWithNullDraw()
    {
        string dynJson = """
            {
              "code": 0,
              "data": {
                "item": {
                  "type": "DYNAMIC_TYPE_AV",
                  "modules": {
                    "module_author": { "name": "IGN中国", "face": "http://i0.hdslb.com/a.jpg", "pub_time": "2026年12月11日 12:12", "pub_action": "投稿了视频" },
                    "module_dynamic": {
                      "topic": { "name": "TGA2026" },
                      "desc": { "text": "首个扩展包公布！" },
                      "major": {
                        "type": "MAJOR_TYPE_ARCHIVE",
                        "draw": null,
                        "opus": null,
                        "archive": {
                          "title": "扩展包预告",
                          "desc": "详细简介",
                          "cover": "http://i2.hdslb.com/bfs/archive/cover.jpg",
                          "duration_text": "01:04",
                          "stat": { "play": "1万", "danmaku": "6" }
                        }
                      }
                    },
                    "module_stat": {
                      "forward": { "count": 2 },
                      "comment": { "count": 38 },
                      "like": { "count": 257 }
                    }
                  }
                }
              }
            }
            """;

        using var stub = new StubHttpHandler(_ => new HttpResponseMessage(HttpStatusCode.OK)
        {
            Content = new StringContent(dynJson, Encoding.UTF8, "application/json"),
        });
        using var reader = new LinkReaderService(new LinkReaderOptions(), stub);
        var parsed = await reader.ParseAsync("https://t.bilibili.com/1280432636899098647", CancellationToken.None);

        Assert.True(parsed.Ok);
        Assert.True(parsed.IsVideo);
        Assert.Equal("扩展包预告", parsed.Title);
        Assert.Equal("TGA2026", parsed.CommunityName);
        Assert.Equal("01:04", parsed.DurationText);
        Assert.Contains("动态", parsed.Tags);
        Assert.Single(parsed.ImageUrls);
        Assert.StartsWith("https://", parsed.ImageUrls[0]);

        var renderer = new LinkCardRenderer();
        byte[] png = renderer.RenderPng(parsed, new CardRenderOptions
        {
            Theme = "light",
            MediaImages = [CreateSamplePng(640, 360)],
        });
        using var bmp = SKBitmap.Decode(png);
        Assert.NotNull(bmp);
        Assert.True(bmp!.Height > 450);
    }

    [Fact]
    public async Task XTwitterSiteParser_ReturnsCleanNoticeOn404_AndParsesGraphQlVisibilityTweet()
    {
        // 1. Without X cookies, 404 from FxTwitter returns a clean native X notice card (never falls back to GenericHtml).
        using var stub404 = new StubHttpHandler(_ => new HttpResponseMessage(HttpStatusCode.NotFound)
        {
            Content = new StringContent("""{"code":404,"message":"NOT_FOUND","tweet":null}""", Encoding.UTF8, "application/json"),
        });
        using var reader = new LinkReaderService(new LinkReaderOptions(), stub404);
        var notice = await reader.ParseAsync("https://x.com/Azalanz/status/2130887768184422471", CancellationToken.None);
        Assert.True(notice.Ok);
        Assert.Equal("X", notice.Site);
        Assert.Equal("@Azalanz", notice.AuthorHandle);
        Assert.Contains("年龄限制", notice.Summary);

        // 2. Authenticated GraphQL TweetWithVisibilityResults payload parses cleanly.
        string gqlJson = """
            {
              "__typename": "TweetWithVisibilityResults",
              "tweet": {
                "core": {
                  "user_results": {
                    "result": {
                      "is_blue_verified": true,
                      "legacy": {
                        "name": "TiltSHIFT",
                        "screen_name": "Azalanz",
                        "profile_image_url_https": "https://pbs.twimg.com/profile_images/1/a_normal.jpg"
                      }
                    }
                  }
                },
                "views": { "count": "12345" },
                "legacy": {
                  "full_text": "Age gated artwork https://t.co/xyz",
                  "lang": "en",
                  "possibly_sensitive": true,
                  "reply_count": 5,
                  "retweet_count": 10,
                  "favorite_count": 200,
                  "created_at": "Thu Dec 10 12:00:00 +0000 2026",
                  "extended_entities": {
                    "media": [
                      { "type": "photo", "url": "https://t.co/xyz", "media_url_https": "https://pbs.twimg.com/media/art1.jpg" }
                    ]
                  }
                }
              }
            }
            """;
        using var doc = JsonDocument.Parse(gqlJson);
        var parsed = XTwitterSiteParser.ParseGraphQlTweetResult(
            doc.RootElement,
            new Uri("https://x.com/Azalanz/status/2130887768184422471"),
            "Azalanz",
            "2130887768184422471");

        Assert.NotNull(parsed);
        Assert.Equal("TiltSHIFT", parsed!.Author);
        Assert.Equal("individual", parsed.VerificationType);
        Assert.True(parsed.PossiblySensitive);
        Assert.Equal("Age gated artwork", parsed.Summary);
        Assert.Single(parsed.ImageUrls);
        Assert.Equal("https://pbs.twimg.com/media/art1.jpg", parsed.ImageUrls[0]);
        Assert.Equal("1.2万", parsed.Stats["views"]);
    }

    [Fact]
    public void LinkTranslationService_SkipsEmojiPunctuationAndHashtagOnlyPosts()
    {
        Assert.False(LinkTranslationService.NeedsTranslation("✨🎨❤️!!! ...", ""));
        Assert.False(LinkTranslationService.NeedsTranslation("#ブルアカ #早瀬ユウカ ＃イラスト #블루아카이브", "日语"));
        Assert.False(LinkTranslationService.NeedsTranslation("@alice https://example.com/a example.com/b… 🔥", "英语"));
        Assert.True(LinkTranslationService.NeedsTranslation("おはよう！ #ブルアカ", "日语"));
        Assert.True(LinkTranslationService.NeedsTranslation("New artwork! #illustration", "英语"));
    }

    [Fact]
    public async Task LinkReaderPlugin_RetryCleanAndRotate_NeverMutatesCardImage()
    {
        string tempDir = Path.Combine(Path.GetTempPath(), $"sumika-retry-card-{Guid.NewGuid():N}");
        Directory.CreateDirectory(tempDir);

        byte[] photoBytes;
        using (var bmp = SKBitmap.Decode(CreateNoisyPng(160, 120, seed: 42)))
        using (var img = SKImage.FromBitmap(bmp))
        using (var jpg = img.Encode(SKEncodedImageFormat.Jpeg, 95))
        {
            photoBytes = jpg.ToArray();
        }
        using var stubHttp = new StubHttpHandler(req =>
        {
            string u = req.RequestUri?.AbsoluteUri ?? "";
            if (u.Contains("api.fxtwitter.com", StringComparison.Ordinal))
            {
                string json = """
                    {
                      "tweet": {
                        "author": { "name": "Alice", "screen_name": "alice" },
                        "text": "Check this photo",
                        "created_timestamp": 1760000000,
                        "media": { "photos": [{ "url": "https://img.test/p1.png" }] }
                      }
                    }
                    """;
                return new HttpResponseMessage(HttpStatusCode.OK)
                {
                    Content = new StringContent(json, Encoding.UTF8, "application/json"),
                    RequestMessage = req,
                };
            }
            var ri = new HttpResponseMessage(HttpStatusCode.OK) { Content = new ByteArrayContent(photoBytes), RequestMessage = req };
            ri.Content.Headers.ContentType = new System.Net.Http.Headers.MediaTypeHeaderValue("image/png");
            return ri;
        });

        using var store = new QqStore(tempDir);
        using var reader = new LinkReaderService(new LinkReaderOptions(), stubHttp);
        using var media = new MediaCacheService(new MediaCacheOptions(), stubHttp);
        var renderer = new LinkCardRenderer();
        var plugin = new LinkReaderOneBotPlugin(reader, media, renderer, store);

        var sent = new List<string>();
        var sender = new FakeSender(sent) { FailFirstNRich = 2 };
        var cfg = new QqHostConfig
        {
            SendEnabled = true,
            AllowedGroups = [20002],
            LinkParseEnabled = true,
            LinkSendCardImage = true,
            LinkAttachOriginalImages = true,
            LinkRotateOnReject = true,
            LinkForwardThreshold = 4,
            LinkCooldownSec = 0,
        };
        var ctx = new OneBotPluginContext(cfg, new OneBotGuard(), sender);
        try
        {
            await plugin.OnMessageAsync(new OneBotMessageEvent
            {
                MessageId = 10, SelfId = 90001, UserId = 30001, GroupId = 20002, MessageType = "group",
                Urls = ["https://x.com/alice/status/3001"],
            }, ctx, CancellationToken.None);

            // Attempt 1 (original) fails -> Attempt 2 (clean re-encode) fails -> Attempt 3 (180 rotate) succeeds.
            Assert.Equal(3, sender.RichPayloads.Count);
            byte[] card0 = sender.RichPayloads[0][0];
            byte[] card1 = sender.RichPayloads[1][0];
            byte[] card2 = sender.RichPayloads[2][0];
            Assert.Equal(card0, card1);
            Assert.Equal(card0, card2);

            // Original photo (index 1) was transformed on retries.
            byte[] orig0 = sender.RichPayloads[0][1];
            byte[] orig1 = sender.RichPayloads[1][1];
            byte[] orig2 = sender.RichPayloads[2][1];
            Assert.False(orig0.AsSpan().SequenceEqual(orig1));
            Assert.False(orig0.AsSpan().SequenceEqual(orig2));
        }
        finally
        {
            store.Dispose();
            try { Directory.Delete(tempDir, recursive: true); } catch { }
        }
    }

    private static byte[] CreateNoisyPng(int w, int h, int seed)
    {
        var rng = new Random(seed);
        using var bitmap = new SKBitmap(w, h, SKColorType.Rgba8888, SKAlphaType.Premul);
        for (int y = 0; y < h; y++)
        {
            for (int x = 0; x < w; x++)
            {
                byte r = (byte)((x * 255 / w + rng.Next(-12, 13)) & 0xFF);
                byte g = (byte)((y * 255 / h + rng.Next(-12, 13)) & 0xFF);
                byte b = (byte)(((x + y) * 127 / (w + h) + rng.Next(-12, 13)) & 0xFF);
                bitmap.SetPixel(x, y, new SKColor(r, g, b));
            }
        }
        using var img = SKImage.FromBitmap(bitmap);
        using var data = img.Encode(SKEncodedImageFormat.Png, 100);
        return data.ToArray();
    }

    private sealed class FakeSender(List<string> sent) : IOneBotSender
    {
        public int FailFirstNRich { get; init; }
        public List<(string Text, int ImageCount)> RichMessages { get; } = [];
        public List<List<byte[]>> RichPayloads { get; } = [];
        public List<(string Title, int ImageCount)> ForwardAlbums { get; } = [];
        public int VideoCount { get; private set; }
        public List<(long MessageId, string EmojiId, bool Set)> EmojiLikes { get; } = [];

        public Task<bool> SendGroupTextAsync(long groupId, long? replyMessageId, string text, CancellationToken ct)
        {
            sent.Add(text);
            return Task.FromResult(true);
        }

        public Task<bool> SendGroupRichAsync(long groupId, long? replyMessageId, string text, IReadOnlyList<byte[]>? images, CancellationToken ct)
        {
            sent.Add(text);
            RichMessages.Add((text, images?.Count ?? 0));
            RichPayloads.Add(images is null ? [] : images.ToList());
            bool ok = RichMessages.Count > FailFirstNRich;
            return Task.FromResult(ok);
        }

        public Task<bool> SendGroupForwardImagesAsync(long groupId, string title, IReadOnlyList<byte[]> images, CancellationToken ct)
        {
            ForwardAlbums.Add((title, images.Count));
            return Task.FromResult(true);
        }

        public Task<bool> SendGroupVideoAsync(long groupId, byte[] videoBytes, CancellationToken ct)
        {
            VideoCount++;
            return Task.FromResult(true);
        }

        public Task<bool> SetMsgEmojiLikeAsync(long messageId, string emojiId, bool set = true, CancellationToken ct = default)
        {
            EmojiLikes.Add((messageId, emojiId, set));
            return Task.FromResult(true);
        }
    }

    private static byte[] CreateSamplePng(int w, int h)
    {
        var info = new SKImageInfo(w, h, SKColorType.Rgba8888, SKAlphaType.Premul);
        using var surface = SKSurface.Create(info);
        surface.Canvas.Clear(new SKColor(64, 142, 224));
        using var img = surface.Snapshot();
        using var data = img.Encode(SKEncodedImageFormat.Png, 90);
        return data.ToArray();
    }

    private static async Task PushGroupMessageAsync(WebSocket ws, long selfId, long userId, long groupId, long msgId, string text)
    {
        var payload = new
        {
            post_type = "message",
            message_type = "group",
            self_id = selfId,
            user_id = userId,
            group_id = groupId,
            message_id = msgId,
            raw_message = text,
            message = new object[] { new { type = "text", data = new { text } } },
            sender = new { nickname = "tester" },
        };
        byte[] bytes = Encoding.UTF8.GetBytes(JsonSerializer.Serialize(payload));
        await ws.SendAsync(bytes, WebSocketMessageType.Text, endOfMessage: true, CancellationToken.None);
    }

    private static async Task WaitUntilAsync(Func<bool> predicate, int timeoutMs = 4000)
    {
        var deadline = DateTime.UtcNow.AddMilliseconds(timeoutMs);
        while (DateTime.UtcNow < deadline)
        {
            if (predicate()) return;
            await Task.Delay(30);
        }
        throw new TimeoutException("Condition not met within timeout.");
    }

    private static int GetFreeTcpPort()
    {
        using var l = new TcpListener(IPAddress.Loopback, 0);
        l.Start();
        return ((IPEndPoint)l.LocalEndpoint).Port;
    }

    [Fact]
    public async Task QqJsonCard_ExtractsOnlyTargetUrl_AndUnsupportedSitesAreIgnored()
    {
        // 1. Bilibili miniapp JSON card with qq.ugcimg.cn preview, gtimg appicon, m.q.qq.com redirect, and real qqdocurl.
        string miniappCard = """
        {
          "app": "com.tencent.miniapp_01",
          "meta": {
            "detail_1": {
              "icon": "http:\/\/miniapp.gtimg.cn\/public\/appicon\/432b76be3a548fc128acaa6c1ec90131_200.jpg",
              "preview": "https:\/\/qq.ugcimg.cn\/v1\/abc123\/def456",
              "url": "https:\/\/m.q.qq.com\/a\/s\/abcdef",
              "qqdocurl": "https:\/\/bili2233.cn\/h6zZnsM?share_source=qq\u0026amp;ts=123"
            }
          }
        }
        """;
        string rawEvent = JsonSerializer.Serialize(new
        {
            post_type = "message",
            message_type = "group",
            self_id = 10001,
            user_id = 20001,
            group_id = 30001,
            message_id = 40001,
            message = new object[]
            {
                new { type = "json", data = new { data = miniappCard } }
            },
            sender = new { nickname = "tester" },
        });

        var ev = OneBotEventParser.TryParseMessage(rawEvent);
        Assert.NotNull(ev);
        Assert.Single(ev!.Urls);
        Assert.Equal("https://bili2233.cn/h6zZnsM?share_source=qq&ts=123", ev.Urls[0]);

        // 2. Default LinkReaderService ignores arbitrary web/payment links and non-content profile/home pages.
        using var defaultReader = new LinkReaderService(new LinkReaderOptions());
        Assert.True(defaultReader.CanHandle("https://bili2233.cn/h6zZnsM"));
        Assert.True(defaultReader.CanHandle("https://x.com/user/status/123456"));
        Assert.True(defaultReader.CanHandle("https://fixupx.com/i/web/status/123456"));
        Assert.True(defaultReader.CanHandle("https://m.bilibili.com/dynamic/1280432636899098647"));
        Assert.True(defaultReader.CanHandle("https://touch.pixiv.net/i/123456"));
        Assert.True(defaultReader.CanHandle("https://www.pixiv.net/member_illust.php?mode=medium&illust_id=123456"));
        Assert.False(defaultReader.CanHandle("https://x.com/home"));
        Assert.False(defaultReader.CanHandle("https://x.com/someuser"));
        Assert.False(defaultReader.CanHandle("https://www.bilibili.com/"));
        Assert.False(defaultReader.CanHandle("https://www.pixiv.net/users/12345"));
        Assert.False(defaultReader.CanHandle("https://www.youtube.com/@channel"));
        Assert.False(defaultReader.CanHandle("https://t.me/somechannel"));
        Assert.False(defaultReader.CanHandle("https://www.wmslz.com/s/crmGmdl76sW"));
        Assert.False(defaultReader.CanHandle("https://render.alipay.com/p/s/i/?scheme=alipays"));
        Assert.False(defaultReader.CanHandle("https://qq.ugcimg.cn/v1/abc/def"));

        // 3. GenericHtmlSiteParser rejects non-HTML image responses even when enabled.
        var imgStub = new StubHttpHandler(req => new HttpResponseMessage(HttpStatusCode.OK)
        {
            Content = new ByteArrayContent([0xFF, 0xD8, 0xFF, 0xE0])
            {
                Headers = { ContentType = new System.Net.Http.Headers.MediaTypeHeaderValue("image/jpeg") }
            },
            RequestMessage = req,
        });
        using var genericReader = new LinkReaderService(new LinkReaderOptions { EnableGenericWebFallback = true }, imgStub);
        var imgRes = await genericReader.ParseAsync("https://example.org/icon.jpg");
        Assert.False(imgRes.Ok);
        Assert.Contains("non-html", imgRes.Error ?? "", StringComparison.OrdinalIgnoreCase);

        // 4. B23ShortLinkParser follows redirect to Bilibili Live as well as Video.
        var b23Stub = new StubHttpHandler(req =>
        {
            string url = req.RequestUri!.AbsoluteUri;
            if (url.Contains("bili2233.cn/live123", StringComparison.Ordinal))
            {
                var redirected = new HttpRequestMessage(HttpMethod.Get, "https://live.bilibili.com/5050");
                return new HttpResponseMessage(HttpStatusCode.OK)
                {
                    Content = new StringContent("", Encoding.UTF8, "text/html"),
                    RequestMessage = redirected,
                };
            }
            if (url.Contains("get_info?room_id=5050", StringComparison.Ordinal))
            {
                string liveJson = """{"code":0,"data":{"room_id":5050,"uid":123,"title":"Live Shortlink Test","live_status":1,"online":999,"area_name":"Games","keyframe":"https://i0.hdslb.com/kf.jpg"}}""";
                return new HttpResponseMessage(HttpStatusCode.OK) { Content = new StringContent(liveJson, Encoding.UTF8, "application/json"), RequestMessage = req };
            }
            return new HttpResponseMessage(HttpStatusCode.NotFound) { RequestMessage = req };
        });
        using var b23Reader = new LinkReaderService(new LinkReaderOptions(), b23Stub);
        var liveRes = await b23Reader.ParseAsync("https://bili2233.cn/live123");
        Assert.True(liveRes.Ok);
        Assert.Equal("Bilibili", liveRes.Site);
        Assert.Equal("Live Shortlink Test", liveRes.Title);
        Assert.Equal("https://live.bilibili.com/5050", liveRes.CanonicalUrl);
    }

    private sealed class StubHttpHandler(Func<HttpRequestMessage, HttpResponseMessage> responder) : HttpMessageHandler
    {
        protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken cancellationToken) =>
            Task.FromResult(responder(request));
    }
}
