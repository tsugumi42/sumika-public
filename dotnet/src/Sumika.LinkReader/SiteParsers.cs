using System.Net;
using System.Text;
using System.Text.Json;
using System.Text.RegularExpressions;

namespace Sumika.LinkReader;

public interface ILinkSiteParser
{
    string SiteName { get; }
    bool CanHandle(Uri uri);
    Task<LinkParseResult?> ParseAsync(Uri uri, HttpClient http, LinkReaderOptions options, CancellationToken ct);
}

public sealed partial class XTwitterSiteParser : ILinkSiteParser
{
    public string SiteName => "X";

    [GeneratedRegex(@"^/(?<user>[A-Za-z0-9_]+)/status/(?<id>\d+)", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex StatusPathRegex();

    public bool CanHandle(Uri uri)
    {
        string h = uri.Host.ToLowerInvariant();
        return h is "x.com" or "www.x.com" or "twitter.com" or "www.twitter.com" or "mobile.twitter.com" or "fxtwitter.com" or "vxtwitter.com";
    }

    public async Task<LinkParseResult?> ParseAsync(Uri uri, HttpClient http, LinkReaderOptions options, CancellationToken ct)
    {
        var m = StatusPathRegex().Match(uri.AbsolutePath);
        if (!m.Success)
        {
            return null;
        }

        string user = m.Groups["user"].Value;
        string id = m.Groups["id"].Value;
        string apiUrl = $"https://api.fxtwitter.com/{user}/status/{id}";

        using var req = new HttpRequestMessage(HttpMethod.Get, apiUrl);
        req.Headers.TryAddWithoutValidation("Accept", "application/json");
        using var resp = await http.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct);
        if (!resp.IsSuccessStatusCode)
        {
            return null;
        }

        string json = await LinkHttpHelper.ReadBoundedStringAsync(resp.Content, options.MaxResponseBytes, ct);
        using var doc = JsonDocument.Parse(json);
        if (!doc.RootElement.TryGetProperty("tweet", out var tweet) || tweet.ValueKind != JsonValueKind.Object)
        {
            return null;
        }

        string authorName = "";
        string screenName = user;
        if (tweet.TryGetProperty("author", out var author) && author.ValueKind == JsonValueKind.Object)
        {
            if (author.TryGetProperty("name", out var n)) authorName = n.GetString() ?? "";
            if (author.TryGetProperty("screen_name", out var sn) && !string.IsNullOrWhiteSpace(sn.GetString()))
            {
                screenName = sn.GetString()!;
            }
        }

        string text = tweet.TryGetProperty("text", out var t) ? (t.GetString() ?? "") : "";
        var images = new List<string>();
        var videos = new List<string>();
        if (tweet.TryGetProperty("media", out var media)
            && media.ValueKind == JsonValueKind.Object)
        {
            if (media.TryGetProperty("photos", out var photos) && photos.ValueKind == JsonValueKind.Array)
            {
                foreach (var p in photos.EnumerateArray())
                {
                    if (p.TryGetProperty("url", out var u) && !string.IsNullOrWhiteSpace(u.GetString()))
                    {
                        images.Add(u.GetString()!);
                    }
                }
            }
            if (media.TryGetProperty("videos", out var vids) && vids.ValueKind == JsonValueKind.Array)
            {
                foreach (var v in vids.EnumerateArray())
                {
                    if (v.TryGetProperty("url", out var u) && !string.IsNullOrWhiteSpace(u.GetString()))
                    {
                        videos.Add(u.GetString()!);
                    }
                    if (v.TryGetProperty("thumbnail_url", out var th) && !string.IsNullOrWhiteSpace(th.GetString()))
                    {
                        images.Add(th.GetString()!);
                    }
                }
            }
        }

        string displayAuthor = string.IsNullOrWhiteSpace(authorName) ? $"@{screenName}" : $"{authorName} (@{screenName})";
        return new LinkParseResult
        {
            Ok = true,
            InputUrl = uri.AbsoluteUri,
            CanonicalUrl = $"https://x.com/{screenName}/status/{id}",
            Site = SiteName,
            Author = displayAuthor,
            Summary = LinkHttpHelper.Truncate(text, options.MaxSummaryChars),
            ImageUrls = images,
            VideoUrls = videos,
            FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };
    }
}

public sealed partial class BilibiliSiteParser : ILinkSiteParser
{
    public string SiteName => "Bilibili";

    [GeneratedRegex(@"/(?<bvid>BV[0-9A-Za-z]{10})", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex BvidRegex();

    public bool CanHandle(Uri uri)
    {
        string h = uri.Host.ToLowerInvariant();
        return h is "www.bilibili.com" or "bilibili.com" or "m.bilibili.com";
    }

    public async Task<LinkParseResult?> ParseAsync(Uri uri, HttpClient http, LinkReaderOptions options, CancellationToken ct)
    {
        var m = BvidRegex().Match(uri.AbsolutePath);
        if (!m.Success)
        {
            return null;
        }

        string bvid = m.Groups["bvid"].Value;
        string apiUrl = $"https://api.bilibili.com/x/web-interface/view?bvid={Uri.EscapeDataString(bvid)}";
        using var resp = await http.GetAsync(apiUrl, HttpCompletionOption.ResponseHeadersRead, ct);
        if (!resp.IsSuccessStatusCode)
        {
            return null;
        }

        string json = await LinkHttpHelper.ReadBoundedStringAsync(resp.Content, options.MaxResponseBytes, ct);
        using var doc = JsonDocument.Parse(json);
        if (!doc.RootElement.TryGetProperty("data", out var data) || data.ValueKind != JsonValueKind.Object)
        {
            return null;
        }

        string title = data.TryGetProperty("title", out var t) ? (t.GetString() ?? "") : "";
        string desc = data.TryGetProperty("desc", out var d) ? (d.GetString() ?? "") : "";
        string pic = data.TryGetProperty("pic", out var p) ? (p.GetString() ?? "") : "";
        string owner = "";
        if (data.TryGetProperty("owner", out var o) && o.ValueKind == JsonValueKind.Object && o.TryGetProperty("name", out var n))
        {
            owner = n.GetString() ?? "";
        }

        var images = new List<string>();
        if (!string.IsNullOrWhiteSpace(pic))
        {
            images.Add(pic.StartsWith("//", StringComparison.Ordinal) ? $"https:{pic}" : pic);
        }

        return new LinkParseResult
        {
            Ok = true,
            InputUrl = uri.AbsoluteUri,
            CanonicalUrl = $"https://www.bilibili.com/video/{bvid}",
            Site = SiteName,
            Title = title.Trim(),
            Author = owner.Trim(),
            Summary = LinkHttpHelper.Truncate(desc, options.MaxSummaryChars),
            ImageUrls = images,
            FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };
    }
}

public sealed class B23ShortLinkParser : ILinkSiteParser
{
    private readonly BilibiliSiteParser _bili = new();

    public string SiteName => "Bilibili";

    public bool CanHandle(Uri uri)
    {
        string h = uri.Host.ToLowerInvariant();
        return h is "b23.tv" or "bili2233.cn";
    }

    public async Task<LinkParseResult?> ParseAsync(Uri uri, HttpClient http, LinkReaderOptions options, CancellationToken ct)
    {
        using var req = new HttpRequestMessage(HttpMethod.Get, uri);
        using var resp = await http.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct);
        Uri? finalUri = resp.RequestMessage?.RequestUri;
        if (finalUri is null || string.Equals(finalUri.Host, uri.Host, StringComparison.OrdinalIgnoreCase))
        {
            return null;
        }
        if (!UrlExtractor.IsSafePublicTarget(finalUri, options.AllowLoopbackForTesting, out _))
        {
            return null;
        }
        if (_bili.CanHandle(finalUri))
        {
            return await _bili.ParseAsync(finalUri, http, options, ct);
        }
        return null;
    }
}

public sealed partial class PixivSiteParser : ILinkSiteParser
{
    public string SiteName => "Pixiv";

    [GeneratedRegex(@"/(?:en/)?artworks/(?<id>\d+)", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex ArtworkRegex();

    public bool CanHandle(Uri uri)
    {
        string h = uri.Host.ToLowerInvariant();
        return h is "www.pixiv.net" or "pixiv.net";
    }

    public async Task<LinkParseResult?> ParseAsync(Uri uri, HttpClient http, LinkReaderOptions options, CancellationToken ct)
    {
        var m = ArtworkRegex().Match(uri.AbsolutePath);
        if (!m.Success)
        {
            return null;
        }

        string id = m.Groups["id"].Value;
        string apiUrl = $"https://www.pixiv.net/ajax/illust/{id}";
        using var req = new HttpRequestMessage(HttpMethod.Get, apiUrl);
        req.Headers.Referrer = new Uri($"https://www.pixiv.net/artworks/{id}");
        req.Headers.TryAddWithoutValidation("Accept", "application/json");

        using var resp = await http.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct);
        if (!resp.IsSuccessStatusCode)
        {
            return null;
        }

        string json = await LinkHttpHelper.ReadBoundedStringAsync(resp.Content, options.MaxResponseBytes, ct);
        using var doc = JsonDocument.Parse(json);
        if (!doc.RootElement.TryGetProperty("body", out var body) || body.ValueKind != JsonValueKind.Object)
        {
            return null;
        }

        string title = body.TryGetProperty("illustTitle", out var t) ? (t.GetString() ?? "") : "";
        string author = body.TryGetProperty("userName", out var u) ? (u.GetString() ?? "") : "";
        string desc = body.TryGetProperty("description", out var d) ? (d.GetString() ?? "") : "";
        desc = Regex.Replace(WebUtility.HtmlDecode(desc), @"<[^>]+>", " ").Trim();

        var images = new List<string>();
        if (body.TryGetProperty("urls", out var urls) && urls.ValueKind == JsonValueKind.Object)
        {
            foreach (string key in new[] { "regular", "original", "small" })
            {
                if (urls.TryGetProperty(key, out var img) && !string.IsNullOrWhiteSpace(img.GetString()))
                {
                    images.Add(img.GetString()!);
                    break;
                }
            }
        }

        var tags = new List<string>();
        if (body.TryGetProperty("tags", out var tagsObj)
            && tagsObj.ValueKind == JsonValueKind.Object
            && tagsObj.TryGetProperty("tags", out var tagArr)
            && tagArr.ValueKind == JsonValueKind.Array)
        {
            foreach (var item in tagArr.EnumerateArray().Take(8))
            {
                if (item.TryGetProperty("tag", out var tg) && !string.IsNullOrWhiteSpace(tg.GetString()))
                {
                    tags.Add(tg.GetString()!);
                }
            }
        }

        return new LinkParseResult
        {
            Ok = true,
            InputUrl = uri.AbsoluteUri,
            CanonicalUrl = $"https://www.pixiv.net/artworks/{id}",
            Site = SiteName,
            Title = title.Trim(),
            Author = author.Trim(),
            Summary = LinkHttpHelper.Truncate(desc, options.MaxSummaryChars),
            ImageUrls = images,
            Tags = tags,
            FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };
    }
}

public sealed partial class BoothSiteParser : ILinkSiteParser
{
    public string SiteName => "BOOTH";

    [GeneratedRegex(@"/(?:[a-z]{2}/)?items/(?<id>\d+)", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex ItemRegex();

    public bool CanHandle(Uri uri)
    {
        string h = uri.Host.ToLowerInvariant();
        return h == "booth.pm" || h.EndsWith(".booth.pm", StringComparison.OrdinalIgnoreCase);
    }

    public async Task<LinkParseResult?> ParseAsync(Uri uri, HttpClient http, LinkReaderOptions options, CancellationToken ct)
    {
        var m = ItemRegex().Match(uri.AbsolutePath);
        if (!m.Success)
        {
            return null;
        }

        string id = m.Groups["id"].Value;
        string jsonUrl = $"https://booth.pm/ja/items/{id}.json";
        using var resp = await http.GetAsync(jsonUrl, HttpCompletionOption.ResponseHeadersRead, ct);
        if (!resp.IsSuccessStatusCode)
        {
            return null;
        }

        string json = await LinkHttpHelper.ReadBoundedStringAsync(resp.Content, options.MaxResponseBytes, ct);
        using var doc = JsonDocument.Parse(json);
        var root = doc.RootElement;
        if (root.ValueKind != JsonValueKind.Object)
        {
            return null;
        }

        string title = root.TryGetProperty("name", out var n) ? (n.GetString() ?? "") : "";
        string desc = root.TryGetProperty("description", out var d) ? (d.GetString() ?? "") : "";
        string price = root.TryGetProperty("price", out var pr) ? (pr.GetString() ?? "") : "";
        string shop = "";
        if (root.TryGetProperty("shop", out var s) && s.ValueKind == JsonValueKind.Object && s.TryGetProperty("name", out var sn))
        {
            shop = sn.GetString() ?? "";
        }

        var images = new List<string>();
        if (root.TryGetProperty("images", out var imgs) && imgs.ValueKind == JsonValueKind.Array)
        {
            foreach (var img in imgs.EnumerateArray().Take(4))
            {
                if (img.TryGetProperty("original", out var orig) && !string.IsNullOrWhiteSpace(orig.GetString()))
                {
                    images.Add(orig.GetString()!);
                }
            }
        }

        string summaryText = string.IsNullOrWhiteSpace(price) ? desc : $"{price} · {desc}";
        return new LinkParseResult
        {
            Ok = true,
            InputUrl = uri.AbsoluteUri,
            CanonicalUrl = $"https://booth.pm/ja/items/{id}",
            Site = SiteName,
            Title = title.Trim(),
            Author = shop.Trim(),
            Summary = LinkHttpHelper.Truncate(summaryText, options.MaxSummaryChars),
            ImageUrls = images,
            FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };
    }
}

public sealed partial class GenericHtmlSiteParser : ILinkSiteParser
{
    public string SiteName => "Web";

    [GeneratedRegex(@"<title[^>]*>(?<val>.*?)</title>", RegexOptions.IgnoreCase | RegexOptions.Singleline | RegexOptions.Compiled)]
    private static partial Regex TitleRegex();

    [GeneratedRegex(@"<meta\s+[^>]*?(?:property|name)\s*=\s*[""'](?<key>og:title|og:description|og:image|description|twitter:title|twitter:description|twitter:image)[""'][^>]*?content\s*=\s*[""'](?<val>[^""']*)[""'][^>]*?>", RegexOptions.IgnoreCase | RegexOptions.Singleline | RegexOptions.Compiled)]
    private static partial Regex MetaKeyFirstRegex();

    [GeneratedRegex(@"<meta\s+[^>]*?content\s*=\s*[""'](?<val>[^""']*)[""'][^>]*?(?:property|name)\s*=\s*[""'](?<key>og:title|og:description|og:image|description|twitter:title|twitter:description|twitter:image)[""'][^>]*?>", RegexOptions.IgnoreCase | RegexOptions.Singleline | RegexOptions.Compiled)]
    private static partial Regex MetaContentFirstRegex();

    public bool CanHandle(Uri uri) => true;

    public async Task<LinkParseResult?> ParseAsync(Uri uri, HttpClient http, LinkReaderOptions options, CancellationToken ct)
    {
        using var req = new HttpRequestMessage(HttpMethod.Get, uri);
        req.Headers.TryAddWithoutValidation("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.5");

        using var resp = await http.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct);
        if (!resp.IsSuccessStatusCode)
        {
            return new LinkParseResult
            {
                Ok = false,
                InputUrl = uri.AbsoluteUri,
                CanonicalUrl = uri.AbsoluteUri,
                Site = uri.Host,
                Error = $"HTTP {(int)resp.StatusCode}",
                FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
            };
        }

        string html = await LinkHttpHelper.ReadBoundedStringAsync(resp.Content, options.MaxResponseBytes, ct);
        var meta = new Dictionary<string, string>(StringComparer.OrdinalIgnoreCase);

        foreach (Match m in MetaKeyFirstRegex().Matches(html))
        {
            meta.TryAdd(m.Groups["key"].Value, WebUtility.HtmlDecode(m.Groups["val"].Value).Trim());
        }
        foreach (Match m in MetaContentFirstRegex().Matches(html))
        {
            meta.TryAdd(m.Groups["key"].Value, WebUtility.HtmlDecode(m.Groups["val"].Value).Trim());
        }

        string title = FirstNonEmpty(
            meta.GetValueOrDefault("og:title"),
            meta.GetValueOrDefault("twitter:title"),
            ExtractTitleTag(html));
        string summary = FirstNonEmpty(
            meta.GetValueOrDefault("og:description"),
            meta.GetValueOrDefault("twitter:description"),
            meta.GetValueOrDefault("description"));
        string image = FirstNonEmpty(
            meta.GetValueOrDefault("og:image"),
            meta.GetValueOrDefault("twitter:image"));

        var images = new List<string>();
        if (!string.IsNullOrWhiteSpace(image))
        {
            if (Uri.TryCreate(uri, image, out var imgUri) && imgUri.Scheme is "http" or "https")
            {
                images.Add(imgUri.AbsoluteUri);
            }
        }

        return new LinkParseResult
        {
            Ok = true,
            InputUrl = uri.AbsoluteUri,
            CanonicalUrl = resp.RequestMessage?.RequestUri?.AbsoluteUri ?? uri.AbsoluteUri,
            Site = uri.Host,
            Title = LinkHttpHelper.Truncate(title, 160),
            Summary = LinkHttpHelper.Truncate(summary, options.MaxSummaryChars),
            ImageUrls = images,
            FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };
    }

    private static string ExtractTitleTag(string html)
    {
        var m = TitleRegex().Match(html);
        return m.Success ? WebUtility.HtmlDecode(m.Groups["val"].Value).Trim() : "";
    }

    private static string FirstNonEmpty(params string?[] items)
    {
        foreach (string? item in items)
        {
            if (!string.IsNullOrWhiteSpace(item))
            {
                return item.Trim();
            }
        }
        return "";
    }
}

internal static class LinkHttpHelper
{
    public static async Task<string> ReadBoundedStringAsync(HttpContent content, int maxBytes, CancellationToken ct)
    {
        await using var stream = await content.ReadAsStreamAsync(ct);
        using var ms = new MemoryStream();
        var buffer = new byte[16 * 1024];
        int total = 0;
        while (total < maxBytes)
        {
            int toRead = Math.Min(buffer.Length, maxBytes - total);
            int read = await stream.ReadAsync(buffer.AsMemory(0, toRead), ct);
            if (read <= 0)
            {
                break;
            }
            ms.Write(buffer, 0, read);
            total += read;
        }
        return Encoding.UTF8.GetString(ms.ToArray());
    }

    public static string Truncate(string? raw, int maxChars)
    {
        if (string.IsNullOrWhiteSpace(raw))
        {
            return "";
        }
        string clean = Regex.Replace(raw.Trim(), @"\s+", " ");
        if (clean.Length <= maxChars)
        {
            return clean;
        }
        return clean[..Math.Max(0, maxChars - 1)].TrimEnd() + "…";
    }
}
