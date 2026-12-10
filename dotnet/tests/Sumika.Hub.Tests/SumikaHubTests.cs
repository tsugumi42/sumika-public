using System.Net;
using System.Text;
using System.Text.Json;
using Sumika.Contracts;
using Sumika.Hub.Services;
using Sumika.Worker.AutoSource;
using Xunit;

namespace Sumika.Hub.Tests;

public sealed class SumikaHubTests
{
    [Fact]
    public async Task EventBus_FiltersByTopicAndStreamsToSubscribers()
    {
        var bus = new EventBus();
        using var sub = bus.Subscribe("qq.image", out var reader);

        bus.Publish("node.state", "hub", new { id = "n1" });
        bus.Publish(BusTopics.QqImageReady, "qq-bridge", new { hash = "abc" });

        using var cts = new CancellationTokenSource(TimeSpan.FromSeconds(2));
        var got = await reader.ReadAsync(cts.Token);
        Assert.Equal(BusTopics.QqImageReady, got.Topic);
        Assert.Equal("qq-bridge", got.Source);
        Assert.Single(bus.GetRecent("qq."));
        Assert.Equal(2, bus.GetRecent().Count);
    }

    [Fact]
    public async Task NodeSupervisor_RebuildsAndRestartsOneWorkerWithoutDisturbingSibling()
    {
        string tempDir = Path.Combine(Path.GetTempPath(), "sumika-hub-test-" + Guid.NewGuid().ToString("N"));
        Directory.CreateDirectory(tempDir);
        try
        {
            var cfg = new HubConfigStore("http://127.0.0.1:7730", dataDirOverride: tempDir, repoRootOverride: tempDir);
            var bus = new EventBus();
            using var sup = new NodeSupervisor(cfg, bus);

            // Two independent dummy long-running processes using system ping/powershell sleep-free wait.
            string cmd = OperatingSystem.IsWindows() ? "cmd.exe" : "/bin/sh";
            List<string> sleepArgs = OperatingSystem.IsWindows()
                ? ["/c", "ping -n 30 127.0.0.1 >nul"]
                : ["-c", "sleep 30"];
            List<string> failBuildArgs = OperatingSystem.IsWindows()
                ? ["/c", "exit 1"]
                : ["-c", "exit 1"];
            List<string> okBuildArgs = OperatingSystem.IsWindows()
                ? ["/c", "echo build-ok"]
                : ["-c", "echo build-ok"];

            await sup.StartAsync(CancellationToken.None);
            await sup.SaveAndReloadNodesAsync(new NodesDocument
            {
                Nodes =
                [
                    new NodeSpec
                    {
                        Id = "sibling-core",
                        Name = "Core",
                        Kind = "managed",
                        Group = "core",
                        Command = cmd,
                        Args = sleepArgs,
                        WorkingDirectory = tempDir,
                    },
                    new NodeSpec
                    {
                        Id = "worker-a",
                        Name = "Worker A",
                        Kind = "worker",
                        Group = "automation",
                        Command = cmd,
                        Args = sleepArgs,
                        BuildCommand = cmd,
                        BuildArgs = failBuildArgs,
                        WorkingDirectory = tempDir,
                    },
                ],
            }, CancellationToken.None);

            var s1 = await sup.StartNodeAsync("sibling-core", CancellationToken.None);
            var w1 = await sup.StartNodeAsync("worker-a", CancellationToken.None);
            Assert.True(s1.Running && s1.Pid is > 0);
            Assert.True(w1.Running && w1.Pid is > 0);

            // Failed rebuild must keep worker-a's existing PID alive and untouched.
            var failedBuild = await sup.RebuildAndRestartAsync("worker-a", CancellationToken.None);
            Assert.False(failedBuild.Ok);
            Assert.False(failedBuild.Restarted);
            var wAfterFail = sup.GetSnapshot("worker-a")!;
            Assert.True(wAfterFail.Running);
            Assert.Equal(w1.Pid, wAfterFail.Pid);

            // Switch worker-a to a succeeding build; restarting worker-a must replace ONLY worker-a's PID.
            var specs = sup.GetSpecs().Select(n => n.Id == "worker-a" ? n with { BuildArgs = okBuildArgs } : n).ToList();
            await sup.SaveAndReloadNodesAsync(new NodesDocument { Nodes = specs }, CancellationToken.None);

            var okBuild = await sup.RebuildAndRestartAsync("worker-a", CancellationToken.None);
            Assert.True(okBuild.Ok);
            Assert.True(okBuild.Restarted);

            var sAfter = sup.GetSnapshot("sibling-core")!;
            var wAfter = sup.GetSnapshot("worker-a")!;
            Assert.True(sAfter.Running);
            Assert.Equal(s1.Pid, sAfter.Pid);
            Assert.True(wAfter.Running);
            Assert.NotEqual(w1.Pid, wAfter.Pid);

            await sup.StopAsync(CancellationToken.None);
            Assert.False(sup.GetSnapshot("sibling-core")!.Running);
            Assert.False(sup.GetSnapshot("worker-a")!.Running);
        }
        finally
        {
            try { Directory.Delete(tempDir, recursive: true); } catch { }
        }
    }

    [Fact]
    public async Task AutoSource_SkipsBotOriginAndNonAnime_MatchesLocalAndOnline_AndRespectsAutoReply()
    {
        var extReplies = new List<ExtReplyRequest>();
        var handler = new StubHttpMessageHandler(req =>
        {
            string url = req.RequestUri!.ToString();
            if (url.Contains("/api/history/media"))
            {
                return new HttpResponseMessage(HttpStatusCode.OK)
                {
                    Content = new ByteArrayContent([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A]),
                };
            }
            if (url.EndsWith("/api/search", StringComparison.Ordinal))
            {
                string bodyStr = req.Content!.ReadAsStringAsync().GetAwaiter().GetResult();
                if (bodyStr.Contains("nonanimehash"))
                {
                    return JsonResp(new
                    {
                        query_sha256 = "nonanimehash",
                        pre_analysis = new { content_type = "not_painting", content_prob = 0.94 },
                    });
                }
                if (bodyStr.Contains("localhithash"))
                {
                    return JsonResp(new
                    {
                        query_sha256 = "localhithash",
                        pre_analysis = new { content_type = "painting", content_prob = 0.96 },
                        exact_local_work = new
                        {
                            illust_id = "12345678",
                            title = "星空",
                            artist_name = "TestArtist",
                            pixiv_url = "https://www.pixiv.net/artworks/12345678",
                            score = 0.985,
                        },
                    });
                }
                return JsonResp(new
                {
                    query_sha256 = "onlinehithash",
                    pre_analysis = new { content_type = "painting", content_prob = 0.92 },
                    auto_stashed_wild = true,
                    in_inbox = true,
                });
            }
            if (url.EndsWith("/api/search/lookup-online", StringComparison.Ordinal))
            {
                return JsonResp(new
                {
                    all_matches = new[]
                    {
                        new
                        {
                            platform = "danbooru",
                            visual_score = 0.89,
                            pixiv_url = "https://www.pixiv.net/artworks/87654321",
                            artist_name = "OnlineArtist",
                            title = "海边",
                        },
                    },
                });
            }
            if (url.EndsWith("/api/ext/reply", StringComparison.Ordinal))
            {
                Assert.Equal("ext", req.Headers.GetValues("X-Sumika-Client").First());
                string json = req.Content!.ReadAsStringAsync().GetAwaiter().GetResult();
                extReplies.Add(JsonSerializer.Deserialize<ExtReplyRequest>(json, SumikaJson.Options)!);
                return JsonResp(new { ok = true, result = new { accepted = true } });
            }
            return new HttpResponseMessage(HttpStatusCode.NotFound);
        });

        using var http = new HttpClient(handler);
        var now = new DateTimeOffset(2026, 12, 9, 14, 0, 0, TimeSpan.Zero);
        var proc = new AutoSourceProcessor(http, () => now);
        var cfg = new AutoSourceConfig
        {
            Enabled = true,
            AutoReply = true,
            ScopeMode = "whitelist",
            Conversations = ["qq:group:10001"],
            QqNodeBaseUrl = "http://127.0.0.1:7720",
            PixivMatcherBaseUrl = "http://127.0.0.1:8785",
            CooldownSec = 600,
        };

        // 1. Bot-originated image must be dropped (anti-loop).
        var botImg = MakeImg("qq:group:10001", "character", "localhithash1234567890");
        Assert.Null(await proc.ProcessAsync(botImg, cfg, CancellationToken.None));

        // 2. Non-whitelisted group must be ignored.
        var otherGroup = MakeImg("qq:group:99999", "human", "localhithash1234567890");
        Assert.Null(await proc.ProcessAsync(otherGroup, cfg, CancellationToken.None));

        // 3. Non-anime image skipped without replying.
        var nonAnime = MakeImg("qq:group:10001", "human", "nonanimehash1234567890");
        var rNonAnime = await proc.ProcessAsync(nonAnime, cfg, CancellationToken.None);
        Assert.Equal("skipped_non_anime", rNonAnime!.Outcome);
        Assert.False(rNonAnime.Replied);

        // 4. Local exact match sends reply with quote.
        var localHit = MakeImg("qq:group:10001", "human", "localhithash1234567890");
        var rLocal = await proc.ProcessAsync(localHit, cfg, CancellationToken.None);
        Assert.Equal("matched", rLocal!.Outcome);
        Assert.Equal("local_exact", rLocal.MatchSource);
        Assert.True(rLocal.Replied);
        Assert.Single(extReplies);
        Assert.Contains("https://www.pixiv.net/artworks/12345678", extReplies[0].Text);

        // 5. Same image within cooldown window is skipped.
        var dup = await proc.ProcessAsync(localHit, cfg, CancellationToken.None);
        Assert.Equal("skipped_cooldown", dup!.Outcome);

        // 6. Local miss -> online lookup hit -> replies when AutoReply=true.
        var onlineHit = MakeImg("qq:group:10001", "human", "onlinehithash123456789");
        var rOnline = await proc.ProcessAsync(onlineHit, cfg, CancellationToken.None);
        Assert.Equal("matched", rOnline!.Outcome);
        Assert.Equal("online:danbooru", rOnline.MatchSource);
        Assert.True(rOnline.Replied);
        Assert.Equal(2, extReplies.Count);

        // 7. Observe-only mode (AutoReply=false) finds match but does not send QQ reply.
        now = now.AddSeconds(700);
        var rObserve = await proc.ProcessAsync(localHit, cfg with { AutoReply = false }, CancellationToken.None);
        Assert.Equal("matched", rObserve!.Outcome);
        Assert.False(rObserve.Replied);
        Assert.Equal(2, extReplies.Count);
    }

    private static QqImageEventPayload MakeImg(string conv, string actorKind, string hashPrefix)
    {
        string hash = hashPrefix.PadRight(64, '0')[..64];
        return new QqImageEventPayload(
            Conversation: conv,
            Title: "测试群",
            Scene: "group",
            EventId: "ev-1",
            Seq: 42,
            CreatedAt: 1700000000000,
            ActorKind: actorKind,
            ActorId: "12345",
            SenderName: "Alice",
            Text: "",
            Hash: hash,
            Width: 800,
            Height: 600,
            Animated: false,
            Sticker: false,
            MediaUrl: $"http://127.0.0.1:7720/api/history/media?hash={hash}",
            ThumbUrl: $"http://127.0.0.1:7720/api/history/media?hash={hash}&tier=512");
    }

    private static HttpResponseMessage JsonResp(object obj) => new(HttpStatusCode.OK)
    {
        Content = new StringContent(JsonSerializer.Serialize(obj), Encoding.UTF8, "application/json"),
    };

    private sealed class StubHttpMessageHandler(Func<HttpRequestMessage, HttpResponseMessage> handler) : HttpMessageHandler
    {
        protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken cancellationToken) =>
            Task.FromResult(handler(request));
    }
}
