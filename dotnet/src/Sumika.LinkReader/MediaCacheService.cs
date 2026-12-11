using System.Collections.Concurrent;
using System.Diagnostics;
using System.Net;
using System.Security.Cryptography;
using SkiaSharp;

namespace Sumika.LinkReader;

public sealed record DiskCacheStats(int FileCount, long TotalBytes);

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
    public long MaxDiskBytes { get; init; } = 256L * 1024 * 1024;
    public TimeSpan DiskTtl { get; init; } = TimeSpan.FromHours(24);
    public bool PersistVideosToDisk { get; init; } = false;
    public bool TranscodeImagesToWebpOnDisk { get; init; } = true;
    public int WebpQuality { get; init; } = 82;
    public int MaxDiskImageDimension { get; init; } = 1600;
    public int MaxLongImageShortEdge { get; init; } = 1280;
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
    private readonly object _diskLock = new();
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
            TouchDiskFile(existing.Media.DiskPath);
            return existing.Media with { FromCache = true };
        }

        HttpResponseMessage? resp = null;
        for (int attempt = 0; attempt < 2; attempt++)
        {
            using var req = new HttpRequestMessage(HttpMethod.Get, uri);
            ApplySiteHeaders(req, uri);
            try
            {
                resp = await _http.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct);
                if ((int)resp.StatusCode >= 500 && attempt == 0)
                {
                    resp.Dispose();
                    resp = null;
                    await Task.Delay(350, ct);
                    continue;
                }
                break;
            }
            catch (HttpRequestException) when (attempt == 0 && !ct.IsCancellationRequested)
            {
                await Task.Delay(350, ct);
            }
            catch (TaskCanceledException) when (attempt == 0 && !ct.IsCancellationRequested)
            {
                await Task.Delay(350, ct);
            }
        }

        using var finalResp = resp ?? throw new HttpRequestException("media fetch failed after retry");
        finalResp.EnsureSuccessStatusCode();

        if (finalResp.Content.Headers.ContentLength is long len && len > _options.MaxItemBytes)
        {
            throw new InvalidOperationException($"media exceeds size limit ({len} > {_options.MaxItemBytes})");
        }

        byte[] bytes = await ReadBoundedBytesAsync(finalResp.Content, _options.MaxItemBytes, ct);
        string sha256 = Convert.ToHexStringLower(SHA256.HashData(bytes));
        string contentType = finalResp.Content.Headers.ContentType?.MediaType ?? InferContentType(uri.AbsolutePath);
        string kind = InferKind(contentType, uri.AbsolutePath);
        string? diskPath = PersistToDiskIfConfigured(sha256, kind, contentType, bytes);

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

    public DiskCacheStats GetDiskCacheStats()
    {
        if (string.IsNullOrWhiteSpace(_options.DiskCacheDir) || !Directory.Exists(_options.DiskCacheDir))
        {
            return new DiskCacheStats(0, 0);
        }
        lock (_diskLock)
        {
            int count = 0;
            long total = 0;
            foreach (string file in Directory.EnumerateFiles(_options.DiskCacheDir))
            {
                if (file.EndsWith(".tmp", StringComparison.OrdinalIgnoreCase)) continue;
                try
                {
                    var fi = new FileInfo(file);
                    count++;
                    total += fi.Length;
                }
                catch { }
            }
            return new DiskCacheStats(count, total);
        }
    }

    public int PruneDiskCache()
    {
        if (string.IsNullOrWhiteSpace(_options.DiskCacheDir) || !Directory.Exists(_options.DiskCacheDir))
        {
            return 0;
        }

        lock (_diskLock)
        {
            return PruneDiskCacheLocked();
        }
    }

    private string? PersistToDiskIfConfigured(string sha256, string kind, string contentType, byte[] bytes)
    {
        if (string.IsNullOrWhiteSpace(_options.DiskCacheDir))
        {
            return null;
        }
        if (kind == "video" && !_options.PersistVideosToDisk)
        {
            return null;
        }
        try
        {
            byte[] payload = bytes;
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

            if (kind == "image"
                && _options.TranscodeImagesToWebpOnDisk
                && !string.Equals(contentType, "image/gif", StringComparison.OrdinalIgnoreCase)
                && TryTranscodeToWebp(bytes, _options.MaxDiskImageDimension, _options.MaxLongImageShortEdge, _options.WebpQuality, out byte[] webpBytes)
                && webpBytes.Length < bytes.Length)
            {
                payload = webpBytes;
                ext = ".webp";
            }

            if (_options.MaxDiskBytes > 0 && payload.Length > _options.MaxDiskBytes)
            {
                return null;
            }

            string path = Path.Combine(_options.DiskCacheDir, $"{sha256}{ext}");
            lock (_diskLock)
            {
                if (!File.Exists(path))
                {
                    string tmp = $"{path}.{Guid.NewGuid():N}.tmp";
                    File.WriteAllBytes(tmp, payload);
                    File.Move(tmp, path, overwrite: true);
                }
                else
                {
                    try { File.SetLastWriteTimeUtc(path, DateTime.UtcNow); } catch { }
                }

                PruneDiskCacheLocked(keepPath: path);
            }
            return path;
        }
        catch
        {
            return null;
        }
    }

    private int PruneDiskCacheLocked(string? keepPath = null)
    {
        if (string.IsNullOrWhiteSpace(_options.DiskCacheDir) || !Directory.Exists(_options.DiskCacheDir))
        {
            return 0;
        }

        int removed = 0;
        DateTime cutoffUtc = _options.DiskTtl > TimeSpan.Zero
            ? DateTime.UtcNow - _options.DiskTtl
            : DateTime.MinValue;

        var entries = new List<FileInfo>();
        long totalBytes = 0;

        foreach (string file in Directory.EnumerateFiles(_options.DiskCacheDir))
        {
            if (file.EndsWith(".tmp", StringComparison.OrdinalIgnoreCase)) continue;
            try
            {
                var fi = new FileInfo(file);
                bool isKeep = !string.IsNullOrWhiteSpace(keepPath)
                    && string.Equals(fi.FullName, Path.GetFullPath(keepPath), StringComparison.OrdinalIgnoreCase);
                if (!isKeep && cutoffUtc > DateTime.MinValue && fi.LastWriteTimeUtc < cutoffUtc)
                {
                    fi.Delete();
                    removed++;
                    continue;
                }
                entries.Add(fi);
                totalBytes += fi.Length;
            }
            catch { }
        }

        if (_options.MaxDiskBytes > 0 && totalBytes > _options.MaxDiskBytes)
        {
            entries.Sort((a, b) => a.LastWriteTimeUtc.CompareTo(b.LastWriteTimeUtc));
            foreach (var fi in entries)
            {
                if (totalBytes <= _options.MaxDiskBytes) break;
                if (!string.IsNullOrWhiteSpace(keepPath)
                    && string.Equals(fi.FullName, Path.GetFullPath(keepPath), StringComparison.OrdinalIgnoreCase))
                {
                    continue;
                }
                try
                {
                    long len = fi.Length;
                    fi.Delete();
                    totalBytes -= len;
                    removed++;
                }
                catch { }
            }
        }

        return removed;
    }

    private static void TouchDiskFile(string? path)
    {
        if (string.IsNullOrWhiteSpace(path)) return;
        try
        {
            if (File.Exists(path))
            {
                File.SetLastWriteTimeUtc(path, DateTime.UtcNow);
            }
        }
        catch { }
    }

    /// <summary>
    /// Normalizes outbound images for QQ/OneBot reliability without degrading standard high-res photos:
    /// - Keeps standard JPEG/PNG/GIF untouched up to 40 MB (zero quality loss; large files use file:/// transport).
    /// - Only re-encodes WebP/AVIF/non-standard formats (or &gt;40 MB extreme files) to standard 8-bit sRGB JPEG.
    /// </summary>
    public static byte[] PrepareImageForQq(byte[] sourceBytes, int maxBytes = 40_000_000)
    {
        if (sourceBytes.Length == 0) return sourceBytes;

        bool isGif = sourceBytes.Length >= 6 && sourceBytes[0] == 0x47 && sourceBytes[1] == 0x49 && sourceBytes[2] == 0x46;
        bool isJpeg = sourceBytes.Length >= 3 && sourceBytes[0] == 0xFF && sourceBytes[1] == 0xD8 && sourceBytes[2] == 0xFF;
        bool isPng = sourceBytes.Length >= 8 && sourceBytes[0] == 0x89 && sourceBytes[1] == 0x50 && sourceBytes[2] == 0x4E && sourceBytes[3] == 0x47;

        // Standard formats within size ceiling pass through untouched (preserve full original quality).
        if ((isGif || isJpeg || isPng) && sourceBytes.Length <= maxBytes)
        {
            return sourceBytes;
        }

        try
        {
            using var bitmap = SKBitmap.Decode(sourceBytes);
            if (bitmap is null || bitmap.Width <= 0 || bitmap.Height <= 0)
            {
                return sourceBytes;
            }

            using var surface = SKSurface.Create(new SKImageInfo(bitmap.Width, bitmap.Height, SKColorType.Rgba8888, SKAlphaType.Opaque));
            var canvas = surface.Canvas;
            canvas.Clear(SKColors.White);
            using var srcImg = SKImage.FromBitmap(bitmap);
            canvas.DrawImage(srcImg, new SKRect(0, 0, bitmap.Width, bitmap.Height), new SKSamplingOptions(SKFilterMode.Linear, SKMipmapMode.Linear));
            using var flatImg = surface.Snapshot();

            foreach (int quality in new[] { 92, 85, 76 })
            {
                using var encoded = flatImg.Encode(SKEncodedImageFormat.Jpeg, quality);
                if (encoded is null) continue;
                byte[] jpeg = encoded.ToArray();
                if (jpeg.Length <= maxBytes || quality == 76)
                {
                    return jpeg;
                }
            }
        }
        catch
        {
            // Fall back to original bytes if decoding fails.
        }

        return sourceBytes;
    }

    private static bool TryTranscodeToWebp(byte[] sourceBytes, int maxDimension, int maxLongImageShortEdge, int quality, out byte[] webpBytes)
    {
        const int WebpHardMaxEdge = 16383;
        webpBytes = [];
        try
        {
            using var bitmap = SKBitmap.Decode(sourceBytes);
            if (bitmap is null || bitmap.Width <= 0 || bitmap.Height <= 0)
            {
                return false;
            }

            SKBitmap target = bitmap;
            SKBitmap? resized = null;
            try
            {
                int longest = Math.Max(bitmap.Width, bitmap.Height);
                int shortest = Math.Min(bitmap.Width, bitmap.Height);
                double aspect = shortest > 0 ? (double)longest / shortest : 1.0;

                double scale = 1.0;
                if (aspect > 2.5)
                {
                    // Long screenshot / strip image: preserve short-edge readability instead of crushing width.
                    if (maxLongImageShortEdge > 0 && shortest > maxLongImageShortEdge)
                    {
                        scale = Math.Min(scale, (double)maxLongImageShortEdge / shortest);
                    }
                }
                else if (maxDimension > 0 && longest > maxDimension)
                {
                    scale = Math.Min(scale, (double)maxDimension / longest);
                }

                // WebP format hard limit is 16383x16383.
                if (longest * scale > WebpHardMaxEdge)
                {
                    scale = Math.Min(scale, (double)WebpHardMaxEdge / longest);
                }

                if (scale < 0.999)
                {
                    int w = Math.Max(1, (int)Math.Round(bitmap.Width * scale));
                    int h = Math.Max(1, (int)Math.Round(bitmap.Height * scale));
                    resized = bitmap.Resize(new SKImageInfo(w, h, bitmap.ColorType, bitmap.AlphaType), new SKSamplingOptions(SKFilterMode.Linear, SKMipmapMode.Linear));
                    if (resized is not null)
                    {
                        target = resized;
                    }
                }

                using var image = SKImage.FromBitmap(target);
                using var encoded = image.Encode(SKEncodedImageFormat.Webp, Math.Clamp(quality, 40, 100));
                if (encoded is null)
                {
                    return false;
                }
                webpBytes = encoded.ToArray();
                return webpBytes.Length > 0;
            }
            finally
            {
                resized?.Dispose();
            }
        }
        catch
        {
            return false;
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

    public static byte[]? ReencodeCleanForQq(byte[] rawBytes)
    {
        if (rawBytes is not { Length: > 16 }) return null;
        // Skip animated GIFs to avoid freezing animation frames.
        if (rawBytes[0] == 0x47 && rawBytes[1] == 0x49 && rawBytes[2] == 0x46 && rawBytes[3] == 0x38) return null;
        try
        {
            using var src = SKBitmap.Decode(rawBytes);
            if (src is null || src.Width <= 0 || src.Height <= 0) return null;

            bool isPng = rawBytes[0] == 0x89 && rawBytes[1] == 0x50 && rawBytes[2] == 0x4E && rawBytes[3] == 0x47;
            bool preserveAlpha = isPng && src.AlphaType != SKAlphaType.Opaque;
            var info = new SKImageInfo(src.Width, src.Height, SKColorType.Rgba8888, SKAlphaType.Premul);
            using var surface = SKSurface.Create(info);
            if (surface is null) return null;

            var canvas = surface.Canvas;
            canvas.Clear(preserveAlpha ? SKColors.Transparent : SKColors.White);
            using var srcImg = SKImage.FromBitmap(src);
            canvas.DrawImage(srcImg, 0, 0, new SKSamplingOptions(SKFilterMode.Linear));

            using var img = surface.Snapshot();
            using var encoded = preserveAlpha
                ? img.Encode(SKEncodedImageFormat.Png, 90)
                : img.Encode(SKEncodedImageFormat.Jpeg, 92);
            return encoded?.ToArray();
        }
        catch
        {
            return null;
        }
    }

    public static byte[]? Rotate180(byte[] rawBytes)
    {
        if (rawBytes is not { Length: > 16 }) return null;
        // Skip animated GIFs to avoid freezing animation frames.
        if (rawBytes[0] == 0x47 && rawBytes[1] == 0x49 && rawBytes[2] == 0x46 && rawBytes[3] == 0x38) return null;
        try
        {
            using var src = SKBitmap.Decode(rawBytes);
            if (src is null || src.Width <= 0 || src.Height <= 0) return null;

            bool isPng = rawBytes[0] == 0x89 && rawBytes[1] == 0x50 && rawBytes[2] == 0x4E && rawBytes[3] == 0x47;
            var info = new SKImageInfo(src.Width, src.Height, SKColorType.Rgba8888, SKAlphaType.Premul);
            using var surface = SKSurface.Create(info);
            if (surface is null) return null;

            var canvas = surface.Canvas;
            canvas.Clear(SKColors.Transparent);
            canvas.Translate(src.Width, src.Height);
            canvas.RotateDegrees(180f);
            using var srcImg = SKImage.FromBitmap(src);
            canvas.DrawImage(srcImg, 0, 0, new SKSamplingOptions(SKFilterMode.Linear));

            using var img = surface.Snapshot();
            using var encoded = isPng
                ? img.Encode(SKEncodedImageFormat.Png, 90)
                : img.Encode(SKEncodedImageFormat.Jpeg, 92);
            return encoded?.ToArray();
        }
        catch
        {
            return null;
        }
    }

    /// <summary>
    /// Converts a looping MP4 clip (e.g. X/Twitter GIF) to an optimized animated GIF using a single-pass
    /// ffmpeg palettegen/paletteuse pipeline with diff-rectangle compression and adaptive size fallback.
    /// Returns null if ffmpeg is unavailable or output exceeds maxBytes.
    /// </summary>
    public async Task<byte[]?> TryConvertMp4ToGifAsync(byte[] mp4Bytes, int maxBytes = 15 * 1024 * 1024, CancellationToken ct = default)
    {
        if (mp4Bytes is not { Length: > 64 }) return null;
        if (mp4Bytes[0] == 0x47 && mp4Bytes[1] == 0x49 && mp4Bytes[2] == 0x46 && mp4Bytes[3] == 0x38) return mp4Bytes;

        string hash = Convert.ToHexString(SHA256.HashData(mp4Bytes)).ToLowerInvariant();
        string? cachedPath = !string.IsNullOrWhiteSpace(_options.DiskCacheDir)
            ? Path.Combine(_options.DiskCacheDir, $"gif_{hash[..24]}.gif")
            : null;
        if (cachedPath is not null && File.Exists(cachedPath))
        {
            try
            {
                byte[] hit = await File.ReadAllBytesAsync(cachedPath, ct);
                if (hit.Length > 16 && hit.Length <= maxBytes) return hit;
            }
            catch { }
        }

        string tempDir = Path.Combine(Path.GetTempPath(), $"sumika-gif-{Guid.NewGuid():N}");
        Directory.CreateDirectory(tempDir);
        string inPath = Path.Combine(tempDir, "in.mp4");
        string outPath = Path.Combine(tempDir, "out.gif");
        try
        {
            await File.WriteAllBytesAsync(inPath, mp4Bytes, ct);

            // Pass 1: crisp 15fps, <=480px width (never upscales small GIFs), 192-color diff palette + rectangle diff mode.
            byte[]? gif = await RunFfmpegGifPassAsync(inPath, outPath, fps: 15, maxWidth: 480, maxColors: 192, ct);
            if (gif is { Length: > 8 * 1024 * 1024 })
            {
                // Pass 2: tighter budget for long/high-res animations to keep QQ upload snappy.
                byte[]? smaller = await RunFfmpegGifPassAsync(inPath, outPath, fps: 12, maxWidth: 360, maxColors: 128, ct);
                if (smaller is { Length: > 16 } && smaller.Length < gif.Length)
                {
                    gif = smaller;
                }
            }

            if (gif is not { Length: > 16 } || gif.Length > maxBytes) return null;

            if (cachedPath is not null)
            {
                try
                {
                    Directory.CreateDirectory(Path.GetDirectoryName(cachedPath)!);
                    await File.WriteAllBytesAsync(cachedPath, gif, ct);
                }
                catch { }
            }
            return gif;
        }
        finally
        {
            try { Directory.Delete(tempDir, recursive: true); } catch { }
        }
    }

    private static async Task<byte[]?> RunFfmpegGifPassAsync(string inPath, string outPath, int fps, int maxWidth, int maxColors, CancellationToken ct)
    {
        try
        {
            if (File.Exists(outPath)) File.Delete(outPath);
            string filter = $"fps={fps},scale='min({maxWidth},iw)':-1:flags=lanczos,split[s0][s1];[s0]palettegen=max_colors={maxColors}:stats_mode=diff[p];[s1][p]paletteuse=dither=sierra2_4a:diff_mode=rectangle";
            var psi = new ProcessStartInfo
            {
                FileName = "ffmpeg",
                RedirectStandardOutput = true,
                RedirectStandardError = true,
                UseShellExecute = false,
                CreateNoWindow = true,
            };
            psi.ArgumentList.Add("-y");
            psi.ArgumentList.Add("-hide_banner");
            psi.ArgumentList.Add("-loglevel");
            psi.ArgumentList.Add("error");
            psi.ArgumentList.Add("-i");
            psi.ArgumentList.Add(inPath);
            psi.ArgumentList.Add("-an");
            psi.ArgumentList.Add("-sn");
            psi.ArgumentList.Add("-dn");
            psi.ArgumentList.Add("-filter_complex");
            psi.ArgumentList.Add(filter);
            psi.ArgumentList.Add("-loop");
            psi.ArgumentList.Add("0");
            psi.ArgumentList.Add("-f");
            psi.ArgumentList.Add("gif");
            psi.ArgumentList.Add(outPath);

            using var proc = Process.Start(psi);
            if (proc is null) return null;

            using var timeoutCts = CancellationTokenSource.CreateLinkedTokenSource(ct);
            timeoutCts.CancelAfter(TimeSpan.FromSeconds(15));
            Task<string> stderrTask = proc.StandardError.ReadToEndAsync(timeoutCts.Token);
            try
            {
                await proc.WaitForExitAsync(timeoutCts.Token);
            }
            catch
            {
                try { proc.Kill(entireProcessTree: true); } catch { }
                return null;
            }
            try { await stderrTask; } catch { }

            if (proc.ExitCode != 0 || !File.Exists(outPath)) return null;
            return await File.ReadAllBytesAsync(outPath, ct);
        }
        catch
        {
            return null;
        }
    }

    public void Dispose()
    {
        if (_ownsHttp)
        {
            _http.Dispose();
        }
    }
}
