namespace Sumika.LinkReader;

public sealed record PlatformAuthCredentials
{
    public string XAuthToken { get; init; } = "";
    public string XCt0 { get; init; } = "";
    public string BilibiliCookie { get; init; } = "";
    public string PixivCookie { get; init; } = "";

    public bool HasXAuth => !string.IsNullOrWhiteSpace(XAuthToken) && !string.IsNullOrWhiteSpace(XCt0);
}

public sealed record LinkReaderOptions
{
    public TimeSpan CacheTtl { get; init; } = TimeSpan.FromSeconds(60);
    public TimeSpan RequestTimeout { get; init; } = TimeSpan.FromSeconds(12);
    public int MaxResponseBytes { get; init; } = 2 * 1024 * 1024;
    public int MaxSummaryChars { get; init; } = 320;
    public string? ProxyUrl { get; init; }
    public bool AllowLoopbackForTesting { get; init; }
    /// <summary>When false (default), only dedicated site parsers handle URLs; arbitrary web/payment links are ignored.</summary>
    public bool EnableGenericWebFallback { get; init; } = false;
    public PlatformAuthCredentials? Auth { get; init; }
    public Func<PlatformAuthCredentials>? AuthProvider { get; init; }

    public PlatformAuthCredentials ResolveAuth() => AuthProvider?.Invoke() ?? Auth ?? new PlatformAuthCredentials();
}

public sealed record LinkMediaSlot
{
    public string ThumbnailUrl { get; init; } = "";
    public bool IsVideo { get; init; }
    public bool IsGif { get; init; }
    public string DurationText { get; init; } = "";
}

public sealed record QuotedLinkPost
{
    public string Author { get; init; } = "";
    public string AuthorHandle { get; init; } = "";
    public string AuthorAvatarUrl { get; init; } = "";
    public string VerificationType { get; init; } = "";
    public string Text { get; init; } = "";
    public string TranslatedText { get; init; } = "";
    public string SourceLanguage { get; init; } = "";
    public string TranslationEngine { get; init; } = "";
    public string ThumbnailUrl { get; init; } = "";
    public bool IsVideo { get; init; }
    public bool IsTombstone { get; init; }
    public string CardSummary { get; init; } = "";
    public string PublishedAt { get; init; } = "";
}

public sealed record EmbeddedLinkCard
{
    public string Url { get; init; } = "";
    public string Domain { get; init; } = "";
    public string Title { get; init; } = "";
    public string Description { get; init; } = "";
    public string ImageUrl { get; init; } = "";
    public int ImageWidth { get; init; }
    public int ImageHeight { get; init; }
}

public sealed record PollChoiceItem
{
    public string Label { get; init; } = "";
    public long Count { get; init; }
    public double Percentage { get; init; }
}

public sealed record LinkPoll
{
    public List<PollChoiceItem> Choices { get; init; } = [];
    public long TotalVotes { get; init; }
    public string TimeLeft { get; init; } = "";
}

public sealed record LinkArticle
{
    public string Title { get; init; } = "";
    public string PreviewText { get; init; } = "";
    public string CoverImageUrl { get; init; } = "";
}

public sealed record LinkParseResult
{
    public bool Ok { get; init; }
    public string InputUrl { get; init; } = "";
    public string CanonicalUrl { get; init; } = "";
    public string Site { get; init; } = "web";
    public string Title { get; init; } = "";
    public string Author { get; init; } = "";
    public string AuthorHandle { get; init; } = "";
    public string AuthorAvatarUrl { get; init; } = "";
    public string VerificationType { get; init; } = "";
    public string ReplyingTo { get; init; } = "";
    public string CommunityName { get; init; } = "";
    public bool PossiblySensitive { get; init; }
    public string Summary { get; init; } = "";
    public string TranslatedSummary { get; init; } = "";
    public string SourceLanguage { get; init; } = "";
    public string TranslationEngine { get; init; } = "";
    public string TranslationMeta { get; init; } = "";
    public string PublishedAt { get; init; } = "";
    public long PublishedAtMs { get; init; }
    public string DurationText { get; init; } = "";
    public int CurrentPage { get; init; }
    public int TotalPages { get; init; }
    public string CurrentPageTitle { get; init; } = "";
    public bool IsVideo { get; init; }
    public int MediaCount { get; init; }
    public QuotedLinkPost? QuotedPost { get; init; }
    public EmbeddedLinkCard? LinkCard { get; init; }
    public LinkPoll? Poll { get; init; }
    public LinkArticle? Article { get; init; }
    public string CommunityNote { get; init; } = "";
    public List<LinkMediaSlot> MediaSlots { get; init; } = [];
    public Dictionary<string, string> Stats { get; init; } = [];
    public List<string> ImageUrls { get; init; } = [];
    public List<string> VideoUrls { get; init; } = [];
    public List<string> GifUrls { get; init; } = [];
    public List<string> Tags { get; init; } = [];
    public bool FromCache { get; init; }
    public long FetchedAtMs { get; init; }
    public string? Error { get; init; }

    public string FormatCompactCaption()
    {
        if (!Ok)
        {
            return $"[解析失败] {CanonicalUrl}: {Error}";
        }
        return CanonicalUrl;
    }

    public string FormatPlainText()
    {
        if (!Ok)
        {
            return $"[解析失败] {CanonicalUrl}: {Error}";
        }

        var lines = new List<string>();
        string head = string.IsNullOrWhiteSpace(Site) ? "" : $"[{Site}] ";
        if (!string.IsNullOrWhiteSpace(Title))
        {
            lines.Add($"{head}{Title}");
        }
        else if (!string.IsNullOrWhiteSpace(Author))
        {
            lines.Add($"{head}{Author}");
        }
        else
        {
            lines.Add($"{head}{CanonicalUrl}");
        }

        if (!string.IsNullOrWhiteSpace(Author) && !string.IsNullOrWhiteSpace(Title))
        {
            lines.Add($"作者: {Author}");
        }

        if (!string.IsNullOrWhiteSpace(Summary))
        {
            lines.Add(Summary);
        }

        lines.Add(CanonicalUrl);
        return string.Join("\n", lines);
    }
}
