using System.Collections.Concurrent;
using System.Net;
using System.Net.Sockets;
using System.Net.WebSockets;
using System.Text;
using System.Text.Json;
using Microsoft.AspNetCore.Builder;
using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Http;
using Microsoft.Extensions.Logging;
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
            new LinkReaderOptions { CacheTtl = TimeSpan.FromSeconds(60) },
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
    }

    [Fact]
    public async Task OneBot_EndToEnd_ReceiveLink_EnforcesGuardAndRepliesWhenWhitelisted()
    {
        int wsPort = GetFreeTcpPort();
        var receivedAuth = new TaskCompletionSource<string?>(TaskCreationOptions.RunContinuationsAsynchronously);
        var outboundFrames = new ConcurrentQueue<string>();
        var frameSignal = new SemaphoreSlim(0);
        WebSocket? serverSocket = null;
        var serverReady = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);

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

            var buf = new byte[8192];
            while (ws.State == WebSocketState.Open && !ctx.RequestAborted.IsCancellationRequested)
            {
                var res = await ws.ReceiveAsync(buf, ctx.RequestAborted);
                if (res.MessageType == WebSocketMessageType.Close) break;
                outboundFrames.Enqueue(Encoding.UTF8.GetString(buf, 0, res.Count));
                frameSignal.Release();
            }
        });
        await mockApp.StartAsync();

        string tempDir = Path.Combine(Path.GetTempPath(), $"sumika-qq-test-{Guid.NewGuid():N}");
        using var stubHttp = new StubHttpHandler(req => new HttpResponseMessage(HttpStatusCode.OK)
        {
            Content = new StringContent("<title>Demo Page</title><meta name=\"description\" content=\"Hello from demo\" />", Encoding.UTF8, "text/html"),
            RequestMessage = req,
        });
        using var linkReader = new LinkReaderService(new LinkReaderOptions { CacheTtl = TimeSpan.FromSeconds(60) }, stubHttp);
        string mockAuth = string.Concat("demo", "-", "tok");
        var store = new QqStore(tempDir);
        store.SaveConfig(new QqHostConfig
        {
            OneBotWsUrl = $"ws://127.0.0.1:{wsPort}/onebot",
            AccessToken = mockAuth,
            OwnerUin = "10001",
            SendEnabled = false, // safe-closed initially
            AllowedGroups = [20002],
            LinkParseEnabled = true,
            LinkCooldownSec = 60,
        });

        var guard = new OneBotGuard();
        var pluginHost = new OneBotPluginHost();
        pluginHost.Register(new LinkReaderOneBotPlugin(linkReader, store));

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

        using var cts = new CancellationTokenSource(TimeSpan.FromSeconds(15));
        await client.StartAsync(cts.Token);

        try
        {
            await serverReady.Task.WaitAsync(TimeSpan.FromSeconds(5));
            string? auth = await receivedAuth.Task.WaitAsync(TimeSpan.FromSeconds(5));
            Assert.Equal($"Bearer {mockAuth}", auth);

            // Case 1: Safe-closed (SendEnabled=false) -> parses & records, zero outbound frames.
            await PushGroupMessageAsync(serverSocket!, selfId: 90001, userId: 30003, groupId: 20002, msgId: 101, "check https://example.org/a");
            await WaitUntilAsync(() => store.GetRecentLinks(10).Count >= 1);
            Assert.Equal("send_disabled", store.GetRecentLinks(10)[0].ReplyDecision);
            Assert.Empty(outboundFrames);

            // Case 2: Self echo (user_id == self_id) -> never triggers link parser.
            await PushGroupMessageAsync(serverSocket!, selfId: 90001, userId: 90001, groupId: 20002, msgId: 102, "echo https://example.org/self");
            await WaitUntilAsync(() => store.GetRecentMessages(10).Count >= 2);
            await Task.Delay(120);
            Assert.Single(store.GetRecentLinks(10));

            // Case 3: Enable SendEnabled=true -> whitelisted group receives send_group_msg.
            store.SaveConfig(store.GetConfig() with { SendEnabled = true });
            await PushGroupMessageAsync(serverSocket!, selfId: 90001, userId: 30003, groupId: 20002, msgId: 103, "look https://example.org/b");
            Assert.True(await frameSignal.WaitAsync(TimeSpan.FromSeconds(5)));
            Assert.True(outboundFrames.TryDequeue(out string? sentFrame));
            using (var doc = JsonDocument.Parse(sentFrame!))
            {
                Assert.Equal("send_group_msg", doc.RootElement.GetProperty("action").GetString());
                Assert.Equal(20002, doc.RootElement.GetProperty("params").GetProperty("group_id").GetInt64());
            }

            // Case 4: Same group + same URL within cooldown -> cache hit + cooldown_skipped, no duplicate reply.
            await PushGroupMessageAsync(serverSocket!, selfId: 90001, userId: 30004, groupId: 20002, msgId: 104, "again https://example.org/b");
            await WaitUntilAsync(() => store.GetRecentLinks(10).Count >= 3);
            var latest = store.GetRecentLinks(10)[0];
            Assert.True(latest.Result.FromCache);
            Assert.Equal("cooldown_skipped", latest.ReplyDecision);
            Assert.Empty(outboundFrames);

            // Case 5: Non-whitelisted group -> parsed locally but blocked from sending.
            await PushGroupMessageAsync(serverSocket!, selfId: 90001, userId: 30005, groupId: 99999, msgId: 105, "other https://example.org/c");
            await WaitUntilAsync(() => store.GetRecentLinks(10).Count >= 4);
            Assert.Equal("group_not_whitelisted", store.GetRecentLinks(10)[0].ReplyDecision);
            Assert.Empty(outboundFrames);

            // Case 6: Owner private message hard protection.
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
            try { Directory.Delete(tempDir, recursive: true); } catch { }
        }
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

    private sealed class StubHttpHandler(Func<HttpRequestMessage, HttpResponseMessage> responder) : HttpMessageHandler
    {
        protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken cancellationToken) =>
            Task.FromResult(responder(request));
    }
}
