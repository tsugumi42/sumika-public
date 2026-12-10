using System.Collections.Concurrent;
using System.Globalization;
using System.Net;
using System.Text;
using SkiaSharp;

namespace Sumika.LinkReader;

/// <summary>
/// Fetches and caches 72x72 PNG Twemoji sprites from the community-maintained jdecked/twemoji repository.
/// </summary>
public sealed class TwemojiCache : IDisposable
{
    private const string CdnTemplate = "https://cdn.jsdelivr.net/gh/jdecked/twemoji@latest/assets/72x72/{0}.png";

    private readonly string? _cacheDir;
    private readonly HttpClient _http;
    private readonly bool _ownsHttp;
    private readonly ConcurrentDictionary<string, byte[]?> _mem = new(StringComparer.OrdinalIgnoreCase);

    public TwemojiCache(string? cacheDir = null, string? proxyUrl = null, HttpMessageHandler? handler = null)
    {
        _cacheDir = string.IsNullOrWhiteSpace(cacheDir) ? null : Path.GetFullPath(cacheDir);
        if (_cacheDir is not null)
        {
            Directory.CreateDirectory(_cacheDir);
        }

        if (handler is not null)
        {
            _http = new HttpClient(handler, disposeHandler: false) { Timeout = TimeSpan.FromSeconds(5) };
            _ownsHttp = true;
        }
        else
        {
            var sockets = new SocketsHttpHandler { AutomaticDecompression = DecompressionMethods.GZip | DecompressionMethods.Deflate };
            if (!string.IsNullOrWhiteSpace(proxyUrl))
            {
                sockets.Proxy = new WebProxy(proxyUrl);
                sockets.UseProxy = true;
            }
            _http = new HttpClient(sockets, disposeHandler: true) { Timeout = TimeSpan.FromSeconds(5) };
            _ownsHttp = true;
        }
    }

    public static bool IsEmojiGrapheme(string grapheme)
    {
        if (string.IsNullOrEmpty(grapheme)) return false;
        foreach (Rune r in grapheme.EnumerateRunes())
        {
            int cp = r.Value;
            if ((cp >= 0x1F300 && cp <= 0x1FAFF)
                || (cp >= 0x2600 && cp <= 0x27BF)
                || (cp >= 0x1F1E6 && cp <= 0x1F1FF)
                || cp == 0x200D
                || cp == 0xFE0F)
            {
                return true;
            }
        }
        return false;
    }

    public static string ToTwemojiCodePoint(string grapheme, bool stripFe0f)
    {
        var parts = new List<string>(4);
        foreach (Rune r in grapheme.EnumerateRunes())
        {
            if (stripFe0f && r.Value == 0xFE0F) continue;
            parts.Add(r.Value.ToString("x"));
        }
        return string.Join("-", parts);
    }

    public SKBitmap? TryGetBitmap(string grapheme)
    {
        if (!IsEmojiGrapheme(grapheme)) return null;
        string key = ToTwemojiCodePoint(grapheme, stripFe0f: true);
        if (string.IsNullOrEmpty(key)) return null;

        byte[]? bytes = _mem.GetOrAdd(key, k => LoadOrFetchBytes(grapheme, k));
        if (bytes is null || bytes.Length == 0) return null;
        try
        {
            return SKBitmap.Decode(bytes);
        }
        catch
        {
            return null;
        }
    }

    private byte[]? LoadOrFetchBytes(string grapheme, string strippedKey)
    {
        string? diskPath = _cacheDir is not null ? Path.Combine(_cacheDir, $"{strippedKey}.png") : null;
        if (diskPath is not null && File.Exists(diskPath))
        {
            try { return File.ReadAllBytes(diskPath); } catch { }
        }

        // Try stripped fe0f first (Twemoji convention), then full sequence if ZWJ present.
        string[] candidates = grapheme.Contains('\u200D')
            ? [ToTwemojiCodePoint(grapheme, stripFe0f: false), strippedKey]
            : [strippedKey, ToTwemojiCodePoint(grapheme, stripFe0f: false)];

        foreach (string code in candidates.Distinct(StringComparer.Ordinal))
        {
            if (string.IsNullOrWhiteSpace(code)) continue;
            try
            {
                using var resp = _http.GetAsync(string.Format(CdnTemplate, code)).GetAwaiter().GetResult();
                if (!resp.IsSuccessStatusCode) continue;
                byte[] data = resp.Content.ReadAsByteArrayAsync().GetAwaiter().GetResult();
                if (data.Length < 8 || data[0] != 0x89 || data[1] != 0x50) continue;

                if (diskPath is not null)
                {
                    try
                    {
                        string tmp = $"{diskPath}.{Guid.NewGuid():N}.tmp";
                        File.WriteAllBytes(tmp, data);
                        File.Move(tmp, diskPath, overwrite: true);
                    }
                    catch { }
                }
                return data;
            }
            catch
            {
                // Best-effort network fetch; never fail card rendering if offline.
            }
        }

        return null;
    }

    public void Dispose()
    {
        if (_ownsHttp)
        {
            _http.Dispose();
        }
    }
}
