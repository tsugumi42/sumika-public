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
        string avatarUrl = "";
        if (tweet.TryGetProperty("author", out var author) && author.ValueKind == JsonValueKind.Object)
        {
            if (author.TryGetProperty("name", out var n)) authorName = n.GetString() ?? "";
            if (author.TryGetProperty("screen_name", out var sn) && !string.IsNullOrWhiteSpace(sn.GetString()))
            {
                screenName = sn.GetString()!;
            }
            if (author.TryGetProperty("avatar_url", out var av) && !string.IsNullOrWhiteSpace(av.GetString()))
            {
                avatarUrl = av.GetString()!;
            }
        }

        string text = tweet.TryGetProperty("text", out var t) ? (t.GetString() ?? "") : "";
        string srcLang = MapLanguageName(tweet.TryGetProperty("lang", out var lg) ? lg.GetString() : null);
        string publishedAt = "";
        long publishedAtMs = 0;
        if (tweet.TryGetProperty("created_timestamp", out var ts) && ts.TryGetInt64(out long unixSec) && unixSec > 0)
        {
            publishedAtMs = unixSec * 1000L;
            publishedAt = DateTimeOffset.FromUnixTimeSeconds(unixSec).ToLocalTime().ToString("yyyy-MM-dd HH:mm");
        }
        else if (tweet.TryGetProperty("created_at", out var ca) && DateTimeOffset.TryParse(ca.GetString(), out var dto))
        {
            publishedAtMs = dto.ToUnixTimeMilliseconds();
            publishedAt = dto.ToLocalTime().ToString("yyyy-MM-dd HH:mm");
        }

        QuotedLinkPost? quotedPost = null;
        if (tweet.TryGetProperty("quote", out var qEl) && qEl.ValueKind == JsonValueKind.Object)
        {
            string qAuthor = "";
            string qHandle = "";
            string qAvatar = "";
            if (qEl.TryGetProperty("author", out var qa) && qa.ValueKind == JsonValueKind.Object)
            {
                if (qa.TryGetProperty("name", out var qn)) qAuthor = qn.GetString() ?? "";
                if (qa.TryGetProperty("screen_name", out var qsn)) qHandle = qsn.GetString() ?? "";
                if (qa.TryGetProperty("avatar_url", out var qav)) qAvatar = qav.GetString() ?? "";
            }
            string qText = qEl.TryGetProperty("text", out var qt) ? (qt.GetString() ?? "") : "";
            string qLang = MapLanguageName(qEl.TryGetProperty("lang", out var qlg) ? qlg.GetString() : null);
            string qThumb = "";
            bool qIsVideo = false;
            string qPublished = "";
            long qTs = LinkHttpHelper.ReadLong(qEl, "created_timestamp");
            if (qTs > 0)
            {
                var qLocal = DateTimeOffset.FromUnixTimeSeconds(qTs).ToLocalTime();
                qPublished = qLocal.Year == DateTimeOffset.Now.Year
                    ? $"{qLocal.Month}月{qLocal.Day}日"
                    : $"{qLocal.Year}年{qLocal.Month}月{qLocal.Day}日";
            }
            if (qEl.TryGetProperty("media", out var qm) && qm.ValueKind == JsonValueKind.Object)
            {
                if (qm.TryGetProperty("photos", out var qp) && qp.ValueKind == JsonValueKind.Array)
                {
                    foreach (var p in qp.EnumerateArray())
                    {
                        if (p.TryGetProperty("url", out var qu) && !string.IsNullOrWhiteSpace(qu.GetString()))
                        {
                            qThumb = qu.GetString()!;
                            break;
                        }
                    }
                }
                if (string.IsNullOrWhiteSpace(qThumb) && qm.TryGetProperty("videos", out var qv) && qv.ValueKind == JsonValueKind.Array)
                {
                    foreach (var v in qv.EnumerateArray())
                    {
                        if (v.TryGetProperty("thumbnail_url", out var qth) && !string.IsNullOrWhiteSpace(qth.GetString()))
                        {
                            qThumb = qth.GetString()!;
                            qIsVideo = true;
                            break;
                        }
                    }
                }
            }
            if (!string.IsNullOrWhiteSpace(qText) || !string.IsNullOrWhiteSpace(qAuthor))
            {
                quotedPost = new QuotedLinkPost
                {
                    Author = string.IsNullOrWhiteSpace(qAuthor) ? $"@{qHandle}" : qAuthor.Trim(),
                    AuthorHandle = string.IsNullOrWhiteSpace(qHandle) ? "" : $"@{qHandle}",
                    AuthorAvatarUrl = qAvatar,
                    Text = LinkHttpHelper.TruncatePreservingNewlines(qText, 1500),
                    SourceLanguage = qLang,
                    ThumbnailUrl = qThumb,
                    IsVideo = qIsVideo,
                    PublishedAt = qPublished,
                };
            }
        }

        var stats = new Dictionary<string, string>(StringComparer.Ordinal);
        LinkHttpHelper.AddStatCount(stats, "replies", LinkHttpHelper.ReadLong(tweet, "replies"));
        LinkHttpHelper.AddStatCount(stats, "retweets", LinkHttpHelper.ReadLong(tweet, "retweets"));
        LinkHttpHelper.AddStatCount(stats, "likes", LinkHttpHelper.ReadLong(tweet, "likes"));
        LinkHttpHelper.AddStatCount(stats, "views", LinkHttpHelper.ReadLong(tweet, "views"));

        var images = new List<string>();
        var videos = new List<string>();
        var mediaSlots = new List<LinkMediaSlot>();
        if (tweet.TryGetProperty("media", out var media)
            && media.ValueKind == JsonValueKind.Object)
        {
            if (media.TryGetProperty("all", out var allArr) && allArr.ValueKind == JsonValueKind.Array && allArr.GetArrayLength() > 0)
            {
                foreach (var item in allArr.EnumerateArray())
                {
                    string mType = item.TryGetProperty("type", out var mt) ? (mt.GetString() ?? "") : "";
                    if (string.Equals(mType, "video", StringComparison.OrdinalIgnoreCase) || string.Equals(mType, "gif", StringComparison.OrdinalIgnoreCase))
                    {
                        string vUrl = item.TryGetProperty("url", out var vu) ? (vu.GetString() ?? "") : "";
                        string thUrl = item.TryGetProperty("thumbnail_url", out var th) ? (th.GetString() ?? "") : "";
                        long durSec = (long)Math.Round(item.TryGetProperty("duration", out var dEl) && dEl.TryGetDouble(out double dv) ? dv : 0);
                        if (!string.IsNullOrWhiteSpace(vUrl)) videos.Add(vUrl);
                        if (!string.IsNullOrWhiteSpace(thUrl))
                        {
                            images.Add(thUrl);
                            mediaSlots.Add(new LinkMediaSlot
                            {
                                ThumbnailUrl = thUrl,
                                IsVideo = true,
                                DurationText = string.Equals(mType, "gif", StringComparison.OrdinalIgnoreCase) ? "GIF" : LinkHttpHelper.FormatDuration(durSec),
                            });
                        }
                    }
                    else
                    {
                        string pUrl = item.TryGetProperty("url", out var pu) ? (pu.GetString() ?? "") : "";
                        if (!string.IsNullOrWhiteSpace(pUrl))
                        {
                            images.Add(pUrl);
                            mediaSlots.Add(new LinkMediaSlot { ThumbnailUrl = pUrl, IsVideo = false });
                        }
                    }
                }
            }
            else
            {
                if (media.TryGetProperty("photos", out var photos) && photos.ValueKind == JsonValueKind.Array)
                {
                    foreach (var p in photos.EnumerateArray())
                    {
                        if (p.TryGetProperty("url", out var u) && !string.IsNullOrWhiteSpace(u.GetString()))
                        {
                            string uStr = u.GetString()!;
                            images.Add(uStr);
                            mediaSlots.Add(new LinkMediaSlot { ThumbnailUrl = uStr, IsVideo = false });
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
                            string thStr = th.GetString()!;
                            images.Add(thStr);
                            mediaSlots.Add(new LinkMediaSlot { ThumbnailUrl = thStr, IsVideo = true });
                        }
                    }
                }
            }
        }

        EmbeddedLinkCard? linkCard = null;
        if (tweet.TryGetProperty("card", out var cardEl) && cardEl.ValueKind == JsonValueKind.Object)
        {
            string cUrl = cardEl.TryGetProperty("url", out var cu) ? (cu.GetString() ?? "").Trim() : "";
            string cTitle = cardEl.TryGetProperty("title", out var ctEl) ? (ctEl.GetString() ?? "").Trim() : "";
            string cDesc = cardEl.TryGetProperty("description", out var cdEl) ? (cdEl.GetString() ?? "").Trim() : "";
            string cDomain = cardEl.TryGetProperty("domain", out var cDom) ? (cDom.GetString() ?? "").Trim() : "";
            if (string.IsNullOrWhiteSpace(cDomain) && Uri.TryCreate(cUrl, UriKind.Absolute, out var cUri))
            {
                cDomain = cUri.Host.StartsWith("www.", StringComparison.OrdinalIgnoreCase) ? cUri.Host[4..] : cUri.Host;
            }
            string cImgUrl = "";
            int cImgW = 0;
            int cImgH = 0;
            if (cardEl.TryGetProperty("image", out var ciEl) && ciEl.ValueKind == JsonValueKind.Object)
            {
                if (ciEl.TryGetProperty("url", out var ciu)) cImgUrl = (ciu.GetString() ?? "").Trim();
                if (ciEl.TryGetProperty("width", out var ciw) && ciw.TryGetInt32(out int iw)) cImgW = iw;
                if (ciEl.TryGetProperty("height", out var cih) && cih.TryGetInt32(out int ih)) cImgH = ih;
            }
            if (!string.IsNullOrWhiteSpace(cTitle) || !string.IsNullOrWhiteSpace(cDomain) || !string.IsNullOrWhiteSpace(cImgUrl))
            {
                linkCard = new EmbeddedLinkCard
                {
                    Url = cUrl,
                    Domain = cDomain,
                    Title = cTitle,
                    Description = cDesc,
                    ImageUrl = cImgUrl,
                    ImageWidth = cImgW,
                    ImageHeight = cImgH,
                };
            }
        }

        string displayAuthor = string.IsNullOrWhiteSpace(authorName) ? $"@{screenName}" : authorName.Trim();
        return new LinkParseResult
        {
            Ok = true,
            InputUrl = uri.AbsoluteUri,
            CanonicalUrl = $"https://x.com/{screenName}/status/{id}",
            Site = SiteName,
            Author = displayAuthor,
            AuthorHandle = $"@{screenName}",
            AuthorAvatarUrl = avatarUrl,
            PublishedAt = publishedAt,
            PublishedAtMs = publishedAtMs,
            IsVideo = videos.Count > 0,
            MediaCount = Math.Max(images.Count, videos.Count),
            QuotedPost = quotedPost,
            LinkCard = linkCard,
            MediaSlots = mediaSlots,
            Stats = stats,
            Summary = LinkHttpHelper.TruncatePreservingNewlines(text, 4000),
            SourceLanguage = srcLang,
            ImageUrls = images,
            VideoUrls = videos,
            FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };
    }

    private static string MapLanguageName(string? code) => (code ?? "").Trim().ToLowerInvariant() switch
    {
        "ja" => "日语",
        "en" => "英语",
        "ko" => "韩语",
        "fr" => "法语",
        "de" => "德语",
        "es" => "西班牙语",
        "ru" => "俄语",
        "pt" => "葡萄牙语",
        "it" => "意大利语",
        "zh" or "zh-cn" or "zh-tw" => "中文",
        "" or "und" or "zxx" => "",
        var other => other.ToUpperInvariant(),
    };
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
        if (desc.Trim() is "-" or "—" or "暂无简介") desc = "";
        string pic = data.TryGetProperty("pic", out var p) ? (p.GetString() ?? "") : "";
        string tname = data.TryGetProperty("tname", out var tn) ? (tn.GetString() ?? "") : "";
        long durationSec = LinkHttpHelper.ReadLong(data, "duration");
        long pubdate = LinkHttpHelper.ReadLong(data, "pubdate");
        string owner = "";
        string ownerFace = "";
        if (data.TryGetProperty("owner", out var o) && o.ValueKind == JsonValueKind.Object)
        {
            if (o.TryGetProperty("name", out var n)) owner = n.GetString() ?? "";
            if (o.TryGetProperty("face", out var fc)) ownerFace = fc.GetString() ?? "";
        }

        var stats = new Dictionary<string, string>(StringComparer.Ordinal);
        if (data.TryGetProperty("stat", out var st) && st.ValueKind == JsonValueKind.Object)
        {
            LinkHttpHelper.AddStatCount(stats, "views", LinkHttpHelper.ReadLong(st, "view"));
            LinkHttpHelper.AddStatCount(stats, "danmaku", LinkHttpHelper.ReadLong(st, "danmaku"));
            LinkHttpHelper.AddStatCount(stats, "likes", LinkHttpHelper.ReadLong(st, "like"));
            LinkHttpHelper.AddStatCount(stats, "coin", LinkHttpHelper.ReadLong(st, "coin"));
            LinkHttpHelper.AddStatCount(stats, "favorite", LinkHttpHelper.ReadLong(st, "favorite"));
        }

        var images = new List<string>();
        if (!string.IsNullOrWhiteSpace(pic))
        {
            images.Add(pic.StartsWith("//", StringComparison.Ordinal) ? $"https:{pic}" : pic);
        }

        var tags = new List<string>();
        if (!string.IsNullOrWhiteSpace(tname)) tags.Add(tname.Trim());

        return new LinkParseResult
        {
            Ok = true,
            InputUrl = uri.AbsoluteUri,
            CanonicalUrl = $"https://www.bilibili.com/video/{bvid}",
            Site = SiteName,
            Title = title.Trim(),
            Author = owner.Trim(),
            AuthorAvatarUrl = ownerFace.StartsWith("//", StringComparison.Ordinal) ? $"https:{ownerFace}" : ownerFace,
            PublishedAt = pubdate > 0 ? DateTimeOffset.FromUnixTimeSeconds(pubdate).ToLocalTime().ToString("yyyy-MM-dd HH:mm") : "",
            DurationText = LinkHttpHelper.FormatDuration(durationSec),
            IsVideo = true,
            MediaCount = images.Count,
            Stats = stats,
            Tags = tags,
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
        int pageCount = (int)Math.Max(1, LinkHttpHelper.ReadLong(body, "pageCount"));
        long xRestrict = LinkHttpHelper.ReadLong(body, "xRestrict");
        long aiType = LinkHttpHelper.ReadLong(body, "aiType");
        string publishedAt = "";
        if (body.TryGetProperty("createDate", out var cd) && DateTimeOffset.TryParse(cd.GetString(), out var cdt))
        {
            publishedAt = cdt.ToLocalTime().ToString("yyyy-MM-dd HH:mm");
        }

        var stats = new Dictionary<string, string>(StringComparer.Ordinal);
        LinkHttpHelper.AddStatCount(stats, "bookmarks", LinkHttpHelper.ReadLong(body, "bookmarkCount"));
        LinkHttpHelper.AddStatCount(stats, "likes", LinkHttpHelper.ReadLong(body, "likeCount"));
        LinkHttpHelper.AddStatCount(stats, "views", LinkHttpHelper.ReadLong(body, "viewCount"));

        var images = new List<string>();
        if (pageCount > 1)
        {
            try
            {
                using var pagesReq = new HttpRequestMessage(HttpMethod.Get, $"https://www.pixiv.net/ajax/illust/{id}/pages");
                pagesReq.Headers.Referrer = new Uri($"https://www.pixiv.net/artworks/{id}");
                pagesReq.Headers.TryAddWithoutValidation("Accept", "application/json");
                using var pagesResp = await http.SendAsync(pagesReq, HttpCompletionOption.ResponseHeadersRead, ct);
                if (pagesResp.IsSuccessStatusCode)
                {
                    string pagesJson = await LinkHttpHelper.ReadBoundedStringAsync(pagesResp.Content, options.MaxResponseBytes, ct);
                    using var pagesDoc = JsonDocument.Parse(pagesJson);
                    if (pagesDoc.RootElement.TryGetProperty("body", out var pagesArr) && pagesArr.ValueKind == JsonValueKind.Array)
                    {
                        foreach (var pg in pagesArr.EnumerateArray().Take(9))
                        {
                            if (!pg.TryGetProperty("urls", out var pgUrls) || pgUrls.ValueKind != JsonValueKind.Object) continue;
                            foreach (string key in new[] { "regular", "original", "small" })
                            {
                                if (pgUrls.TryGetProperty(key, out var img) && !string.IsNullOrWhiteSpace(img.GetString()))
                                {
                                    images.Add(img.GetString()!);
                                    break;
                                }
                            }
                        }
                    }
                }
            }
            catch { }
        }

        if (images.Count == 0 && body.TryGetProperty("urls", out var urls) && urls.ValueKind == JsonValueKind.Object)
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
        if (LinkHttpHelper.ReadLong(body, "illustType") == 2) tags.Add("动图");
        if (xRestrict >= 1) tags.Add("R-18");
        if (aiType == 2) tags.Add("AI生成");
        if (body.TryGetProperty("tags", out var tagsObj)
            && tagsObj.ValueKind == JsonValueKind.Object
            && tagsObj.TryGetProperty("tags", out var tagArr)
            && tagArr.ValueKind == JsonValueKind.Array)
        {
            foreach (var item in tagArr.EnumerateArray().Take(8))
            {
                if (item.TryGetProperty("tag", out var tg) && !string.IsNullOrWhiteSpace(tg.GetString()))
                {
                    string val = tg.GetString()!;
                    if (!tags.Contains(val, StringComparer.OrdinalIgnoreCase)) tags.Add(val);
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
            PublishedAt = publishedAt,
            MediaCount = Math.Max(pageCount, images.Count),
            Stats = stats,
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

        string html = await LinkHttpHelper.ReadHeadOrBoundedStringAsync(resp.Content, Math.Min(options.MaxResponseBytes, 256 * 1024), ct);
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
    public static async Task<string> ReadHeadOrBoundedStringAsync(HttpContent content, int maxBytes, CancellationToken ct)
    {
        await using var stream = await content.ReadAsStreamAsync(ct);
        using var ms = new MemoryStream();
        var buffer = new byte[16 * 1024];
        int total = 0;
        while (total < maxBytes)
        {
            int toRead = Math.Min(buffer.Length, maxBytes - total);
            int read = await stream.ReadAsync(buffer.AsMemory(0, toRead), ct);
            if (read <= 0) break;
            ms.Write(buffer, 0, read);
            total += read;
            if (total >= 1024)
            {
                string tail = Encoding.UTF8.GetString(ms.GetBuffer(), Math.Max(0, total - read - 16), Math.Min(total, read + 16));
                if (tail.Contains("</head>", StringComparison.OrdinalIgnoreCase))
                {
                    break;
                }
            }
        }
        return Encoding.UTF8.GetString(ms.ToArray());
    }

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

    public static async Task<string?> GetStringAsync(HttpClient http, string url, CancellationToken ct, int maxBytes = 512 * 1024)
    {
        try
        {
            using var resp = await http.GetAsync(url, HttpCompletionOption.ResponseHeadersRead, ct);
            if (!resp.IsSuccessStatusCode) return null;
            return await ReadBoundedStringAsync(resp.Content, maxBytes, ct);
        }
        catch
        {
            return null;
        }
    }

    public static string ReadString(JsonElement obj, string prop)
    {
        if (obj.TryGetProperty(prop, out var el) && el.ValueKind == JsonValueKind.String)
        {
            return el.GetString() ?? "";
        }
        return "";
    }

    public static long ReadLong(JsonElement obj, string prop)
    {
        if (!obj.TryGetProperty(prop, out var el)) return 0;
        if (el.ValueKind == JsonValueKind.Number && el.TryGetInt64(out long v)) return v;
        if (el.ValueKind == JsonValueKind.String && long.TryParse(el.GetString(), out long s)) return s;
        return 0;
    }

    public static void AddStatCount(Dictionary<string, string> stats, string key, long count)
    {
        if (count <= 0) return;
        stats[key] = FormatCompactCount(count);
    }

    public static string FormatCompactCount(long count)
    {
        if (count >= 100_000_000) return $"{count / 100_000_000.0:0.#}亿";
        if (count >= 10_000) return $"{count / 10_000.0:0.#}万";
        return count.ToString("N0");
    }

    public static string FormatDuration(long seconds)
    {
        if (seconds <= 0) return "";
        var ts = TimeSpan.FromSeconds(seconds);
        return ts.TotalHours >= 1
            ? $"{(int)ts.TotalHours}:{ts.Minutes:D2}:{ts.Seconds:D2}"
            : $"{ts.Minutes:D2}:{ts.Seconds:D2}";
    }

    public static string TruncatePreservingNewlines(string? raw, int maxChars)
    {
        if (string.IsNullOrWhiteSpace(raw)) return "";
        string normalized = raw.Replace("\r\n", "\n").Replace('\r', '\n').Trim();
        normalized = Regex.Replace(normalized, @"\n{3,}", "\n\n");
        if (normalized.Length <= maxChars) return normalized;
        return normalized[..Math.Max(0, maxChars - 1)].TrimEnd() + "…";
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
