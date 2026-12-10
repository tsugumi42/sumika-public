using System.Text.RegularExpressions;
using SkiaSharp;
using Sumika.LinkReader;
using Sumika.QQ.OneBot;

namespace Sumika.QQ.Services;

public sealed record RecentImageItem(
    string Conversation,
    string Title,
    string Scene,
    string EventId,
    long Seq,
    long CreatedAt,
    string ActorKind,
    string ActorId,
    string SenderName,
    string Text,
    string Hash,
    int Width,
    int Height,
    bool Animated,
    bool Sticker,
    string Url,
    string ThumbUrl);

public sealed class RecentImageTracker
{
    private const int MaxEntries = 200;
    private static readonly Regex Hex64Regex = new("^[0-9a-f]{64}$", RegexOptions.Compiled);

    private readonly MediaCacheService _mediaCache;
    private readonly string? _diskCacheDir;
    private readonly object _lock = new();
    private readonly LinkedList<RecentImageItem> _items = new();
    private readonly HashSet<string> _seenKeys = new(StringComparer.Ordinal);

    public RecentImageTracker(MediaCacheService mediaCache, string? diskCacheDir)
    {
        _mediaCache = mediaCache;
        _diskCacheDir = diskCacheDir;
    }

    public async Task IngestAsync(OneBotMessageEvent ev, long seq, string ownerUin, CancellationToken ct)
    {
        if (ev.IsBackfill || ev.ImageUrls.Count == 0 || ev.UserId == ev.SelfId)
        {
            return;
        }

        string actorKind = !string.IsNullOrWhiteSpace(ownerUin)
            && string.Equals(ev.UserId.ToString(), ownerUin.Trim(), StringComparison.Ordinal)
                ? "owner"
                : "human";
        string conv = $"qq:{ev.ConversationKey}";
        string scene = string.Equals(ev.MessageType, "group", StringComparison.OrdinalIgnoreCase) ? "group" : "private";
        string title = ev.GroupId.HasValue ? $"群 {ev.GroupId.Value}" : ev.SenderName;
        string eventId = string.IsNullOrWhiteSpace(ev.EventId) ? $"ob:{ev.MessageId}" : ev.EventId;

        foreach (string rawUrl in ev.ImageUrls)
        {
            if (string.IsNullOrWhiteSpace(rawUrl) || !rawUrl.StartsWith("http", StringComparison.OrdinalIgnoreCase))
            {
                continue;
            }
            try
            {
                var media = await _mediaCache.FetchOrGetAsync(rawUrl, ct);
                if (media.Kind != "image" || media.Sha256.Length != 64)
                {
                    continue;
                }

                bool animated = string.Equals(media.ContentType, "image/gif", StringComparison.OrdinalIgnoreCase);
                int width = 0;
                int height = 0;
                try
                {
                    using var codec = SKCodec.Create(new MemoryStream(media.Bytes));
                    if (codec is not null)
                    {
                        width = codec.Info.Width;
                        height = codec.Info.Height;
                        if (codec.FrameCount > 1) animated = true;
                    }
                }
                catch { }

                string mediaPath = $"/api/media/{media.Sha256}";
                var item = new RecentImageItem(
                    Conversation: conv,
                    Title: title,
                    Scene: scene,
                    EventId: eventId,
                    Seq: seq,
                    CreatedAt: ev.OccurredAtMs > 0 ? ev.OccurredAtMs : ev.ReceivedAtMs,
                    ActorKind: actorKind,
                    ActorId: $"qq:{ev.UserId}",
                    SenderName: ev.SenderName,
                    Text: ev.PlainText,
                    Hash: media.Sha256,
                    Width: width,
                    Height: height,
                    Animated: animated,
                    Sticker: false,
                    Url: mediaPath,
                    ThumbUrl: mediaPath);

                AddItem(item);
            }
            catch
            {
                // Best-effort image ingestion; failures must never break message handling.
            }
        }
    }

    public List<RecentImageItem> GetRecent(int limit = 50)
    {
        int n = Math.Clamp(limit, 1, MaxEntries);
        lock (_lock)
        {
            return _items.Take(n).ToList();
        }
    }

    public bool TryResolveMedia(string hash, out byte[] bytes, out string contentType)
    {
        bytes = [];
        contentType = "application/octet-stream";
        if (string.IsNullOrWhiteSpace(hash) || !Hex64Regex.IsMatch(hash))
        {
            return false;
        }

        if (_mediaCache.TryGetByHash(hash, out var cached))
        {
            bytes = cached.Bytes;
            contentType = cached.ContentType;
            return true;
        }

        if (!string.IsNullOrWhiteSpace(_diskCacheDir) && Directory.Exists(_diskCacheDir))
        {
            string[] exts = [".webp", ".png", ".jpg", ".gif", ".bin"];
            foreach (string ext in exts)
            {
                string path = Path.Combine(_diskCacheDir, hash + ext);
                if (File.Exists(path))
                {
                    bytes = File.ReadAllBytes(path);
                    contentType = ext switch
                    {
                        ".webp" => "image/webp",
                        ".png" => "image/png",
                        ".jpg" => "image/jpeg",
                        ".gif" => "image/gif",
                        _ => "application/octet-stream",
                    };
                    return true;
                }
            }
        }

        return false;
    }

    private void AddItem(RecentImageItem item)
    {
        string key = $"{item.Conversation}|{item.EventId}|{item.Hash}";
        lock (_lock)
        {
            if (!_seenKeys.Add(key))
            {
                return;
            }
            _items.AddFirst(item);
            while (_items.Count > MaxEntries)
            {
                var last = _items.Last!;
                _items.RemoveLast();
                _seenKeys.Remove($"{last.Value.Conversation}|{last.Value.EventId}|{last.Value.Hash}");
            }
        }
    }
}
