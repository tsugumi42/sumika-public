using System.Text.Json;
using Sumika.LinkReader;

namespace Sumika.QQ.OneBot;

public sealed record QqHostConfig
{
    public string OneBotWsUrl { get; init; } = "ws://127.0.0.1:3001";
    public string AccessToken { get; init; } = "";
    public string OwnerUin { get; init; } = "";
    public bool SendEnabled { get; init; } = false;
    public List<long> AllowedGroups { get; init; } = [];
    public bool LinkParseEnabled { get; init; } = true;
    public bool LinkBareBiliIdEnabled { get; init; } = true;
    public bool AllowOwnerPrivateLinkReply { get; init; } = false;
    public bool LinkSendCardImage { get; init; } = true;
    /// <summary>"twitter" (classic blue bird + Dim dark) | "x" (X logo + pure black dark)</summary>
    public string LinkXBrandStyle { get; init; } = "twitter";
    public bool LinkTranslateEnabled { get; init; } = false;
    /// <summary>"google" | "edge" | "ai"</summary>
    public string LinkTranslationEngine { get; init; } = "google";
    /// <summary>"original_first" | "translated_first" | "translated_only"</summary>
    public string LinkTranslationDisplayMode { get; init; } = "translated_only";
    public string LinkTranslationAiBaseUrl { get; init; } = "";
    public string LinkTranslationAiApiKey { get; init; } = "";
    public string LinkTranslationAiModel { get; init; } = "";
    public string LinkTranslationAiPrompt { get; init; } = "";
    public string LinkTranslationGoogleHtmlKey { get; init; } = "";
    /// <summary>Optional per-platform session cookies stored locally (never committed). Used for age-restricted X tweets, Bilibili, and Pixiv R-18.</summary>
    public string LinkXAuthToken { get; init; } = "";
    public string LinkXCt0 { get; init; } = "";
    public string LinkBilibiliCookie { get; init; } = "";
    public string LinkPixivCookie { get; init; } = "";
    public bool LinkAttachOriginalImages { get; init; } = true;
    public bool LinkSendVideo { get; init; } = true;
    /// <summary>When QQ rejects an image/card, rotate 180 degrees and retry via forward message.</summary>
    public bool LinkRotateOnReject { get; init; } = true;
    /// <summary>Group message emoji reactions for link parsing lifecycle (empty string disables that stage).</summary>
    public string LinkStartEmoji { get; init; } = "289";
    public string LinkDoneEmoji { get; init; } = "124";
    public string LinkFailEmoji { get; init; } = "9";
    /// <summary>Total image count (including the card image itself) at or above which original images split into a forward message. Default 4; &lt;= 0 disables forward splitting.</summary>
    public int LinkForwardThreshold { get; init; } = 4;
    /// <summary>Per-group override for LinkForwardThreshold (higher priority than global LinkForwardThreshold).</summary>
    public Dictionary<long, int> LinkForwardThresholdByGroup { get; init; } = [];
    /// <summary>Per-group link sender whitelist (key = groupId string). When present, only OwnerUin and listed users trigger link parsing in that group.</summary>
    public Dictionary<string, List<long>> LinkSendersByGroup { get; init; } = [];
    /// <summary>Custom forward album node display name and templates ($标题, $作者, $UP主, $站点, $图片数, $字数).</summary>
    public string LinkForwardNodeName { get; init; } = "";
    public string LinkForwardPromptTemplate { get; init; } = "";
    public string LinkForwardSummaryTemplate { get; init; } = "";
    /// <summary>Keyword-triggered cross-group link forwarding rules with target groups and user allow/block lists.</summary>
    public List<LinkCrossForwardRule> LinkCrossForwardRules { get; init; } = [];
    public int LinkCacheTtlSec { get; init; } = 60;
    public int MediaCacheTtlSec { get; init; } = 120;
    public int LinkCooldownSec { get; init; } = 30;
    public bool BackfillOnConnect { get; init; } = true;
    public List<long> BackfillGroups { get; init; } = [];
    public string ProxyUrl { get; init; } = "";
    public KeywordReplyConfig KeywordReply { get; init; } = KeywordReplyConfig.CreateDefault();
    public RepeaterConfig Repeater { get; init; } = new();

    public int ResolveForwardThreshold(long groupId)
    {
        if (LinkForwardThresholdByGroup is not null && LinkForwardThresholdByGroup.TryGetValue(groupId, out int perGroup))
        {
            return perGroup;
        }
        return LinkForwardThreshold;
    }

    public TranslationConfig ToTranslationConfig(bool? forceEnabled = null, string? engineOverride = null) => new()
    {
        Enabled = forceEnabled ?? LinkTranslateEnabled,
        Engine = string.IsNullOrWhiteSpace(engineOverride) ? LinkTranslationEngine : engineOverride,
        AiBaseUrl = LinkTranslationAiBaseUrl,
        AiApiKey = LinkTranslationAiApiKey,
        AiModel = LinkTranslationAiModel,
        AiSystemPrompt = LinkTranslationAiPrompt,
        GoogleHtmlApiKey = LinkTranslationGoogleHtmlKey,
        ProxyUrl = string.IsNullOrWhiteSpace(ProxyUrl) ? null : ProxyUrl,
    };

    public PlatformAuthCredentials ToPlatformAuth() => new()
    {
        XAuthToken = LinkXAuthToken.Trim(),
        XCt0 = LinkXCt0.Trim(),
        BilibiliCookie = LinkBilibiliCookie.Trim(),
        PixivCookie = LinkPixivCookie.Trim(),
    };
}

public sealed record LinkCrossForwardRule
{
    public string Id { get; init; } = "";
    public string Name { get; init; } = "";
    public bool Enabled { get; init; } = true;
    public List<string> Keywords { get; init; } = [];
    public List<long> SourceGroups { get; init; } = [];
    public List<long> TargetGroups { get; init; } = [];
    public List<long> AllowedUsers { get; init; } = [];
    public List<long> BlockedUsers { get; init; } = [];
}

public sealed record KeywordReplyRule
{
    public string Id { get; init; } = "";
    public string Name { get; init; } = "";
    public bool Enabled { get; init; } = true;
    public string MatchType { get; init; } = "contains"; // contains | exact | prefix | suffix | regex
    public List<string> Keywords { get; init; } = [];
    public bool CaseSensitive { get; init; }
    public string ReplyType { get; init; } = "text"; // text | random
    public string Reply { get; init; } = "";
    public List<string> Replies { get; init; } = [];
    public int DelayMinMs { get; init; } = 1000;
    public int DelayMaxMs { get; init; } = 3000;
    public int CooldownSec { get; init; } = 15;
    public List<long> Groups { get; init; } = [];
}

public sealed record KeywordReplyConfig
{
    public bool Enabled { get; init; } = false;
    public List<long> AllowedGroups { get; init; } = [];
    public List<KeywordReplyRule> Rules { get; init; } = [];

    public static KeywordReplyConfig CreateDefault() => new()
    {
        Enabled = false,
        AllowedGroups = [],
        Rules =
        [
            new KeywordReplyRule
            {
                Id = "eat-what",
                Name = "吃什么附和",
                Enabled = true,
                MatchType = "contains",
                Keywords = ["吃什么"],
                ReplyType = "text",
                Reply = "是啊 吃什么",
                DelayMinMs = 1000,
                DelayMaxMs = 3000,
                CooldownSec = 15,
            },
        ],
    };
}

public sealed record RepeaterConfig
{
    public bool Enabled { get; init; } = false;
    public List<long> AllowedGroups { get; init; } = [];
    public double Chance { get; init; } = 1.0;
    public int CooldownSec { get; init; } = 180;
    public List<List<string>> Homophones { get; init; } = [];
}

public sealed record OneBotMessageEvent
{
    public long Seq { get; init; }
    public string EventId { get; init; } = "";
    public long MessageId { get; init; }
    public long SelfId { get; init; }
    public long UserId { get; init; }
    public long? GroupId { get; init; }
    public string MessageType { get; init; } = "group"; // "group" | "private"
    public string SenderName { get; init; } = "";
    public string PlainText { get; init; } = "";
    public List<string> ImageUrls { get; init; } = [];
    public List<string> Urls { get; init; } = [];
    public long OccurredAtMs { get; init; }
    public long ReceivedAtMs { get; init; }
    public bool IsBackfill { get; init; }

    public string ConversationKey => MessageType == "group" && GroupId.HasValue
        ? $"group:{GroupId.Value}"
        : $"private:{UserId}";
}

public sealed record ConversationSummary
{
    public string ConversationKey { get; init; } = "";
    public string MessageType { get; init; } = "group";
    public long? GroupId { get; init; }
    public long LastMessageId { get; init; }
    public long LastOccurredAtMs { get; init; }
    public string LastPreview { get; init; } = "";
    public int MessageCount { get; init; }
}

public sealed record BackfillReport
{
    public string ConversationKey { get; init; } = "";
    public long? AnchorMessageId { get; init; }
    public int FetchedCount { get; init; }
    public int InsertedCount { get; init; }
    public bool ReachedLatest { get; init; }
    public string? Error { get; init; }
    public long FinishedAtMs { get; init; }
}

public sealed record LinkParseRecord
{
    public string Id { get; init; } = "";
    public string ConversationKey { get; init; } = "";
    public long SourceMessageId { get; init; }
    public long SourceUserId { get; init; }
    public LinkParseResult Result { get; init; } = new();
    public bool Replied { get; init; }
    public string ReplyDecision { get; init; } = "";
    public long RecordedAtMs { get; init; }
}

public static class OneBotEventParser
{
    public static OneBotMessageEvent? TryParseMessage(string rawJson)
    {
        if (string.IsNullOrWhiteSpace(rawJson))
        {
            return null;
        }

        using var doc = JsonDocument.Parse(rawJson);
        var root = doc.RootElement;
        if (root.ValueKind != JsonValueKind.Object)
        {
            return null;
        }

        if (!root.TryGetProperty("post_type", out var pt) || !string.Equals(pt.GetString(), "message", StringComparison.OrdinalIgnoreCase))
        {
            return null;
        }

        return ParseMessageElement(root, fallbackSelfId: 0, fallbackGroupId: null, fallbackMsgType: null, isBackfill: false);
    }

    public static OneBotMessageEvent? TryParseHistoryItem(JsonElement root, long selfId, long? groupId, string messageType)
    {
        if (root.ValueKind != JsonValueKind.Object)
        {
            return null;
        }
        return ParseMessageElement(root, fallbackSelfId: selfId, fallbackGroupId: groupId, fallbackMsgType: messageType, isBackfill: true);
    }

    private static OneBotMessageEvent? ParseMessageElement(
        JsonElement root,
        long fallbackSelfId,
        long? fallbackGroupId,
        string? fallbackMsgType,
        bool isBackfill)
    {
        string msgType = root.TryGetProperty("message_type", out var mt) && !string.IsNullOrWhiteSpace(mt.GetString())
            ? mt.GetString()!
            : (fallbackMsgType ?? (fallbackGroupId.HasValue ? "group" : "private"));
        long selfId = ReadInt64(root, "self_id");
        if (selfId <= 0) selfId = fallbackSelfId;
        long userId = ReadInt64(root, "user_id");
        long messageId = ReadInt64(root, "message_id");
        if (userId <= 0 || messageId == 0)
        {
            return null;
        }
        long? groupId = msgType == "group" ? (ReadNullableInt64(root, "group_id") ?? fallbackGroupId) : null;
        long timeSec = ReadInt64(root, "time");
        long nowMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds();
        long occurredMs = timeSec > 0 ? (timeSec > 10_000_000_000L ? timeSec : timeSec * 1000L) : nowMs;

        string senderName = "";
        if (root.TryGetProperty("sender", out var sender) && sender.ValueKind == JsonValueKind.Object)
        {
            string card = sender.TryGetProperty("card", out var c) ? (c.GetString() ?? "") : "";
            string nick = sender.TryGetProperty("nickname", out var n) ? (n.GetString() ?? "") : "";
            senderName = !string.IsNullOrWhiteSpace(card) ? card.Trim() : nick.Trim();
        }

        var textParts = new List<string>();
        var images = new List<string>();
        var jsonCardUrls = new List<string>();

        if (root.TryGetProperty("message", out var msgEl))
        {
            if (msgEl.ValueKind == JsonValueKind.Array)
            {
                foreach (var seg in msgEl.EnumerateArray())
                {
                    if (seg.ValueKind != JsonValueKind.Object) continue;
                    string segType = seg.TryGetProperty("type", out var st) ? (st.GetString() ?? "") : "";
                    if (!seg.TryGetProperty("data", out var data) || data.ValueKind != JsonValueKind.Object) continue;

                    switch (segType)
                    {
                        case "text":
                            if (data.TryGetProperty("text", out var t) && t.ValueKind == JsonValueKind.String)
                            {
                                textParts.Add(t.GetString() ?? "");
                            }
                            break;
                        case "image":
                            string img = ReadString(data, "url");
                            if (string.IsNullOrWhiteSpace(img)) img = ReadString(data, "file");
                            if (!string.IsNullOrWhiteSpace(img)) images.Add(img);
                            break;
                        case "json":
                            string cardJson = ReadString(data, "data");
                            if (!string.IsNullOrWhiteSpace(cardJson))
                            {
                                jsonCardUrls.AddRange(ExtractUrlsFromQqJsonCard(cardJson));
                            }
                            break;
                    }
                }
            }
            else if (msgEl.ValueKind == JsonValueKind.String)
            {
                textParts.Add(msgEl.GetString() ?? "");
            }
        }

        string plain = string.Join("", textParts).Trim();
        if (string.IsNullOrWhiteSpace(plain)
            && images.Count == 0
            && jsonCardUrls.Count == 0
            && root.TryGetProperty("raw_message", out var rawEl)
            && rawEl.ValueKind == JsonValueKind.String)
        {
            plain = System.Text.RegularExpressions.Regex.Replace(rawEl.GetString() ?? "", @"\[CQ:[^\]]+\]", "").Trim();
        }

        var urlBag = new List<string>();
        var seen = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
        void AddFilteredUrl(string u)
        {
            if (IsInternalQqMediaUrl(u)) return;
            if (seen.Add(u)) urlBag.Add(u);
        }
        foreach (string u in UrlExtractor.ExtractUrls(plain))
        {
            AddFilteredUrl(u);
        }
        foreach (string cardUrl in jsonCardUrls)
        {
            AddFilteredUrl(cardUrl);
        }

        return new OneBotMessageEvent
        {
            EventId = $"ob:{messageId}:{Guid.NewGuid().ToString("N")[..8]}",
            MessageId = messageId,
            SelfId = selfId,
            UserId = userId,
            GroupId = groupId,
            MessageType = msgType,
            SenderName = senderName,
            PlainText = plain,
            ImageUrls = images,
            Urls = urlBag,
            OccurredAtMs = occurredMs,
            ReceivedAtMs = nowMs,
            IsBackfill = isBackfill,
        };
    }

    private static readonly HashSet<string> IgnoredQqCardApps = new(StringComparer.OrdinalIgnoreCase)
    {
        "com.tencent.multimsg",
        "com.tencent.mannounce",
        "com.tencent.qun.invite",
        "com.tencent.troopsharecard",
        "com.tencent.cmshow",
        "com.tencent.map",
        "com.tencent.contact.lua",
        "com.tencent.mobileqq.reading",
    };

    private static readonly string[] PrimaryCardUrlKeys =
    [
        "qqdocurl",
        "jumpUrl",
        "jump_url",
        "pcJumpUrl",
        "targetUrl",
        "shareUrl",
    ];

    private static List<string> ExtractUrlsFromQqJsonCard(string cardJson)
    {
        var results = new List<string>();
        try
        {
            using var doc = JsonDocument.Parse(cardJson);
            var root = doc.RootElement;
            if (root.ValueKind != JsonValueKind.Object) return results;

            string app = ReadString(root, "app");
            if (!string.IsNullOrWhiteSpace(app) && IgnoredQqCardApps.Contains(app))
            {
                return results;
            }

            if (!root.TryGetProperty("meta", out var meta) || meta.ValueKind != JsonValueKind.Object)
            {
                return results;
            }

            var primary = new List<string>();
            var fallback = new List<string>();
            CollectCardTargetUrls(meta, primary, fallback, depth: 0);

            foreach (string u in primary.Count > 0 ? primary : fallback)
            {
                if (IsQqMiniappRedirectHost(u)) continue;
                results.Add(u);
            }
        }
        catch (JsonException)
        {
            // Malformed QQ JSON card: ignore rather than regex-scraping icon/preview CDN URLs.
        }
        return results;
    }

    private static void CollectCardTargetUrls(JsonElement el, List<string> primary, List<string> fallback, int depth)
    {
        if (depth > 5) return;
        if (el.ValueKind == JsonValueKind.Object)
        {
            foreach (var prop in el.EnumerateObject())
            {
                if (prop.Value.ValueKind == JsonValueKind.String)
                {
                    string raw = System.Net.WebUtility.HtmlDecode(prop.Value.GetString() ?? "").Trim();
                    if (string.IsNullOrWhiteSpace(raw)) continue;

                    if (Array.Exists(PrimaryCardUrlKeys, k => k.Equals(prop.Name, StringComparison.OrdinalIgnoreCase)))
                    {
                        if (UrlExtractor.TryNormalizeUrl(raw, out string canonical))
                        {
                            primary.Add(canonical);
                        }
                    }
                    else if (prop.Name.Equals("url", StringComparison.OrdinalIgnoreCase)
                        || prop.Name.Equals("link", StringComparison.OrdinalIgnoreCase))
                    {
                        if (UrlExtractor.TryNormalizeUrl(raw, out string canonical))
                        {
                            fallback.Add(canonical);
                        }
                    }
                }
                else if (prop.Value.ValueKind is JsonValueKind.Object or JsonValueKind.Array)
                {
                    CollectCardTargetUrls(prop.Value, primary, fallback, depth + 1);
                }
            }
        }
        else if (el.ValueKind == JsonValueKind.Array)
        {
            foreach (var item in el.EnumerateArray())
            {
                CollectCardTargetUrls(item, primary, fallback, depth + 1);
            }
        }
    }

    private static bool IsQqMiniappRedirectHost(string url)
    {
        if (!Uri.TryCreate(url, UriKind.Absolute, out var uri)) return false;
        string host = uri.Host.ToLowerInvariant();
        return host == "m.q.qq.com" || host.EndsWith(".q.qq.com", StringComparison.Ordinal);
    }

    private static bool IsInternalQqMediaUrl(string url)
    {
        if (!Uri.TryCreate(url, UriKind.Absolute, out var uri)) return false;
        string host = uri.Host.ToLowerInvariant();
        return host == "multimedia.nt.qq.com.cn"
            || host == "qq.ugcimg.cn"
            || host.EndsWith(".ugcimg.cn", StringComparison.Ordinal)
            || host == "gtimg.cn"
            || host.EndsWith(".gtimg.cn", StringComparison.Ordinal)
            || host.EndsWith(".qpic.cn", StringComparison.Ordinal)
            || host == "qpic.cn"
            || host.EndsWith(".qlogo.cn", StringComparison.Ordinal)
            || host == "qlogo.cn";
    }

    private static string ReadString(JsonElement obj, string prop)
    {
        return obj.TryGetProperty(prop, out var el) && el.ValueKind == JsonValueKind.String
            ? (el.GetString() ?? "")
            : "";
    }

    private static long ReadInt64(JsonElement obj, string prop)
    {
        return ReadNullableInt64(obj, prop) ?? 0;
    }

    private static long? ReadNullableInt64(JsonElement obj, string prop)
    {
        if (!obj.TryGetProperty(prop, out var el)) return null;
        if (el.ValueKind == JsonValueKind.Number && el.TryGetInt64(out long n)) return n;
        if (el.ValueKind == JsonValueKind.String && long.TryParse(el.GetString(), out long s)) return s;
        return null;
    }
}
