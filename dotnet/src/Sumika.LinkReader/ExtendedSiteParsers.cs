using System.Net;
using System.Text.Json;
using System.Text.RegularExpressions;

namespace Sumika.LinkReader;

public sealed partial class BilibiliLiveSiteParser : ILinkSiteParser
{
    public string SiteName => "Bilibili";

    [GeneratedRegex(@"^/(?:h5/)?(?<id>\d+)", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex RoomRegex();

    public bool CanHandle(Uri uri) =>
        uri.Host.Equals("live.bilibili.com", StringComparison.OrdinalIgnoreCase);

    public async Task<LinkParseResult?> ParseAsync(Uri uri, HttpClient http, LinkReaderOptions options, CancellationToken ct)
    {
        var m = RoomRegex().Match(uri.AbsolutePath);
        if (!m.Success) return null;

        string roomId = m.Groups["id"].Value;
        string? json = await LinkHttpHelper.GetStringAsync(http, $"https://api.live.bilibili.com/room/v1/Room/get_info?room_id={roomId}", ct);
        if (string.IsNullOrWhiteSpace(json)) return null;

        using var doc = JsonDocument.Parse(json);
        if (!doc.RootElement.TryGetProperty("data", out var data) || data.ValueKind != JsonValueKind.Object) return null;

        string title = LinkHttpHelper.ReadString(data, "title");
        string cover = LinkHttpHelper.ReadString(data, "user_cover");
        if (string.IsNullOrWhiteSpace(cover)) cover = LinkHttpHelper.ReadString(data, "keyframe");
        string area = LinkHttpHelper.ReadString(data, "area_name");
        long uid = LinkHttpHelper.ReadLong(data, "uid");
        long online = LinkHttpHelper.ReadLong(data, "online");
        long liveStatus = LinkHttpHelper.ReadLong(data, "live_status");

        string anchorName = "";
        string anchorAvatar = "";
        if (uid > 0)
        {
            string? masterJson = await LinkHttpHelper.GetStringAsync(http, $"https://api.live.bilibili.com/live_user/v1/Master/info?uid={uid}", ct);
            if (!string.IsNullOrWhiteSpace(masterJson))
            {
                try
                {
                    using var mDoc = JsonDocument.Parse(masterJson);
                    if (mDoc.RootElement.TryGetProperty("data", out var mData)
                        && mData.TryGetProperty("info", out var info)
                        && info.ValueKind == JsonValueKind.Object)
                    {
                        anchorName = LinkHttpHelper.ReadString(info, "uname");
                        anchorAvatar = LinkHttpHelper.ReadString(info, "face");
                    }
                }
                catch { }
            }
        }

        var tags = new List<string> { liveStatus == 1 ? "直播中" : (liveStatus == 2 ? "轮播中" : "未开播") };
        if (!string.IsNullOrWhiteSpace(area)) tags.Add(area);

        var stats = new Dictionary<string, string>(StringComparer.Ordinal);
        LinkHttpHelper.AddStatCount(stats, "views", online);

        return new LinkParseResult
        {
            Ok = true,
            InputUrl = uri.AbsoluteUri,
            CanonicalUrl = $"https://live.bilibili.com/{roomId}",
            Site = SiteName,
            Title = string.IsNullOrWhiteSpace(title) ? $"B站直播间 {roomId}" : title.Trim(),
            Author = anchorName.Trim(),
            AuthorAvatarUrl = anchorAvatar,
            IsVideo = liveStatus == 1,
            Stats = stats,
            Tags = tags,
            ImageUrls = string.IsNullOrWhiteSpace(cover) ? [] : [cover],
            FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };
    }
}

public sealed partial class BilibiliDynamicSiteParser : ILinkSiteParser
{
    public string SiteName => "Bilibili";

    [GeneratedRegex(@"/(?:opus/)?(?<id>\d{15,22})", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex DynIdRegex();

    public bool CanHandle(Uri uri)
    {
        string h = uri.Host.ToLowerInvariant();
        if (h == "t.bilibili.com") return true;
        return (h == "www.bilibili.com" || h == "m.bilibili.com" || h == "bilibili.com")
            && uri.AbsolutePath.StartsWith("/opus/", StringComparison.OrdinalIgnoreCase);
    }

    public async Task<LinkParseResult?> ParseAsync(Uri uri, HttpClient http, LinkReaderOptions options, CancellationToken ct)
    {
        var m = DynIdRegex().Match(uri.AbsolutePath);
        if (!m.Success) return null;

        string id = m.Groups["id"].Value;
        string? json = await LinkHttpHelper.GetStringAsync(http, $"https://api.bilibili.com/x/polymer/web-dynamic/v1/detail?id={id}", ct);
        if (string.IsNullOrWhiteSpace(json)) return null;

        using var doc = JsonDocument.Parse(json);
        if (!doc.RootElement.TryGetProperty("data", out var data)
            || !data.TryGetProperty("item", out var item)
            || !item.TryGetProperty("modules", out var mods))
        {
            return null;
        }

        string author = "";
        string avatar = "";
        string pubTime = "";
        if (mods.TryGetProperty("module_author", out var ma) && ma.ValueKind == JsonValueKind.Object)
        {
            author = LinkHttpHelper.ReadString(ma, "name");
            avatar = LinkHttpHelper.ReadString(ma, "face");
            pubTime = LinkHttpHelper.ReadString(ma, "pub_time");
        }

        string title = "";
        string summary = "";
        var images = new List<string>();
        if (mods.TryGetProperty("module_dynamic", out var md) && md.ValueKind == JsonValueKind.Object)
        {
            if (md.TryGetProperty("desc", out var desc) && desc.ValueKind == JsonValueKind.Object)
            {
                summary = LinkHttpHelper.ReadString(desc, "text");
            }
            if (md.TryGetProperty("major", out var major) && major.ValueKind == JsonValueKind.Object)
            {
                if (major.TryGetProperty("opus", out var opus) && opus.ValueKind == JsonValueKind.Object)
                {
                    title = LinkHttpHelper.ReadString(opus, "title");
                    if (string.IsNullOrWhiteSpace(summary) && opus.TryGetProperty("summary", out var os))
                    {
                        summary = LinkHttpHelper.ReadString(os, "text");
                    }
                    if (opus.TryGetProperty("pics", out var pics) && pics.ValueKind == JsonValueKind.Array)
                    {
                        foreach (var pic in pics.EnumerateArray().Take(9))
                        {
                            string u = LinkHttpHelper.ReadString(pic, "url");
                            if (!string.IsNullOrWhiteSpace(u)) images.Add(u);
                        }
                    }
                }
                else if (major.TryGetProperty("draw", out var draw) && draw.TryGetProperty("items", out var dItems) && dItems.ValueKind == JsonValueKind.Array)
                {
                    foreach (var di in dItems.EnumerateArray().Take(9))
                    {
                        string u = LinkHttpHelper.ReadString(di, "src");
                        if (!string.IsNullOrWhiteSpace(u)) images.Add(u);
                    }
                }
            }
        }

        var stats = new Dictionary<string, string>(StringComparer.Ordinal);
        if (mods.TryGetProperty("module_stat", out var ms) && ms.ValueKind == JsonValueKind.Object)
        {
            if (ms.TryGetProperty("like", out var lk)) LinkHttpHelper.AddStatCount(stats, "likes", LinkHttpHelper.ReadLong(lk, "count"));
            if (ms.TryGetProperty("comment", out var cm)) LinkHttpHelper.AddStatCount(stats, "replies", LinkHttpHelper.ReadLong(cm, "count"));
            if (ms.TryGetProperty("forward", out var fw)) LinkHttpHelper.AddStatCount(stats, "retweets", LinkHttpHelper.ReadLong(fw, "count"));
        }

        return new LinkParseResult
        {
            Ok = true,
            InputUrl = uri.AbsoluteUri,
            CanonicalUrl = $"https://t.bilibili.com/{id}",
            Site = SiteName,
            Title = !string.IsNullOrWhiteSpace(title) ? title.Trim() : (!string.IsNullOrWhiteSpace(author) ? $"{author} 的动态" : $"B站动态 {id}"),
            Author = author.Trim(),
            AuthorAvatarUrl = avatar,
            PublishedAt = pubTime,
            Summary = LinkHttpHelper.TruncatePreservingNewlines(summary, options.MaxSummaryChars),
            Stats = stats,
            Tags = ["动态"],
            ImageUrls = images,
            MediaCount = images.Count,
            FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };
    }
}

public sealed partial class SteamStoreSiteParser : ILinkSiteParser
{
    public string SiteName => "Steam";

    [GeneratedRegex(@"/app/(?<id>\d+)", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex AppIdRegex();

    public bool CanHandle(Uri uri) =>
        uri.Host.Equals("store.steampowered.com", StringComparison.OrdinalIgnoreCase);

    public async Task<LinkParseResult?> ParseAsync(Uri uri, HttpClient http, LinkReaderOptions options, CancellationToken ct)
    {
        var m = AppIdRegex().Match(uri.AbsolutePath);
        if (!m.Success) return null;

        string appId = m.Groups["id"].Value;
        string? json = await LinkHttpHelper.GetStringAsync(http, $"https://store.steampowered.com/api/appdetails?appids={appId}&l=schinese", ct);
        if (string.IsNullOrWhiteSpace(json)) return null;

        using var doc = JsonDocument.Parse(json);
        if (!doc.RootElement.TryGetProperty(appId, out var appEl)
            || !appEl.TryGetProperty("success", out var succ) || succ.ValueKind != JsonValueKind.True
            || !appEl.TryGetProperty("data", out var data) || data.ValueKind != JsonValueKind.Object)
        {
            return null;
        }

        string title = LinkHttpHelper.ReadString(data, "name");
        string desc = LinkHttpHelper.ReadString(data, "short_description");
        string headerImg = LinkHttpHelper.ReadString(data, "header_image");
        bool isFree = data.TryGetProperty("is_free", out var fr) && fr.ValueKind == JsonValueKind.True;

        string author = "";
        if (data.TryGetProperty("developers", out var devs) && devs.ValueKind == JsonValueKind.Array && devs.GetArrayLength() > 0)
        {
            author = devs[0].GetString() ?? "";
        }

        var tags = new List<string>();
        if (isFree)
        {
            tags.Add("免费开玩");
        }
        else if (data.TryGetProperty("price_overview", out var po) && po.ValueKind == JsonValueKind.Object)
        {
            long discount = LinkHttpHelper.ReadLong(po, "discount_percent");
            string finalPrice = LinkHttpHelper.ReadString(po, "final_formatted");
            if (!string.IsNullOrWhiteSpace(finalPrice))
            {
                tags.Add(discount > 0 ? $"-{discount}% {finalPrice}" : finalPrice);
            }
        }
        if (data.TryGetProperty("genres", out var genres) && genres.ValueKind == JsonValueKind.Array)
        {
            foreach (var g in genres.EnumerateArray().Take(3))
            {
                string gd = LinkHttpHelper.ReadString(g, "description");
                if (!string.IsNullOrWhiteSpace(gd)) tags.Add(gd);
            }
        }

        var images = new List<string>();
        if (!string.IsNullOrWhiteSpace(headerImg)) images.Add(headerImg);
        if (data.TryGetProperty("screenshots", out var ss) && ss.ValueKind == JsonValueKind.Array)
        {
            foreach (var s in ss.EnumerateArray().Take(3))
            {
                string u = LinkHttpHelper.ReadString(s, "path_thumbnail");
                if (!string.IsNullOrWhiteSpace(u)) images.Add(u);
            }
        }

        return new LinkParseResult
        {
            Ok = true,
            InputUrl = uri.AbsoluteUri,
            CanonicalUrl = $"https://store.steampowered.com/app/{appId}/",
            Site = SiteName,
            Title = title.Trim(),
            Author = author.Trim(),
            Summary = LinkHttpHelper.Truncate(desc, options.MaxSummaryChars),
            Tags = tags,
            ImageUrls = images,
            MediaCount = images.Count,
            FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };
    }
}

public sealed partial class YouTubeSiteParser : ILinkSiteParser
{
    public string SiteName => "YouTube";

    [GeneratedRegex(@"/(?:shorts|embed|live)/(?<id>[A-Za-z0-9_-]{11})", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex PathVideoRegex();

    [GeneratedRegex(@"[?&]v=(?<id>[A-Za-z0-9_-]{11})", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex QueryVideoRegex();

    public bool CanHandle(Uri uri)
    {
        string h = uri.Host.ToLowerInvariant();
        return h == "youtu.be" || h == "youtube.com" || h.EndsWith(".youtube.com", StringComparison.OrdinalIgnoreCase);
    }

    public async Task<LinkParseResult?> ParseAsync(Uri uri, HttpClient http, LinkReaderOptions options, CancellationToken ct)
    {
        string? videoId = null;
        if (uri.Host.Equals("youtu.be", StringComparison.OrdinalIgnoreCase))
        {
            string seg = uri.AbsolutePath.Trim('/').Split('/')[0];
            if (seg.Length == 11) videoId = seg;
        }
        else
        {
            var qm = QueryVideoRegex().Match(uri.Query);
            if (qm.Success) videoId = qm.Groups["id"].Value;
            else
            {
                var pm = PathVideoRegex().Match(uri.AbsolutePath);
                if (pm.Success) videoId = pm.Groups["id"].Value;
            }
        }
        if (string.IsNullOrWhiteSpace(videoId)) return null;

        string canonical = $"https://www.youtube.com/watch?v={videoId}";
        string oembedUrl = $"https://www.youtube.com/oembed?url={Uri.EscapeDataString(canonical)}&format=json";
        string? json = await LinkHttpHelper.GetStringAsync(http, oembedUrl, ct);
        if (string.IsNullOrWhiteSpace(json)) return null;

        using var doc = JsonDocument.Parse(json);
        string title = LinkHttpHelper.ReadString(doc.RootElement, "title");
        string author = LinkHttpHelper.ReadString(doc.RootElement, "author_name");
        string thumb = LinkHttpHelper.ReadString(doc.RootElement, "thumbnail_url");
        if (string.IsNullOrWhiteSpace(thumb)) thumb = $"https://i.ytimg.com/vi/{videoId}/hqdefault.jpg";

        return new LinkParseResult
        {
            Ok = true,
            InputUrl = uri.AbsoluteUri,
            CanonicalUrl = canonical,
            Site = SiteName,
            Title = title.Trim(),
            Author = author.Trim(),
            IsVideo = true,
            ImageUrls = [thumb],
            Tags = ["YouTube"],
            FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };
    }
}

public sealed partial class AfdianSiteParser : ILinkSiteParser
{
    public string SiteName => "爱发电";

    [GeneratedRegex(@"/p/(?<id>[a-f0-9]{16,40})", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex PostIdRegex();

    [GeneratedRegex(@"<[^>]+>", RegexOptions.Compiled)]
    private static partial Regex HtmlTagRegex();

    public bool CanHandle(Uri uri)
    {
        string h = uri.Host.ToLowerInvariant();
        return h is "afdian.com" or "www.afdian.com" or "afdian.net" or "www.afdian.net";
    }

    public async Task<LinkParseResult?> ParseAsync(Uri uri, HttpClient http, LinkReaderOptions options, CancellationToken ct)
    {
        var m = PostIdRegex().Match(uri.AbsolutePath);
        if (!m.Success) return null;

        string postId = m.Groups["id"].Value;
        string? json = await LinkHttpHelper.GetStringAsync(http, $"https://afdian.com/api/post/get-detail?post_id={postId}", ct);
        if (string.IsNullOrWhiteSpace(json)) return null;

        using var doc = JsonDocument.Parse(json);
        if (!doc.RootElement.TryGetProperty("data", out var data)
            || !data.TryGetProperty("post", out var post)
            || post.ValueKind != JsonValueKind.Object)
        {
            return null;
        }

        string title = LinkHttpHelper.ReadString(post, "title");
        string rawContent = LinkHttpHelper.ReadString(post, "content");
        string summary = WebUtility.HtmlDecode(HtmlTagRegex().Replace(rawContent, " ")).Trim();
        string author = "";
        string avatar = "";
        if (post.TryGetProperty("user", out var uEl) && uEl.ValueKind == JsonValueKind.Object)
        {
            author = LinkHttpHelper.ReadString(uEl, "name");
            avatar = LinkHttpHelper.ReadString(uEl, "avatar");
        }

        var images = new List<string>();
        if (post.TryGetProperty("pics", out var pics) && pics.ValueKind == JsonValueKind.Array)
        {
            foreach (var p in pics.EnumerateArray().Take(9))
            {
                if (p.ValueKind == JsonValueKind.String && !string.IsNullOrWhiteSpace(p.GetString()))
                {
                    images.Add(p.GetString()!);
                }
            }
        }

        var stats = new Dictionary<string, string>(StringComparer.Ordinal);
        LinkHttpHelper.AddStatCount(stats, "likes", LinkHttpHelper.ReadLong(post, "like_count"));

        return new LinkParseResult
        {
            Ok = true,
            InputUrl = uri.AbsoluteUri,
            CanonicalUrl = $"https://afdian.com/p/{postId}",
            Site = SiteName,
            Title = string.IsNullOrWhiteSpace(title) ? $"爱发电动态 {postId}" : title.Trim(),
            Author = author.Trim(),
            AuthorAvatarUrl = avatar,
            Summary = LinkHttpHelper.Truncate(summary, options.MaxSummaryChars),
            Stats = stats,
            ImageUrls = images,
            MediaCount = images.Count,
            FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };
    }
}

public sealed partial class TelegramSiteParser : ILinkSiteParser
{
    public string SiteName => "Telegram";

    [GeneratedRegex(@"^/(?:s/)?(?<channel>[A-Za-z0-9_]{4,})/(?<id>\d+)", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex PostRegex();

    [GeneratedRegex(@"class=""tgme_widget_message_author_name""[^>]*><span[^>]*>(?<v>.*?)</span>", RegexOptions.IgnoreCase | RegexOptions.Singleline | RegexOptions.Compiled)]
    private static partial Regex AuthorRegex();

    [GeneratedRegex(@"class=""tgme_widget_message_text[^""]*""[^>]*>(?<v>.*?)</div>", RegexOptions.IgnoreCase | RegexOptions.Singleline | RegexOptions.Compiled)]
    private static partial Regex TextRegex();

    [GeneratedRegex(@"class=""tgme_widget_message_photo_wrap[^""]*""[^>]*style=""[^""]*background-image:url\('(?<u>https?://[^']+)'\)", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex PhotoRegex();

    [GeneratedRegex(@"class=""tgme_widget_message_views""[^>]*>(?<v>[^<]+)</span>", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex ViewsRegex();

    [GeneratedRegex(@"<[^>]+>", RegexOptions.Compiled)]
    private static partial Regex HtmlTagRegex();

    public bool CanHandle(Uri uri) =>
        uri.Host.Equals("t.me", StringComparison.OrdinalIgnoreCase)
        || uri.Host.Equals("telegram.me", StringComparison.OrdinalIgnoreCase);

    public async Task<LinkParseResult?> ParseAsync(Uri uri, HttpClient http, LinkReaderOptions options, CancellationToken ct)
    {
        var m = PostRegex().Match(uri.AbsolutePath);
        if (!m.Success) return null;

        string channel = m.Groups["channel"].Value;
        string msgId = m.Groups["id"].Value;
        string embedUrl = $"https://t.me/{channel}/{msgId}?embed=1&mode=tme";
        string? html = await LinkHttpHelper.GetStringAsync(http, embedUrl, ct);
        if (string.IsNullOrWhiteSpace(html)) return null;

        string author = AuthorRegex().Match(html) is { Success: true } am
            ? WebUtility.HtmlDecode(HtmlTagRegex().Replace(am.Groups["v"].Value, "")).Trim()
            : $"@{channel}";

        string text = TextRegex().Match(html) is { Success: true } tm
            ? WebUtility.HtmlDecode(HtmlTagRegex().Replace(tm.Groups["v"].Value.Replace("<br/>", "\n").Replace("<br>", "\n"), "")).Trim()
            : "";

        var images = new List<string>();
        foreach (Match pm in PhotoRegex().Matches(html))
        {
            string u = pm.Groups["u"].Value;
            if (!string.IsNullOrWhiteSpace(u) && !images.Contains(u)) images.Add(u);
            if (images.Count >= 9) break;
        }

        var stats = new Dictionary<string, string>(StringComparer.Ordinal);
        if (ViewsRegex().Match(html) is { Success: true } vm && !string.IsNullOrWhiteSpace(vm.Groups["v"].Value))
        {
            stats["views"] = vm.Groups["v"].Value.Trim();
        }

        if (string.IsNullOrWhiteSpace(text) && images.Count == 0) return null;

        return new LinkParseResult
        {
            Ok = true,
            InputUrl = uri.AbsoluteUri,
            CanonicalUrl = $"https://t.me/{channel}/{msgId}",
            Site = SiteName,
            Title = $"{author} · Telegram",
            Author = author,
            AuthorHandle = $"@{channel}",
            Summary = LinkHttpHelper.TruncatePreservingNewlines(text, options.MaxSummaryChars),
            Stats = stats,
            ImageUrls = images,
            MediaCount = images.Count,
            FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };
    }
}
