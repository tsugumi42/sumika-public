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
        uri.Host.Equals("live.bilibili.com", StringComparison.OrdinalIgnoreCase)
        && RoomRegex().IsMatch(uri.AbsolutePath);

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
        long liveStatus = LinkHttpHelper.ReadLong(data, "live_status");
        string keyframe = LinkHttpHelper.ReadString(data, "keyframe");
        string userCover = LinkHttpHelper.ReadString(data, "user_cover");
        // When live, prefer the real-time stream keyframe thumbnail; otherwise fall back to static room cover.
        string cover = liveStatus == 1
            ? (!string.IsNullOrWhiteSpace(keyframe) ? keyframe : userCover)
            : (!string.IsNullOrWhiteSpace(userCover) ? userCover : keyframe);
        if (cover.StartsWith("//", StringComparison.Ordinal)) cover = "https:" + cover;
        else if (cover.StartsWith("http://", StringComparison.OrdinalIgnoreCase)) cover = "https://" + cover[7..];
        string area = LinkHttpHelper.ReadString(data, "area_name");
        string liveTime = LinkHttpHelper.ReadString(data, "live_time");
        if (liveTime.StartsWith("0000-00-00", StringComparison.Ordinal)) liveTime = "";
        else if (liveTime.Length >= 16) liveTime = liveTime[..16] + " 开播";
        long uid = LinkHttpHelper.ReadLong(data, "uid");
        long online = LinkHttpHelper.ReadLong(data, "online");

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
            AuthorAvatarUrl = anchorAvatar.StartsWith("http://", StringComparison.OrdinalIgnoreCase) ? "https://" + anchorAvatar[7..] : anchorAvatar,
            CommunityName = $"房间 {roomId}",
            PublishedAt = liveStatus == 1 ? liveTime : "",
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

    [GeneratedRegex(@"/(?:(?:opus|dynamic)/)?(?<id>\d{15,22})", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex DynIdRegex();

    public bool CanHandle(Uri uri)
    {
        string h = uri.Host.ToLowerInvariant();
        if (h == "t.bilibili.com") return DynIdRegex().IsMatch(uri.AbsolutePath);
        return (h == "www.bilibili.com" || h == "m.bilibili.com" || h == "bilibili.com")
            && (uri.AbsolutePath.StartsWith("/opus/", StringComparison.OrdinalIgnoreCase)
                || uri.AbsolutePath.StartsWith("/dynamic/", StringComparison.OrdinalIgnoreCase))
            && DynIdRegex().IsMatch(uri.AbsolutePath);
    }

    public async Task<LinkParseResult?> ParseAsync(Uri uri, HttpClient http, LinkReaderOptions options, CancellationToken ct)
    {
        var m = DynIdRegex().Match(uri.AbsolutePath);
        if (!m.Success) return null;

        string id = m.Groups["id"].Value;
        string biliCookie = LinkHttpHelper.FormatCookie(options.ResolveAuth().BilibiliCookie, "SESSDATA");
        string? json = await LinkHttpHelper.GetStringAsync(http, $"https://api.bilibili.com/x/polymer/web-dynamic/v1/detail?id={id}", ct, cookie: biliCookie);
        if (string.IsNullOrWhiteSpace(json)) return null;

        using var doc = JsonDocument.Parse(json);
        if (!doc.RootElement.TryGetProperty("data", out var data) || data.ValueKind != JsonValueKind.Object
            || !data.TryGetProperty("item", out var item) || item.ValueKind != JsonValueKind.Object
            || !item.TryGetProperty("modules", out var mods) || mods.ValueKind != JsonValueKind.Object)
        {
            return null;
        }

        string author = "";
        string avatar = "";
        string pubTime = "";
        string pubAction = "";
        if (mods.TryGetProperty("module_author", out var ma) && ma.ValueKind == JsonValueKind.Object)
        {
            author = LinkHttpHelper.ReadString(ma, "name");
            avatar = LinkHttpHelper.ReadString(ma, "face");
            pubTime = LinkHttpHelper.ReadString(ma, "pub_time");
            pubAction = LinkHttpHelper.ReadString(ma, "pub_action");
        }
        string pubDisplay = string.Join(" · ", new[] { pubTime, pubAction }.Where(s => !string.IsNullOrWhiteSpace(s)));

        string title = "";
        string summary = "";
        string topicName = "";
        string durationText = "";
        bool isVideo = false;
        var images = new List<string>();
        var mediaSlots = new List<LinkMediaSlot>();
        var stats = new Dictionary<string, string>(StringComparer.Ordinal);

        if (mods.TryGetProperty("module_dynamic", out var md) && md.ValueKind == JsonValueKind.Object)
        {
            if (md.TryGetProperty("topic", out var tp) && tp.ValueKind == JsonValueKind.Object)
            {
                topicName = LinkHttpHelper.ReadString(tp, "name");
            }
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
                            if (!string.IsNullOrWhiteSpace(u))
                            {
                                string norm = NormalizeBiliUrl(u);
                                images.Add(norm);
                                mediaSlots.Add(new LinkMediaSlot { ThumbnailUrl = norm, IsVideo = false });
                            }
                        }
                    }
                }
                else if (major.TryGetProperty("draw", out var draw) && draw.ValueKind == JsonValueKind.Object && draw.TryGetProperty("items", out var dItems) && dItems.ValueKind == JsonValueKind.Array)
                {
                    foreach (var di in dItems.EnumerateArray().Take(9))
                    {
                        string u = LinkHttpHelper.ReadString(di, "src");
                        if (!string.IsNullOrWhiteSpace(u))
                        {
                            string norm = NormalizeBiliUrl(u);
                            images.Add(norm);
                            mediaSlots.Add(new LinkMediaSlot { ThumbnailUrl = norm, IsVideo = false });
                        }
                    }
                }
                else if (major.TryGetProperty("archive", out var arc) && arc.ValueKind == JsonValueKind.Object)
                {
                    isVideo = true;
                    title = LinkHttpHelper.ReadString(arc, "title");
                    durationText = LinkHttpHelper.ReadString(arc, "duration_text");
                    if (string.IsNullOrWhiteSpace(summary))
                    {
                        summary = LinkHttpHelper.ReadString(arc, "desc");
                    }
                    string cover = NormalizeBiliUrl(LinkHttpHelper.ReadString(arc, "cover"));
                    if (!string.IsNullOrWhiteSpace(cover))
                    {
                        images.Add(cover);
                        mediaSlots.Add(new LinkMediaSlot { ThumbnailUrl = cover, IsVideo = true, DurationText = durationText });
                    }
                    if (arc.TryGetProperty("stat", out var aStat) && aStat.ValueKind == JsonValueKind.Object)
                    {
                        string playStr = LinkHttpHelper.ReadString(aStat, "play");
                        string dmStr = LinkHttpHelper.ReadString(aStat, "danmaku");
                        if (!string.IsNullOrWhiteSpace(playStr)) stats["plays"] = playStr;
                        if (!string.IsNullOrWhiteSpace(dmStr)) stats["danmaku"] = dmStr;
                    }
                }
                else if (major.TryGetProperty("article", out var art) && art.ValueKind == JsonValueKind.Object)
                {
                    title = LinkHttpHelper.ReadString(art, "title");
                    if (string.IsNullOrWhiteSpace(summary)) summary = LinkHttpHelper.ReadString(art, "desc");
                    if (art.TryGetProperty("covers", out var covs) && covs.ValueKind == JsonValueKind.Array)
                    {
                        foreach (var c in covs.EnumerateArray().Take(3))
                        {
                            string u = c.GetString() ?? "";
                            if (!string.IsNullOrWhiteSpace(u))
                            {
                                string norm = NormalizeBiliUrl(u);
                                images.Add(norm);
                                mediaSlots.Add(new LinkMediaSlot { ThumbnailUrl = norm, IsVideo = false });
                            }
                        }
                    }
                }
            }
        }

        QuotedLinkPost? origPost = null;
        if (item.TryGetProperty("orig", out var origEl) && origEl.ValueKind == JsonValueKind.Object
            && origEl.TryGetProperty("modules", out var oMods) && oMods.ValueKind == JsonValueKind.Object)
        {
            string oAuthor = "";
            string oAvatar = "";
            string oPub = "";
            if (oMods.TryGetProperty("module_author", out var oma) && oma.ValueKind == JsonValueKind.Object)
            {
                oAuthor = LinkHttpHelper.ReadString(oma, "name");
                oAvatar = NormalizeBiliUrl(LinkHttpHelper.ReadString(oma, "face"));
                oPub = LinkHttpHelper.ReadString(oma, "pub_time");
            }
            string oText = "";
            string oThumb = "";
            bool oIsVideo = false;
            if (oMods.TryGetProperty("module_dynamic", out var omd) && omd.ValueKind == JsonValueKind.Object)
            {
                if (omd.TryGetProperty("desc", out var od) && od.ValueKind == JsonValueKind.Object)
                    oText = LinkHttpHelper.ReadString(od, "text");
                if (omd.TryGetProperty("major", out var omj) && omj.ValueKind == JsonValueKind.Object)
                {
                    if (omj.TryGetProperty("archive", out var oarc) && oarc.ValueKind == JsonValueKind.Object)
                    {
                        oIsVideo = true;
                        string ot = LinkHttpHelper.ReadString(oarc, "title");
                        if (!string.IsNullOrWhiteSpace(ot)) oText = string.IsNullOrWhiteSpace(oText) ? ot : $"{ot}\n{oText}";
                        oThumb = NormalizeBiliUrl(LinkHttpHelper.ReadString(oarc, "cover"));
                    }
                    else if (omj.TryGetProperty("opus", out var oop) && oop.ValueKind == JsonValueKind.Object)
                    {
                        if (string.IsNullOrWhiteSpace(oText) && oop.TryGetProperty("summary", out var oos))
                            oText = LinkHttpHelper.ReadString(oos, "text");
                        if (oop.TryGetProperty("pics", out var opics) && opics.ValueKind == JsonValueKind.Array)
                        {
                            foreach (var p in opics.EnumerateArray())
                            {
                                string u = LinkHttpHelper.ReadString(p, "url");
                                if (!string.IsNullOrWhiteSpace(u)) { oThumb = NormalizeBiliUrl(u); break; }
                            }
                        }
                    }
                    else if (omj.TryGetProperty("draw", out var odr) && odr.ValueKind == JsonValueKind.Object && odr.TryGetProperty("items", out var odi) && odi.ValueKind == JsonValueKind.Array)
                    {
                        foreach (var p in odi.EnumerateArray())
                        {
                            string u = LinkHttpHelper.ReadString(p, "src");
                            if (!string.IsNullOrWhiteSpace(u)) { oThumb = NormalizeBiliUrl(u); break; }
                        }
                    }
                }
            }
            if (!string.IsNullOrWhiteSpace(oAuthor) || !string.IsNullOrWhiteSpace(oText) || !string.IsNullOrWhiteSpace(oThumb))
            {
                origPost = new QuotedLinkPost
                {
                    Author = oAuthor.Trim(),
                    AuthorAvatarUrl = oAvatar,
                    Text = LinkHttpHelper.TruncatePreservingNewlines(oText, 800),
                    ThumbnailUrl = oThumb,
                    IsVideo = oIsVideo,
                    PublishedAt = oPub,
                };
            }
        }

        if (mods.TryGetProperty("module_stat", out var ms) && ms.ValueKind == JsonValueKind.Object)
        {
            if (ms.TryGetProperty("like", out var lk) && lk.ValueKind == JsonValueKind.Object) LinkHttpHelper.AddStatCount(stats, "likes", LinkHttpHelper.ReadLong(lk, "count"));
            if (ms.TryGetProperty("comment", out var cm) && cm.ValueKind == JsonValueKind.Object) LinkHttpHelper.AddStatCount(stats, "replies", LinkHttpHelper.ReadLong(cm, "count"));
            if (ms.TryGetProperty("forward", out var fw) && fw.ValueKind == JsonValueKind.Object) LinkHttpHelper.AddStatCount(stats, "retweets", LinkHttpHelper.ReadLong(fw, "count"));
        }

        return new LinkParseResult
        {
            Ok = true,
            InputUrl = uri.AbsoluteUri,
            CanonicalUrl = $"https://t.bilibili.com/{id}",
            Site = SiteName,
            Title = title.Trim(),
            Author = author.Trim(),
            AuthorAvatarUrl = NormalizeBiliUrl(avatar),
            CommunityName = topicName.Trim(),
            PublishedAt = pubDisplay,
            DurationText = durationText,
            IsVideo = isVideo,
            Summary = LinkHttpHelper.TruncatePreservingNewlines(summary, 2000),
            QuotedPost = origPost,
            Stats = stats,
            Tags = ["动态"],
            ImageUrls = images,
            MediaSlots = mediaSlots,
            MediaCount = images.Count,
            FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };
    }

    private static string NormalizeBiliUrl(string url)
    {
        if (string.IsNullOrWhiteSpace(url)) return "";
        string u = url.Trim();
        if (u.StartsWith("//", StringComparison.Ordinal)) return "https:" + u;
        if (u.StartsWith("http://", StringComparison.OrdinalIgnoreCase)) return "https://" + u[7..];
        return u;
    }
}

public sealed partial class SteamStoreSiteParser : ILinkSiteParser
{
    public string SiteName => "Steam";

    [GeneratedRegex(@"/app/(?<id>\d+)", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex AppIdRegex();

    public bool CanHandle(Uri uri) =>
        uri.Host.Equals("store.steampowered.com", StringComparison.OrdinalIgnoreCase)
        && AppIdRegex().IsMatch(uri.AbsolutePath);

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

    private static string? ExtractVideoId(Uri uri)
    {
        if (uri.Host.Equals("youtu.be", StringComparison.OrdinalIgnoreCase))
        {
            string seg = uri.AbsolutePath.Trim('/').Split('/')[0];
            return seg.Length == 11 ? seg : null;
        }
        var qm = QueryVideoRegex().Match(uri.Query);
        if (qm.Success) return qm.Groups["id"].Value;
        var pm = PathVideoRegex().Match(uri.AbsolutePath);
        return pm.Success ? pm.Groups["id"].Value : null;
    }

    public bool CanHandle(Uri uri)
    {
        string h = uri.Host.ToLowerInvariant();
        bool hostOk = h == "youtu.be" || h == "youtube.com" || h.EndsWith(".youtube.com", StringComparison.OrdinalIgnoreCase);
        return hostOk && ExtractVideoId(uri) is not null;
    }

    public async Task<LinkParseResult?> ParseAsync(Uri uri, HttpClient http, LinkReaderOptions options, CancellationToken ct)
    {
        string? videoId = ExtractVideoId(uri);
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
        return (h is "afdian.com" or "www.afdian.com" or "afdian.net" or "www.afdian.net")
            && PostIdRegex().IsMatch(uri.AbsolutePath);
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
        (uri.Host.Equals("t.me", StringComparison.OrdinalIgnoreCase)
            || uri.Host.Equals("telegram.me", StringComparison.OrdinalIgnoreCase))
        && PostRegex().IsMatch(uri.AbsolutePath);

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
