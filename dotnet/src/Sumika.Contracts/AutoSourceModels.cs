namespace Sumika.Contracts;

public sealed record AutoSourceConfig
{
    public bool Enabled { get; init; } = false;
    public bool AutoReply { get; init; } = false;
    public string ScopeMode { get; init; } = "whitelist";
    public List<string> Conversations { get; init; } = [];

    /// <summary>
    /// Base URL of the QQ gateway node (defaults to local C# Sumika.QQ loopback endpoint).
    /// </summary>
    public string QqNodeBaseUrl { get; init; } = "http://127.0.0.1:7725";

    /// <summary>
    /// Base URL of the PixivMatcher C# service.
    /// </summary>
    public string PixivMatcherBaseUrl { get; init; } = "http://127.0.0.1:8785";

    /// <summary>
    /// When pre_analysis.content_type == "not_painting" and prob >= threshold, skip as non-anime.
    /// </summary>
    public double NonPaintingThreshold { get; init; } = 0.75;

    /// <summary>
    /// Allow fallback to PixivMatcher POST /api/search/lookup-online when local library misses.
    /// </summary>
    public bool EnableOnlineLookup { get; init; } = true;

    /// <summary>
    /// Minimum visual_score required for an online match to be treated as a confident hit.
    /// </summary>
    public double OnlineMinScore { get; init; } = 0.78;

    /// <summary>
    /// Whether to auto-stash unmatched anime illustrations into PixivMatcher Wild Inbox.
    /// </summary>
    public bool AutoStashWild { get; init; } = true;

    public bool SkipStickers { get; init; } = true;
    public bool SkipAnimated { get; init; } = true;
    public bool QuoteReply { get; init; } = true;
    public int CooldownSec { get; init; } = 600;
    public string ReplyPrefix { get; init; } = "来源";

    public bool AllowsConversation(string conversation)
    {
        if (!Enabled || string.IsNullOrWhiteSpace(conversation))
        {
            return false;
        }
        bool listed = Conversations.Any(c => string.Equals(c, conversation, StringComparison.OrdinalIgnoreCase));
        return ScopeMode.ToLowerInvariant() switch
        {
            "all" => true,
            "blacklist" => !listed,
            _ => listed,
        };
    }
}

public sealed record AutoSourceResultRecord(
    long TimestampMs,
    string Conversation,
    string Title,
    string EventId,
    long Seq,
    string SenderName,
    string ImageHash,
    string ThumbUrl,
    string Outcome,
    string ContentType,
    double ContentProb,
    string MatchSource,
    double MatchScore,
    string SourceTitle,
    string ArtistName,
    string SourceUrl,
    bool StashedWild,
    bool Replied,
    string ReplyText,
    string Note);
