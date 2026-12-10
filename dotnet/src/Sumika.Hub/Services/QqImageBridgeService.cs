using System.Text.Json;
using Sumika.Contracts;

namespace Sumika.Hub.Services;

/// <summary>
/// Polls the configured QQ gateway node's /api/history/images/recent endpoint and emits
/// deduplicated, human-originated qq.image.ready events onto Sumika.Hub's EventBus.
/// Uses a bounded (conversation, eventId, hash) seen-set instead of a single global seq
/// because seq is per-conversation and mediafetch backfills hashes asynchronously.
/// </summary>
public sealed class QqImageBridgeService : BackgroundService
{
    private const int MaxSeenKeys = 5000;

    private readonly HubConfigStore _config;
    private readonly EventBus _bus;
    private readonly HttpClient _http;
    private readonly HashSet<string> _seen = new(StringComparer.Ordinal);
    private readonly Queue<string> _seenOrder = new();
    private bool _primed;

    public QqImageBridgeService(HubConfigStore config, EventBus bus)
    {
        _config = config;
        _bus = bus;
        _http = new HttpClient { Timeout = TimeSpan.FromSeconds(4) };
    }

    public override void Dispose()
    {
        _http.Dispose();
        base.Dispose();
    }

    protected override async Task ExecuteAsync(CancellationToken stoppingToken)
    {
        LoadSeenFromDisk();
        using var timer = new PeriodicTimer(TimeSpan.FromSeconds(2));
        while (await timer.WaitForNextTickAsync(stoppingToken))
        {
            try
            {
                await PollOnceAsync(stoppingToken);
            }
            catch (OperationCanceledException) when (stoppingToken.IsCancellationRequested)
            {
                break;
            }
            catch
            {
                // QQ node may be offline or restarting; keep polling silently.
            }
        }
    }

    private async Task PollOnceAsync(CancellationToken ct)
    {
        var cfg = _config.LoadAutoSourceConfig();
        string baseUrl = cfg.QqNodeBaseUrl.TrimEnd('/');
        if (!HubConfigStore.IsLoopbackUrl(baseUrl))
        {
            return;
        }

        using var resp = await _http.GetAsync($"{baseUrl}/api/history/images/recent?limit=50", ct);
        if (!resp.IsSuccessStatusCode)
        {
            return;
        }
        using var doc = await JsonDocument.ParseAsync(await resp.Content.ReadAsStreamAsync(ct), cancellationToken: ct);
        if (!doc.RootElement.TryGetProperty("images", out var imgs) || imgs.ValueKind != JsonValueKind.Array)
        {
            return;
        }

        var items = new List<QqImageEventPayload>();
        foreach (var el in imgs.EnumerateArray())
        {
            string conv = GetStr(el, "conversation");
            string eventId = GetStr(el, "eventId");
            string hash = GetStr(el, "hash");
            string actorKind = GetStr(el, "actorKind");
            if (conv.Length == 0 || eventId.Length == 0 || hash.Length != 64)
            {
                continue;
            }
            // Anti-loop invariant: only human/owner images may enter automation pipelines.
            if (!string.Equals(actorKind, "human", StringComparison.OrdinalIgnoreCase)
                && !string.Equals(actorKind, "owner", StringComparison.OrdinalIgnoreCase))
            {
                continue;
            }
            string rawUrl = GetStr(el, "url");
            string rawThumb = GetStr(el, "thumbUrl");
            items.Add(new QqImageEventPayload(
                Conversation: conv,
                Title: GetStr(el, "title"),
                Scene: GetStr(el, "scene"),
                EventId: eventId,
                Seq: GetLong(el, "seq"),
                CreatedAt: GetLong(el, "createdAt"),
                ActorKind: actorKind,
                ActorId: GetStr(el, "actorId"),
                SenderName: GetStr(el, "senderName"),
                Text: GetStr(el, "text"),
                Hash: hash,
                Width: GetInt(el, "width"),
                Height: GetInt(el, "height"),
                Animated: GetBool(el, "animated"),
                Sticker: GetBool(el, "sticker"),
                MediaUrl: rawUrl.StartsWith('/') ? baseUrl + rawUrl : rawUrl,
                ThumbUrl: rawThumb.StartsWith('/') ? baseUrl + rawThumb : rawThumb));
        }

        // Cold-start safety: seed currently existing history images on first poll without firing replies for old history.
        if (!_primed)
        {
            _primed = true;
            bool added = false;
            foreach (var it in items)
            {
                if (TrackSeen(MakeKey(it))) added = true;
            }
            if (added) SaveSeenToDisk();
            return;
        }

        // Emit oldest-first among newly arrived images.
        items.Reverse();
        bool changed = false;
        foreach (var it in items)
        {
            string key = MakeKey(it);
            if (!TrackSeen(key))
            {
                continue;
            }
            changed = true;
            _bus.Publish(BusTopics.QqImageReady, "qq-bridge", it);
        }
        if (changed)
        {
            SaveSeenToDisk();
        }
    }

    private static string MakeKey(QqImageEventPayload it) => $"{it.Conversation}|{it.EventId}|{it.Hash}";

    private bool TrackSeen(string key)
    {
        if (!_seen.Add(key))
        {
            return false;
        }
        _seenOrder.Enqueue(key);
        while (_seenOrder.Count > MaxSeenKeys)
        {
            string old = _seenOrder.Dequeue();
            _seen.Remove(old);
        }
        return true;
    }

    private void LoadSeenFromDisk()
    {
        try
        {
            if (!File.Exists(_config.SeenImagesFilePath)) return;
            var list = JsonSerializer.Deserialize<List<string>>(File.ReadAllText(_config.SeenImagesFilePath), SumikaJson.Options);
            if (list is null) return;
            foreach (string k in list.TakeLast(MaxSeenKeys))
            {
                if (_seen.Add(k)) _seenOrder.Enqueue(k);
            }
        }
        catch { }
    }

    private void SaveSeenToDisk()
    {
        try
        {
            string tmp = _config.SeenImagesFilePath + ".tmp";
            File.WriteAllText(tmp, JsonSerializer.Serialize(_seenOrder.ToList(), SumikaJson.Options));
            File.Move(tmp, _config.SeenImagesFilePath, overwrite: true);
        }
        catch { }
    }

    private static string GetStr(JsonElement el, string prop) =>
        el.TryGetProperty(prop, out var v) && v.ValueKind == JsonValueKind.String ? (v.GetString() ?? "") : "";
    private static long GetLong(JsonElement el, string prop) =>
        el.TryGetProperty(prop, out var v) && v.TryGetInt64(out var n) ? n : 0;
    private static int GetInt(JsonElement el, string prop) =>
        el.TryGetProperty(prop, out var v) && v.TryGetInt32(out var n) ? n : 0;
    private static bool GetBool(JsonElement el, string prop) =>
        el.TryGetProperty(prop, out var v) && (v.ValueKind == JsonValueKind.True || v.ValueKind == JsonValueKind.False) && v.GetBoolean();
}
