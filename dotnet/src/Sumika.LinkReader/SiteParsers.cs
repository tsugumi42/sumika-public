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

    [GeneratedRegex(@"^/(?:i/web|(?<user>[A-Za-z0-9_]+))/status/(?<id>\d+)", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex StatusPathRegex();

    public bool CanHandle(Uri uri)
    {
        string h = uri.Host.ToLowerInvariant();
        bool hostOk = h is "x.com" or "www.x.com" or "mobile.x.com"
            or "twitter.com" or "www.twitter.com" or "mobile.twitter.com"
            or "fxtwitter.com" or "www.fxtwitter.com"
            or "vxtwitter.com" or "www.vxtwitter.com"
            or "fixupx.com" or "www.fixupx.com"
            or "fixvx.com" or "www.fixvx.com";
        return hostOk && StatusPathRegex().IsMatch(uri.AbsolutePath);
    }

    public async Task<LinkParseResult?> ParseAsync(Uri uri, HttpClient http, LinkReaderOptions options, CancellationToken ct)
    {
        var m = StatusPathRegex().Match(uri.AbsolutePath);
        if (!m.Success)
        {
            return null;
        }

        string user = m.Groups["user"].Success && !string.IsNullOrWhiteSpace(m.Groups["user"].Value)
            ? m.Groups["user"].Value
            : "i";
        string id = m.Groups["id"].Value;
        string apiUrl = $"https://api.fxtwitter.com/{user}/status/{id}";

        using var req = new HttpRequestMessage(HttpMethod.Get, apiUrl);
        req.Headers.TryAddWithoutValidation("Accept", "application/json");
        using var resp = await http.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct);
        if (!resp.IsSuccessStatusCode)
        {
            return await HandleFxTwitterMissAsync(uri, user, id, http, options, ct);
        }

        string json = await LinkHttpHelper.ReadBoundedStringAsync(resp.Content, options.MaxResponseBytes, ct);
        using var doc = JsonDocument.Parse(json);
        if (!doc.RootElement.TryGetProperty("tweet", out var tweet) || tweet.ValueKind != JsonValueKind.Object)
        {
            return await HandleFxTwitterMissAsync(uri, user, id, http, options, ct);
        }

        string authorName = "";
        string screenName = user;
        string avatarUrl = "";
        string verificationType = "";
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
            verificationType = ReadVerificationType(author);
        }

        string text = tweet.TryGetProperty("text", out var t) ? (t.GetString() ?? "") : "";
        text = ApplyFacetUrlDisplay(text, tweet);
        string srcLang = MapLanguageName(tweet.TryGetProperty("lang", out var lg) ? lg.GetString() : null);
        bool possiblySensitive = tweet.TryGetProperty("possibly_sensitive", out var psEl) && psEl.ValueKind == JsonValueKind.True;
        string replyingTo = ReadReplyingTo(tweet);
        string communityName = "";
        if (tweet.TryGetProperty("community", out var commEl) && commEl.ValueKind == JsonValueKind.Object
            && commEl.TryGetProperty("name", out var cnEl))
        {
            communityName = (cnEl.GetString() ?? "").Trim();
        }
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
            string qObjType = qEl.TryGetProperty("type", out var qtType) ? (qtType.GetString() ?? "") : "";
            if (string.Equals(qObjType, "tombstone", StringComparison.OrdinalIgnoreCase))
            {
                string tombMsg = qEl.TryGetProperty("message", out var tmEl) ? (tmEl.GetString() ?? "").Trim() : "";
                if (string.IsNullOrWhiteSpace(tombMsg))
                {
                    string reason = qEl.TryGetProperty("reason", out var rEl) ? (rEl.GetString() ?? "") : "";
                    tombMsg = reason switch
                    {
                        "deleted" => "此帖子已被作者删除",
                        "suspended" => "此账号已被冻结",
                        "private" => "此帖子来自受保护账号",
                        "blocked" => "此帖子不可查看",
                        _ => "此帖子不可用",
                    };
                }
                quotedPost = new QuotedLinkPost
                {
                    IsTombstone = true,
                    Text = tombMsg,
                };
            }
            else
            {
                string qAuthor = "";
                string qHandle = "";
                string qAvatar = "";
                string qVerify = "";
                if (qEl.TryGetProperty("author", out var qa) && qa.ValueKind == JsonValueKind.Object)
                {
                    if (qa.TryGetProperty("name", out var qn)) qAuthor = qn.GetString() ?? "";
                    if (qa.TryGetProperty("screen_name", out var qsn)) qHandle = qsn.GetString() ?? "";
                    if (qa.TryGetProperty("avatar_url", out var qav)) qAvatar = qav.GetString() ?? "";
                    qVerify = ReadVerificationType(qa);
                }
                string qText = qEl.TryGetProperty("text", out var qt) ? (qt.GetString() ?? "") : "";
                qText = ApplyFacetUrlDisplay(qText, qEl);
                string qLang = MapLanguageName(qEl.TryGetProperty("lang", out var qlg) ? qlg.GetString() : null);
                string qThumb = "";
                bool qIsVideo = false;
                string qPublished = "";
                string qCardSummary = "";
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
                if (qEl.TryGetProperty("card", out var qCardEl) && qCardEl.ValueKind == JsonValueKind.Object)
                {
                    string qcd = qCardEl.TryGetProperty("domain", out var dEl) ? (dEl.GetString() ?? "").Trim() : "";
                    string qct = qCardEl.TryGetProperty("title", out var tEl) ? (tEl.GetString() ?? "").Trim() : "";
                    qCardSummary = string.Join(" · ", new[] { qcd, qct }.Where(s => !string.IsNullOrWhiteSpace(s)));
                    if (string.IsNullOrWhiteSpace(qThumb) && qCardEl.TryGetProperty("image", out var qci) && qci.ValueKind == JsonValueKind.Object
                        && qci.TryGetProperty("url", out var qciu) && !string.IsNullOrWhiteSpace(qciu.GetString()))
                    {
                        qThumb = qciu.GetString()!;
                    }
                }
                else if (qEl.TryGetProperty("poll", out var qPollEl) && qPollEl.ValueKind == JsonValueKind.Object)
                {
                    long qVotes = LinkHttpHelper.ReadLong(qPollEl, "total_votes");
                    qCardSummary = qVotes > 0 ? $"投票 · {qVotes:N0} 票" : "包含投票";
                }
                if (!string.IsNullOrWhiteSpace(qText) || !string.IsNullOrWhiteSpace(qAuthor))
                {
                    quotedPost = new QuotedLinkPost
                    {
                        Author = string.IsNullOrWhiteSpace(qAuthor) ? $"@{qHandle}" : qAuthor.Trim(),
                        AuthorHandle = string.IsNullOrWhiteSpace(qHandle) ? "" : $"@{qHandle}",
                        AuthorAvatarUrl = qAvatar,
                        VerificationType = qVerify,
                        Text = LinkHttpHelper.TruncatePreservingNewlines(qText, 1500),
                        SourceLanguage = qLang,
                        ThumbnailUrl = qThumb,
                        IsVideo = qIsVideo,
                        CardSummary = qCardSummary,
                        PublishedAt = qPublished,
                    };
                }
            }
        }

        var stats = new Dictionary<string, string>(StringComparer.Ordinal);
        LinkHttpHelper.AddStatCount(stats, "replies", LinkHttpHelper.ReadLong(tweet, "replies"));
        LinkHttpHelper.AddStatCount(stats, "retweets", LinkHttpHelper.ReadLong(tweet, "retweets"));
        LinkHttpHelper.AddStatCount(stats, "likes", LinkHttpHelper.ReadLong(tweet, "likes"));
        LinkHttpHelper.AddStatCount(stats, "views", LinkHttpHelper.ReadLong(tweet, "views"));

        var images = new List<string>();
        var videos = new List<string>();
        var gifUrls = new List<string>();
        var mediaSlots = new List<LinkMediaSlot>();
        if (tweet.TryGetProperty("media", out var media)
            && media.ValueKind == JsonValueKind.Object)
        {
            if (media.TryGetProperty("all", out var allArr) && allArr.ValueKind == JsonValueKind.Array && allArr.GetArrayLength() > 0)
            {
                foreach (var item in allArr.EnumerateArray())
                {
                    string mType = item.TryGetProperty("type", out var mt) ? (mt.GetString() ?? "") : "";
                    bool isGif = string.Equals(mType, "gif", StringComparison.OrdinalIgnoreCase);
                    if (string.Equals(mType, "video", StringComparison.OrdinalIgnoreCase) || isGif)
                    {
                        string vUrl = item.TryGetProperty("url", out var vu) ? (vu.GetString() ?? "") : "";
                        string thUrl = item.TryGetProperty("thumbnail_url", out var th) ? (th.GetString() ?? "") : "";
                        long durSec = (long)Math.Round(item.TryGetProperty("duration", out var dEl) && dEl.TryGetDouble(out double dv) ? dv : 0);
                        if (!string.IsNullOrWhiteSpace(vUrl))
                        {
                            if (isGif) gifUrls.Add(vUrl);
                            else videos.Add(vUrl);
                        }
                        if (!string.IsNullOrWhiteSpace(thUrl))
                        {
                            images.Add(thUrl);
                            mediaSlots.Add(new LinkMediaSlot
                            {
                                ThumbnailUrl = thUrl,
                                IsVideo = true,
                                IsGif = isGif,
                                DurationText = isGif ? "GIF" : LinkHttpHelper.FormatDuration(durSec),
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
            if (images.Count == 0 && media.TryGetProperty("external", out var extEl) && extEl.ValueKind == JsonValueKind.Object)
            {
                string extThumb = extEl.TryGetProperty("thumbnail_url", out var et) ? (et.GetString() ?? "").Trim() : "";
                if (!string.IsNullOrWhiteSpace(extThumb))
                {
                    images.Add(extThumb);
                    mediaSlots.Add(new LinkMediaSlot { ThumbnailUrl = extThumb, IsVideo = true, DurationText = "外站视频" });
                }
            }
            if (images.Count == 0 && media.TryGetProperty("broadcast", out var bcEl) && bcEl.ValueKind == JsonValueKind.Object)
            {
                string bcThumb = "";
                if (bcEl.TryGetProperty("thumbnail", out var bth) && bth.ValueKind == JsonValueKind.Object)
                {
                    foreach (string k in new[] { "original", "large", "x_large", "medium", "small" })
                    {
                        if (bth.TryGetProperty(k, out var sub) && sub.ValueKind == JsonValueKind.Object
                            && sub.TryGetProperty("url", out var bu) && !string.IsNullOrWhiteSpace(bu.GetString()))
                        {
                            bcThumb = bu.GetString()!.Trim();
                            break;
                        }
                    }
                }
                string bcState = bcEl.TryGetProperty("state", out var bs) ? (bs.GetString() ?? "") : "";
                if (!string.IsNullOrWhiteSpace(bcThumb))
                {
                    images.Add(bcThumb);
                    mediaSlots.Add(new LinkMediaSlot
                    {
                        ThumbnailUrl = bcThumb,
                        IsVideo = true,
                        DurationText = string.Equals(bcState, "RUNNING", StringComparison.OrdinalIgnoreCase) ? "LIVE" : "直播回放",
                    });
                }
            }
        }

        LinkPoll? poll = ParsePoll(tweet);
        LinkArticle? article = ParseArticle(tweet);
        string communityNote = ParseCommunityNote(tweet);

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
        string finalSummary = LinkHttpHelper.TruncatePreservingNewlines(text, 4000);
        if (article is not null && (string.IsNullOrWhiteSpace(finalSummary) || finalSummary.StartsWith("https://x.com/i/article/", StringComparison.OrdinalIgnoreCase)))
        {
            finalSummary = "";
        }
        return new LinkParseResult
        {
            Ok = true,
            InputUrl = uri.AbsoluteUri,
            CanonicalUrl = $"https://x.com/{screenName}/status/{id}",
            Site = SiteName,
            Title = article?.Title ?? "",
            Author = displayAuthor,
            AuthorHandle = $"@{screenName}",
            AuthorAvatarUrl = avatarUrl,
            VerificationType = verificationType,
            ReplyingTo = replyingTo,
            CommunityName = communityName,
            PossiblySensitive = possiblySensitive,
            PublishedAt = publishedAt,
            PublishedAtMs = publishedAtMs,
            IsVideo = videos.Count > 0,
            MediaCount = Math.Max(images.Count, videos.Count),
            QuotedPost = quotedPost,
            LinkCard = linkCard,
            Poll = poll,
            Article = article,
            CommunityNote = communityNote,
            MediaSlots = mediaSlots,
            Stats = stats,
            Summary = finalSummary,
            SourceLanguage = srcLang,
            ImageUrls = images,
            VideoUrls = videos,
            GifUrls = gifUrls,
            FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };
    }

    private static string ReadVerificationType(JsonElement author)
    {
        if (!author.TryGetProperty("verification", out var vEl) || vEl.ValueKind != JsonValueKind.Object)
        {
            return "";
        }
        if (!vEl.TryGetProperty("verified", out var vf) || vf.ValueKind != JsonValueKind.True)
        {
            return "";
        }
        string rawType = vEl.TryGetProperty("type", out var vt) ? (vt.GetString() ?? "").Trim().ToLowerInvariant() : "";
        return rawType is "organization" or "government" or "individual" ? rawType : "individual";
    }

    private static string ReadReplyingTo(JsonElement tweet)
    {
        if (!tweet.TryGetProperty("replying_to", out var rEl)) return "";
        if (rEl.ValueKind == JsonValueKind.String)
        {
            string s = (rEl.GetString() ?? "").Trim().TrimStart('@');
            return string.IsNullOrWhiteSpace(s) ? "" : $"@{s}";
        }
        if (rEl.ValueKind == JsonValueKind.Object && rEl.TryGetProperty("screen_name", out var sn))
        {
            string s = (sn.GetString() ?? "").Trim().TrimStart('@');
            return string.IsNullOrWhiteSpace(s) ? "" : $"@{s}";
        }
        return "";
    }

    private static string ApplyFacetUrlDisplay(string text, JsonElement container)
    {
        if (string.IsNullOrWhiteSpace(text)) return text;
        JsonElement facets = default;
        bool hasFacets = false;
        if (container.TryGetProperty("raw_text", out var rt) && rt.ValueKind == JsonValueKind.Object
            && rt.TryGetProperty("facets", out var f1) && f1.ValueKind == JsonValueKind.Array)
        {
            facets = f1;
            hasFacets = true;
        }
        else if (container.TryGetProperty("facets", out var f2) && f2.ValueKind == JsonValueKind.Array)
        {
            facets = f2;
            hasFacets = true;
        }
        if (!hasFacets) return text;

        string result = text;
        foreach (var f in facets.EnumerateArray())
        {
            string fType = f.TryGetProperty("type", out var ft) ? (ft.GetString() ?? "") : "";
            if (!string.Equals(fType, "url", StringComparison.OrdinalIgnoreCase)) continue;
            string display = f.TryGetProperty("display", out var fd) ? (fd.GetString() ?? "").Trim() : "";
            if (string.IsNullOrWhiteSpace(display)) continue;
            string replacement = f.TryGetProperty("replacement", out var fr) ? (fr.GetString() ?? "").Trim() : "";
            string original = f.TryGetProperty("original", out var fo) ? (fo.GetString() ?? "").Trim() : "";
            if (!string.IsNullOrWhiteSpace(replacement) && result.Contains(replacement, StringComparison.Ordinal))
            {
                result = result.Replace(replacement, display, StringComparison.Ordinal);
            }
            else if (!string.IsNullOrWhiteSpace(original) && result.Contains(original, StringComparison.Ordinal))
            {
                result = result.Replace(original, display, StringComparison.Ordinal);
            }
        }
        return result;
    }

    private static LinkPoll? ParsePoll(JsonElement tweet)
    {
        if (!tweet.TryGetProperty("poll", out var pEl) || pEl.ValueKind != JsonValueKind.Object) return null;
        if (!pEl.TryGetProperty("choices", out var chArr) || chArr.ValueKind != JsonValueKind.Array) return null;

        var choices = new List<PollChoiceItem>();
        foreach (var ch in chArr.EnumerateArray())
        {
            string label = ch.TryGetProperty("label", out var l) ? (l.GetString() ?? "").Trim() : "";
            if (string.IsNullOrWhiteSpace(label)) continue;
            long count = LinkHttpHelper.ReadLong(ch, "count");
            double pct = ch.TryGetProperty("percentage", out var pctEl) && pctEl.TryGetDouble(out double d) ? d : 0;
            choices.Add(new PollChoiceItem { Label = label, Count = count, Percentage = pct });
        }
        if (choices.Count == 0) return null;

        long total = LinkHttpHelper.ReadLong(pEl, "total_votes");
        string timeLeft = pEl.TryGetProperty("time_left_en", out var tl) ? (tl.GetString() ?? "").Trim() : "";
        if (string.Equals(timeLeft, "Final results", StringComparison.OrdinalIgnoreCase)) timeLeft = "最终结果";
        return new LinkPoll { Choices = choices, TotalVotes = total, TimeLeft = timeLeft };
    }

    private static LinkArticle? ParseArticle(JsonElement tweet)
    {
        if (!tweet.TryGetProperty("article", out var aEl) || aEl.ValueKind != JsonValueKind.Object) return null;
        string title = aEl.TryGetProperty("title", out var tEl) ? (tEl.GetString() ?? "").Trim() : "";
        string preview = aEl.TryGetProperty("preview_text", out var pEl) ? (pEl.GetString() ?? "").Trim() : "";

        if (aEl.TryGetProperty("content", out var cEl) && cEl.ValueKind == JsonValueKind.Object
            && cEl.TryGetProperty("blocks", out var blocks) && blocks.ValueKind == JsonValueKind.Array)
        {
            var sb = new StringBuilder();
            foreach (var blk in blocks.EnumerateArray())
            {
                string bt = blk.TryGetProperty("text", out var btEl) ? (btEl.GetString() ?? "").Trim() : "";
                if (string.IsNullOrWhiteSpace(bt)) continue;
                if (sb.Length > 0) sb.Append('\n');
                sb.Append(bt);
                if (sb.Length >= 420) break;
            }
            if (sb.Length > preview.Length)
            {
                preview = LinkHttpHelper.TruncatePreservingNewlines(sb.ToString(), 420);
            }
        }

        string coverUrl = "";
        if (aEl.TryGetProperty("cover_media", out var cmEl) && cmEl.ValueKind == JsonValueKind.Object
            && cmEl.TryGetProperty("media_info", out var miEl) && miEl.ValueKind == JsonValueKind.Object)
        {
            foreach (string k in new[] { "original_img_url", "media_url_https", "media_url" })
            {
                if (miEl.TryGetProperty(k, out var uEl) && !string.IsNullOrWhiteSpace(uEl.GetString()))
                {
                    coverUrl = uEl.GetString()!.Trim();
                    break;
                }
            }
        }

        if (string.IsNullOrWhiteSpace(title) && string.IsNullOrWhiteSpace(preview) && string.IsNullOrWhiteSpace(coverUrl))
        {
            return null;
        }
        return new LinkArticle
        {
            Title = title,
            PreviewText = preview,
            CoverImageUrl = coverUrl,
        };
    }

    private static string ParseCommunityNote(JsonElement tweet)
    {
        if (!tweet.TryGetProperty("community_note", out var cnEl) || cnEl.ValueKind != JsonValueKind.Object) return "";
        string note = cnEl.TryGetProperty("text", out var tEl) ? (tEl.GetString() ?? "").Trim() : "";
        if (string.IsNullOrWhiteSpace(note)) return "";
        return LinkHttpHelper.TruncatePreservingNewlines(ApplyFacetUrlDisplay(note, cnEl), 1200);
    }

    private static string _cachedXWebBearer = "";
    private static readonly SemaphoreSlim _bearerLock = new(1, 1);

    private const string XGraphQlTweetQueryId = "U8lc5aomF5krJzZ9vJ9wxg";
    private const string XGraphQlFeaturesJson =
        "{\"creator_subscriptions_tweet_preview_api_enabled\":true,\"communities_web_enable_tweet_community_results_fetch\":true,\"c9s_tweet_anatomy_moderator_badge_enabled\":true,\"articles_preview_enabled\":true,\"responsive_web_edit_tweet_api_enabled\":true,\"graphql_is_translatable_rweb_tweet_is_translatable_enabled\":true,\"view_counts_everywhere_api_enabled\":true,\"longform_notetweets_consumption_enabled\":true,\"responsive_web_twitter_article_tweet_consumption_enabled\":true,\"tweet_awards_web_tipping_enabled\":false,\"freedom_of_speech_not_reach_fetch_enabled\":true,\"standardized_nudges_misinfo\":true,\"tweet_with_visibility_results_prefer_gql_limited_actions_policy_enabled\":true,\"longform_notetweets_rich_text_read_enabled\":true,\"longform_notetweets_inline_media_enabled\":true,\"responsive_web_enhance_cards_enabled\":false}";

    private async Task<LinkParseResult> HandleFxTwitterMissAsync(Uri uri, string user, string id, HttpClient http, LinkReaderOptions options, CancellationToken ct)
    {
        var auth = options.ResolveAuth();
        if (auth.HasXAuth)
        {
            var authed = await TryParseViaAuthenticatedGraphQlAsync(uri, user, id, http, options, auth, ct);
            if (authed is not null) return authed;
        }

        string notice = auth.HasXAuth
            ? "该推文无法读取（可能已删除、账号受保护，或当前 X 登录态已过期）。"
            : "该推文受年龄限制或需要登录 X 查看。\n可在 Hub「平台登录态管理」中填写 X Cookie（auth_token / ct0）以自动解析。";
        return new LinkParseResult
        {
            Ok = true,
            InputUrl = uri.AbsoluteUri,
            CanonicalUrl = $"https://x.com/{user}/status/{id}",
            Site = SiteName,
            Author = $"@{user}",
            AuthorHandle = $"@{user}",
            Summary = notice,
            SourceLanguage = "中文",
            FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };
    }

    private async Task<LinkParseResult?> TryParseViaAuthenticatedGraphQlAsync(
        Uri uri,
        string fallbackUser,
        string id,
        HttpClient http,
        LinkReaderOptions options,
        PlatformAuthCredentials auth,
        CancellationToken ct)
    {
        try
        {
            string bearer = await ResolveXWebBearerAsync(http, ct);
            if (string.IsNullOrWhiteSpace(bearer)) return null;

            string variables = JsonSerializer.Serialize(new
            {
                tweetId = id,
                withCommunity = true,
                includePromotedContent = false,
                withVoice = false,
            });
            string gqlUrl = $"https://x.com/i/api/graphql/{XGraphQlTweetQueryId}/TweetResultByRestId?variables={Uri.EscapeDataString(variables)}&features={Uri.EscapeDataString(XGraphQlFeaturesJson)}";

            using var req = new HttpRequestMessage(HttpMethod.Get, gqlUrl);
            req.Headers.TryAddWithoutValidation("Authorization", $"Bearer {bearer}");
            req.Headers.TryAddWithoutValidation("Cookie", $"auth_token={auth.XAuthToken.Trim()}; ct0={auth.XCt0.Trim()}");
            req.Headers.TryAddWithoutValidation("x-csrf-token", auth.XCt0.Trim());
            req.Headers.TryAddWithoutValidation("x-twitter-auth-type", "OAuth2Session");
            req.Headers.TryAddWithoutValidation("x-twitter-active-user", "yes");
            req.Headers.TryAddWithoutValidation("Accept", "application/json");
            req.Headers.Referrer = new Uri($"https://x.com/{fallbackUser}/status/{id}");

            using var resp = await http.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct);
            if (!resp.IsSuccessStatusCode) return null;

            string json = await LinkHttpHelper.ReadBoundedStringAsync(resp.Content, options.MaxResponseBytes, ct);
            using var doc = JsonDocument.Parse(json);
            if (!doc.RootElement.TryGetProperty("data", out var data) || data.ValueKind != JsonValueKind.Object
                || !data.TryGetProperty("tweetResult", out var tr) || tr.ValueKind != JsonValueKind.Object
                || !tr.TryGetProperty("result", out var resultEl) || resultEl.ValueKind != JsonValueKind.Object)
            {
                return null;
            }

            return ParseGraphQlTweetResult(resultEl, uri, fallbackUser, id);
        }
        catch
        {
            return null;
        }
    }

    private static async Task<string> ResolveXWebBearerAsync(HttpClient http, CancellationToken ct)
    {
        if (!string.IsNullOrEmpty(_cachedXWebBearer)) return _cachedXWebBearer;
        await _bearerLock.WaitAsync(ct);
        try
        {
            if (!string.IsNullOrEmpty(_cachedXWebBearer)) return _cachedXWebBearer;

            // Source 1: Try x.com main web bundle
            try
            {
                using var homeReq = new HttpRequestMessage(HttpMethod.Get, "https://x.com/");
                homeReq.Headers.TryAddWithoutValidation("Accept", "text/html");
                using var homeResp = await http.SendAsync(homeReq, HttpCompletionOption.ResponseHeadersRead, ct);
                if (homeResp.IsSuccessStatusCode)
                {
                    string html = await LinkHttpHelper.ReadBoundedStringAsync(homeResp.Content, 512 * 1024, ct);
                    var jsMatch = Regex.Match(html, @"https://abs\.twimg\.com/responsive-web/client-web[^""']+/main\.[^""']+\.js", RegexOptions.IgnoreCase);
                    if (jsMatch.Success)
                    {
                        using var jsResp = await http.GetAsync(jsMatch.Value, HttpCompletionOption.ResponseHeadersRead, ct);
                        if (jsResp.IsSuccessStatusCode)
                        {
                            string js = await LinkHttpHelper.ReadBoundedStringAsync(jsResp.Content, 4 * 1024 * 1024, ct);
                            var bMatch = Regex.Match(js, @"Bearer\s+(A{10,}[A-Za-z0-9%\-_=]+)");
                            if (bMatch.Success)
                            {
                                _cachedXWebBearer = bMatch.Groups[1].Value;
                                return _cachedXWebBearer;
                            }
                        }
                    }
                }
            }
            catch { }

            // Source 2: Fallback to upstream FxEmbed public web client constants
            try
            {
                using var resp = await http.GetAsync("https://raw.githubusercontent.com/FxEmbed/FxEmbed/main/src/constants.ts", HttpCompletionOption.ResponseHeadersRead, ct);
                if (resp.IsSuccessStatusCode)
                {
                    string ts = await LinkHttpHelper.ReadBoundedStringAsync(resp.Content, 256 * 1024, ct);
                    var bMatch = Regex.Match(ts, @"Bearer\s+(A{10,}[A-Za-z0-9%\-_=]+)");
                    if (bMatch.Success)
                    {
                        _cachedXWebBearer = bMatch.Groups[1].Value;
                    }
                }
            }
            catch { }

            return _cachedXWebBearer;
        }
        finally
        {
            _bearerLock.Release();
        }
    }

    public static LinkParseResult? ParseGraphQlTweetResult(JsonElement resultEl, Uri uri, string fallbackUser, string id)
    {
        var tw = resultEl;
        if (tw.TryGetProperty("__typename", out var tn) && string.Equals(tn.GetString(), "TweetWithVisibilityResults", StringComparison.OrdinalIgnoreCase)
            && tw.TryGetProperty("tweet", out var inner) && inner.ValueKind == JsonValueKind.Object)
        {
            tw = inner;
        }
        if (!tw.TryGetProperty("legacy", out var legacy) || legacy.ValueKind != JsonValueKind.Object)
        {
            return null;
        }

        string authorName = "";
        string screenName = fallbackUser;
        string avatarUrl = "";
        string verifyType = "";
        if (tw.TryGetProperty("core", out var core) && core.ValueKind == JsonValueKind.Object
            && core.TryGetProperty("user_results", out var ur) && ur.ValueKind == JsonValueKind.Object
            && ur.TryGetProperty("result", out var uRes) && uRes.ValueKind == JsonValueKind.Object)
        {
            if (uRes.TryGetProperty("is_blue_verified", out var bv) && bv.ValueKind == JsonValueKind.True)
            {
                verifyType = "individual";
            }
            if (uRes.TryGetProperty("core", out var uCore) && uCore.ValueKind == JsonValueKind.Object)
            {
                string cn = LinkHttpHelper.ReadString(uCore, "name");
                if (!string.IsNullOrWhiteSpace(cn)) authorName = cn;
                string csn = LinkHttpHelper.ReadString(uCore, "screen_name");
                if (!string.IsNullOrWhiteSpace(csn)) screenName = csn;
            }
            if (uRes.TryGetProperty("avatar", out var uAv) && uAv.ValueKind == JsonValueKind.Object)
            {
                string avu = LinkHttpHelper.ReadString(uAv, "image_url");
                if (!string.IsNullOrWhiteSpace(avu)) avatarUrl = avu.Replace("_normal", "_200x200", StringComparison.Ordinal);
            }
            if (uRes.TryGetProperty("legacy", out var uLeg) && uLeg.ValueKind == JsonValueKind.Object)
            {
                if (string.IsNullOrWhiteSpace(authorName)) authorName = LinkHttpHelper.ReadString(uLeg, "name");
                string sn = LinkHttpHelper.ReadString(uLeg, "screen_name");
                if (!string.IsNullOrWhiteSpace(sn)) screenName = sn;
                if (string.IsNullOrWhiteSpace(avatarUrl)) avatarUrl = LinkHttpHelper.ReadString(uLeg, "profile_image_url_https").Replace("_normal", "_200x200", StringComparison.Ordinal);
                string vRaw = LinkHttpHelper.ReadString(uLeg, "verified_type");
                if (string.Equals(vRaw, "Business", StringComparison.OrdinalIgnoreCase)) verifyType = "organization";
                else if (string.Equals(vRaw, "Government", StringComparison.OrdinalIgnoreCase)) verifyType = "government";
            }
        }

        string text = LinkHttpHelper.ReadString(legacy, "full_text");
        if (tw.TryGetProperty("note_tweet", out var nt) && nt.ValueKind == JsonValueKind.Object
            && nt.TryGetProperty("note_tweet_results", out var ntr) && ntr.ValueKind == JsonValueKind.Object
            && ntr.TryGetProperty("result", out var ntRes) && ntRes.ValueKind == JsonValueKind.Object)
        {
            string noteText = LinkHttpHelper.ReadString(ntRes, "text");
            if (!string.IsNullOrWhiteSpace(noteText)) text = noteText;
        }
        text = WebUtility.HtmlDecode(text);

        // Strip trailing media t.co shortlink
        if (legacy.TryGetProperty("entities", out var ent) && ent.ValueKind == JsonValueKind.Object
            && ent.TryGetProperty("urls", out var urlArr) && urlArr.ValueKind == JsonValueKind.Array)
        {
            foreach (var u in urlArr.EnumerateArray())
            {
                string shortUrl = LinkHttpHelper.ReadString(u, "url");
                string displayUrl = LinkHttpHelper.ReadString(u, "display_url");
                if (!string.IsNullOrWhiteSpace(shortUrl) && !string.IsNullOrWhiteSpace(displayUrl))
                {
                    text = text.Replace(shortUrl, displayUrl, StringComparison.Ordinal);
                }
            }
        }

        var images = new List<string>();
        var videos = new List<string>();
        var gifUrls = new List<string>();
        var mediaSlots = new List<LinkMediaSlot>();
        if (legacy.TryGetProperty("extended_entities", out var extEnt) && extEnt.ValueKind == JsonValueKind.Object
            && extEnt.TryGetProperty("media", out var mediaArr) && mediaArr.ValueKind == JsonValueKind.Array)
        {
            foreach (var mItem in mediaArr.EnumerateArray())
            {
                string shortUrl = LinkHttpHelper.ReadString(mItem, "url");
                if (!string.IsNullOrWhiteSpace(shortUrl))
                {
                    text = text.Replace(shortUrl, "", StringComparison.Ordinal).Trim();
                }
                string mType = LinkHttpHelper.ReadString(mItem, "type");
                string mUrl = LinkHttpHelper.ReadString(mItem, "media_url_https");
                if (mType is "video" or "animated_gif")
                {
                    string bestMp4 = "";
                    long bestBr = -1;
                    long durMs = 0;
                    if (mItem.TryGetProperty("video_info", out var vi) && vi.ValueKind == JsonValueKind.Object)
                    {
                        durMs = LinkHttpHelper.ReadLong(vi, "duration_millis");
                        if (vi.TryGetProperty("variants", out var vars) && vars.ValueKind == JsonValueKind.Array)
                        {
                            foreach (var v in vars.EnumerateArray())
                            {
                                if (!string.Equals(LinkHttpHelper.ReadString(v, "content_type"), "video/mp4", StringComparison.OrdinalIgnoreCase)) continue;
                                long br = LinkHttpHelper.ReadLong(v, "bitrate");
                                string vu = LinkHttpHelper.ReadString(v, "url");
                                if (!string.IsNullOrWhiteSpace(vu) && br >= bestBr)
                                {
                                    bestBr = br;
                                    bestMp4 = vu;
                                }
                            }
                        }
                    }
                    bool isGif = mType == "animated_gif";
                    if (!string.IsNullOrWhiteSpace(bestMp4))
                    {
                        if (isGif) gifUrls.Add(bestMp4);
                        else videos.Add(bestMp4);
                    }
                    if (!string.IsNullOrWhiteSpace(mUrl))
                    {
                        images.Add(mUrl);
                        mediaSlots.Add(new LinkMediaSlot
                        {
                            ThumbnailUrl = mUrl,
                            IsVideo = true,
                            IsGif = isGif,
                            DurationText = isGif ? "GIF" : LinkHttpHelper.FormatDuration((long)Math.Round(durMs / 1000.0)),
                        });
                    }
                }
                else if (!string.IsNullOrWhiteSpace(mUrl))
                {
                    images.Add(mUrl);
                    mediaSlots.Add(new LinkMediaSlot { ThumbnailUrl = mUrl, IsVideo = false });
                }
            }
        }

        string publishedAt = "";
        long publishedAtMs = 0;
        string createdStr = LinkHttpHelper.ReadString(legacy, "created_at");
        if (DateTimeOffset.TryParseExact(createdStr, "ddd MMM dd HH:mm:ss zzz yyyy", System.Globalization.CultureInfo.InvariantCulture, System.Globalization.DateTimeStyles.None, out var dto)
            || DateTimeOffset.TryParse(createdStr, out dto))
        {
            publishedAtMs = dto.ToUnixTimeMilliseconds();
            publishedAt = dto.ToLocalTime().ToString("yyyy-MM-dd HH:mm");
        }

        var stats = new Dictionary<string, string>(StringComparer.Ordinal);
        LinkHttpHelper.AddStatCount(stats, "replies", LinkHttpHelper.ReadLong(legacy, "reply_count"));
        LinkHttpHelper.AddStatCount(stats, "retweets", LinkHttpHelper.ReadLong(legacy, "retweet_count"));
        LinkHttpHelper.AddStatCount(stats, "likes", LinkHttpHelper.ReadLong(legacy, "favorite_count"));
        if (tw.TryGetProperty("views", out var vEl) && vEl.ValueKind == JsonValueKind.Object)
        {
            LinkHttpHelper.AddStatCount(stats, "views", LinkHttpHelper.ReadLong(vEl, "count"));
        }

        string replyingTo = LinkHttpHelper.ReadString(legacy, "in_reply_to_screen_name");
        if (!string.IsNullOrWhiteSpace(replyingTo)) replyingTo = $"@{replyingTo.TrimStart('@')}";
        bool sensitive = legacy.TryGetProperty("possibly_sensitive", out var ps) && ps.ValueKind == JsonValueKind.True;
        string srcLang = MapLanguageName(LinkHttpHelper.ReadString(legacy, "lang"));

        return new LinkParseResult
        {
            Ok = true,
            InputUrl = uri.AbsoluteUri,
            CanonicalUrl = $"https://x.com/{screenName}/status/{id}",
            Site = "X",
            Author = string.IsNullOrWhiteSpace(authorName) ? $"@{screenName}" : authorName.Trim(),
            AuthorHandle = $"@{screenName}",
            AuthorAvatarUrl = avatarUrl,
            VerificationType = verifyType,
            ReplyingTo = replyingTo,
            PossiblySensitive = sensitive,
            PublishedAt = publishedAt,
            PublishedAtMs = publishedAtMs,
            IsVideo = videos.Count > 0,
            MediaCount = Math.Max(images.Count, videos.Count),
            MediaSlots = mediaSlots,
            Stats = stats,
            Summary = LinkHttpHelper.TruncatePreservingNewlines(text, 4000),
            SourceLanguage = srcLang,
            ImageUrls = images,
            VideoUrls = videos,
            GifUrls = gifUrls,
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
        return (h is "www.bilibili.com" or "bilibili.com" or "m.bilibili.com")
            && BvidRegex().IsMatch(uri.AbsolutePath);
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
        using var req = new HttpRequestMessage(HttpMethod.Get, apiUrl);
        string biliCookie = LinkHttpHelper.FormatCookie(options.ResolveAuth().BilibiliCookie, "SESSDATA");
        if (!string.IsNullOrEmpty(biliCookie)) req.Headers.TryAddWithoutValidation("Cookie", biliCookie);
        using var resp = await http.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct);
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

        int totalPages = (int)Math.Max(1, LinkHttpHelper.ReadLong(data, "videos"));
        int currentPage = 1;
        string currentPageTitle = "";
        if (totalPages > 1)
        {
            var pMatch = Regex.Match(uri.Query ?? "", @"(?:^|[?&])p=(\d+)", RegexOptions.IgnoreCase);
            if (pMatch.Success && int.TryParse(pMatch.Groups[1].Value, out int parsedP) && parsedP >= 1)
            {
                currentPage = Math.Min(parsedP, totalPages);
            }
            if (data.TryGetProperty("pages", out var pagesArr) && pagesArr.ValueKind == JsonValueKind.Array)
            {
                int idx = 0;
                foreach (var pg in pagesArr.EnumerateArray())
                {
                    idx++;
                    int pgNum = (int)LinkHttpHelper.ReadLong(pg, "page");
                    if (pgNum == currentPage || (pgNum == 0 && idx == currentPage))
                    {
                        string part = LinkHttpHelper.ReadString(pg, "part").Trim();
                        if (!string.IsNullOrWhiteSpace(part) && !string.Equals(part, title.Trim(), StringComparison.OrdinalIgnoreCase))
                        {
                            currentPageTitle = part;
                        }
                        long pgDur = LinkHttpHelper.ReadLong(pg, "duration");
                        if (pgDur > 0) durationSec = pgDur;
                        break;
                    }
                }
            }
        }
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
            CanonicalUrl = totalPages > 1 && currentPage > 1
                ? $"https://www.bilibili.com/video/{bvid}?p={currentPage}"
                : $"https://www.bilibili.com/video/{bvid}",
            Site = SiteName,
            Title = title.Trim(),
            Author = owner.Trim(),
            AuthorAvatarUrl = ownerFace.StartsWith("//", StringComparison.Ordinal) ? $"https:{ownerFace}" : ownerFace,
            PublishedAt = pubdate > 0 ? DateTimeOffset.FromUnixTimeSeconds(pubdate).ToLocalTime().ToString("yyyy-MM-dd HH:mm") : "",
            DurationText = LinkHttpHelper.FormatDuration(durationSec),
            CurrentPage = totalPages > 1 ? currentPage : 0,
            TotalPages = totalPages > 1 ? totalPages : 0,
            CurrentPageTitle = currentPageTitle,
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
    private readonly ILinkSiteParser[] _targets =
    [
        new BilibiliSiteParser(),
        new BilibiliLiveSiteParser(),
        new BilibiliDynamicSiteParser(),
    ];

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
        foreach (var target in _targets)
        {
            if (target.CanHandle(finalUri))
            {
                return await target.ParseAsync(finalUri, http, options, ct);
            }
        }
        return null;
    }
}

public sealed partial class PixivSiteParser : ILinkSiteParser
{
    public string SiteName => "Pixiv";

    [GeneratedRegex(@"/(?:(?:en/)?artworks|i)/(?<id>\d+)", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex ArtworkRegex();

    [GeneratedRegex(@"[?&]illust_id=(?<id>\d+)", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex LegacyIllustQueryRegex();

    private static string? ExtractArtworkId(Uri uri)
    {
        var m = ArtworkRegex().Match(uri.AbsolutePath);
        if (m.Success) return m.Groups["id"].Value;
        var qm = LegacyIllustQueryRegex().Match(uri.Query);
        return qm.Success ? qm.Groups["id"].Value : null;
    }

    public bool CanHandle(Uri uri)
    {
        string h = uri.Host.ToLowerInvariant();
        bool hostOk = h is "www.pixiv.net" or "pixiv.net" or "touch.pixiv.net" or "phixiv.net" or "www.phixiv.net";
        return hostOk && ExtractArtworkId(uri) is not null;
    }

    public async Task<LinkParseResult?> ParseAsync(Uri uri, HttpClient http, LinkReaderOptions options, CancellationToken ct)
    {
        string? id = ExtractArtworkId(uri);
        if (string.IsNullOrEmpty(id))
        {
            return null;
        }
        string apiUrl = $"https://www.pixiv.net/ajax/illust/{id}";
        string pixivCookie = LinkHttpHelper.FormatCookie(options.ResolveAuth().PixivCookie, "PHPSESSID");
        using var req = new HttpRequestMessage(HttpMethod.Get, apiUrl);
        req.Headers.Referrer = new Uri($"https://www.pixiv.net/artworks/{id}");
        req.Headers.TryAddWithoutValidation("Accept", "application/json");
        if (!string.IsNullOrEmpty(pixivCookie)) req.Headers.TryAddWithoutValidation("Cookie", pixivCookie);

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
        return (h == "booth.pm" || h.EndsWith(".booth.pm", StringComparison.OrdinalIgnoreCase))
            && ItemRegex().IsMatch(uri.AbsolutePath);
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

        string? mediaType = resp.Content.Headers.ContentType?.MediaType;
        if (!string.IsNullOrWhiteSpace(mediaType)
            && !mediaType.Equals("text/html", StringComparison.OrdinalIgnoreCase)
            && !mediaType.Equals("application/xhtml+xml", StringComparison.OrdinalIgnoreCase))
        {
            return new LinkParseResult
            {
                Ok = false,
                InputUrl = uri.AbsoluteUri,
                CanonicalUrl = resp.RequestMessage?.RequestUri?.AbsoluteUri ?? uri.AbsoluteUri,
                Site = uri.Host,
                Error = $"non-html content: {mediaType}",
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

        if (string.IsNullOrWhiteSpace(title) && string.IsNullOrWhiteSpace(summary))
        {
            return new LinkParseResult
            {
                Ok = false,
                InputUrl = uri.AbsoluteUri,
                CanonicalUrl = resp.RequestMessage?.RequestUri?.AbsoluteUri ?? uri.AbsoluteUri,
                Site = uri.Host,
                Error = "empty html metadata",
                FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
            };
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

    public static async Task<string?> GetStringAsync(HttpClient http, string url, CancellationToken ct, int maxBytes = 512 * 1024, string? cookie = null)
    {
        try
        {
            using var req = new HttpRequestMessage(HttpMethod.Get, url);
            if (!string.IsNullOrWhiteSpace(cookie))
            {
                req.Headers.TryAddWithoutValidation("Cookie", cookie);
            }
            using var resp = await http.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct);
            if (!resp.IsSuccessStatusCode) return null;
            return await ReadBoundedStringAsync(resp.Content, maxBytes, ct);
        }
        catch
        {
            return null;
        }
    }

    public static string FormatCookie(string? raw, string defaultKey)
    {
        string s = (raw ?? "").Trim();
        if (string.IsNullOrEmpty(s)) return "";
        return s.Contains('=') ? s : $"{defaultKey}={s}";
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
