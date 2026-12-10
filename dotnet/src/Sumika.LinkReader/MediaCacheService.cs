using System.Collections.Concurrent;
using System.Net;
using System.Security.Cryptography;

namespace Sumika.LinkReader;

public sealed record CachedMedia
{
    public string Url { get; init; } = "";
    public string Sha256 { get; init; } = "";
    public string ContentType { get; init; } = "application/octet-stream";
    public string Kind { get; init; } = "binary"; // "image" | "video" | "binary"
    public byte[] Bytes { get; init; } = [];
    public string? DiskPath { get; init; }
    public bool FromCache { get; init; }
    public long FetchedAtMs { get; init; }
}

public sealed record MediaCacheOptions
{
    public TimeSpan Ttl { get; init; } = TimeSpan.FromSeconds(120);
    public int MaxItemBytes { get; init; } = 25 * 1024 * 1024;
    public long MaxMemoryBytes { get; init; } = 128 * 1024 * 1024;
    public TimeSpan RequestTimeout { get; init; } = TimeSpan.FromSeconds(25);
    public string? DiskCacheDir { get; init; }
    public string? ProxyUrl { get; init; }
    public bool AllowLoopbackForTesting { get; init; }
}

public sealed class MediaCacheService : IDisposable
{
    private sealed record CacheEntry(CachedMedia Media, DateTimeOffset ExpiresAt);

    private readonly MediaCacheOptions _options;
    private readonly HttpClient _http;
    private readonly bool _ownsHttp;
    private readonly ConcurrentDictionary<string, CacheEntry> _byUrl = new(StringComparer.OrdinalIgnoreCase);
    private readonly ConcurrentDictionary<string, CacheEntry> _byHash = new(StringComparer.OrdinalIgnoreCase);
    private long _currentMemoryBytes;

    public MediaCacheService(MediaCacheOptions? options = null, HttpMessageHandler? handler = null)
    {
        _options = options ?? new MediaCacheOptions();
        if (!string.IsNullOrWhiteSpace(_options.DiskCacheDir))
        {
            Directory.CreateDirectory(_options.DiskCacheDir);
        }

        if (handler is not null)
        {
            _http = new HttpClient(handler, disposeHandler: false) { Timeout = _options.RequestTimeout };
            _ownsHttp = true;
        }
        else
        {
            var sockets = new SocketsHttpHandler
            {
                AutomaticDecompression = DecompressionMethods.GZip | DecompressionMethods.Deflate | DecompressionMethods.Brotli,
                AllowAutoRedirect = true,
                MaxAutomaticRedirections = 5,
            };
            if (!string.IsNullOrWhiteSpace(_options.ProxyUrl))
            {
                sockets.Proxy = new WebProxy(_options.ProxyUrl);
                sockets.UseProxy = true;
            }
            _http = new HttpClient(sockets, disposeHandler: true) { Timeout = _options.RequestTimeout };
            _ownsHttp = true;
        }
        _http.DefaultRequestHeaders.UserAgent.ParseAdd("SumikaMediaCache/1.0");
    }

    public bool TryGetByHash(string sha256, out CachedMedia media)
    {
        media = default!;
        if (_byHash.TryGetValue(sha256, out var entry) && entry.ExpiresAt > DateTimeOffset.UtcNow)
        {
            media = entry.Media with { FromCache = true };
            return true;
        }
        return false;
    }

    public async Task<CachedMedia> FetchOrGetAsync(string rawUrl, CancellationToken ct = default)
    {
        if (!UrlExtractor.TryNormalizeUrl(rawUrl, out string canonical) || !Uri.TryCreate(canonical, UriKind.Absolute, out var uri))
        {
            throw new ArgumentException("invalid media url", nameof(rawUrl));
        }

        if (!UrlExtractor.IsSafePublicTarget(uri, _options.AllowLoopbackForTesting, out string? reason))
        {
            throw new InvalidOperationException(reason ?? "blocked media target");
        }

        if (_byUrl.TryGetValue(canonical, out var existing) && existing.ExpiresAt > DateTimeOffset.UtcNow)
        {
            return existing.Media with { FromCache = true };
        }

        using var req = new HttpRequestMessage(HttpMethod.Get, uri);
        ApplySiteHeaders(req, uri);

        using var resp = await _http.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct);
        resp.EnsureSuccessStatusCode();

        if (resp.Content.Headers.ContentLength is long len && len > _options.MaxItemBytes)
        {
            throw new InvalidOperationException($"media exceeds size limit ({len} > {_options.MaxItemBytes})");
        }

        byte[] bytes = await ReadBoundedBytesAsync(resp.Content, _options.MaxItemBytes, ct);
        string sha256 = Convert.ToHexStringLower(SHA256.HashData(bytes));
        string contentType = resp.Content.Headers.ContentType?.MediaType ?? InferContentType(uri.AbsolutePath);
        string kind = InferKind(contentType, uri.AbsolutePath);
        string? diskPath = PersistToDiskIfConfigured(sha256, contentType, bytes);

        var media = new CachedMedia
        {
            Url = canonical,
            Sha256 = sha256,
            ContentType = contentType,
            Kind = kind,
            Bytes = bytes,
            DiskPath = diskPath,
            FromCache = false,
            FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };

        var expiresAt = DateTimeOffset.UtcNow + (_options.Ttl > TimeSpan.Zero ? _options.Ttl : TimeSpan.FromSeconds(120));
        var entry = new CacheEntry(media, expiresAt);

        EvictIfNeeded(bytes.Length);
        _byUrl[canonical] = entry;
        _byHash[sha256] = entry;
        Interlocked.Add(ref _currentMemoryBytes, bytes.Length);

        return media;
    }

    private string? PersistToDiskIfConfigured(string sha256, string contentType, byte[] bytes)
    {
        if (string.IsNullOrWhiteSpace(_options.DiskCacheDir))
        {
            return null;
        }
        try
        {
            string ext = contentType switch
            {
                "image/png" => ".png",
                "image/jpeg" => ".jpg",
                "image/webp" => ".webp",
                "image/gif" => ".gif",
                "video/mp4" => ".mp4",
                "video/webm" => ".webm",
                _ => ".bin",
            };
            string path = Path.Combine(_options.DiskCacheDir, $"{sha256}{ext}");
            if (!File.Exists(path))
            {
                string tmp = $"{path}.{Guid.NewGuid():N}.tmp";
                File.WriteAllBytes(tmp, bytes);
                File.Move(tmp, path, overwrite: true);
            }
            return path;
        }
        catch
        {
            return null;
        }
    }

    private void EvictIfNeeded(int incomingBytes)
    {
        var now = DateTimeOffset.UtcNow;
        foreach (var kv in _byUrl)
        {
            if (kv.Value.ExpiresAt <= now && _byUrl.TryRemove(kv.Key, out var removed))
            {
                _byHash.TryRemove(removed.Media.Sha256, out _);
                Interlocked.Add(ref _currentMemoryBytes, -removed.Media.Bytes.Length);
            }
        }

        if (Interlocked.Read(ref _currentMemoryBytes) + incomingBytes <= _options.MaxMemoryBytes)
        {
            return;
        }

        foreach (var kv in _byUrl.OrderBy(x => x.Value.ExpiresAt).ToList())
        {
            if (_byUrl.TryRemove(kv.Key, out var removed))
            {
                _byHash.TryRemove(removed.Media.Sha256, out _);
                Interlocked.Add(ref _currentMemoryBytes, -removed.Media.Bytes.Length);
                if (Interlocked.Read(ref _currentMemoryBytes) + incomingBytes <= _options.MaxMemoryBytes)
                {
                    break;
                }
            }
        }
    }

    private static void ApplySiteHeaders(HttpRequestMessage req, Uri uri)
    {
        string h = uri.Host.ToLowerInvariant();
        if (h.EndsWith("pximg.net", StringComparison.Ordinal))
        {
            req.Headers.Referrer = new Uri("https://www.pixiv.net/");
        }
        else if (h.EndsWith("hdslb.com", StringComparison.Ordinal))
        {
            req.Headers.Referrer = new Uri("https://www.bilibili.com/");
        }
    }

    private static async Task<byte[]> ReadBoundedBytesAsync(HttpContent content, int maxBytes, CancellationToken ct)
    {
        await using var stream = await content.ReadAsStreamAsync(ct);
        using var ms = new MemoryStream();
        var buf = new byte[32 * 1024];
        int total = 0;
        while (true)
        {
            int read = await stream.ReadAsync(buf, ct);
            if (read <= 0) break;
            total += read;
            if (total > maxBytes)
            {
                throw new InvalidOperationException($"media stream exceeded limit ({maxBytes} bytes)");
            }
            ms.Write(buf, 0, read);
        }
        return ms.ToArray();
    }

    private static string InferContentType(string path)
    {
        string ext = Path.GetExtension(path).ToLowerInvariant();
        return ext switch
        {
            ".png" => "image/png",
            ".jpg" or ".jpeg" => "image/jpeg",
            ".webp" => "image/webp",
            ".gif" => "image/gif",
            ".mp4" => "video/mp4",
            ".webm" => "video/webm",
            _ => "application/octet-stream",
        };
    }

    private static string InferKind(string contentType, string path)
    {
        if (contentType.StartsWith("image/", StringComparison.OrdinalIgnoreCase)) return "image";
        if (contentType.StartsWith("video/", StringComparison.OrdinalIgnoreCase)) return "video";
        string ext = Path.GetExtension(path).ToLowerInvariant();
        if (ext is ".png" or ".jpg" or ".jpeg" or ".webp" or ".gif") return "image";
        if (ext is ".mp4" or ".webm" or ".mov") return "video";
        return "binary";
    }

    public void Dispose()
    {
        if (_ownsHttp)
        {
            _http.Dispose();
        }
    }
}
