using System.Collections.Concurrent;
using System.Net.Http.Headers;
using System.Text;
using System.Text.Json;
using Sumika.Contracts;

namespace Sumika.Worker.AutoSource;

public sealed class AutoSourceProcessor
{
    private readonly HttpClient _http;
    private readonly Func<DateTimeOffset> _now;
    private readonly ConcurrentDictionary<string, DateTimeOffset> _cooldown = new(StringComparer.Ordinal);

    public AutoSourceProcessor(HttpClient http, Func<DateTimeOffset>? now = null)
    {
        _http = http;
        _now = now ?? (() => DateTimeOffset.UtcNow);
    }

    public async Task<AutoSourceResultRecord?> ProcessAsync(
        QqImageEventPayload img,
        AutoSourceConfig cfg,
        CancellationToken ct)
    {
        long nowMs = _now().ToUnixTimeMilliseconds();

        // Hard anti-loop guard: never process bot/system originated images.
        if (!string.Equals(img.ActorKind, "human", StringComparison.OrdinalIgnoreCase)
            && !string.Equals(img.ActorKind, "owner", StringComparison.OrdinalIgnoreCase))
        {
            return null;
        }

        if (!cfg.AllowsConversation(img.Conversation))
        {
            return null;
        }

        if (cfg.SkipStickers && img.Sticker)
        {
            return MakeSkip(nowMs, img, "skipped_sticker", "已跳过表情包/贴纸");
        }
        if (cfg.SkipAnimated && img.Animated)
        {
            return MakeSkip(nowMs, img, "skipped_animated", "已跳过动图");
        }

        string dedupeKey = $"{img.Conversation}|{img.Hash}";
        if (cfg.CooldownSec > 0 && _cooldown.TryGetValue(dedupeKey, out var lastAt))
        {
            if (_now() - lastAt < TimeSpan.FromSeconds(cfg.CooldownSec))
            {
                return MakeSkip(nowMs, img, "skipped_cooldown", "同会话同图冷却中");
            }
        }

        if (!IsLoopbackUrl(img.MediaUrl))
        {
            return MakeSkip(nowMs, img, "error", "媒体地址不是本机回环地址，已拒绝拉取");
        }

        byte[] imageBytes;
        try
        {
            imageBytes = await _http.GetByteArrayAsync(img.MediaUrl, ct);
            if (imageBytes.Length == 0)
            {
                return MakeSkip(nowMs, img, "error", "拉取到的图片为空");
            }
        }
        catch (Exception ex)
        {
            return MakeSkip(nowMs, img, "error", $"拉取原图失败：{ex.Message}");
        }

        return await EvaluateImageBytesAsync(img, imageBytes, cfg, dedupeKey, ct);
    }

    public async Task<AutoSourceResultRecord> EvaluateImageBytesAsync(
        QqImageEventPayload img,
        byte[] imageBytes,
        AutoSourceConfig cfg,
        string? dedupeKey,
        CancellationToken ct)
    {
        long nowMs = _now().ToUnixTimeMilliseconds();
        string pmBase = cfg.PixivMatcherBaseUrl.TrimEnd('/');

        JsonDocument searchDoc;
        try
        {
            using var form = new MultipartFormDataContent();
            var fileContent = new ByteArrayContent(imageBytes);
            fileContent.Headers.ContentType = new MediaTypeHeaderValue("application/octet-stream");
            form.Add(fileContent, "file", $"{img.Hash[..Math.Min(12, img.Hash.Length)]}.jpg");
            form.Add(new StringContent(cfg.AutoStashWild ? "true" : "false"), "auto_stash_wild");
            form.Add(new StringContent("false"), "all_ages_only");
            form.Add(new StringContent("true"), "rerank");

            using var resp = await _http.PostAsync($"{pmBase}/api/search", form, ct);
            string body = await resp.Content.ReadAsStringAsync(ct);
            if (!resp.IsSuccessStatusCode)
            {
                return MakeSkip(nowMs, img, "error", $"PixivMatcher 搜索返回 {(int)resp.StatusCode}：{Truncate(body, 140)}");
            }
            searchDoc = JsonDocument.Parse(body);
        }
        catch (Exception ex)
        {
            return MakeSkip(nowMs, img, "error", $"调用 PixivMatcher 失败：{ex.Message}");
        }

        using (searchDoc)
        {
            var root = searchDoc.RootElement;
            string contentType = "";
            double contentProb = 0;
            if (root.TryGetProperty("pre_analysis", out var pre) && pre.ValueKind == JsonValueKind.Object)
            {
                contentType = GetStr(pre, "content_type");
                contentProb = GetDouble(pre, "content_prob");
            }

            if (string.Equals(contentType, "not_painting", StringComparison.OrdinalIgnoreCase)
                && contentProb >= cfg.NonPaintingThreshold)
            {
                return new AutoSourceResultRecord(
                    nowMs, img.Conversation, img.Title, img.EventId, img.Seq, img.SenderName, img.Hash, img.ThumbUrl,
                    Outcome: "skipped_non_anime",
                    ContentType: contentType,
                    ContentProb: Math.Round(contentProb, 4),
                    MatchSource: "",
                    MatchScore: 0,
                    SourceTitle: "",
                    ArtistName: "",
                    SourceUrl: "",
                    StashedWild: false,
                    Replied: false,
                    ReplyText: "",
                    Note: $"非二次元插画（not_painting {contentProb:P0}），已跳过");
            }

            bool stashedWild = GetBool(root, "auto_stashed_wild") || GetBool(root, "in_inbox");
            string querySha = GetStr(root, "query_sha256");

            string matchSource = "";
            double matchScore = 0;
            string sourceTitle = "";
            string artistName = "";
            string sourceUrl = "";

            // 1. Check local exact library hit.
            if (root.TryGetProperty("exact_local_work", out var ew) && ew.ValueKind == JsonValueKind.Object)
            {
                string pixivUrl = GetStr(ew, "pixiv_url");
                string illustId = GetStr(ew, "illust_id");
                if (pixivUrl.Length == 0 && illustId.Length > 0 && !illustId.StartsWith("wild:", StringComparison.OrdinalIgnoreCase))
                {
                    pixivUrl = $"https://www.pixiv.net/artworks/{illustId}";
                }
                if (pixivUrl.Length > 0)
                {
                    matchSource = "local_exact";
                    matchScore = GetDouble(ew, "score");
                    sourceTitle = GetStr(ew, "title");
                    artistName = GetStr(ew, "artist_name");
                    sourceUrl = pixivUrl;
                }
            }

            // 2. Fallback to online multi-platform lookup when local misses.
            if (sourceUrl.Length == 0 && cfg.EnableOnlineLookup && querySha.Length > 0)
            {
                var onlineHit = await TryOnlineLookupAsync(pmBase, querySha, cfg.OnlineMinScore, ct);
                if (onlineHit is not null)
                {
                    matchSource = $"online:{onlineHit.Value.Platform}";
                    matchScore = onlineHit.Value.Score;
                    sourceTitle = onlineHit.Value.Title;
                    artistName = onlineHit.Value.Artist;
                    sourceUrl = onlineHit.Value.Url;
                }
            }

            if (sourceUrl.Length == 0)
            {
                if (dedupeKey is not null) _cooldown[dedupeKey] = _now();
                return new AutoSourceResultRecord(
                    nowMs, img.Conversation, img.Title, img.EventId, img.Seq, img.SenderName, img.Hash, img.ThumbUrl,
                    Outcome: "missed",
                    ContentType: contentType,
                    ContentProb: Math.Round(contentProb, 4),
                    MatchSource: "",
                    MatchScore: 0,
                    SourceTitle: "",
                    ArtistName: "",
                    SourceUrl: "",
                    StashedWild: stashedWild,
                    Replied: false,
                    ReplyText: "",
                    Note: stashedWild ? "未命中来源，已暂存 Wild Inbox" : "未命中来源");
            }

            string replyText = FormatReply(cfg.ReplyPrefix, sourceUrl, artistName, sourceTitle);
            bool replied = false;
            string note = cfg.AutoReply ? "命中来源" : "命中来源（仅观察模式，未自动回发）";

            if (cfg.AutoReply)
            {
                var (sent, errMsg) = await TrySendQqReplyAsync(img, cfg, replyText, ct);
                replied = sent;
                note = sent ? "命中来源并已回发 QQ" : $"命中来源但回发被拒/失败：{errMsg}";
            }

            if (dedupeKey is not null) _cooldown[dedupeKey] = _now();
            return new AutoSourceResultRecord(
                nowMs, img.Conversation, img.Title, img.EventId, img.Seq, img.SenderName, img.Hash, img.ThumbUrl,
                Outcome: "matched",
                ContentType: contentType,
                ContentProb: Math.Round(contentProb, 4),
                MatchSource: matchSource,
                MatchScore: Math.Round(matchScore, 4),
                SourceTitle: sourceTitle,
                ArtistName: artistName,
                SourceUrl: sourceUrl,
                StashedWild: stashedWild,
                Replied: replied,
                ReplyText: replyText,
                Note: note);
        }
    }

    private async Task<(string Platform, double Score, string Url, string Artist, string Title)?> TryOnlineLookupAsync(
        string pmBase,
        string sha256,
        double minScore,
        CancellationToken ct)
    {
        try
        {
            string payload = JsonSerializer.Serialize(new { sha256, hint_tags = Array.Empty<string>(), reset = false });
            using var content = new StringContent(payload, Encoding.UTF8, "application/json");
            using var resp = await _http.PostAsync($"{pmBase}/api/search/lookup-online", content, ct);
            if (!resp.IsSuccessStatusCode) return null;
            using var doc = JsonDocument.Parse(await resp.Content.ReadAsStringAsync(ct));

            JsonElement list = default;
            if (doc.RootElement.TryGetProperty("all_matches", out var allM) && allM.ValueKind == JsonValueKind.Array && allM.GetArrayLength() > 0)
            {
                list = allM;
            }
            else if (doc.RootElement.TryGetProperty("matches", out var m) && m.ValueKind == JsonValueKind.Array)
            {
                list = m;
            }
            if (list.ValueKind != JsonValueKind.Array) return null;

            foreach (var item in list.EnumerateArray())
            {
                double score = GetDouble(item, "visual_score");
                if (score < minScore) continue;
                string url = FirstNonEmpty(GetStr(item, "pixiv_url"), GetStr(item, "post_url"), GetStr(item, "source_url"));
                if (url.Length == 0) continue;
                string platform = FirstNonEmpty(GetStr(item, "platform"), "online");
                string artist = GetStr(item, "artist_name");
                string title = GetStr(item, "title");
                return (platform, score, url, artist, title);
            }
            return null;
        }
        catch
        {
            return null;
        }
    }

    private async Task<(bool Ok, string Error)> TrySendQqReplyAsync(
        QqImageEventPayload img,
        AutoSourceConfig cfg,
        string replyText,
        CancellationToken ct)
    {
        string qqBase = cfg.QqNodeBaseUrl.TrimEnd('/');
        if (!IsLoopbackUrl(qqBase))
        {
            return (false, "QQ 节点地址非本机回环");
        }
        try
        {
            var reqObj = new ExtReplyRequest(
                Conversation: img.Conversation,
                Text: replyText,
                SourceSeq: img.Seq,
                QuoteEventId: cfg.QuoteReply ? img.EventId : null,
                DedupeKey: $"autosource:{img.Hash}",
                Source: "worker-autosource");

            using var req = new HttpRequestMessage(HttpMethod.Post, $"{qqBase}/api/ext/reply");
            req.Headers.Add("X-Sumika-Client", "ext");
            req.Content = new StringContent(JsonSerializer.Serialize(reqObj, SumikaJson.Options), Encoding.UTF8, "application/json");
            using var resp = await _http.SendAsync(req, ct);
            string body = await resp.Content.ReadAsStringAsync(ct);
            if (!resp.IsSuccessStatusCode)
            {
                try
                {
                    var errObj = JsonSerializer.Deserialize<ExtReplyResponse>(body, SumikaJson.Options);
                    return (false, errObj?.Error ?? $"HTTP {(int)resp.StatusCode}");
                }
                catch
                {
                    return (false, $"HTTP {(int)resp.StatusCode}");
                }
            }
            return (true, "");
        }
        catch (Exception ex)
        {
            return (false, ex.Message);
        }
    }

    public static string FormatReply(string prefix, string url, string artist, string title)
    {
        string p = string.IsNullOrWhiteSpace(prefix) ? "来源" : prefix.Trim();
        var meta = new List<string>(2);
        if (!string.IsNullOrWhiteSpace(artist)) meta.Add(artist.Trim());
        if (!string.IsNullOrWhiteSpace(title)) meta.Add(Truncate(title.Trim(), 40));
        return meta.Count > 0
            ? $"{p}：{url}\n{string.Join(" · ", meta)}"
            : $"{p}：{url}";
    }

    private static AutoSourceResultRecord MakeSkip(long nowMs, QqImageEventPayload img, string outcome, string note) =>
        new(nowMs, img.Conversation, img.Title, img.EventId, img.Seq, img.SenderName, img.Hash, img.ThumbUrl,
            outcome, "", 0, "", 0, "", "", "", false, false, "", note);

    private static bool IsLoopbackUrl(string raw)
    {
        if (!Uri.TryCreate(raw, UriKind.Absolute, out var uri)) return false;
        if (uri.Scheme is not ("http" or "https")) return false;
        if (string.Equals(uri.Host, "localhost", StringComparison.OrdinalIgnoreCase)) return true;
        return System.Net.IPAddress.TryParse(uri.Host, out var ip) && System.Net.IPAddress.IsLoopback(ip);
    }

    private static string FirstNonEmpty(params string[] vals) =>
        vals.FirstOrDefault(v => !string.IsNullOrWhiteSpace(v)) ?? "";

    private static string Truncate(string s, int max) =>
        s.Length <= max ? s : s[..max] + "…";

    private static string GetStr(JsonElement el, string prop) =>
        el.TryGetProperty(prop, out var v) && v.ValueKind == JsonValueKind.String ? (v.GetString() ?? "") : "";

    private static double GetDouble(JsonElement el, string prop) =>
        el.TryGetProperty(prop, out var v) && v.TryGetDouble(out var d) ? d : 0;

    private static bool GetBool(JsonElement el, string prop) =>
        el.TryGetProperty(prop, out var v) && (v.ValueKind == JsonValueKind.True || v.ValueKind == JsonValueKind.False) && v.GetBoolean();
}
