using System.Globalization;
using SkiaSharp;

namespace Sumika.LinkReader;

public sealed record CardRenderOptions
{
    /// <summary>"auto" (light 07:00-19:00, dark 19:00-07:00) | "light" | "dark"</summary>
    public string Theme { get; init; } = "auto";
    /// <summary>"twitter" (classic blue bird + Dim dark) | "x" (X mark + pure black dark)</summary>
    public string XBrandStyle { get; init; } = "twitter";
    /// <summary>"original_first" | "translated_first" | "translated_only"</summary>
    public string TranslationDisplayMode { get; init; } = "original_first";
    public int Width { get; init; } = 600;
    public byte[]? AvatarBytes { get; init; }
    public IReadOnlyList<byte[]>? MediaImages { get; init; }
    public byte[]? QuoteAvatarBytes { get; init; }
    public byte[]? QuoteThumbBytes { get; init; }
    public byte[]? LinkCardImageBytes { get; init; }
    public byte[]? ArticleCoverBytes { get; init; }
    public DateTimeOffset? LocalNowOverride { get; init; }
}

public sealed class LinkCardRenderer
{
    private const float CardCornerRadius = 20f;
    private const float EqualPad = 22f;
    private const float FooterHeight = 48f;
    private const float MetricIconSize = 19f;

    // Verified official 24x24 Simple Icons CC0 SVG paths (synced with viewer-hud-kit/hud-brands.js)
    private const string SvgBilibiliLogo =
        "M17.813 4.653h.854c1.51.054 2.769.578 3.773 1.574 1.004.995 1.524 2.249 1.56 3.76v7.36c-.036 1.51-.556 2.769-1.56 3.773s-2.262 1.524-3.773 1.56H5.333c-1.51-.036-2.769-.556-3.773-1.56S.036 18.858 0 17.347v-7.36c.036-1.511.556-2.765 1.56-3.76 1.004-.996 2.262-1.52 3.773-1.574h.774l-1.174-1.12a1.234 1.234 0 0 1-.373-.906c0-.356.124-.658.373-.907l.027-.027c.267-.249.573-.373.92-.373.347 0 .653.124.92.373L9.653 4.44c.071.071.134.142.187.213h4.267a.836.836 0 0 1 .16-.213l2.853-2.747c.267-.249.573-.373.92-.373.347 0 .662.151.929.4.267.249.391.551.391.907 0 .355-.124.657-.373.906zM5.333 7.24c-.746.018-1.373.276-1.88.773-.506.498-.769 1.13-.786 1.894v7.52c.017.764.28 1.395.786 1.893.507.498 1.134.756 1.88.773h13.334c.746-.017 1.373-.275 1.88-.773.506-.498.769-1.129.786-1.893v-7.52c-.017-.765-.28-1.396-.786-1.894-.507-.497-1.134-.755-1.88-.773zM8 11.107c.373 0 .684.124.933.373.25.249.383.569.4.96v1.173c-.017.391-.15.711-.4.96-.249.25-.56.374-.933.374s-.684-.125-.933-.374c-.25-.249-.383-.569-.4-.96V12.44c0-.373.129-.689.386-.947.258-.257.574-.386.947-.386zm8 0c.373 0 .684.124.933.373.25.249.383.569.4.96v1.173c-.017.391-.15.711-.4.96-.249.25-.56.374-.933.374s-.684-.125-.933-.374c-.25-.249-.383-.569-.4-.96V12.44c.017-.391.15-.711.4-.96.249-.249.56-.373.933-.373Z";

    private const string SvgXLogo =
        "M14.234 10.162 22.977 0h-2.072l-7.591 8.824L7.251 0H.258l9.168 13.343L.258 24H2.33l8.016-9.318L16.749 24h6.993zm-2.837 3.299-.929-1.329L3.076 1.56h3.182l5.965 8.532.929 1.329 7.754 11.09h-3.182z";

    private const string SvgTwitterBirdLogo =
        "M23.953 4.57a10 10 0 01-2.825.775 4.958 4.958 0 002.163-2.723c-.951.555-2.005.959-3.127 1.184a4.92 4.92 0 00-8.384 4.482C7.69 8.095 4.067 6.13 1.64 3.162a4.822 4.822 0 00-.666 2.475c0 1.71.87 3.213 2.188 4.096a4.904 4.904 0 01-2.228-.616v.06a4.923 4.923 0 003.946 4.827 4.996 4.996 0 01-2.212.085 4.936 4.936 0 004.604 3.417 9.867 9.867 0 01-6.102 2.105c-.39 0-.779-.023-1.17-.067a13.995 13.995 0 007.557 2.209c9.053 0 13.998-7.496 13.998-13.985 0-.21 0-.42-.015-.63A9.935 9.935 0 0024 4.59z";

    private const string SvgPixivLogo =
        "M4.94 0A4.953 4.953 0 0 0 0 4.94v14.12A4.953 4.953 0 0 0 4.94 24h14.12A4.953 4.953 0 0 0 24 19.06c-.014 1.355 0-14.12 0-14.12A4.953 4.953 0 0 0 19.06 0Zm1.783 5.465h.904a.37.37 0 0 1 .31.17l.752 1.17a6.172 6.172 0 0 1 10.01 4.834 6.172 6.172 0 0 1-9.394 5.265v2.016a.37.37 0 0 1-.37.367H6.724a.37.37 0 0 1-.37-.367V5.834a.37.37 0 0 1 .37-.37m5.804 2.951a3.222 3.222 0 1 0-.002 6.443 3.222 3.222 0 0 0 .002-6.443";

    // Crisp 24x24 UI / social metric icons
    private const string SvgThumbUp =
        "M2 20h3V10H2v10zm19.5-9.5c0-1.1-.9-2-2-2h-5.6l.85-4.1.03-.32c0-.41-.17-.79-.44-1.06L13.17 2 7.59 7.59C7.22 7.95 7 8.45 7 9v9c0 1.1.9 2 2 2h7.6c.83 0 1.54-.5 1.84-1.22l2.9-6.77c.1-.23.16-.47.16-.73v-.78z";

    private const string SvgCoin =
        "M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zm0 2.2a7.8 7.8 0 1 1 0 15.6 7.8 7.8 0 0 1 0-15.6zm-3.2 4.3h6.4v1.7h-2.3v1.6h2.6v1.7h-2.6v2.7h-1.8v-2.7H8.5v-1.7h2.6v-1.6H8.8V8.5z";

    private const string SvgStar =
        "M12 2.4l2.92 5.92 6.53.95-4.72 4.6 1.11 6.5L12 17.3l-5.84 3.07 1.11-6.5-4.72-4.6 6.53-.95L12 2.4z";

    private const string SvgPlayBox =
        "M4 4h16a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2zm5.5 4.5v7l6.5-3.5-6.5-3.5z";

    private const string SvgDanmaku =
        "M4 4h16a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H8l-4 3v-3a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2zm2.5 4.2v1.8h7V8.2h-7zm0 3.6v1.8h11v-1.8h-11z";

    // Official 24x24 Twitter/X action bar SVG paths extracted directly from live X DOM
    private const string SvgReply =
        "M1.751 10c0-4.42 3.584-8 8.005-8h4.366c4.49 0 8.129 3.64 8.129 8.13 0 2.96-1.607 5.68-4.196 7.11l-8.054 4.46v-3.69h-.067c-4.49.1-8.183-3.51-8.183-8.01zm8.005-6c-3.317 0-6.005 2.69-6.005 6 0 3.37 2.77 6.08 6.138 6.01l.351-.01h1.761v2.3l5.087-2.81c1.951-1.08 3.163-3.13 3.163-5.36 0-3.39-2.744-6.13-6.129-6.13H9.756z";

    private const string SvgRetweet =
        "M4.5 3.88l4.432 4.14-1.364 1.46L5.5 7.55V16c0 1.1.896 2 2 2H13v2H7.5c-2.209 0-4-1.79-4-4V7.55L1.432 9.48.068 8.02 4.5 3.88zM16.5 6H11V4h5.5c2.209 0 4 1.79 4 4v8.45l2.068-1.93 1.364 1.46-4.432 4.14-4.432-4.14 1.364-1.46 2.068 1.93V8c0-1.1-.896-2-2-2z";

    private const string SvgTwitterViews =
        "M8.75 21V3h2v18h-2zM18 21V8.5h2V21h-2zM4 21l.004-10h2L6 21H4zm9.248 0v-7h2v7h-2z";

    private const string SvgTwitterHeartOutline =
        "M16.697 5.5c-1.222-.06-2.679.51-3.89 2.16l-.805 1.09-.806-1.09C9.984 6.01 8.526 5.44 7.304 5.5c-1.243.07-2.349.78-2.91 1.91-.552 1.12-.633 2.78.479 4.82 1.074 1.97 3.257 4.27 7.129 6.61 3.87-2.34 6.052-4.64 7.126-6.61 1.111-2.04 1.03-3.7.477-4.82-.561-1.13-1.666-1.84-2.908-1.91zm4.187 7.69c-1.351 2.48-4.001 5.12-8.379 7.67l-.503.3-.504-.3c-4.379-2.55-7.029-5.19-8.382-7.67-1.36-2.5-1.41-4.86-.514-6.67.887-1.79 2.647-2.91 4.601-3.01 1.651-.09 3.368.56 4.798 2.01 1.429-1.45 3.146-2.1 4.796-2.01 1.954.1 3.714 1.22 4.601 3.01.896 1.81.846 4.17-.514 6.67z";

    private const string SvgTranslateGlobe =
        "M12.87 15.07l-2.54-2.51.03-.03A17.52 17.52 0 0 0 14.07 6H17V4h-7V2H8v2H1v2h11.17C11.5 7.92 10.44 9.75 9 11.35 8.07 10.32 7.3 9.19 6.69 8h-2c.73 1.63 1.73 3.17 2.98 4.56l-5.09 5.02L4 19l5-5 3.11 3.11.76-2.04zM18.5 10h-2L12 22h2l1.12-3h4.75L21 22h2l-4.5-12zm-2.62 7l1.62-4.33L19.12 17h-3.24z";

    private const string SvgHeart =
        "M12 21.35l-1.45-1.32C5.4 15.36 2 12.28 2 8.5 2 5.42 4.42 3 7.5 3c1.74 0 3.41.81 4.5 2.09C13.09 3.81 14.76 3 16.5 3 19.58 3 22 5.42 22 8.5c0 3.78-3.4 6.86-8.55 11.54L12 21.35z";

    private const string SvgEye =
        "M12 5C6.5 5 2 9.2 1 12c1 2.8 5.5 7 11 7s10-4.2 11-7c-1-2.8-5.5-7-11-7zm0 11.5A4.5 4.5 0 1 1 12 7.5a4.5 4.5 0 0 1 0 9zm0-7a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5z";

    private const string SvgVerifiedBadge =
        "M22.25 12c0-1.43-.88-2.67-2.19-3.34.46-1.39.2-2.9-.81-3.91s-2.52-1.27-3.91-.81c-.66-1.31-1.91-2.19-3.34-2.19s-2.67.88-3.33 2.19c-1.4-.46-2.91-.2-3.92.81s-1.26 2.52-.8 3.91c-1.31.67-2.2 1.91-2.2 3.34s.89 2.67 2.2 3.34c-.46 1.39-.21 2.9.8 3.91s2.52 1.26 3.91.81c.67 1.31 1.91 2.19 3.34 2.19s2.68-.88 3.34-2.19c1.39.45 2.9.2 3.91-.81s1.27-2.52.81-3.91c1.31-.67 2.19-1.91 2.19-3.34zm-11.71 4.2L6.8 12.46l1.41-1.42 2.26 2.26 4.8-5.23 1.47 1.36-6.2 6.77z";

    private const string SvgCommunityPeople =
        "M16 11c1.66 0 2.99-1.34 2.99-3S17.66 5 16 5c-1.66 0-3 1.34-3 3s1.34 3 3 3zm-8 0c1.66 0 2.99-1.34 2.99-3S9.66 5 8 5C6.34 5 5 6.34 5 8s1.34 3 3 3zm0 2c-2.33 0-7 1.17-7 3.5V19h14v-2.5c0-2.33-4.67-3.5-7-3.5zm8 0c-.29 0-.62.02-.97.05 1.16.84 1.97 1.97 1.97 3.45V19h6v-2.5c0-2.33-4.67-3.5-7-3.5z";

    private const string SvgInfoCircle =
        "M12 2C6.48 2 2 6.48 2 12s4.48 10 10 10 10-4.48 10-10S17.52 2 12 2zm1 15h-2v-6h2v6zm0-8h-2V7h2v2z";

    private static readonly string[] PreferredFonts =
    [
        "Sarasa UI SC",
        "Sarasa Gothic SC",
        "Microsoft YaHei UI",
        "Microsoft YaHei",
        "PingFang SC",
        "Noto Sans CJK SC",
        "Segoe UI",
    ];

    private readonly TwemojiCache? _twemoji;

    public LinkCardRenderer(TwemojiCache? twemoji = null)
    {
        _twemoji = twemoji;
    }

    private sealed record CardPalette(
        SKColor CardBg,
        SKColor Divider,
        SKColor AvatarRing,
        SKColor MediaSlotBg,
        SKColor TextPrimary,
        SKColor TextSecondary,
        SKColor TextMuted,
        SKColor Accent,
        SKColor TagBg,
        SKColor TagText);

    private sealed record MetricItem(string SvgPath, string Value);

    public byte[] RenderPng(LinkParseResult result, byte[]? thumbnailBytes = null, int width = 600)
    {
        var media = thumbnailBytes is { Length: > 0 } ? new[] { thumbnailBytes } : [];
        return RenderPng(result, new CardRenderOptions { Width = width, MediaImages = media });
    }

    public byte[] RenderPng(LinkParseResult result, CardRenderOptions? options)
    {
        var opt = options ?? new CardRenderOptions();
        int width = Math.Clamp(opt.Width, 480, 960);
        bool isDark = ResolveIsDark(opt.Theme, opt.LocalNowOverride);

        using var regular = ResolveTypeface(bold: false);
        using var bold = ResolveTypeface(bold: true);
        using SKBitmap? avatar = TryDecodeBitmap(opt.AvatarBytes);
        using SKBitmap? quoteAvatar = TryDecodeBitmap(opt.QuoteAvatarBytes);
        using SKBitmap? quoteThumb = TryDecodeBitmap(opt.QuoteThumbBytes);
        using SKBitmap? linkCardImg = TryDecodeBitmap(opt.LinkCardImageBytes);
        using SKBitmap? articleCoverImg = TryDecodeBitmap(opt.ArticleCoverBytes);

        var bitmaps = new List<SKBitmap>();
        try
        {
            if (opt.MediaImages is not null)
            {
                foreach (byte[] raw in opt.MediaImages.Take(4))
                {
                    var bmp = TryDecodeBitmap(raw);
                    if (bmp is not null) bitmaps.Add(bmp);
                }
            }

            string siteKey = (result.Site ?? "").Trim().ToLowerInvariant();
            bool useClassicTwitter = !string.Equals(opt.XBrandStyle, "x", StringComparison.OrdinalIgnoreCase);
            return siteKey switch
            {
                "x" or "twitter" => RenderXCard(result, avatar, bitmaps, quoteAvatar, quoteThumb, linkCardImg, articleCoverImg, width, isDark, useClassicTwitter, opt.TranslationDisplayMode, regular, bold),
                "bilibili" => result.Tags.Contains("动态")
                    ? RenderBilibiliDynamicCard(result, avatar, bitmaps, quoteAvatar, quoteThumb, width, isDark, regular, bold)
                    : RenderBilibiliCard(result, avatar, bitmaps, width, isDark, regular, bold),
                "pixiv" => RenderPixivCard(result, bitmaps, width, isDark, regular, bold),
                _ => RenderGenericCard(result, bitmaps, width, isDark, regular, bold),
            };
        }
        finally
        {
            foreach (var b in bitmaps) b.Dispose();
        }
    }

    public static bool ResolveIsDark(string? theme, DateTimeOffset? localNowOverride = null)
    {
        string t = (theme ?? "auto").Trim().ToLowerInvariant();
        if (t == "dark") return true;
        if (t == "light") return false;
        int hour = (localNowOverride ?? DateTimeOffset.Now).Hour;
        return hour < 7 || hour >= 19;
    }

    private static SKColor GetVerificationColor(string? type) => (type ?? "").Trim().ToLowerInvariant() switch
    {
        "organization" => new SKColor(226, 183, 25),
        "government" => new SKColor(130, 154, 171),
        _ => new SKColor(29, 155, 240),
    };

    // -------------------------------------------------------------------------
    // 1. Twitter (Classic Blue Bird) / X Native Detail Card
    // -------------------------------------------------------------------------
    private byte[] RenderXCard(
        LinkParseResult result,
        SKBitmap? avatar,
        List<SKBitmap> images,
        SKBitmap? quoteAvatar,
        SKBitmap? quoteThumb,
        SKBitmap? linkCardImg,
        SKBitmap? articleCoverImg,
        int width,
        bool isDark,
        bool useClassicTwitter,
        string translationDisplayMode,
        SKTypeface regular,
        SKTypeface bold)
    {
        var p = GetPalette(useClassicTwitter ? "twitter" : "x", isDark);
        SKColor mediaBorderColor = isDark
            ? (useClassicTwitter ? new SKColor(56, 68, 77) : new SKColor(47, 51, 54))
            : new SKColor(207, 217, 222);

        float pad = EqualPad;
        const float avatarSize = 48;
        float contentW = width - pad * 2;
        string tMode = NormalizeTranslationMode(translationDisplayMode);

        using var nameFont = new SKFont(bold, 18.5f);
        using var handleFont = new SKFont(regular, 15f);
        using var bodyFont = new SKFont(regular, 20f);
        using var secondaryBodyFont = new SKFont(regular, 17.5f);
        using var transBadgeFont = new SKFont(bold, 11.5f);
        using var transNoteFont = new SKFont(regular, 13.5f);
        using var metaFont = new SKFont(regular, 14.5f);
        using var metaBoldFont = new SKFont(bold, 14.5f);
        using var statFont = new SKFont(regular, 14.5f);
        using var quoteNameFont = new SKFont(bold, 14.5f);
        using var quoteBodyFont = new SKFont(regular, 15f);
        using var quoteSubFont = new SKFont(regular, 14f);

        string origBodyText = CleanPlaceholderSummary(!string.IsNullOrWhiteSpace(result.Summary) ? result.Summary : result.Title);
        string transBodyText = CleanPlaceholderSummary(result.TranslatedSummary);
        bool hasMainTrans = !string.IsNullOrWhiteSpace(transBodyText);

        var (mainPrimaryLines, mainSecondaryLines, mainPrimaryLineH, mainSecondaryLineH, mainPrimaryIsTranslated) =
            PlanBilingualText(origBodyText, transBodyText, tMode, bodyFont, secondaryBodyFont, contentW, 30f, 26f, maxLines: 80);

        const float transHeaderRowH = 22f;
        const float bilingualDivGap = 16f;
        float mainTextBlockH = 0;
        if (!hasMainTrans)
        {
            if (mainPrimaryLines.Count > 0) mainTextBlockH = mainPrimaryLines.Count * mainPrimaryLineH;
        }
        else
        {
            mainTextBlockH = transHeaderRowH + 6f
                + mainPrimaryLines.Count * mainPrimaryLineH
                + (mainPrimaryLines.Count > 0 && mainSecondaryLines.Count > 0 ? bilingualDivGap : 0)
                + mainSecondaryLines.Count * mainSecondaryLineH;
        }

        float mediaH = ComputeMediaGridHeight(images, contentW, maxSingleHeight: 1200);

        // Optional Embedded Link Preview Card (modern X summary_large_image pill style + compact fallback)
        using var lcPillFont = new SKFont(bold, 13.5f);
        using var lcDomainFont = new SKFont(regular, 13.5f);
        using var lcTitleFont = new SKFont(bold, 15f);
        using var lcDescFont = new SKFont(regular, 13.5f);
        bool hasLinkCard = result.LinkCard is not null
            && (!string.IsNullOrWhiteSpace(result.LinkCard.Title)
                || !string.IsNullOrWhiteSpace(result.LinkCard.Domain)
                || linkCardImg is not null);
        bool lcUseLargeImage = hasLinkCard
            && linkCardImg is not null
            && linkCardImg.Width >= 240
            && (float)linkCardImg.Width / Math.Max(1, linkCardImg.Height) >= 1.15f;
        float lcImageH = 0;
        float lcBlockH = 0;
        List<string> lcCompactTitleLines = [];
        List<string> lcCompactDescLines = [];
        if (hasLinkCard && result.LinkCard is not null)
        {
            if (lcUseLargeImage && linkCardImg is not null)
            {
                float ratio = (float)linkCardImg.Height / Math.Max(1, linkCardImg.Width);
                lcImageH = Math.Clamp(MathF.Round(contentW * ratio), 180f, 340f);
                bool hasDomainLine = !string.IsNullOrWhiteSpace(result.LinkCard.Domain);
                lcBlockH = lcImageH + (hasDomainLine ? 6f + 20f : 0f);
            }
            else
            {
                const float cPad = 14f;
                float thumbW = linkCardImg is not null ? 108f : 0f;
                float textW = Math.Max(100f, contentW - thumbW - cPad * 2);
                if (!string.IsNullOrWhiteSpace(result.LinkCard.Title))
                    lcCompactTitleLines = WrapTextSmart(result.LinkCard.Title, lcTitleFont, textW, maxLines: 2);
                if (!string.IsNullOrWhiteSpace(result.LinkCard.Description))
                    lcCompactDescLines = WrapTextSmart(result.LinkCard.Description, lcDescFont, textW, maxLines: 2);
                float textH = (!string.IsNullOrWhiteSpace(result.LinkCard.Domain) ? 20f : 0f)
                    + (lcCompactTitleLines.Count > 0 ? lcCompactTitleLines.Count * 21f + 3f : 0f)
                    + (lcCompactDescLines.Count > 0 ? lcCompactDescLines.Count * 19f + 2f : 0f);
                lcBlockH = Math.Max(linkCardImg is not null ? 108f : 0f, cPad * 2 + Math.Max(24f, textH));
            }
        }

        // Optional Community header & "Replying to @xxx" row
        bool hasCommunity = !string.IsNullOrWhiteSpace(result.CommunityName);
        bool hasReplyingTo = !string.IsNullOrWhiteSpace(result.ReplyingTo);
        const float communityRowH = 20f;
        const float replyingRowH = 20f;

        // Optional X Article card
        using var artTitleFont = new SKFont(bold, 17f);
        using var artBodyFont = new SKFont(regular, 14.5f);
        float articleCoverH = 0;
        float articleBoxH = 0;
        List<string> artTitleLines = [];
        List<string> artBodyLines = [];
        if (result.Article is not null)
        {
            const float aPad = 14f;
            float aTextW = contentW - aPad * 2;
            if (!string.IsNullOrWhiteSpace(result.Article.Title))
                artTitleLines = WrapTextSmart(result.Article.Title, artTitleFont, aTextW, maxLines: 3);
            if (!string.IsNullOrWhiteSpace(result.Article.PreviewText))
                artBodyLines = WrapTextSmart(result.Article.PreviewText, artBodyFont, aTextW, maxLines: 6);
            if (articleCoverImg is not null)
            {
                float aRatio = (float)articleCoverImg.Height / Math.Max(1, articleCoverImg.Width);
                articleCoverH = Math.Clamp(MathF.Round(contentW * aRatio), 160f, 280f);
            }
            float aTextH = 20f // "文章" tag row
                + (artTitleLines.Count > 0 ? 6f + artTitleLines.Count * 23f : 0f)
                + (artBodyLines.Count > 0 ? 6f + artBodyLines.Count * 20f : 0f);
            articleBoxH = articleCoverH + aPad * 2 + aTextH;
        }

        // Optional Poll block
        using var pollLabelFont = new SKFont(regular, 14.5f);
        using var pollBoldFont = new SKFont(bold, 14.5f);
        float pollBoxH = 0;
        if (result.Poll is { Choices.Count: > 0 })
        {
            const float rowH = 34f;
            const float rowGap = 8f;
            int n = Math.Min(result.Poll.Choices.Count, 6);
            pollBoxH = n * rowH + Math.Max(0, n - 1) * rowGap + 10f + 18f;
        }

        // Optional Quote Tweet box (unfolded + full-bleed bottom media + tombstone support)
        List<string> quotePrimaryLines = [];
        List<string> quoteSecondaryLines = [];
        bool hasQuoteTrans = false;
        float quoteMediaH = 0;
        float quoteBoxH = 0;
        if (result.QuotedPost is not null)
        {
            if (result.QuotedPost.IsTombstone)
            {
                quoteBoxH = 48f;
            }
            else
            {
                const float qPad = 14f;
                float qTextW = contentW - qPad * 2;
                string qOrig = CleanPlaceholderSummary(result.QuotedPost.Text);
                string qTrans = CleanPlaceholderSummary(result.QuotedPost.TranslatedText);
                hasQuoteTrans = !string.IsNullOrWhiteSpace(qTrans);

                var qPlan = PlanBilingualText(qOrig, qTrans, tMode, quoteBodyFont, quoteSubFont, qTextW, 22f, 20f, maxLines: 30);
                quotePrimaryLines = qPlan.Primary;
                quoteSecondaryLines = qPlan.Secondary;

                float qTextTotalH = 22f;
                if (!hasQuoteTrans)
                {
                    if (quotePrimaryLines.Count > 0) qTextTotalH += 8f + quotePrimaryLines.Count * 22f;
                }
                else
                {
                    float qSecLineH = tMode == "translated_first" ? 20f : 22f;
                    qTextTotalH += 8f + 20f + 4f + quotePrimaryLines.Count * 22f
                        + (quotePrimaryLines.Count > 0 && quoteSecondaryLines.Count > 0 ? 14f : 0)
                        + quoteSecondaryLines.Count * qSecLineH;
                }
                if (!string.IsNullOrWhiteSpace(result.QuotedPost.CardSummary))
                {
                    qTextTotalH += 8f + 18f;
                }
                if (quoteThumb is not null)
                {
                    float qRatio = (float)quoteThumb.Height / Math.Max(1, quoteThumb.Width);
                    quoteMediaH = Math.Clamp(MathF.Round(contentW * qRatio), 140, 480);
                    quoteBoxH = qPad + qTextTotalH + 12f + quoteMediaH;
                }
                else
                {
                    quoteBoxH = qPad * 2 + qTextTotalH;
                }
            }
        }

        // Optional Community Note block
        List<string> noteLines = [];
        float noteBoxH = 0;
        if (!string.IsNullOrWhiteSpace(result.CommunityNote))
        {
            noteLines = WrapTextSmart(result.CommunityNote, quoteBodyFont, contentW - 28f, maxLines: 12);
            if (noteLines.Count > 0)
            {
                noteBoxH = 34f + 10f + noteLines.Count * 21f + 12f;
            }
        }

        string detailTime = FormatTweetDetailTimestamp(result);
        bool hasTimeRow = !string.IsNullOrWhiteSpace(detailTime);

        var actionMetrics = BuildTwitterActionMetrics(result);

        float bodySectionH = pad
            + (hasCommunity ? communityRowH + 8 : 0)
            + avatarSize
            + (hasReplyingTo ? 10 + replyingRowH : 0)
            + (mainTextBlockH > 0 ? 14 + mainTextBlockH : 0)
            + (mediaH > 0 ? 14 + mediaH : 0)
            + (articleBoxH > 0 ? 12 + articleBoxH : 0)
            + (pollBoxH > 0 ? 12 + pollBoxH : 0)
            + (lcBlockH > 0 ? 12 + lcBlockH : 0)
            + (quoteBoxH > 0 ? 12 + quoteBoxH : 0)
            + (noteBoxH > 0 ? 12 + noteBoxH : 0)
            + (hasTimeRow ? 16 + 22 : 0)
            + 14;

        int h = (int)Math.Ceiling(bodySectionH + FooterHeight);
        using var surface = CreateBaseSurface(width, h, p.CardBg, out var canvas);
        float y = pad;

        using var primaryPaint = MakePaint(p.TextPrimary);
        using var secondaryPaint = MakePaint(p.TextSecondary);
        using var mutedPaint = MakePaint(p.TextMuted);
        using var accentPaint = MakePaint(p.Accent);

        if (hasCommunity)
        {
            DrawSvgIcon(canvas, SvgCommunityPeople, pad, y + 2f, 16f, p.TextSecondary);
            canvas.DrawText(TruncateToWidth(result.CommunityName, transNoteFont, contentW - 24f), pad + 22f, GetCenteredBaseline(y + communityRowH / 2f, transNoteFont), SKTextAlign.Left, transNoteFont, secondaryPaint);
            y += communityRowH + 8f;
        }

        string authorDisplay = !string.IsNullOrWhiteSpace(result.Author) ? result.Author : "Twitter User";
        DrawCircleAvatar(canvas, avatar, pad, y, avatarSize, p.Accent, p.AvatarRing, authorDisplay, bold);

        float nameX = pad + avatarSize + 12;
        bool hasVerify = !string.IsNullOrWhiteSpace(result.VerificationType);
        float verifyReserve = hasVerify ? 23f : 0f;
        float nameMaxW = Math.Max(80, contentW - avatarSize - 12 - 26 - 12 - verifyReserve);
        string drawnAuthor = TruncateToWidth(authorDisplay, nameFont, nameMaxW);
        DrawTextWithEmoji(canvas, drawnAuthor, nameX, y + 20, nameFont, primaryPaint);
        if (hasVerify)
        {
            float vx = nameX + MeasureTextWithEmoji(drawnAuthor, nameFont) + 5f;
            DrawSvgIcon(canvas, SvgVerifiedBadge, vx, y + 5f, 17f, GetVerificationColor(result.VerificationType));
        }
        if (!string.IsNullOrWhiteSpace(result.AuthorHandle))
        {
            canvas.DrawText(TruncateToWidth(result.AuthorHandle, handleFont, nameMaxW + verifyReserve), nameX, y + 41, SKTextAlign.Left, handleFont, secondaryPaint);
        }

        if (useClassicTwitter)
        {
            DrawSvgIcon(canvas, SvgTwitterBirdLogo, width - pad - 25, y + 10, 24, p.Accent);
        }
        else
        {
            DrawSvgIcon(canvas, SvgXLogo, width - pad - 22, y + 11, 22, p.TextPrimary);
        }

        y += avatarSize;

        if (hasReplyingTo)
        {
            y += 10f;
            float ry = GetCenteredBaseline(y + replyingRowH / 2f, handleFont);
            const string replyPrefix = "回复 ";
            canvas.DrawText(replyPrefix, pad, ry, SKTextAlign.Left, handleFont, secondaryPaint);
            float prefW = handleFont.MeasureText(replyPrefix);
            canvas.DrawText(TruncateToWidth(result.ReplyingTo, handleFont, Math.Max(60f, contentW - prefW)), pad + prefW, ry, SKTextAlign.Left, handleFont, accentPaint);
            y += replyingRowH;
        }

        // Main tweet body + fixed top translation attribution + Markdown-style bilingual divider
        if (mainTextBlockH > 0)
        {
            y += 14;
            if (hasMainTrans)
            {
                DrawTranslationBadgeRow(canvas, pad, y + transHeaderRowH / 2f, result.TranslationEngine, result.SourceLanguage, result.TranslationMeta, transBadgeFont, transNoteFont, p);
                y += transHeaderRowH + 6f;
            }
            foreach (string line in mainPrimaryLines)
            {
                DrawHighlightedLineWithEmoji(canvas, line, pad, y + 21, bodyFont, primaryPaint, accentPaint);
                y += mainPrimaryLineH;
            }
            if (hasMainTrans && mainSecondaryLines.Count > 0)
            {
                if (mainPrimaryLines.Count > 0)
                {
                    DrawFooterDivider(canvas, pad, y + bilingualDivGap / 2f, contentW, p.Divider);
                    y += bilingualDivGap;
                }
                bool secMuted = tMode == "translated_first";
                var secFont = secMuted ? secondaryBodyFont : bodyFont;
                var secPaint = secMuted ? secondaryPaint : primaryPaint;
                float secBaseline = secMuted ? 18f : 21f;
                foreach (string sl in mainSecondaryLines)
                {
                    DrawHighlightedLineWithEmoji(canvas, sl, pad, y + secBaseline, secFont, secPaint, accentPaint);
                    y += mainSecondaryLineH;
                }
            }
        }

        if (mediaH > 0)
        {
            y += 14;
            float mediaBoxW = contentW;
            if (images.Count == 1)
            {
                float natRatio = (float)images[0].Height / Math.Max(1, images[0].Width);
                if (contentW * natRatio > mediaH + 1f)
                {
                    // Ultra-tall single image: shrink box width proportionally to avoid cropping.
                    mediaBoxW = Math.Clamp(MathF.Round(mediaH / natRatio), 240f, contentW);
                }
            }
            var mediaRect = new SKRect(pad, y, pad + mediaBoxW, y + mediaH);
            DrawMediaGrid(canvas, images, mediaRect, 16, p.MediaSlotBg, result.IsVideo, p.Accent, bold, gap: 2f, borderColor: mediaBorderColor, slots: result.MediaSlots, totalMediaCount: result.MediaCount);
            y += mediaH;
        }

        // X Article card (cover image + "文章" badge + bold title + preview)
        if (articleBoxH > 0 && result.Article is not null)
        {
            y += 12;
            const float aPad = 14f;
            var aRect = new SKRect(pad, y, pad + contentW, y + articleBoxH);
            if (articleCoverImg is not null && articleCoverH > 0)
            {
                var covRect = new SKRect(aRect.Left, aRect.Top, aRect.Right, aRect.Top + articleCoverH);
                int cw = Math.Max(1, (int)MathF.Ceiling(covRect.Width));
                int ch = Math.Max(1, (int)MathF.Ceiling(covRect.Height));
                using var covSurf = SKSurface.Create(new SKImageInfo(cw, ch, SKColorType.Rgba8888, SKAlphaType.Premul));
                if (covSurf is not null)
                {
                    var cc = covSurf.Canvas;
                    var localR = new SKRect(0, 0, cw, ch);
                    using var slotBg = MakePaint(p.MediaSlotBg);
                    cc.DrawRect(localR, slotBg);
                    DrawCenterCropped(cc, articleCoverImg, localR);
                    using var snap = covSurf.Snapshot();
                    using var shader = SKShader.CreateImage(snap, SKShaderTileMode.Clamp, SKShaderTileMode.Clamp, SKMatrix.CreateTranslation(covRect.Left, covRect.Top));
                    using var imgPaint = new SKPaint { IsAntialias = true, Shader = shader };
                    using var topRr = new SKRoundRect();
                    topRr.SetRectRadii(covRect, [new SKPoint(16, 16), new SKPoint(16, 16), new SKPoint(0, 0), new SKPoint(0, 0)]);
                    canvas.DrawRoundRect(topRr, imgPaint);
                }
            }

            float ay = aRect.Top + articleCoverH + aPad;
            float ax = aRect.Left + aPad;
            var tagRect = new SKRect(ax, ay, ax + 40f, ay + 20f);
            using var artTagBg = MakePaint(p.TagBg);
            using var artTagFg = MakePaint(p.TagText);
            canvas.DrawRoundRect(new SKRoundRect(tagRect, 5f, 5f), artTagBg);
            canvas.DrawText("文章", tagRect.MidX, GetCenteredBaseline(tagRect.MidY, transBadgeFont), SKTextAlign.Center, transBadgeFont, artTagFg);
            ay += 20f;

            if (artTitleLines.Count > 0)
            {
                ay += 6f;
                foreach (string tl in artTitleLines)
                {
                    DrawTextWithEmoji(canvas, tl, ax, ay + 17f, artTitleFont, primaryPaint);
                    ay += 23f;
                }
            }
            if (artBodyLines.Count > 0)
            {
                ay += 6f;
                foreach (string bl in artBodyLines)
                {
                    DrawTextWithEmoji(canvas, bl, ax, ay + 15f, artBodyFont, secondaryPaint);
                    ay += 20f;
                }
            }

            using var aBorder = new SKPaint { Color = mediaBorderColor, IsAntialias = true, IsStroke = true, StrokeWidth = 1f };
            canvas.DrawRoundRect(new SKRoundRect(new SKRect(aRect.Left + 0.5f, aRect.Top + 0.5f, aRect.Right - 0.5f, aRect.Bottom - 0.5f), 15.5f, 15.5f), aBorder);
            y += articleBoxH;
        }

        // Poll block (horizontal progress bars + vote count & remaining time)
        if (pollBoxH > 0 && result.Poll is { Choices.Count: > 0 })
        {
            y += 12;
            const float rowH = 34f;
            const float rowGap = 8f;
            var choices = result.Poll.Choices.Take(6).ToList();
            double maxPct = choices.Max(c => c.Percentage);
            SKColor winBar = isDark ? new SKColor(29, 155, 240, 88) : new SKColor(29, 155, 240, 56);
            SKColor normBar = isDark ? new SKColor(255, 255, 255, 34) : new SKColor(15, 20, 25, 22);
            SKColor trackBg = isDark ? new SKColor(255, 255, 255, 10) : new SKColor(15, 20, 25, 8);
            using var trackPaint = MakePaint(trackBg);
            using var winPaint = MakePaint(winBar);
            using var normPaint = MakePaint(normBar);

            float py = y;
            foreach (var ch in choices)
            {
                var rowRect = new SKRect(pad, py, pad + contentW, py + rowH);
                canvas.DrawRoundRect(new SKRoundRect(rowRect, 6f, 6f), trackPaint);
                double clampedPct = Math.Clamp(ch.Percentage, 0, 100);
                float fillW = Math.Max(clampedPct > 0 ? 6f : 0f, contentW * (float)(clampedPct / 100.0));
                if (fillW > 0)
                {
                    bool isWinner = maxPct > 0 && Math.Abs(ch.Percentage - maxPct) < 0.05;
                    canvas.DrawRoundRect(new SKRoundRect(new SKRect(pad, py, pad + fillW, py + rowH), 6f, 6f), isWinner ? winPaint : normPaint);
                }
                string pctText = $"{clampedPct:0.#}%";
                float pctW = pollBoldFont.MeasureText(pctText);
                bool boldRow = maxPct > 0 && Math.Abs(ch.Percentage - maxPct) < 0.05;
                var lblFont = boldRow ? pollBoldFont : pollLabelFont;
                float baseY = GetCenteredBaseline(rowRect.MidY, lblFont);
                string lbl = TruncateToWidth(ch.Label, lblFont, Math.Max(80f, contentW - pctW - 32f));
                DrawTextWithEmoji(canvas, lbl, pad + 12f, baseY, lblFont, primaryPaint);
                canvas.DrawText(pctText, pad + contentW - 10f, GetCenteredBaseline(rowRect.MidY, pollBoldFont), SKTextAlign.Right, pollBoldFont, primaryPaint);
                py += rowH + rowGap;
            }
            string pollMeta = string.Join(" · ", new[]
            {
                result.Poll.TotalVotes > 0 ? $"{result.Poll.TotalVotes:N0} 票" : "",
                result.Poll.TimeLeft,
            }.Where(s => !string.IsNullOrWhiteSpace(s)));
            if (!string.IsNullOrWhiteSpace(pollMeta))
            {
                canvas.DrawText(pollMeta, pad, GetCenteredBaseline(py + 10f, lcDomainFont), SKTextAlign.Left, lcDomainFont, secondaryPaint);
            }
            y += pollBoxH;
        }

        // Embedded Link Preview Card (native X summary_large_image with bottom-left title pill + "来自 domain")
        if (lcBlockH > 0 && result.LinkCard is not null)
        {
            y += 12;
            var lc = result.LinkCard;
            if (lcUseLargeImage && linkCardImg is not null)
            {
                var imgRect = new SKRect(pad, y, pad + contentW, y + lcImageH);
                int iw = Math.Max(1, (int)MathF.Ceiling(imgRect.Width));
                int ih = Math.Max(1, (int)MathF.Ceiling(imgRect.Height));
                using var lcSurf = SKSurface.Create(new SKImageInfo(iw, ih, SKColorType.Rgba8888, SKAlphaType.Premul));
                if (lcSurf is not null)
                {
                    var lcCanvas = lcSurf.Canvas;
                    var localRect = new SKRect(0, 0, iw, ih);
                    using var slotBg = MakePaint(p.MediaSlotBg);
                    lcCanvas.DrawRect(localRect, slotBg);
                    DrawCenterCropped(lcCanvas, linkCardImg, localRect);

                    if (!string.IsNullOrWhiteSpace(lc.Title))
                    {
                        const float pillInset = 12f;
                        const float pillPadX = 9f;
                        const float pillH = 24f;
                        float maxTextW = Math.Max(60f, iw - pillInset * 2 - pillPadX * 2);
                        string pillTitle = TruncateToWidth(lc.Title, lcPillFont, maxTextW);
                        float pillTextW = MeasureTextWithEmoji(pillTitle, lcPillFont);
                        float pillW = Math.Min(iw - pillInset * 2, pillTextW + pillPadX * 2);
                        var pillRect = new SKRect(pillInset, ih - pillInset - pillH, pillInset + pillW, ih - pillInset);
                        using var pillBg = MakePaint(new SKColor(15, 20, 25, 200));
                        lcCanvas.DrawRoundRect(new SKRoundRect(pillRect, 5f, 5f), pillBg);
                        using var pillFg = MakePaint(SKColors.White);
                        DrawTextWithEmoji(lcCanvas, pillTitle, pillRect.Left + pillPadX, GetCenteredBaseline(pillRect.MidY, lcPillFont), lcPillFont, pillFg);
                    }

                    using var lcSnap = lcSurf.Snapshot();
                    using var lcShader = SKShader.CreateImage(lcSnap, SKShaderTileMode.Clamp, SKShaderTileMode.Clamp, SKMatrix.CreateTranslation(imgRect.Left, imgRect.Top));
                    using var lcPaint = new SKPaint { IsAntialias = true, Shader = lcShader };
                    canvas.DrawRoundRect(new SKRoundRect(imgRect, 16f, 16f), lcPaint);
                }

                using var lcBorder = new SKPaint { Color = mediaBorderColor, IsAntialias = true, IsStroke = true, StrokeWidth = 1f };
                canvas.DrawRoundRect(new SKRoundRect(new SKRect(imgRect.Left + 0.5f, imgRect.Top + 0.5f, imgRect.Right - 0.5f, imgRect.Bottom - 0.5f), 15.5f, 15.5f), lcBorder);

                if (!string.IsNullOrWhiteSpace(lc.Domain))
                {
                    float domY = imgRect.Bottom + 6f;
                    canvas.DrawText($"来自 {lc.Domain}", pad, GetCenteredBaseline(domY + 10f, lcDomainFont), SKTextAlign.Left, lcDomainFont, secondaryPaint);
                }
            }
            else
            {
                const float cPad = 14f;
                var boxRect = new SKRect(pad, y, pad + contentW, y + lcBlockH);
                float textX = pad + cPad;
                if (linkCardImg is not null)
                {
                    float thumbW = 108f;
                    var thumbRect = new SKRect(boxRect.Left, boxRect.Top, boxRect.Left + thumbW, boxRect.Bottom);
                    int tw = Math.Max(1, (int)MathF.Ceiling(thumbRect.Width));
                    int th = Math.Max(1, (int)MathF.Ceiling(thumbRect.Height));
                    using var tSurf = SKSurface.Create(new SKImageInfo(tw, th, SKColorType.Rgba8888, SKAlphaType.Premul));
                    if (tSurf is not null)
                    {
                        var tc = tSurf.Canvas;
                        var localR = new SKRect(0, 0, tw, th);
                        using var slotBg = MakePaint(p.MediaSlotBg);
                        tc.DrawRect(localR, slotBg);
                        DrawCenterCropped(tc, linkCardImg, localR);
                        using var tSnap = tSurf.Snapshot();
                        using var tShader = SKShader.CreateImage(tSnap, SKShaderTileMode.Clamp, SKShaderTileMode.Clamp, SKMatrix.CreateTranslation(thumbRect.Left, thumbRect.Top));
                        using var tPaint = new SKPaint { IsAntialias = true, Shader = tShader };
                        using var leftRr = new SKRoundRect();
                        leftRr.SetRectRadii(thumbRect, [new SKPoint(16, 16), new SKPoint(0, 0), new SKPoint(0, 0), new SKPoint(16, 16)]);
                        canvas.DrawRoundRect(leftRr, tPaint);
                    }
                    using var sepPaint = new SKPaint { Color = mediaBorderColor, StrokeWidth = 1f, IsAntialias = true };
                    canvas.DrawLine(thumbRect.Right, boxRect.Top + 0.5f, thumbRect.Right, boxRect.Bottom - 0.5f, sepPaint);
                    textX = thumbRect.Right + cPad;
                }

                float ty = boxRect.Top + cPad;
                if (!string.IsNullOrWhiteSpace(lc.Domain))
                {
                    canvas.DrawText(lc.Domain, textX, GetCenteredBaseline(ty + 9f, lcDomainFont), SKTextAlign.Left, lcDomainFont, secondaryPaint);
                    ty += 20f;
                }
                foreach (string tl in lcCompactTitleLines)
                {
                    DrawTextWithEmoji(canvas, tl, textX, ty + 15f, lcTitleFont, primaryPaint);
                    ty += 21f;
                }
                if (lcCompactTitleLines.Count > 0 && lcCompactDescLines.Count > 0) ty += 3f;
                foreach (string dl in lcCompactDescLines)
                {
                    DrawTextWithEmoji(canvas, dl, textX, ty + 14f, lcDescFont, secondaryPaint);
                    ty += 19f;
                }

                using var lcBorder = new SKPaint { Color = mediaBorderColor, IsAntialias = true, IsStroke = true, StrokeWidth = 1f };
                canvas.DrawRoundRect(new SKRoundRect(new SKRect(boxRect.Left + 0.5f, boxRect.Top + 0.5f, boxRect.Right - 0.5f, boxRect.Bottom - 0.5f), 15.5f, 15.5f), lcBorder);
            }

            y += lcBlockH;
        }

        // Nested Quote Tweet card (native X/Twitter: full-width text + full-bleed bottom media + tombstone)
        if (quoteBoxH > 0 && result.QuotedPost is not null)
        {
            y += 12;
            const float qPad = 14f;
            var qRect = new SKRect(pad, y, pad + contentW, y + quoteBoxH);

            if (result.QuotedPost.IsTombstone)
            {
                using var tombBg = MakePaint(p.MediaSlotBg);
                canvas.DrawRoundRect(new SKRoundRect(qRect, 14f, 14f), tombBg);
                string tombText = !string.IsNullOrWhiteSpace(result.QuotedPost.Text) ? result.QuotedPost.Text : "此帖子不可用";
                canvas.DrawText(TruncateToWidth(tombText, quoteBodyFont, contentW - qPad * 2), pad + qPad, GetCenteredBaseline(qRect.MidY, quoteBodyFont), SKTextAlign.Left, quoteBodyFont, secondaryPaint);
            }
            else
            {
                float qx = pad + qPad;
                float qy = y + qPad;
                DrawCircleAvatar(canvas, quoteAvatar, qx, qy, 20, p.Accent, p.AvatarRing, result.QuotedPost.Author, bold);
                float qHeaderMaxW = contentW - qPad * 2 - 28;
                bool qHasVerify = !string.IsNullOrWhiteSpace(result.QuotedPost.VerificationType);
                string qAuthor = TruncateToWidth(result.QuotedPost.Author, quoteNameFont, qHeaderMaxW * 0.52f);
                float qBaseY = GetCenteredBaseline(qy + 10, quoteNameFont);
                DrawTextWithEmoji(canvas, qAuthor, qx + 26, qBaseY, quoteNameFont, primaryPaint);
                float nextX = qx + 26 + MeasureTextWithEmoji(qAuthor, quoteNameFont) + 4f;
                if (qHasVerify)
                {
                    DrawSvgIcon(canvas, SvgVerifiedBadge, nextX, qy + 3f, 14f, GetVerificationColor(result.QuotedPost.VerificationType));
                    nextX += 18f;
                }
                else
                {
                    nextX += 2f;
                }
                float remainHandleW = (qx + 26 + qHeaderMaxW) - nextX;
                string qMeta = string.Join(" · ", new[] { result.QuotedPost.AuthorHandle, result.QuotedPost.PublishedAt }.Where(s => !string.IsNullOrWhiteSpace(s)));
                if (!string.IsNullOrWhiteSpace(qMeta) && remainHandleW > 30)
                {
                    canvas.DrawText(TruncateToWidth(qMeta, handleFont, remainHandleW), nextX, qBaseY, SKTextAlign.Left, handleFont, secondaryPaint);
                }

                float qLineY = qy + 30;
                float qDivW = contentW - qPad * 2;
                string qEngine = !string.IsNullOrWhiteSpace(result.QuotedPost.TranslationEngine)
                    ? result.QuotedPost.TranslationEngine
                    : result.TranslationEngine;

                if (hasQuoteTrans)
                {
                    DrawTranslationBadgeRow(canvas, qx, qLineY + 10f, qEngine, result.QuotedPost.SourceLanguage, "", transBadgeFont, transNoteFont, p);
                    qLineY += 24;
                }
                foreach (string ql in quotePrimaryLines)
                {
                    DrawHighlightedLineWithEmoji(canvas, ql, qx, qLineY + 15, quoteBodyFont, primaryPaint, accentPaint);
                    qLineY += 22;
                }
                if (hasQuoteTrans && quoteSecondaryLines.Count > 0)
                {
                    if (quotePrimaryLines.Count > 0)
                    {
                        DrawFooterDivider(canvas, qx, qLineY + 7f, qDivW, p.Divider);
                        qLineY += 14;
                    }
                    bool qSecMuted = tMode == "translated_first";
                    var qSecFont = qSecMuted ? quoteSubFont : quoteBodyFont;
                    var qSecPaint = qSecMuted ? secondaryPaint : primaryPaint;
                    float qSecBaseline = qSecMuted ? 14f : 15f;
                    float qSecStep = qSecMuted ? 20f : 22f;
                    foreach (string qsl in quoteSecondaryLines)
                    {
                        DrawHighlightedLineWithEmoji(canvas, qsl, qx, qLineY + qSecBaseline, qSecFont, qSecPaint, accentPaint);
                        qLineY += qSecStep;
                    }
                }
                if (!string.IsNullOrWhiteSpace(result.QuotedPost.CardSummary))
                {
                    qLineY += 8f;
                    DrawTextWithEmoji(canvas, TruncateToWidth(result.QuotedPost.CardSummary, lcDomainFont, qDivW), qx, qLineY + 13f, lcDomainFont, secondaryPaint);
                }

                if (quoteThumb is not null && quoteMediaH > 0)
                {
                    var qtRect = new SKRect(qRect.Left, qRect.Bottom - quoteMediaH, qRect.Right, qRect.Bottom);
                    int qw = Math.Max(1, (int)MathF.Ceiling(qtRect.Width));
                    int qh = Math.Max(1, (int)MathF.Ceiling(qtRect.Height));
                    using var qSurf = SKSurface.Create(new SKImageInfo(qw, qh, SKColorType.Rgba8888, SKAlphaType.Premul));
                    if (qSurf is not null)
                    {
                        var qc = qSurf.Canvas;
                        var localRect = new SKRect(0, 0, qw, qh);
                        using var qSlotBg = MakePaint(p.MediaSlotBg);
                        qc.DrawRect(localRect, qSlotBg);
                        DrawCenterCropped(qc, quoteThumb, localRect);
                        if (result.QuotedPost.IsVideo)
                        {
                            const float vr = 26f;
                            float vcx = localRect.MidX;
                            float vcy = localRect.MidY;
                            using var circleFill = MakePaint(p.Accent);
                            using var circleStroke = new SKPaint { Color = SKColors.White, IsAntialias = true, IsStroke = true, StrokeWidth = 2.5f };
                            qc.DrawCircle(vcx, vcy, vr, circleFill);
                            qc.DrawCircle(vcx, vcy, vr, circleStroke);
                            using var tri = MakePaint(SKColors.White);
                            using var tb = new SKPathBuilder();
                            tb.MoveTo(vcx - 7f, vcy - 10f);
                            tb.LineTo(vcx + 12f, vcy);
                            tb.LineTo(vcx - 7f, vcy + 10f);
                            tb.Close();
                            using var triPath = tb.Detach();
                            qc.DrawPath(triPath, tri);
                        }
                        using var qImg = qSurf.Snapshot();
                        using var qShader = SKShader.CreateImage(qImg, SKShaderTileMode.Clamp, SKShaderTileMode.Clamp, SKMatrix.CreateTranslation(qtRect.Left, qtRect.Top));
                        using var qPaint = new SKPaint { IsAntialias = true, Shader = qShader };
                        using var qBottomRr = new SKRoundRect();
                        qBottomRr.SetRectRadii(qtRect, [new SKPoint(0, 0), new SKPoint(0, 0), new SKPoint(14, 14), new SKPoint(14, 14)]);
                        canvas.DrawRoundRect(qBottomRr, qPaint);
                    }
                }
            }

            using var qBorder = new SKPaint { Color = mediaBorderColor, IsAntialias = true, IsStroke = true, StrokeWidth = 1f };
            canvas.DrawRoundRect(new SKRoundRect(new SKRect(qRect.Left + 0.5f, qRect.Top + 0.5f, qRect.Right - 0.5f, qRect.Bottom - 0.5f), 13.5f, 13.5f), qBorder);

            y += quoteBoxH;
        }

        // Community Note ("读者添加了背景信息")
        if (noteBoxH > 0 && noteLines.Count > 0)
        {
            y += 12;
            var nRect = new SKRect(pad, y, pad + contentW, y + noteBoxH);
            var nHeaderRect = new SKRect(nRect.Left, nRect.Top, nRect.Right, nRect.Top + 34f);
            using var nHeaderBg = MakePaint(p.MediaSlotBg);
            using var nTopRr = new SKRoundRect();
            nTopRr.SetRectRadii(nHeaderRect, [new SKPoint(14, 14), new SKPoint(14, 14), new SKPoint(0, 0), new SKPoint(0, 0)]);
            canvas.DrawRoundRect(nTopRr, nHeaderBg);
            DrawSvgIcon(canvas, SvgInfoCircle, nRect.Left + 12f, nRect.Top + 9f, 16f, p.Accent);
            canvas.DrawText("读者添加了背景信息", nRect.Left + 34f, GetCenteredBaseline(nHeaderRect.MidY, quoteNameFont), SKTextAlign.Left, quoteNameFont, primaryPaint);

            float ny = nHeaderRect.Bottom + 10f;
            foreach (string nl in noteLines)
            {
                DrawHighlightedLineWithEmoji(canvas, nl, nRect.Left + 14f, ny + 15f, quoteBodyFont, primaryPaint, accentPaint);
                ny += 21f;
            }

            using var nBorder = new SKPaint { Color = mediaBorderColor, IsAntialias = true, IsStroke = true, StrokeWidth = 1f };
            canvas.DrawRoundRect(new SKRoundRect(new SKRect(nRect.Left + 0.5f, nRect.Top + 0.5f, nRect.Right - 0.5f, nRect.Bottom - 0.5f), 13.5f, 13.5f), nBorder);
            y += noteBoxH;
        }

        // Signature Twitter/X detail timestamp row: "下午 2:20 · 2026年12月10日"
        if (hasTimeRow)
        {
            y += 16;
            float tBaseY = GetCenteredBaseline(y + 10, metaFont);
            canvas.DrawText(detailTime, pad, tBaseY, SKTextAlign.Left, metaFont, secondaryPaint);
        }

        // Native evenly-spaced action bar
        float divY = h - FooterHeight;
        DrawFooterDivider(canvas, pad, divY, contentW, p.Divider);
        float centerY = divY + FooterHeight / 2f;

        if (actionMetrics.Count > 0)
        {
            DrawEvenlySpacedMetricRow(canvas, actionMetrics, pad, centerY, contentW, statFont, p.TextSecondary, iconSize: MetricIconSize);
        }
        else
        {
            canvas.DrawText(TruncateToWidth(result.CanonicalUrl, metaFont, contentW), pad, GetCenteredBaseline(centerY, metaFont), SKTextAlign.Left, metaFont, mutedPaint);
        }

        return FinalizeRoundedPng(surface, width, h);
    }

    // -------------------------------------------------------------------------
    // 2. Bilibili Native Card (official Simple Icons TV logo + triple icons)
    // -------------------------------------------------------------------------
    private byte[] RenderBilibiliDynamicCard(
        LinkParseResult result,
        SKBitmap? avatar,
        List<SKBitmap> images,
        SKBitmap? quoteAvatar,
        SKBitmap? quoteThumb,
        int width,
        bool isDark,
        SKTypeface regular,
        SKTypeface bold)
    {
        var p = GetPalette("bilibili", isDark);
        SKColor biliBlue = new(0, 174, 236);
        SKColor borderColor = isDark ? new SKColor(52, 56, 62) : new SKColor(227, 229, 231);
        SKColor origBoxBg = isDark ? new SKColor(34, 36, 40) : new SKColor(246, 247, 248);

        float pad = EqualPad;
        const float avatarSize = 46f;
        float contentW = width - pad * 2;

        using var nameFont = new SKFont(bold, 17.5f);
        using var subFont = new SKFont(regular, 13.5f);
        using var tagFont = new SKFont(bold, 12.5f);
        using var titleFont = new SKFont(bold, 19f);
        using var bodyFont = new SKFont(regular, 17f);
        using var videoTitleFont = new SKFont(bold, 16f);
        using var pillFont = new SKFont(bold, 12.5f);
        using var quoteNameFont = new SKFont(bold, 14.5f);
        using var quoteBodyFont = new SKFont(regular, 14.5f);
        using var statFont = new SKFont(regular, 14.5f);

        bool hasTopic = !string.IsNullOrWhiteSpace(result.CommunityName);
        bool isVideoArchive = result.IsVideo && images.Count > 0;
        bool hasOpusTitle = !isVideoArchive && !string.IsNullOrWhiteSpace(result.Title);
        string cleanSummary = CleanPlaceholderSummary(result.Summary);

        var opusTitleLines = hasOpusTitle ? WrapTextSmart(result.Title, titleFont, contentW, maxLines: 3) : [];
        var bodyLines = !string.IsNullOrWhiteSpace(cleanSummary) ? WrapTextSmart(cleanSummary, bodyFont, contentW, maxLines: 40) : [];

        // Embedded video card (MAJOR_TYPE_ARCHIVE) or photo grid (DRAW/OPUS)
        float videoCardH = 0;
        float videoCoverH = 0;
        List<string> videoTitleLines = [];
        float mediaH = 0;
        if (isVideoArchive)
        {
            videoCoverH = MathF.Round(contentW * 9f / 16f);
            string vTitle = !string.IsNullOrWhiteSpace(result.Title) ? result.Title : "哔哩哔哩视频";
            videoTitleLines = WrapTextSmart(vTitle, videoTitleFont, contentW - 28f, maxLines: 2);
            videoCardH = videoCoverH + 12f + videoTitleLines.Count * 22f + 12f;
        }
        else if (images.Count > 0)
        {
            mediaH = ComputeMediaGridHeight(images, contentW, maxSingleHeight: 1200);
        }

        // Forwarded original dynamic box (item.orig)
        List<string> origLines = [];
        float origMediaH = 0;
        float origBoxH = 0;
        if (result.QuotedPost is not null)
        {
            const float oPad = 14f;
            float oTextW = contentW - oPad * 2;
            string oText = CleanPlaceholderSummary(result.QuotedPost.Text);
            if (!string.IsNullOrWhiteSpace(oText))
                origLines = WrapTextSmart(oText, quoteBodyFont, oTextW, maxLines: 14);
            float oTextH = 22f + (origLines.Count > 0 ? 8f + origLines.Count * 21f : 0f);
            if (quoteThumb is not null)
            {
                float oRatio = (float)quoteThumb.Height / Math.Max(1, quoteThumb.Width);
                origMediaH = Math.Clamp(MathF.Round(contentW * oRatio), 140f, 380f);
                origBoxH = oPad + oTextH + 10f + origMediaH;
            }
            else
            {
                origBoxH = oPad * 2 + oTextH;
            }
        }

        float bodySectionH = pad
            + avatarSize
            + (hasTopic ? 10f + 24f : 0f)
            + (opusTitleLines.Count > 0 ? 12f + opusTitleLines.Count * 26f : 0f)
            + (bodyLines.Count > 0 ? 10f + bodyLines.Count * 25f : 0f)
            + (videoCardH > 0 ? 12f + videoCardH : 0f)
            + (mediaH > 0 ? 12f + mediaH : 0f)
            + (origBoxH > 0 ? 12f + origBoxH : 0f)
            + 16f;

        int h = (int)Math.Ceiling(bodySectionH + FooterHeight);
        using var surface = CreateBaseSurface(width, h, p.CardBg, out var canvas);
        float y = pad;

        using var primaryPaint = MakePaint(p.TextPrimary);
        using var secondaryPaint = MakePaint(p.TextSecondary);
        using var accentPaint = MakePaint(p.Accent);
        using var bluePaint = MakePaint(biliBlue);

        string authorDisplay = !string.IsNullOrWhiteSpace(result.Author) ? result.Author : "哔哩哔哩用户";
        DrawCircleAvatar(canvas, avatar, pad, y, avatarSize, p.Accent, p.AvatarRing, authorDisplay, bold);

        float nameX = pad + avatarSize + 12f;
        float nameMaxW = Math.Max(80f, contentW - avatarSize - 12f - 30f - 44f);
        string drawnAuthor = TruncateToWidth(authorDisplay, nameFont, nameMaxW);
        DrawTextWithEmoji(canvas, drawnAuthor, nameX, y + 19f, nameFont, primaryPaint);

        float badgeX = nameX + MeasureTextWithEmoji(drawnAuthor, nameFont) + 8f;
        var upRect = new SKRect(badgeX, y + 4f, badgeX + 30f, y + 22f);
        using var upBg = MakePaint(p.TagBg);
        using var upFg = MakePaint(p.TagText);
        canvas.DrawRoundRect(new SKRoundRect(upRect, 4f, 4f), upBg);
        canvas.DrawText("UP", upRect.MidX, GetCenteredBaseline(upRect.MidY, tagFont), SKTextAlign.Center, tagFont, upFg);

        if (!string.IsNullOrWhiteSpace(result.PublishedAt))
        {
            canvas.DrawText(TruncateToWidth(result.PublishedAt, subFont, contentW - avatarSize - 48f), nameX, y + 40f, SKTextAlign.Left, subFont, secondaryPaint);
        }

        DrawSvgIcon(canvas, SvgBilibiliLogo, width - pad - 24f, y + 10f, 24f, p.Accent);
        y += avatarSize;

        if (hasTopic)
        {
            y += 10f;
            string tLabel = $"# {result.CommunityName}";
            float tw = Math.Min(contentW, MeasureTextWithEmoji(tLabel, tagFont) + 18f);
            var tRect = new SKRect(pad, y, pad + tw, y + 24f);
            using var tBg = MakePaint(isDark ? new SKColor(0, 174, 236, 36) : new SKColor(0, 174, 236, 22));
            canvas.DrawRoundRect(new SKRoundRect(tRect, 12f, 12f), tBg);
            DrawTextWithEmoji(canvas, TruncateToWidth(tLabel, tagFont, tw - 16f), pad + 9f, GetCenteredBaseline(tRect.MidY, tagFont), tagFont, bluePaint);
            y += 24f;
        }

        if (opusTitleLines.Count > 0)
        {
            y += 12f;
            foreach (string tl in opusTitleLines)
            {
                DrawTextWithEmoji(canvas, tl, pad, y + 19f, titleFont, primaryPaint);
                y += 26f;
            }
        }

        if (bodyLines.Count > 0)
        {
            y += 10f;
            foreach (string bl in bodyLines)
            {
                DrawHighlightedLineWithEmoji(canvas, bl, pad, y + 18f, bodyFont, primaryPaint, bluePaint);
                y += 25f;
            }
        }

        if (isVideoArchive && videoCardH > 0)
        {
            y += 12f;
            var vRect = new SKRect(pad, y, pad + contentW, y + videoCardH);
            var covRect = new SKRect(vRect.Left, vRect.Top, vRect.Right, vRect.Top + videoCoverH);
            int cw = Math.Max(1, (int)MathF.Ceiling(covRect.Width));
            int ch = Math.Max(1, (int)MathF.Ceiling(covRect.Height));
            using var vSurf = SKSurface.Create(new SKImageInfo(cw, ch, SKColorType.Rgba8888, SKAlphaType.Premul));
            if (vSurf is not null)
            {
                var vc = vSurf.Canvas;
                var lr = new SKRect(0, 0, cw, ch);
                using var slotBg = MakePaint(p.MediaSlotBg);
                vc.DrawRect(lr, slotBg);
                DrawCenterCropped(vc, images[0], lr);

                var scrimR = new SKRect(0, ch - 68f, cw, ch);
                using var scrimShader = SKShader.CreateLinearGradient(
                    new SKPoint(0, scrimR.Top), new SKPoint(0, scrimR.Bottom),
                    [new SKColor(0, 0, 0, 0), new SKColor(0, 0, 0, 190)], SKShaderTileMode.Clamp);
                using var scrimPaint = new SKPaint { Shader = scrimShader, IsAntialias = true };
                vc.DrawRect(scrimR, scrimPaint);

                // Center play circle
                const float vr = 26f;
                using var circleFill = MakePaint(new SKColor(0, 0, 0, 130));
                using var circleStroke = new SKPaint { Color = SKColors.White, IsAntialias = true, IsStroke = true, StrokeWidth = 2.2f };
                vc.DrawCircle(lr.MidX, lr.MidY, vr, circleFill);
                vc.DrawCircle(lr.MidX, lr.MidY, vr, circleStroke);
                using var tri = MakePaint(SKColors.White);
                using var tb = new SKPathBuilder();
                tb.MoveTo(lr.MidX - 7f, lr.MidY - 10f);
                tb.LineTo(lr.MidX + 12f, lr.MidY);
                tb.LineTo(lr.MidX - 7f, lr.MidY + 10f);
                tb.Close();
                using var triPath = tb.Detach();
                vc.DrawPath(triPath, tri);

                // Bottom-left plays/danmaku + bottom-right duration
                using var whitePaint = MakePaint(SKColors.White);
                float ox = 12f;
                float oy = ch - 18f;
                if (result.Stats.TryGetValue("plays", out var plays) && !string.IsNullOrWhiteSpace(plays))
                {
                    DrawSvgIcon(vc, SvgPlayBox, ox, oy - 7.5f, 15f, SKColors.White);
                    ox += 19f;
                    vc.DrawText(plays, ox, GetCenteredBaseline(oy, pillFont), SKTextAlign.Left, pillFont, whitePaint);
                    ox += pillFont.MeasureText(plays) + 14f;
                }
                if (result.Stats.TryGetValue("danmaku", out var dm) && !string.IsNullOrWhiteSpace(dm))
                {
                    DrawSvgIcon(vc, SvgDanmaku, ox, oy - 7.5f, 15f, SKColors.White);
                    ox += 19f;
                    vc.DrawText(dm, ox, GetCenteredBaseline(oy, pillFont), SKTextAlign.Left, pillFont, whitePaint);
                }
                if (!string.IsNullOrWhiteSpace(result.DurationText))
                {
                    float dw = pillFont.MeasureText(result.DurationText) + 14f;
                    var dr = new SKRect(cw - dw - 10f, ch - 29f, cw - 10f, ch - 7f);
                    using var dBg = MakePaint(new SKColor(0, 0, 0, 175));
                    vc.DrawRoundRect(new SKRoundRect(dr, 5f, 5f), dBg);
                    vc.DrawText(result.DurationText, dr.MidX, GetCenteredBaseline(dr.MidY, pillFont), SKTextAlign.Center, pillFont, whitePaint);
                }

                using var snap = vSurf.Snapshot();
                using var shader = SKShader.CreateImage(snap, SKShaderTileMode.Clamp, SKShaderTileMode.Clamp, SKMatrix.CreateTranslation(covRect.Left, covRect.Top));
                using var imgPaint = new SKPaint { IsAntialias = true, Shader = shader };
                using var topRr = new SKRoundRect();
                topRr.SetRectRadii(covRect, [new SKPoint(12, 12), new SKPoint(12, 12), new SKPoint(0, 0), new SKPoint(0, 0)]);
                canvas.DrawRoundRect(topRr, imgPaint);
            }

            float vty = covRect.Bottom + 12f;
            foreach (string vtl in videoTitleLines)
            {
                DrawTextWithEmoji(canvas, vtl, vRect.Left + 14f, vty + 16f, videoTitleFont, primaryPaint);
                vty += 22f;
            }
            using var vBorder = new SKPaint { Color = borderColor, IsAntialias = true, IsStroke = true, StrokeWidth = 1f };
            canvas.DrawRoundRect(new SKRoundRect(new SKRect(vRect.Left + 0.5f, vRect.Top + 0.5f, vRect.Right - 0.5f, vRect.Bottom - 0.5f), 11.5f, 11.5f), vBorder);
            y += videoCardH;
        }
        else if (mediaH > 0)
        {
            y += 12f;
            float mediaBoxW = contentW;
            if (images.Count == 1)
            {
                float natRatio = (float)images[0].Height / Math.Max(1, images[0].Width);
                if (contentW * natRatio > mediaH + 1f)
                {
                    mediaBoxW = Math.Clamp(MathF.Round(mediaH / natRatio), 240f, contentW);
                }
            }
            var mediaRect = new SKRect(pad, y, pad + mediaBoxW, y + mediaH);
            DrawMediaGrid(canvas, images, mediaRect, 12, p.MediaSlotBg, false, p.Accent, bold, gap: 4f, borderColor: borderColor, slots: result.MediaSlots, totalMediaCount: result.MediaCount);
            y += mediaH;
        }

        if (origBoxH > 0 && result.QuotedPost is not null)
        {
            y += 12f;
            const float oPad = 14f;
            var oRect = new SKRect(pad, y, pad + contentW, y + origBoxH);
            using var oBg = MakePaint(origBoxBg);
            canvas.DrawRoundRect(new SKRoundRect(oRect, 12f, 12f), oBg);

            float ox = pad + oPad;
            float oy = y + oPad;
            DrawCircleAvatar(canvas, quoteAvatar, ox, oy, 20f, p.Accent, p.AvatarRing, result.QuotedPost.Author, bold);
            string oAuthor = $"@{result.QuotedPost.Author}";
            float oBaseY = GetCenteredBaseline(oy + 10f, quoteNameFont);
            DrawTextWithEmoji(canvas, TruncateToWidth(oAuthor, quoteNameFont, contentW - oPad * 2 - 28f), ox + 26f, oBaseY, quoteNameFont, bluePaint);

            float oLineY = oy + 30f;
            foreach (string ol in origLines)
            {
                DrawHighlightedLineWithEmoji(canvas, ol, ox, oLineY + 15f, quoteBodyFont, primaryPaint, bluePaint);
                oLineY += 21f;
            }
            if (quoteThumb is not null && origMediaH > 0)
            {
                var otRect = new SKRect(oRect.Left, oRect.Bottom - origMediaH, oRect.Right, oRect.Bottom);
                int ow = Math.Max(1, (int)MathF.Ceiling(otRect.Width));
                int oh = Math.Max(1, (int)MathF.Ceiling(otRect.Height));
                using var oSurf = SKSurface.Create(new SKImageInfo(ow, oh, SKColorType.Rgba8888, SKAlphaType.Premul));
                if (oSurf is not null)
                {
                    var oc = oSurf.Canvas;
                    var lr = new SKRect(0, 0, ow, oh);
                    using var slotBg = MakePaint(p.MediaSlotBg);
                    oc.DrawRect(lr, slotBg);
                    DrawCenterCropped(oc, quoteThumb, lr);
                    using var snap = oSurf.Snapshot();
                    using var shader = SKShader.CreateImage(snap, SKShaderTileMode.Clamp, SKShaderTileMode.Clamp, SKMatrix.CreateTranslation(otRect.Left, otRect.Top));
                    using var imgPaint = new SKPaint { IsAntialias = true, Shader = shader };
                    using var botRr = new SKRoundRect();
                    botRr.SetRectRadii(otRect, [new SKPoint(0, 0), new SKPoint(0, 0), new SKPoint(12, 12), new SKPoint(12, 12)]);
                    canvas.DrawRoundRect(botRr, imgPaint);
                }
            }
            using var oBorder = new SKPaint { Color = borderColor, IsAntialias = true, IsStroke = true, StrokeWidth = 1f };
            canvas.DrawRoundRect(new SKRoundRect(new SKRect(oRect.Left + 0.5f, oRect.Top + 0.5f, oRect.Right - 0.5f, oRect.Bottom - 0.5f), 11.5f, 11.5f), oBorder);
            y += origBoxH;
        }

        // Bilibili Dynamic 3-column footer: Forward (left) / Comment (center) / Like (right) justify-between
        float footerTop = h - FooterHeight;
        DrawFooterDivider(canvas, pad, footerTop, contentW, p.Divider);
        float footerCenterY = footerTop + FooterHeight / 2f;
        var dynMetrics = new List<MetricItem>
        {
            new(SvgRetweet, result.Stats.TryGetValue("retweets", out var fw) && !string.IsNullOrWhiteSpace(fw) ? fw : "转发"),
            new(SvgReply, result.Stats.TryGetValue("replies", out var cm) && !string.IsNullOrWhiteSpace(cm) ? cm : "评论"),
            new(SvgThumbUp, result.Stats.TryGetValue("likes", out var lk) && !string.IsNullOrWhiteSpace(lk) ? lk : "点赞"),
        };
        for (int i = 0; i < dynMetrics.Count; i++)
        {
            float itemW = MetricIconSize + 7f + statFont.MeasureText(dynMetrics[i].Value);
            float cx = i switch
            {
                0 => pad,
                1 => pad + (contentW - itemW) / 2f,
                _ => pad + contentW - itemW,
            };
            DrawSvgIcon(canvas, dynMetrics[i].SvgPath, cx, footerCenterY - MetricIconSize / 2f, MetricIconSize, p.TextSecondary);
            canvas.DrawText(dynMetrics[i].Value, cx + MetricIconSize + 7f, GetCenteredBaseline(footerCenterY, statFont), SKTextAlign.Left, statFont, secondaryPaint);
        }

        return FinalizeRoundedPng(surface, width, h);
    }

    private byte[] RenderBilibiliCard(
        LinkParseResult result,
        SKBitmap? avatar,
        List<SKBitmap> images,
        int width,
        bool isDark,
        SKTypeface regular,
        SKTypeface bold)
    {
        var p = GetPalette("bilibili", isDark);
        float pad = EqualPad;
        float contentW = width - pad * 2;
        bool hasCover = images.Count > 0;
        float coverH = hasCover ? MathF.Round(width * 9f / 16f) : 0;

        using var titleFont = new SKFont(bold, 21);
        using var upFont = new SKFont(bold, 15.5f);
        using var bodyFont = new SKFont(regular, 15);
        using var pillFont = new SKFont(bold, 13);
        using var statFont = new SKFont(bold, 14);
        using var metaFont = new SKFont(regular, 13);

        string displayTitle = !string.IsNullOrWhiteSpace(result.Title) ? result.Title : result.CanonicalUrl;
        string cleanSummary = CleanPlaceholderSummary(result.Summary);
        bool isLiveCard = result.Tags.Count > 0 && result.Tags[0] is "直播中" or "轮播中" or "未开播";
        bool hasMultiP = !isLiveCard && result.TotalPages > 1;
        bool hasPageSubtitle = hasMultiP && !string.IsNullOrWhiteSpace(result.CurrentPageTitle);
        var titleLines = WrapTextSmart(displayTitle, titleFont, contentW, maxLines: 3);
        var descLines = WrapTextSmart(cleanSummary, bodyFont, contentW, maxLines: 2);
        var stats = BuildBilibiliStats(result);

        float infoAboveFooter = pad
            + titleLines.Count * 30
            + (hasPageSubtitle ? 8 + 22 : 0)
            + 12 + 32 // UP / Anchor row
            + (descLines.Count > 0 ? 10 + descLines.Count * 22 : 0)
            + 16;

        int h = (int)Math.Ceiling(coverH + infoAboveFooter + FooterHeight);
        using var surface = CreateBaseSurface(width, h, p.CardBg, out var canvas);
        float y = 0;

        if (hasCover)
        {
            var coverRect = new SKRect(0, 0, width, coverH);
            DrawCenterCropped(canvas, images[0], coverRect);

            var scrimRect = new SKRect(0, coverH - 82, width, coverH);
            using var scrimPaint = new SKPaint
            {
                Shader = SKShader.CreateLinearGradient(
                    new SKPoint(0, scrimRect.Top),
                    new SKPoint(0, scrimRect.Bottom),
                    [SKColors.Transparent, new SKColor(0, 0, 0, 185)],
                    SKShaderTileMode.Clamp),
            };
            canvas.DrawRect(scrimRect, scrimPaint);

            // Cover top badges: Live status (top-left) or Multi-P "P3 / 12" (top-right)
            if (isLiveCard)
            {
                string liveState = result.Tags[0];
                bool isLiveNow = liveState == "直播中";
                string badgeText = isLiveNow ? "LIVE 直播中" : liveState;
                float dotSpace = isLiveNow ? 13f : 0f;
                float bw = pillFont.MeasureText(badgeText) + 18f + dotSpace;
                var liveRect = new SKRect(pad, 12f, pad + bw, 36f);
                using var liveBg = MakePaint(isLiveNow ? p.Accent : new SKColor(0, 0, 0, 175));
                using var white = MakePaint(SKColors.White);
                canvas.DrawRoundRect(new SKRoundRect(liveRect, 6f, 6f), liveBg);
                if (isLiveNow)
                {
                    canvas.DrawCircle(liveRect.Left + 11f, liveRect.MidY, 3.5f, white);
                }
                canvas.DrawText(badgeText, liveRect.Left + 9f + dotSpace, GetCenteredBaseline(liveRect.MidY, pillFont), SKTextAlign.Left, pillFont, white);
            }
            else if (hasMultiP)
            {
                string pBadge = $"P{Math.Max(1, result.CurrentPage)} / {result.TotalPages}";
                float pw = pillFont.MeasureText(pBadge) + 16f;
                var pRect = new SKRect(width - pad - pw, 12f, width - pad, 36f);
                using var pBg = MakePaint(new SKColor(0, 0, 0, 185));
                using var white = MakePaint(SKColors.White);
                canvas.DrawRoundRect(new SKRoundRect(pRect, 6f, 6f), pBg);
                canvas.DrawText(pBadge, pRect.MidX, GetCenteredBaseline(pRect.MidY, pillFont), SKTextAlign.Center, pillFont, white);
            }

            // Cover bottom-left: live online viewers OR video play & danmaku icons
            var overlayStats = new List<MetricItem>();
            if (isLiveCard)
            {
                if (result.Stats.TryGetValue("views", out string? liveViews)) overlayStats.Add(new MetricItem(SvgEye, liveViews));
            }
            else
            {
                if (result.Stats.TryGetValue("views", out string? vw)) overlayStats.Add(new MetricItem(SvgPlayBox, vw));
                if (result.Stats.TryGetValue("danmaku", out string? dm)) overlayStats.Add(new MetricItem(SvgDanmaku, dm));
            }
            if (overlayStats.Count > 0)
            {
                DrawMetricRow(canvas, overlayStats, pad, coverH - 22, statFont, SKColors.White, iconSize: MetricIconSize, gap: 18f);
            }

            // Cover bottom-right: live area pill OR video duration pill
            string bottomRightPill = isLiveCard
                ? (result.Tags.Count > 1 ? result.Tags[1] : "")
                : result.DurationText;
            if (!string.IsNullOrWhiteSpace(bottomRightPill))
            {
                float durW = pillFont.MeasureText(bottomRightPill) + 16;
                var durRect = new SKRect(width - pad - durW, coverH - 34, width - pad, coverH - 10);
                using var durBg = MakePaint(new SKColor(0, 0, 0, 190));
                using var white = MakePaint(SKColors.White);
                canvas.DrawRoundRect(new SKRoundRect(durRect, 6, 6), durBg);
                canvas.DrawText(bottomRightPill, durRect.MidX, GetCenteredBaseline(durRect.MidY, pillFont), SKTextAlign.Center, pillFont, white);
            }

            y = coverH;
        }

        y += pad;
        using var primaryPaint = MakePaint(p.TextPrimary);
        using var secondaryPaint = MakePaint(p.TextSecondary);
        using var mutedPaint = MakePaint(p.TextMuted);

        foreach (string line in titleLines)
        {
            float optOffset = GetOpticalLeftOffset(line, titleFont);
            DrawTextWithEmoji(canvas, line, pad - optOffset, y + 21, titleFont, primaryPaint);
            y += 30;
        }

        if (hasPageSubtitle)
        {
            y += 8;
            float subCenterY = y + 11f;
            string pTag = $"P{Math.Max(1, result.CurrentPage)}";
            DrawPillCentered(canvas, pTag, pad, subCenterY, pillFont, p.TagBg, p.Accent, out float pTagW);
            float partX = pad + pTagW + 8f;
            float partMaxW = Math.Max(80f, contentW - pTagW - 8f);
            DrawTextWithEmoji(canvas, TruncateToWidth(result.CurrentPageTitle, bodyFont, partMaxW), partX, GetCenteredBaseline(subCenterY, bodyFont), bodyFont, secondaryPaint);
            y += 22;
        }

        // UP / Anchor row (true flex layout: left fixed avatar+pill, right fixed tag/room, middle flex name)
        y += 12;
        const float upAv = 32;
        string upName = !string.IsNullOrWhiteSpace(result.Author) ? result.Author : "bilibili";
        DrawCircleAvatar(canvas, avatar, pad, y, upAv, p.Accent, p.AvatarRing, upName, bold);

        float upCenterY = y + upAv / 2f;
        float ux = pad + upAv + 10;
        DrawPillCentered(canvas, isLiveCard ? "主播" : "UP", ux, upCenterY, pillFont, p.TagBg, p.Accent, out float upPillW);
        ux += upPillW + 8;

        float rightReserved = 0;
        if (isLiveCard)
        {
            if (!string.IsNullOrWhiteSpace(result.CommunityName))
            {
                float rw = metaFont.MeasureText(result.CommunityName);
                canvas.DrawText(result.CommunityName, pad + contentW, GetCenteredBaseline(upCenterY, metaFont), SKTextAlign.Right, metaFont, mutedPaint);
                rightReserved = rw + 12f;
            }
        }
        else if (result.Tags.Count > 0)
        {
            string tname = TruncateToWidth(result.Tags[0], pillFont, 140);
            float tw = pillFont.MeasureText(tname) + 16;
            DrawPillCentered(canvas, tname, pad + contentW - tw, upCenterY, pillFont, p.TagBg, p.Accent, out _);
            rightReserved = tw + 12;
        }

        float upNameFlexW = Math.Max(60, (pad + contentW - rightReserved) - ux);
        DrawTextWithEmoji(canvas, TruncateToWidth(upName, upFont, upNameFlexW), ux, GetCenteredBaseline(upCenterY, upFont), upFont, primaryPaint);
        y += upAv;

        if (descLines.Count > 0)
        {
            y += 10;
            foreach (string line in descLines)
            {
                DrawTextWithEmoji(canvas, line, pad, y + 16, bodyFont, secondaryPaint);
                y += 22;
            }
        }

        // Perfectly vertically centered footer bar with collision-safe flex date
        float divY = h - FooterHeight;
        DrawFooterDivider(canvas, pad, divY, contentW, p.Divider);
        float centerY = divY + FooterHeight / 2f;

        const float logoSize = 22f;
        DrawSvgIcon(canvas, SvgBilibiliLogo, pad, centerY - logoSize / 2f, logoSize, p.Accent);

        float rightEdge = pad + contentW;
        string pubText = result.PublishedAt;
        float dateW = string.IsNullOrWhiteSpace(pubText) ? 0 : metaFont.MeasureText(pubText);
        float statsStartX = pad + logoSize + 14;
        float statsEndX = statsStartX;
        if (isLiveCard)
        {
            string liveFooter = result.Tags[0] == "直播中" ? "正在直播" : (result.Tags[0] == "轮播中" ? "正在轮播" : "当前未开播");
            canvas.DrawText(liveFooter, statsStartX, GetCenteredBaseline(centerY, statFont), SKTextAlign.Left, statFont, secondaryPaint);
            statsEndX = statsStartX + statFont.MeasureText(liveFooter);
        }

        if (stats.Count > 0)
        {
            float maxStatsWidth = dateW > 0 ? Math.Max(120, contentW - logoSize - 14 - dateW - 14) : contentW - logoSize - 14;
            statsEndX = DrawMetricRowFlex(canvas, stats, statsStartX, centerY, maxStatsWidth, statFont, p.TextSecondary, iconSize: MetricIconSize, preferredGap: 18f);
        }

        if (!string.IsNullOrWhiteSpace(pubText))
        {
            float remainForDate = rightEdge - statsEndX - 10;
            if (remainForDate < dateW && pubText.Length >= 16)
            {
                pubText = pubText[5..]; // compact "MM-DD HH:mm" when stats are wide
                dateW = metaFont.MeasureText(pubText);
            }
            if (remainForDate >= dateW)
            {
                canvas.DrawText(pubText, rightEdge, GetCenteredBaseline(centerY, metaFont), SKTextAlign.Right, metaFont, mutedPaint);
            }
        }

        return FinalizeRoundedPng(surface, width, h);
    }

    // -------------------------------------------------------------------------
    // 3. Pixiv Native Card (official Simple Icons Pixiv logo + heart/like/eye icons)
    // -------------------------------------------------------------------------
    private byte[] RenderPixivCard(
        LinkParseResult result,
        List<SKBitmap> images,
        int width,
        bool isDark,
        SKTypeface regular,
        SKTypeface bold)
    {
        var p = GetPalette("pixiv", isDark);
        float pad = EqualPad;
        float contentW = width - pad * 2;

        float artH = 0;
        float stripH = 0;
        const float stripGap = 4f;
        if (images.Count > 0)
        {
            var bmp = images[0];
            float ratio = (float)bmp.Height / Math.Max(1, bmp.Width);
            artH = Math.Clamp(MathF.Round(width * ratio), images.Count > 1 ? 260 : 120, images.Count > 1 ? 420 : 1200);
            if (images.Count > 1)
            {
                stripH = 114f;
            }
        }

        using var titleFont = new SKFont(bold, 21);
        using var authorFont = new SKFont(bold, 15.5f);
        using var pillFont = new SKFont(bold, 13);
        using var statFont = new SKFont(bold, 14);
        using var metaFont = new SKFont(regular, 13);

        string displayTitle = !string.IsNullOrWhiteSpace(result.Title) ? result.Title : result.CanonicalUrl;
        var titleLines = WrapTextSmart(displayTitle, titleFont, contentW, maxLines: 2);
        var displayTags = result.Tags
            .Where(t => !string.Equals(t, "R-18", StringComparison.OrdinalIgnoreCase) && !string.Equals(t, "AI生成", StringComparison.OrdinalIgnoreCase))
            .Take(5)
            .ToList();
        bool hasTags = displayTags.Count > 0;
        var stats = BuildPixivStats(result);

        float infoAboveFooter = pad
            + titleLines.Count * 29
            + 12 + 24
            + (hasTags ? 12 + 24 : 0)
            + 16;

        int h = (int)Math.Ceiling(artH + (stripH > 0 ? stripGap + stripH : 0) + infoAboveFooter + FooterHeight);
        using var surface = CreateBaseSurface(width, h, p.CardBg, out var canvas);
        float y = 0;

        if (artH > 0)
        {
            var artRect = new SKRect(0, 0, width, artH);
            using var slot = MakePaint(p.MediaSlotBg);
            canvas.DrawRect(artRect, slot);
            DrawCenterCropped(canvas, images[0], artRect);

            float bx = pad;
            if (result.Tags.Any(t => string.Equals(t, "R-18", StringComparison.OrdinalIgnoreCase)))
            {
                DrawPillCentered(canvas, "R-18", bx, 26, pillFont, new SKColor(235, 58, 92), SKColors.White, out float w1);
                bx += w1 + 8;
            }
            if (result.Tags.Any(t => string.Equals(t, "AI生成", StringComparison.OrdinalIgnoreCase)))
            {
                DrawPillCentered(canvas, "AI", bx, 26, pillFont, new SKColor(115, 92, 230), SKColors.White, out _);
            }

            if (result.MediaCount > 1)
            {
                string pg = $"1/{result.MediaCount}";
                float pgW = pillFont.MeasureText(pg) + 16;
                DrawPillCentered(canvas, pg, width - pad - pgW, 26, pillFont, new SKColor(0, 0, 0, 180), SKColors.White, out _);
            }

            y = artH;

            // Multi-page Pixiv thumbnail strip (P2..P4, with +N overflow mask when pageCount > 4)
            if (stripH > 0)
            {
                y += stripGap;
                int stripCount = Math.Min(3, images.Count - 1);
                float tileW = (width - stripGap * (stripCount - 1)) / stripCount;
                for (int i = 0; i < stripCount; i++)
                {
                    float tx = i * (tileW + stripGap);
                    var tileRect = new SKRect(tx, y, tx + tileW, y + stripH);
                    DrawCenterCropped(canvas, images[i + 1], tileRect);

                    if (i == stripCount - 1 && result.MediaCount > stripCount + 1)
                    {
                        using var dim = MakePaint(new SKColor(0, 0, 0, 145));
                        canvas.DrawRect(tileRect, dim);
                        string more = $"+{result.MediaCount - (stripCount + 1)}";
                        using var moreFont = new SKFont(bold, 22);
                        using var white = MakePaint(SKColors.White);
                        canvas.DrawText(more, tileRect.MidX, GetCenteredBaseline(tileRect.MidY, moreFont), SKTextAlign.Center, moreFont, white);
                    }
                }
                y += stripH;
            }
        }

        y += pad;
        using var primaryPaint = MakePaint(p.TextPrimary);
        using var mutedPaint = MakePaint(p.TextMuted);
        using var accentPaint = MakePaint(p.Accent);

        foreach (string line in titleLines)
        {
            float optOffset = GetOpticalLeftOffset(line, titleFont);
            DrawTextWithEmoji(canvas, line, pad - optOffset, y + 21, titleFont, primaryPaint);
            y += 29;
        }

        y += 12;
        string artist = !string.IsNullOrWhiteSpace(result.Author) ? result.Author : "Pixiv";
        DrawTextWithEmoji(canvas, TruncateToWidth(artist, authorFont, contentW), pad, y + 17, authorFont, accentPaint);
        y += 24;

        if (hasTags)
        {
            y += 12;
            float tx = pad;
            float tagCenterY = y + 12;
            foreach (string tag in displayTags)
            {
                string label = $"#{tag}";
                float pw = pillFont.MeasureText(label) + 16;
                if (tx + pw > pad + contentW) break;
                DrawPillCentered(canvas, label, tx, tagCenterY, pillFont, p.TagBg, p.TagText, out _);
                tx += pw + 8;
            }
        }

        // Perfectly vertically centered footer bar: official Pixiv logo + stats + date
        float divY = h - FooterHeight;
        DrawFooterDivider(canvas, pad, divY, contentW, p.Divider);
        float centerY = divY + FooterHeight / 2f;

        const float logoSize = 21f;
        DrawSvgIcon(canvas, SvgPixivLogo, pad, centerY - logoSize / 2f, logoSize, p.Accent);

        if (stats.Count > 0)
        {
            DrawMetricRowFlex(canvas, stats, pad + logoSize + 14, centerY, contentW - logoSize - 130, statFont, p.TextSecondary, iconSize: MetricIconSize, preferredGap: 18f);
        }

        string rightFooter = !string.IsNullOrWhiteSpace(result.PublishedAt)
            ? result.PublishedAt
            : TruncateToWidth(result.CanonicalUrl, metaFont, contentW - 180);
        canvas.DrawText(rightFooter, pad + contentW, GetCenteredBaseline(centerY, metaFont), SKTextAlign.Right, metaFont, mutedPaint);

        return FinalizeRoundedPng(surface, width, h);
    }

    // -------------------------------------------------------------------------
    // 4. Generic / BOOTH Card
    // -------------------------------------------------------------------------
    private byte[] RenderGenericCard(
        LinkParseResult result,
        List<SKBitmap> images,
        int width,
        bool isDark,
        SKTypeface regular,
        SKTypeface bold)
    {
        var p = GetPalette(result.Site, isDark);
        float pad = EqualPad;
        const float thumbSize = 132;
        const float thumbGap = 18;
        bool hasThumb = images.Count > 0;
        float textW = width - pad * 2 - (hasThumb ? thumbSize + thumbGap : 0);

        using var siteFont = new SKFont(bold, 13);
        using var titleFont = new SKFont(bold, 20);
        using var authorFont = new SKFont(regular, 14.5f);
        using var bodyFont = new SKFont(regular, 15.5f);
        using var metaFont = new SKFont(regular, 13);

        string displayTitle = !string.IsNullOrWhiteSpace(result.Title) ? result.Title : (!string.IsNullOrWhiteSpace(result.Author) ? result.Author : result.CanonicalUrl);
        var titleLines = WrapTextSmart(displayTitle, titleFont, textW, maxLines: 2);
        var bodyLines = WrapTextSmart(CleanPlaceholderSummary(result.Summary), bodyFont, textW, maxLines: 4);

        float textH = 26 + 10 + titleLines.Count * 28
            + (string.IsNullOrWhiteSpace(result.Author) ? 0 : 22)
            + (bodyLines.Count > 0 ? 8 + bodyLines.Count * 22 : 0);
        float contentH = Math.Max(textH, hasThumb ? thumbSize : 0);
        int h = (int)Math.Ceiling(pad + contentH + 16 + FooterHeight);

        using var surface = CreateBaseSurface(width, h, p.CardBg, out var canvas);
        float y = pad;

        using var primaryPaint = MakePaint(p.TextPrimary);
        using var secondaryPaint = MakePaint(p.TextSecondary);
        using var mutedPaint = MakePaint(p.TextMuted);

        string siteLabel = string.IsNullOrWhiteSpace(result.Site) ? "WEB" : result.Site.ToUpperInvariant();
        DrawPillCentered(canvas, siteLabel, pad, y + 12, siteFont, p.TagBg, p.Accent, out _);
        y += 34;

        foreach (string line in titleLines)
        {
            DrawTextWithEmoji(canvas, line, pad, y + 19, titleFont, primaryPaint);
            y += 28;
        }

        if (!string.IsNullOrWhiteSpace(result.Author))
        {
            DrawTextWithEmoji(canvas, TruncateToWidth(result.Author, authorFont, textW), pad, y + 15, authorFont, secondaryPaint);
            y += 22;
        }

        if (bodyLines.Count > 0)
        {
            y += 8;
            foreach (string line in bodyLines)
            {
                DrawTextWithEmoji(canvas, line, pad, y + 15, bodyFont, secondaryPaint);
                y += 22;
            }
        }

        if (hasThumb)
        {
            float tx = width - pad - thumbSize;
            float ty = pad;
            var dst = new SKRect(tx, ty, tx + thumbSize, ty + thumbSize);
            canvas.Save();
            canvas.ClipRoundRect(new SKRoundRect(dst, 12, 12), antialias: true);
            DrawCenterCropped(canvas, images[0], dst);
            canvas.Restore();
        }

        float divY = h - FooterHeight;
        DrawFooterDivider(canvas, pad, divY, width - pad * 2, p.Divider);
        float centerY = divY + FooterHeight / 2f;
        canvas.DrawText(TruncateToWidth(result.CanonicalUrl, metaFont, width - pad * 2), pad, GetCenteredBaseline(centerY, metaFont), SKTextAlign.Left, metaFont, mutedPaint);

        return FinalizeRoundedPng(surface, width, h);
    }

    // -------------------------------------------------------------------------
    // Seamless Single-Pass DstIn Rounded Masking (zero corner seams!)
    // -------------------------------------------------------------------------
    private static SKSurface CreateBaseSurface(int width, int height, SKColor cardBg, out SKCanvas canvas)
    {
        var surface = SKSurface.Create(new SKImageInfo(width, height, SKColorType.Rgba8888, SKAlphaType.Premul));
        canvas = surface.Canvas;
        canvas.Clear(cardBg);
        return surface;
    }

    private static byte[] FinalizeRoundedPng(SKSurface contentSurface, int width, int height)
    {
        using var contentImg = contentSurface.Snapshot();
        using var outSurface = SKSurface.Create(new SKImageInfo(width, height, SKColorType.Rgba8888, SKAlphaType.Premul));
        var outCanvas = outSurface.Canvas;
        outCanvas.Clear(SKColors.Transparent);
        using var shader = SKShader.CreateImage(contentImg);
        using var paint = new SKPaint { IsAntialias = true, Shader = shader };
        outCanvas.DrawRoundRect(new SKRoundRect(new SKRect(0, 0, width, height), CardCornerRadius, CardCornerRadius), paint);
        using var finalImg = outSurface.Snapshot();
        using var data = finalImg.Encode(SKEncodedImageFormat.Png, 95);
        return data.ToArray();
    }

    private static void DrawFooterDivider(SKCanvas canvas, float x, float y, float width, SKColor color)
    {
        using var divPaint = new SKPaint { Color = color, StrokeWidth = 1 };
        canvas.DrawLine(x, y, x + width, y, divPaint);
    }

    private static float GetCenteredBaseline(float centerY, SKFont font)
    {
        var m = font.Metrics;
        return centerY - (m.Ascent + m.Descent) / 2f;
    }

    private static void DrawSvgIcon(SKCanvas canvas, string svgPathData, float x, float y, float size, SKColor color)
    {
        using var path = SKPath.ParseSvgPathData(svgPathData);
        if (path is null) return;
        float scale = size / 24f;
        canvas.Save();
        canvas.Translate(x, y);
        canvas.Scale(scale, scale);
        using var paint = MakePaint(color);
        canvas.DrawPath(path, paint);
        canvas.Restore();
    }

    private static float GetOpticalLeftOffset(string line, SKFont font)
    {
        if (string.IsNullOrEmpty(line)) return 0;
        return line[0] is '【' or '「' or '『' or '（' or '《' or '〈' or '〔'
            ? font.Size * 0.42f
            : 0f;
    }

    private static float DrawMetricRowFlex(
        SKCanvas canvas,
        IReadOnlyList<MetricItem> items,
        float startX,
        float centerY,
        float maxWidth,
        SKFont font,
        SKColor color,
        float iconSize,
        float preferredGap)
    {
        if (items.Count == 0) return startX;
        float contentSum = 0;
        foreach (var it in items) contentSum += iconSize + 6f + font.MeasureText(it.Value);
        float gap = items.Count > 1
            ? Math.Clamp((maxWidth - contentSum) / (items.Count - 1), 10f, preferredGap)
            : preferredGap;
        return DrawMetricRow(canvas, items, startX, centerY, font, color, iconSize, gap);
    }

    private static float DrawMetricRow(
        SKCanvas canvas,
        IReadOnlyList<MetricItem> items,
        float startX,
        float centerY,
        SKFont font,
        SKColor color,
        float iconSize,
        float gap)
    {
        float x = startX;
        float baselineY = GetCenteredBaseline(centerY, font);
        using var paint = MakePaint(color);

        for (int i = 0; i < items.Count; i++)
        {
            var item = items[i];
            DrawSvgIcon(canvas, item.SvgPath, x, centerY - iconSize / 2f, iconSize, color);
            x += iconSize + 6f;
            canvas.DrawText(item.Value, x, baselineY, SKTextAlign.Left, font, paint);
            x += font.MeasureText(item.Value);
            if (i < items.Count - 1) x += gap;
        }
        return x;
    }

    private static string NormalizeTranslationMode(string? mode) => (mode ?? "original_first").Trim().ToLowerInvariant() switch
    {
        "translated_first" => "translated_first",
        "translated_only" => "translated_only",
        _ => "original_first",
    };

    private (List<string> Primary, List<string> Secondary, float PrimaryLineH, float SecondaryLineH, bool PrimaryIsTranslated) PlanBilingualText(
        string original,
        string translated,
        string mode,
        SKFont primaryFont,
        SKFont secondaryFont,
        float maxWidth,
        float primaryLineH,
        float secondaryLineH,
        int maxLines)
    {
        bool hasTrans = !string.IsNullOrWhiteSpace(translated);
        if (!hasTrans)
        {
            return (WrapTextSmart(original, primaryFont, maxWidth, maxLines), [], primaryLineH, secondaryLineH, false);
        }

        return mode switch
        {
            "translated_only" => (WrapTextSmart(translated, primaryFont, maxWidth, maxLines), [], primaryLineH, secondaryLineH, true),
            "translated_first" => (WrapTextSmart(translated, primaryFont, maxWidth, maxLines), WrapTextSmart(original, secondaryFont, maxWidth, maxLines), primaryLineH, secondaryLineH, true),
            _ => (WrapTextSmart(original, primaryFont, maxWidth, maxLines), WrapTextSmart(translated, primaryFont, maxWidth, maxLines), primaryLineH, primaryLineH, false),
        };
    }

    private static void DrawTranslationBadgeRow(
        SKCanvas canvas,
        float x,
        float centerY,
        string? engine,
        string? sourceLang,
        string? customMeta,
        SKFont badgeFont,
        SKFont noteFont,
        CardPalette p)
    {
        float cx = x;
        const float iconSize = 15f;
        DrawSvgIcon(canvas, SvgTranslateGlobe, cx, centerY - iconSize / 2f, iconSize, p.Accent);
        cx += iconSize + 6f;

        if (!string.IsNullOrWhiteSpace(engine))
        {
            string eng = engine.Trim();
            float bw = badgeFont.MeasureText(eng) + 12f;
            const float bh = 18f;
            var rect = new SKRect(cx, centerY - bh / 2f, cx + bw, centerY + bh / 2f);
            using var bg = MakePaint(p.TagBg);
            using var fg = MakePaint(p.Accent);
            canvas.DrawRoundRect(new SKRoundRect(rect, 5, 5), bg);
            canvas.DrawText(eng, rect.MidX, GetCenteredBaseline(centerY, badgeFont), SKTextAlign.Center, badgeFont, fg);
            cx += bw + 6f;
        }

        string label;
        if (!string.IsNullOrWhiteSpace(customMeta))
        {
            label = customMeta.Trim();
        }
        else if (!string.IsNullOrWhiteSpace(sourceLang))
        {
            label = $"翻译自 {sourceLang.Trim()}";
        }
        else
        {
            label = "已翻译";
        }

        using var notePaint = MakePaint(p.Accent);
        canvas.DrawText(label, cx, GetCenteredBaseline(centerY, noteFont), SKTextAlign.Left, noteFont, notePaint);
    }

    private static string CleanPlaceholderSummary(string? raw)
    {
        if (string.IsNullOrWhiteSpace(raw)) return "";
        string t = raw.Trim();
        return t is "-" or "—" or "–" or "暂无简介" ? "" : t;
    }

    // -------------------------------------------------------------------------
    // Twemoji-Aware Text Rendering
    // -------------------------------------------------------------------------
    private void DrawTextWithEmoji(SKCanvas canvas, string text, float x, float y, SKFont font, SKPaint paint)
    {
        if (string.IsNullOrEmpty(text)) return;
        float cx = x;
        float emojiSize = font.Size * 1.08f;
        var enumerator = StringInfo.GetTextElementEnumerator(text);
        int runStart = 0;

        void FlushRun(int endIdx)
        {
            if (endIdx <= runStart) return;
            string seg = text[runStart..endIdx];
            canvas.DrawText(seg, cx, y, SKTextAlign.Left, font, paint);
            cx += font.MeasureText(seg);
        }

        while (enumerator.MoveNext())
        {
            int idx = enumerator.ElementIndex;
            string g = enumerator.GetTextElement();
            if (_twemoji is not null && TwemojiCache.IsEmojiGrapheme(g))
            {
                using var bmp = _twemoji.TryGetBitmap(g);
                if (bmp is not null)
                {
                    FlushRun(idx);
                    float top = y - emojiSize * 0.84f;
                    var dst = new SKRect(cx, top, cx + emojiSize, top + emojiSize);
                    using var img = SKImage.FromBitmap(bmp);
                    canvas.DrawImage(img, dst, new SKSamplingOptions(SKFilterMode.Linear, SKMipmapMode.Linear));
                    cx += emojiSize + 1.5f;
                    runStart = idx + g.Length;
                }
            }
        }
        FlushRun(text.Length);
    }

    private void DrawHighlightedLineWithEmoji(SKCanvas canvas, string line, float x, float y, SKFont font, SKPaint normalPaint, SKPaint highlightPaint)
    {
        float cx = x;
        int i = 0;
        while (i < line.Length)
        {
            bool isToken = (line[i] == '#' || line[i] == '@') && i + 1 < line.Length && !char.IsWhiteSpace(line[i + 1]);
            int start = i;
            if (isToken)
            {
                i++;
                while (i < line.Length && !char.IsWhiteSpace(line[i])) i++;
            }
            else
            {
                i++;
                while (i < line.Length && !((line[i] == '#' || line[i] == '@') && i + 1 < line.Length && !char.IsWhiteSpace(line[i + 1]))) i++;
            }

            string seg = line[start..i];
            DrawTextWithEmoji(canvas, seg, cx, y, font, isToken ? highlightPaint : normalPaint);
            cx += MeasureTextWithEmoji(seg, font);
        }
    }

    private float MeasureTextWithEmoji(string text, SKFont font)
    {
        if (_twemoji is null || string.IsNullOrEmpty(text)) return font.MeasureText(text);
        float total = 0;
        float emojiSize = font.Size * 1.08f;
        var enumerator = StringInfo.GetTextElementEnumerator(text);
        int runStart = 0;

        while (enumerator.MoveNext())
        {
            int idx = enumerator.ElementIndex;
            string g = enumerator.GetTextElement();
            if (TwemojiCache.IsEmojiGrapheme(g))
            {
                if (idx > runStart) total += font.MeasureText(text[runStart..idx]);
                total += emojiSize + 1.5f;
                runStart = idx + g.Length;
            }
        }
        if (runStart < text.Length) total += font.MeasureText(text[runStart..]);
        return total;
    }

    // -------------------------------------------------------------------------
    // Shared Drawing & Typography Helpers
    // -------------------------------------------------------------------------
    private static void DrawCircleAvatar(
        SKCanvas canvas,
        SKBitmap? avatar,
        float x,
        float y,
        float size,
        SKColor fallbackBg,
        SKColor ringColor,
        string name,
        SKTypeface bold)
    {
        var rect = new SKRect(x, y, x + size, y + size);
        canvas.Save();
        canvas.ClipRoundRect(new SKRoundRect(rect, size / 2f, size / 2f), antialias: true);
        if (avatar is not null)
        {
            DrawCenterCropped(canvas, avatar, rect);
        }
        else
        {
            using var bg = MakePaint(fallbackBg);
            canvas.DrawRect(rect, bg);
            string ch = string.IsNullOrWhiteSpace(name) ? "?" : name.Trim()[..1].ToUpperInvariant();
            using var f = new SKFont(bold, size * 0.46f);
            using var white = MakePaint(SKColors.White);
            canvas.DrawText(ch, rect.MidX, GetCenteredBaseline(rect.MidY, f), SKTextAlign.Center, f, white);
        }
        canvas.Restore();

        // Adaptive subtle contrast ring so dark avatars stand out on dark cards and light avatars stand out on light cards.
        using var ringPaint = new SKPaint
        {
            Color = ringColor,
            IsAntialias = true,
            IsStroke = true,
            StrokeWidth = 1.5f,
        };
        canvas.DrawCircle(rect.MidX, rect.MidY, size / 2f - 0.75f, ringPaint);
    }

    private static void DrawPillCentered(SKCanvas canvas, string text, float x, float centerY, SKFont font, SKColor bg, SKColor fg, out float pillWidth)
    {
        pillWidth = font.MeasureText(text) + 16;
        const float h = 23f;
        float top = centerY - h / 2f;
        using var bgPaint = MakePaint(bg);
        using var fgPaint = MakePaint(fg);
        canvas.DrawRoundRect(new SKRoundRect(new SKRect(x, top, x + pillWidth, top + h), 7, 7), bgPaint);
        canvas.DrawText(text, x + 8, GetCenteredBaseline(centerY, font), SKTextAlign.Left, font, fgPaint);
    }

    private static float ComputeMediaGridHeight(List<SKBitmap> images, float width, float maxSingleHeight)
    {
        if (images.Count == 0) return 0;
        if (images.Count == 1)
        {
            float ratio = (float)images[0].Height / Math.Max(1, images[0].Width);
            return Math.Clamp(MathF.Round(width * ratio), 80, maxSingleHeight);
        }
        return images.Count == 2 ? MathF.Round(width * 0.54f) : MathF.Round(width * 0.64f);
    }

    private static void DrawMediaGrid(
        SKCanvas canvas,
        List<SKBitmap> images,
        SKRect area,
        float radius,
        SKColor slotBg,
        bool isVideoFallback,
        SKColor accent,
        SKTypeface bold,
        float gap = 4f,
        SKColor? borderColor = null,
        IReadOnlyList<LinkMediaSlot>? slots = null,
        int totalMediaCount = 0)
    {
        int mw = Math.Max(1, (int)MathF.Ceiling(area.Width));
        int mh = Math.Max(1, (int)MathF.Ceiling(area.Height));
        using var offSurf = SKSurface.Create(new SKImageInfo(mw, mh, SKColorType.Rgba8888, SKAlphaType.Premul));
        if (offSurf is null) return;
        var oc = offSurf.Canvas;
        var localArea = new SKRect(0, 0, mw, mh);

        using var bg = MakePaint(slotBg);
        oc.DrawRect(localArea, bg);

        var cellRects = new List<SKRect>(4);
        if (images.Count == 1)
        {
            cellRects.Add(localArea);
        }
        else if (images.Count == 2)
        {
            float halfW = (localArea.Width - gap) / 2f;
            cellRects.Add(new SKRect(0, 0, halfW, localArea.Height));
            cellRects.Add(new SKRect(halfW + gap, 0, localArea.Width, localArea.Height));
        }
        else if (images.Count == 3)
        {
            float halfW = (localArea.Width - gap) / 2f;
            float halfH = (localArea.Height - gap) / 2f;
            cellRects.Add(new SKRect(0, 0, halfW, localArea.Height));
            cellRects.Add(new SKRect(halfW + gap, 0, localArea.Width, halfH));
            cellRects.Add(new SKRect(halfW + gap, halfH + gap, localArea.Width, localArea.Height));
        }
        else
        {
            float halfW = (localArea.Width - gap) / 2f;
            float halfH = (localArea.Height - gap) / 2f;
            cellRects.Add(new SKRect(0, 0, halfW, halfH));
            cellRects.Add(new SKRect(halfW + gap, 0, localArea.Width, halfH));
            cellRects.Add(new SKRect(0, halfH + gap, halfW, localArea.Height));
            cellRects.Add(new SKRect(halfW + gap, halfH + gap, localArea.Width, localArea.Height));
        }

        using var pillFont = new SKFont(bold, 12.5f);
        for (int i = 0; i < cellRects.Count && i < images.Count; i++)
        {
            var rect = cellRects[i];
            DrawCenterCropped(oc, images[i], rect);

            bool cellIsGif = slots is { Count: > 0 } && i < slots.Count
                && (slots[i].IsGif || string.Equals(slots[i].DurationText, "GIF", StringComparison.OrdinalIgnoreCase));
            bool cellIsVideo = slots is { Count: > 0 } && i < slots.Count
                ? slots[i].IsVideo
                : (images.Count == 1 && isVideoFallback);

            if (cellIsVideo || cellIsGif)
            {
                using var white = MakePaint(SKColors.White);
                if (!cellIsGif)
                {
                    float r = images.Count == 1 ? 28f : 21f;
                    float cx = rect.MidX;
                    float cy = rect.MidY;
                    using var circle = MakePaint(accent.WithAlpha(228));
                    using var ring = new SKPaint { Color = SKColors.White, IsAntialias = true, IsStroke = true, StrokeWidth = 2.5f };
                    oc.DrawCircle(cx, cy, r, circle);
                    oc.DrawCircle(cx, cy, r, ring);

                    float triScale = r / 28f;
                    using var triBuilder = new SKPathBuilder();
                    triBuilder.MoveTo(cx - 7f * triScale, cy - 10.5f * triScale);
                    triBuilder.LineTo(cx + 12.5f * triScale, cy);
                    triBuilder.LineTo(cx - 7f * triScale, cy + 10.5f * triScale);
                    triBuilder.Close();
                    using var tri = triBuilder.Detach();
                    oc.DrawPath(tri, white);
                }

                string dur = slots is { Count: > 0 } && i < slots.Count ? slots[i].DurationText : "";
                if (string.IsNullOrWhiteSpace(dur) && cellIsGif) dur = "GIF";
                if (!string.IsNullOrWhiteSpace(dur))
                {
                    float dw = pillFont.MeasureText(dur) + 12;
                    var durRect = new SKRect(rect.Left + 8, rect.Bottom - 28, rect.Left + 8 + dw, rect.Bottom - 8);
                    using var durBg = MakePaint(new SKColor(0, 0, 0, 185));
                    oc.DrawRoundRect(new SKRoundRect(durRect, 5, 5), durBg);
                    oc.DrawText(dur, durRect.MidX, GetCenteredBaseline(durRect.MidY, pillFont), SKTextAlign.Center, pillFont, white);
                }
            }

            // Overflow "+N" mask on the 4th tile when tweet carries >4 media items (e.g., 11-photo tweets)
            if (i == cellRects.Count - 1 && totalMediaCount > cellRects.Count)
            {
                using var dim = MakePaint(new SKColor(0, 0, 0, 145));
                oc.DrawRect(rect, dim);
                string more = $"+{totalMediaCount - cellRects.Count}";
                using var moreFont = new SKFont(bold, 26);
                using var white = MakePaint(SKColors.White);
                oc.DrawText(more, rect.MidX, GetCenteredBaseline(rect.MidY, moreFont), SKTextAlign.Center, moreFont, white);
            }
        }

        // Single-pass shader DrawRoundRect eliminates double-alpha corner seams completely.
        using var snap = offSurf.Snapshot();
        using var shader = SKShader.CreateImage(snap, SKShaderTileMode.Clamp, SKShaderTileMode.Clamp, SKMatrix.CreateTranslation(area.Left, area.Top));
        using var paint = new SKPaint { IsAntialias = true, Shader = shader };
        canvas.DrawRoundRect(new SKRoundRect(area, radius, radius), paint);

        if (borderColor.HasValue)
        {
            using var borderPaint = new SKPaint { Color = borderColor.Value, IsAntialias = true, IsStroke = true, StrokeWidth = 1f };
            float br = Math.Max(0f, radius - 0.5f);
            canvas.DrawRoundRect(new SKRoundRect(new SKRect(area.Left + 0.5f, area.Top + 0.5f, area.Right - 0.5f, area.Bottom - 0.5f), br, br), borderPaint);
        }
    }

    private static string FormatTweetDetailTimestamp(LinkParseResult r)
    {
        if (r.PublishedAtMs > 0)
        {
            var local = DateTimeOffset.FromUnixTimeMilliseconds(r.PublishedAtMs).ToLocalTime();
            string period = local.Hour < 12 ? "上午" : "下午";
            int h12 = local.Hour % 12;
            if (h12 == 0) h12 = 12;
            return $"{period}{h12}:{local.Minute:D2} · {local.Year}年{local.Month}月{local.Day}日";
        }
        return r.PublishedAt;
    }

    private static List<MetricItem> BuildTwitterActionMetrics(LinkParseResult r)
    {
        return
        [
            new MetricItem(SvgReply, r.Stats.GetValueOrDefault("replies", "")),
            new MetricItem(SvgRetweet, r.Stats.GetValueOrDefault("retweets", "")),
            new MetricItem(SvgTwitterHeartOutline, r.Stats.GetValueOrDefault("likes", "")),
            new MetricItem(SvgTwitterViews, r.Stats.GetValueOrDefault("views", "")),
        ];
    }

    private static void DrawEvenlySpacedMetricRow(
        SKCanvas canvas,
        IReadOnlyList<MetricItem> items,
        float startX,
        float centerY,
        float totalWidth,
        SKFont font,
        SKColor color,
        float iconSize)
    {
        if (items.Count == 0) return;
        float baselineY = GetCenteredBaseline(centerY, font);
        using var paint = MakePaint(color);

        float[] widths = new float[items.Count];
        float sumW = 0;
        for (int i = 0; i < items.Count; i++)
        {
            float textW = string.IsNullOrEmpty(items[i].Value) ? 0 : (6f + font.MeasureText(items[i].Value));
            widths[i] = iconSize + textW;
            sumW += widths[i];
        }

        float gap = items.Count > 1 ? Math.Max(8f, (totalWidth - sumW) / (items.Count - 1)) : 0f;
        float x = startX;
        for (int i = 0; i < items.Count; i++)
        {
            var item = items[i];
            DrawSvgIcon(canvas, item.SvgPath, x, centerY - iconSize / 2f, iconSize, color);
            if (!string.IsNullOrEmpty(item.Value))
            {
                canvas.DrawText(item.Value, x + iconSize + 6f, baselineY, SKTextAlign.Left, font, paint);
            }
            x += widths[i] + gap;
        }
    }

    private static List<MetricItem> BuildBilibiliStats(LinkParseResult r)
    {
        var list = new List<MetricItem>();
        if (r.Stats.TryGetValue("likes", out string? lk)) list.Add(new MetricItem(SvgThumbUp, lk));
        if (r.Stats.TryGetValue("coin", out string? cn)) list.Add(new MetricItem(SvgCoin, cn));
        if (r.Stats.TryGetValue("favorite", out string? fav)) list.Add(new MetricItem(SvgStar, fav));
        return list;
    }

    private static List<MetricItem> BuildPixivStats(LinkParseResult r)
    {
        var list = new List<MetricItem>();
        if (r.Stats.TryGetValue("bookmarks", out string? bm)) list.Add(new MetricItem(SvgHeart, bm));
        if (r.Stats.TryGetValue("likes", out string? lk)) list.Add(new MetricItem(SvgThumbUp, lk));
        if (r.Stats.TryGetValue("views", out string? vw)) list.Add(new MetricItem(SvgEye, vw));
        return list;
    }

    private static CardPalette GetPalette(string? site, bool isDark)
    {
        string s = (site ?? "").Trim().ToLowerInvariant();
        SKColor accent = s switch
        {
            "bilibili" => new SKColor(251, 114, 153),
            "pixiv" => new SKColor(0, 150, 250),
            "twitter" => new SKColor(29, 161, 242),
            "x" => new SKColor(29, 155, 240),
            "booth" => new SKColor(252, 77, 80),
            _ => new SKColor(45, 136, 255),
        };

        if (isDark)
        {
            SKColor cardBg = s switch
            {
                "twitter" => new SKColor(21, 32, 43), // Classic Twitter Dim
                "x" => new SKColor(0, 0, 0),          // Native X Lights Out
                _ => new SKColor(26, 29, 36),
            };
            SKColor divider = s switch
            {
                "twitter" => new SKColor(56, 68, 77),
                "x" => new SKColor(47, 51, 54),
                _ => new SKColor(44, 51, 63),
            };
            return new CardPalette(
                CardBg: cardBg,
                Divider: divider,
                AvatarRing: new SKColor(255, 255, 255, 62),
                MediaSlotBg: new SKColor(15, 18, 24),
                TextPrimary: new SKColor(238, 241, 246),
                TextSecondary: s is "twitter" or "x" ? new SKColor(139, 152, 165) : new SKColor(154, 165, 181),
                TextMuted: new SKColor(122, 134, 150),
                Accent: accent,
                TagBg: accent.WithAlpha(36),
                TagText: new SKColor(210, 224, 242));
        }

        return new CardPalette(
            CardBg: SKColors.White,
            Divider: new SKColor(235, 238, 242),
            AvatarRing: new SKColor(0, 0, 0, 36),
            MediaSlotBg: new SKColor(244, 246, 249),
            TextPrimary: new SKColor(20, 23, 28),
            TextSecondary: new SKColor(83, 100, 113),
            TextMuted: new SKColor(118, 130, 142),
            Accent: accent,
            TagBg: accent.WithAlpha(24),
            TagText: new SKColor(45, 58, 72));
    }

    private static SKTypeface ResolveTypeface(bool bold)
    {
        var style = bold ? SKFontStyle.Bold : SKFontStyle.Normal;

        string localAppData = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
        if (!string.IsNullOrWhiteSpace(localAppData))
        {
            string file = bold ? "SarasaUiSC-Bold.ttf" : "SarasaUiSC-Regular.ttf";
            string userFontPath = Path.Combine(localAppData, "Microsoft", "Windows", "Fonts", file);
            if (File.Exists(userFontPath))
            {
                var fromFile = SKTypeface.FromFile(userFontPath);
                if (fromFile is not null) return fromFile;
            }
        }

        foreach (string family in PreferredFonts)
        {
            var tf = SKTypeface.FromFamilyName(family, style);
            if (tf is not null && !string.Equals(tf.FamilyName, SKTypeface.Default.FamilyName, StringComparison.OrdinalIgnoreCase))
            {
                return tf;
            }
            tf?.Dispose();
        }
        return SKTypeface.Default;
    }

    private static SKPaint MakePaint(SKColor color) => new() { Color = color, IsAntialias = true };

    private static SKBitmap? TryDecodeBitmap(byte[]? bytes)
    {
        if (bytes is null || bytes.Length == 0) return null;
        try { return SKBitmap.Decode(bytes); } catch { return null; }
    }

    private static void DrawCenterCropped(SKCanvas canvas, SKBitmap bmp, SKRect dst)
    {
        float srcRatio = (float)bmp.Width / Math.Max(1, bmp.Height);
        float dstRatio = dst.Width / Math.Max(1, dst.Height);
        SKRect src;
        if (srcRatio > dstRatio)
        {
            float cropW = bmp.Height * dstRatio;
            float left = (bmp.Width - cropW) / 2f;
            src = new SKRect(left, 0, left + cropW, bmp.Height);
        }
        else
        {
            float cropH = bmp.Width / dstRatio;
            float top = (bmp.Height - cropH) / 2f;
            src = new SKRect(0, top, bmp.Width, top + cropH);
        }
        using var img = SKImage.FromBitmap(bmp);
        canvas.DrawImage(img, src, dst, new SKSamplingOptions(SKFilterMode.Linear, SKMipmapMode.Linear));
    }

    private static bool IsNoLineStartChar(char c) =>
        c is '，' or '。' or '！' or '？' or '、' or '；' or '：' or '）' or '】' or '》' or '」' or '』' or '〉' or '〕' or '％' or '…' or '—' or '–' or '·'
            or ',' or '.' or '!' or '?' or ';' or ':' or ')' or ']' or '}' or '%';

    private static bool IsNoLineEndChar(char c) =>
        c is '（' or '【' or '《' or '「' or '『' or '〈' or '〔' or '(' or '[';

    private static bool IsSemanticBreakAfterChar(char c) =>
        c is '】' or '」' or '』' or '》' or '〉' or '〕' or '|' or '｜' or '/' or '·' or '，' or '。' or '！' or '？' or '、' or '；' or '：' or ' ';

    public List<string> WrapTextSmart(string? text, SKFont font, float maxWidth, int maxLines)
    {
        var lines = new List<string>();
        if (string.IsNullOrWhiteSpace(text) || maxLines <= 0) return lines;

        string[] paragraphs = text.Replace("\r\n", "\n").Replace('\r', '\n').Split('\n');
        for (int pIdx = 0; pIdx < paragraphs.Length && lines.Count < maxLines; pIdx++)
        {
            string para = paragraphs[pIdx].Trim();
            if (para.Length == 0)
            {
                if (lines.Count > 0 && lines[^1].Length > 0 && lines.Count < maxLines - 1)
                {
                    lines.Add("");
                }
                continue;
            }

            int idx = 0;
            while (idx < para.Length && lines.Count < maxLines)
            {
                bool isLastLine = lines.Count == maxLines - 1;
                int len = 0;
                int lastSafeBreak = -1;
                int lastSemanticBreak = -1;

                while (idx + len < para.Length)
                {
                    int step = char.IsHighSurrogate(para[idx + len]) && idx + len + 1 < para.Length ? 2 : 1;
                    string slice = para.Substring(idx, len + step);
                    float w = MeasureTextWithEmoji(slice, font);
                    if (w > maxWidth)
                    {
                        break;
                    }
                    char ch = para[idx + len];
                    if (char.IsWhiteSpace(ch) || ch > 0x2E80)
                    {
                        lastSafeBreak = len + step;
                    }
                    if (IsSemanticBreakAfterChar(ch) && w >= maxWidth * 0.70f)
                    {
                        lastSemanticBreak = len + step;
                    }
                    len += step;
                }

                if (len == 0) len = char.IsHighSurrogate(para[idx]) && idx + 1 < para.Length ? 2 : 1;

                if (!isLastLine && idx + len < para.Length)
                {
                    // 1. Keep ASCII words intact.
                    if (lastSafeBreak > 0 && IsAsciiWordChar(para[idx + len]) && IsAsciiWordChar(para[idx + len - 1]))
                    {
                        len = lastSafeBreak;
                    }

                    // 2. Prefer semantic break points (after 】/｜/,/space) when near line end.
                    if (lastSemanticBreak > 0 && lastSemanticBreak < len)
                    {
                        len = lastSemanticBreak;
                    }

                    // 3. Kinsoku: prevent closing punctuation from starting the next line.
                    int guard = 0;
                    while (idx + len < para.Length && IsNoLineStartChar(para[idx + len]) && len > 2 && guard++ < 3)
                    {
                        len -= (len >= 2 && char.IsLowSurrogate(para[idx + len - 1])) ? 2 : 1;
                    }

                    // 4. Kinsoku: prevent opening brackets from dangling at line end.
                    guard = 0;
                    while (len > 1 && IsNoLineEndChar(para[idx + len - 1]) && guard++ < 2)
                    {
                        len -= 1;
                    }
                }

                string line = para.Substring(idx, len).Trim();
                idx += len;
                while (idx < para.Length && char.IsWhiteSpace(para[idx])) idx++;

                bool hasMore = idx < para.Length || pIdx < paragraphs.Length - 1;
                if (isLastLine && hasMore)
                {
                    line = TruncateToWidth(line + "…", font, maxWidth);
                }
                lines.Add(line);
            }
        }
        return lines;
    }

    private static bool IsAsciiWordChar(char c) =>
        (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c is '_' or '-' or '/' or '.';

    private string TruncateToWidth(string text, SKFont font, float maxWidth)
    {
        if (MeasureTextWithEmoji(text, font) <= maxWidth) return text;
        for (int len = text.Length - 1; len > 1; len--)
        {
            if (char.IsLowSurrogate(text[len])) continue;
            string cand = text[..len].TrimEnd() + "…";
            if (MeasureTextWithEmoji(cand, font) <= maxWidth) return cand;
        }
        return "…";
    }
}
