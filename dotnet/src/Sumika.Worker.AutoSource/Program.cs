using System.Security.Cryptography;
using System.Text;
using System.Text.Json;
using Sumika.Contracts;
using Sumika.Worker.AutoSource;

string hubUrl = (Environment.GetEnvironmentVariable("SUMIKA_HUB_URL") ?? "http://127.0.0.1:7730").TrimEnd('/');
using var http = new HttpClient { Timeout = TimeSpan.FromSeconds(45) };
var processor = new AutoSourceProcessor(http);

// CLI single-file dry-run helper: dotnet run -- --once <imagePath>
if (args.Length >= 2 && args[0] == "--once")
{
    string path = args[1];
    byte[] bytes = await File.ReadAllBytesAsync(path);
    string sha = Convert.ToHexString(SHA256.HashData(bytes)).ToLowerInvariant();
    var cfg = await FetchConfigAsync(http, hubUrl, CancellationToken.None) ?? new AutoSourceConfig { Enabled = true, AutoReply = false };
    var fakeImg = new QqImageEventPayload(
        "qq:group:0", "CLI Test", "group", "cli-1", 0, DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        "owner", "0", "CLI", "", sha, 0, 0, false, false, "", "");
    var rec = await processor.EvaluateImageBytesAsync(fakeImg, bytes, cfg with { AutoReply = false }, null, CancellationToken.None);
    Console.WriteLine(JsonSerializer.Serialize(rec, SumikaJson.IndentedOptions));
    return;
}

using var shutdownCts = new CancellationTokenSource();
Console.CancelKeyPress += (_, e) => { e.Cancel = true; shutdownCts.Cancel(); };

Console.WriteLine($"[worker-autosource] 已启动，订阅总线：{hubUrl}/api/bus/events?topic={BusTopics.QqImageReady}");

using var sseClient = new HttpClient { Timeout = Timeout.InfiniteTimeSpan };
int backoffSec = 1;

while (!shutdownCts.IsCancellationRequested)
{
    try
    {
        using var req = new HttpRequestMessage(HttpMethod.Get, $"{hubUrl}/api/bus/events?topic={Uri.EscapeDataString(BusTopics.QqImageReady)}");
        using var resp = await sseClient.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, shutdownCts.Token);
        resp.EnsureSuccessStatusCode();
        backoffSec = 1;
        Console.WriteLine("[worker-autosource] 已连接到 Sumika Hub 事件总线，等待 qq.image.ready ...");

        await using var stream = await resp.Content.ReadAsStreamAsync(shutdownCts.Token);
        using var reader = new StreamReader(stream, Encoding.UTF8);

        string? currentEvent = null;
        while (!shutdownCts.IsCancellationRequested)
        {
            string? line = await reader.ReadLineAsync(shutdownCts.Token);
            if (line is null) break;
            if (line.StartsWith("event:", StringComparison.Ordinal))
            {
                currentEvent = line[6..].Trim();
                continue;
            }
            if (!line.StartsWith("data:", StringComparison.Ordinal) || currentEvent != "event")
            {
                continue;
            }
            string rawJson = line[5..].Trim();
            if (rawJson.Length == 0) continue;

            try
            {
                var busEv = JsonSerializer.Deserialize<BusEvent>(rawJson, SumikaJson.Options);
                if (busEv is null || !string.Equals(busEv.Topic, BusTopics.QqImageReady, StringComparison.OrdinalIgnoreCase))
                {
                    continue;
                }
                var img = busEv.Payload.Deserialize<QqImageEventPayload>(SumikaJson.Options);
                if (img is null) continue;

                var cfg = await FetchConfigAsync(http, hubUrl, shutdownCts.Token);
                if (cfg is null) continue;

                var result = await processor.ProcessAsync(img, cfg, shutdownCts.Token);
                if (result is not null)
                {
                    Console.WriteLine($"[worker-autosource] {result.Conversation} #{result.Seq} -> {result.Outcome} ({result.Note})");
                    await PublishResultAsync(http, hubUrl, result, shutdownCts.Token);
                }
            }
            catch (Exception ex)
            {
                Console.Error.WriteLine($"[worker-autosource] 处理图片事件异常：{ex.Message}");
            }
        }
    }
    catch (OperationCanceledException) when (shutdownCts.IsCancellationRequested)
    {
        break;
    }
    catch (Exception ex)
    {
        Console.Error.WriteLine($"[worker-autosource] 总线连接断开：{ex.Message}，{backoffSec}s 后重连...");
        try { await Task.Delay(TimeSpan.FromSeconds(backoffSec), shutdownCts.Token); }
        catch (OperationCanceledException) { break; }
        backoffSec = Math.Min(backoffSec * 2, 15);
    }
}

Console.WriteLine("[worker-autosource] 已退出");

static async Task<AutoSourceConfig?> FetchConfigAsync(HttpClient http, string hubUrl, CancellationToken ct)
{
    try
    {
        using var resp = await http.GetAsync($"{hubUrl}/api/autosource/config", ct);
        if (!resp.IsSuccessStatusCode) return null;
        using var doc = JsonDocument.Parse(await resp.Content.ReadAsStringAsync(ct));
        if (doc.RootElement.TryGetProperty("config", out var cfgEl))
        {
            return cfgEl.Deserialize<AutoSourceConfig>(SumikaJson.Options);
        }
    }
    catch { }
    return null;
}

static async Task PublishResultAsync(HttpClient http, string hubUrl, AutoSourceResultRecord rec, CancellationToken ct)
{
    try
    {
        var pub = new BusPublishRequest(
            Topic: BusTopics.AutoSourceResult,
            Source: "worker-autosource",
            Payload: JsonSerializer.SerializeToElement(rec, SumikaJson.Options));
        using var req = new HttpRequestMessage(HttpMethod.Post, $"{hubUrl}/api/bus/publish");
        req.Headers.Add("X-Sumika-Client", "worker");
        req.Content = new StringContent(JsonSerializer.Serialize(pub, SumikaJson.Options), Encoding.UTF8, "application/json");
        using var resp = await http.SendAsync(req, ct);
        _ = resp.IsSuccessStatusCode;
    }
    catch { }
}
