using System.Collections.Concurrent;

namespace Sumika.LinkReader;

public sealed class LinkCache
{
    private sealed record Entry(LinkParseResult Result, DateTimeOffset ExpiresAt);

    private readonly ConcurrentDictionary<string, Entry> _entries = new(StringComparer.OrdinalIgnoreCase);
    private readonly TimeSpan _ttl;
    private readonly int _maxEntries;

    public LinkCache(TimeSpan ttl, int maxEntries = 256)
    {
        _ttl = ttl > TimeSpan.Zero ? ttl : TimeSpan.FromSeconds(60);
        _maxEntries = Math.Max(16, maxEntries);
    }

    public bool TryGet(string canonicalUrl, out LinkParseResult result)
    {
        result = default!;
        if (_entries.TryGetValue(canonicalUrl, out var entry))
        {
            if (entry.ExpiresAt > DateTimeOffset.UtcNow)
            {
                result = entry.Result with { FromCache = true };
                return true;
            }
            _entries.TryRemove(canonicalUrl, out _);
        }
        return false;
    }

    public void Set(string canonicalUrl, LinkParseResult result)
    {
        if (!result.Ok)
        {
            return;
        }

        if (_entries.Count >= _maxEntries)
        {
            Prune();
        }

        _entries[canonicalUrl] = new Entry(result with { FromCache = false }, DateTimeOffset.UtcNow + _ttl);
    }

    private void Prune()
    {
        var now = DateTimeOffset.UtcNow;
        foreach (var kv in _entries)
        {
            if (kv.Value.ExpiresAt <= now)
            {
                _entries.TryRemove(kv.Key, out _);
            }
        }

        if (_entries.Count >= _maxEntries)
        {
            foreach (var key in _entries.OrderBy(k => k.Value.ExpiresAt).Take(_maxEntries / 4).Select(k => k.Key).ToList())
            {
                _entries.TryRemove(key, out _);
            }
        }
    }
}
