using System.Globalization;
using SkiaSharp;

namespace Sumika.LinkReader;

public sealed record CardRenderOptions
{
    /// <summary>"auto" (light 07:00-19:00, dark 19:00-07:00) | "light" | "dark"</summary>
    public string Theme { get; init; } = "auto";
    public int Width { get; init; } = 600;
    public byte[]? AvatarBytes { get; init; }
    public IReadOnlyList<byte[]>? MediaImages { get; init; }
    public DateTimeOffset? LocalNowOverride { get; init; }
}

public sealed class LinkCardRenderer
{
    private const float CardCornerRadius = 20f;
    private const float EqualPad = 22f;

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
        SKColor MediaSlotBg,
        SKColor TextPrimary,
        SKColor TextSecondary,
        SKColor TextMuted,
        SKColor Accent,
        SKColor TagBg,
        SKColor TagText);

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
            return siteKey switch
            {
                "x" or "twitter" => RenderXCard(result, avatar, bitmaps, width, isDark, regular, bold),
                "bilibili" => RenderBilibiliCard(result, avatar, bitmaps, width, isDark, regular, bold),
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

    // -------------------------------------------------------------------------
    // 1. X / Twitter Native Card (600px mobile-friendly, transparent rounded corners)
    // -------------------------------------------------------------------------
    private byte[] RenderXCard(
        LinkParseResult result,
        SKBitmap? avatar,
        List<SKBitmap> images,
        int width,
        bool isDark,
        SKTypeface regular,
        SKTypeface bold)
    {
        var p = GetPalette("x", isDark);
        float pad = EqualPad;
        const float avatarSize = 44;
        float contentW = width - pad * 2;

        using var nameFont = new SKFont(bold, 19);
        using var handleFont = new SKFont(regular, 14.5f);
        using var bodyFont = new SKFont(regular, 19.5f);
        using var metaFont = new SKFont(regular, 13.5f);
        using var statFont = new SKFont(bold, 14.5f);

        string bodyText = !string.IsNullOrWhiteSpace(result.Summary) ? result.Summary : result.Title;
        var bodyLines = WrapTextSmart(bodyText, bodyFont, contentW, maxLines: 7);
        const float bodyLineH = 29;
        float mediaH = ComputeMediaGridHeight(images, contentW, maxSingleHeight: 390);
        List<string> stats = BuildXStats(result);

        float height = pad * 2
            + avatarSize
            + (bodyLines.Count > 0 ? 14 + bodyLines.Count * bodyLineH : 0)
            + (mediaH > 0 ? 14 + mediaH : 0)
            + (!string.IsNullOrWhiteSpace(result.PublishedAt) ? 26 : 0)
            + (stats.Count > 0 ? 34 : 20);

        int h = (int)Math.Ceiling(height);
        using var surface = CreateTransparentCardSurface(width, h, p.CardBg, out var canvas);
        float y = pad;

        string authorDisplay = !string.IsNullOrWhiteSpace(result.Author) ? result.Author : "X User";
        DrawCircleAvatar(canvas, avatar, pad, y, avatarSize, p.Accent, authorDisplay, bold);

        float nameX = pad + avatarSize + 12;
        using var primaryPaint = MakePaint(p.TextPrimary);
        using var secondaryPaint = MakePaint(p.TextSecondary);
        using var mutedPaint = MakePaint(p.TextMuted);
        using var accentPaint = MakePaint(p.Accent);

        DrawTextWithEmoji(canvas, TruncateToWidth(authorDisplay, nameFont, contentW - avatarSize - 56), nameX, y + 19, nameFont, primaryPaint);
        if (!string.IsNullOrWhiteSpace(result.AuthorHandle))
        {
            canvas.DrawText(TruncateToWidth(result.AuthorHandle, handleFont, contentW - avatarSize - 56), nameX, y + 39, SKTextAlign.Left, handleFont, secondaryPaint);
        }

        // Vector X Logo (top-right)
        DrawXLogo(canvas, width - pad - 24, y + 10, 22, p.TextPrimary);

        y += avatarSize;

        if (bodyLines.Count > 0)
        {
            y += 14;
            foreach (string line in bodyLines)
            {
                DrawHighlightedLineWithEmoji(canvas, line, pad, y + 20, bodyFont, primaryPaint, accentPaint);
                y += bodyLineH;
            }
        }

        if (mediaH > 0)
        {
            y += 14;
            DrawMediaGrid(canvas, images, new SKRect(pad, y, pad + contentW, y + mediaH), 14, p.MediaSlotBg, result.IsVideo, p.Accent);
            y += mediaH;
        }

        if (!string.IsNullOrWhiteSpace(result.PublishedAt))
        {
            y += 20;
            canvas.DrawText(result.PublishedAt, pad, y, SKTextAlign.Left, metaFont, mutedPaint);
            y += 6;
        }

        y += 10;
        using var divPaint = new SKPaint { Color = p.Divider, StrokeWidth = 1 };
        canvas.DrawLine(pad, y, pad + contentW, y, divPaint);
        y += 22;

        if (stats.Count > 0)
        {
            float sx = pad;
            foreach (string st in stats)
            {
                canvas.DrawText(st, sx, y, SKTextAlign.Left, statFont, secondaryPaint);
                sx += statFont.MeasureText(st) + 20;
            }
        }
        else
        {
            canvas.DrawText(TruncateToWidth(result.CanonicalUrl, metaFont, contentW), pad, y, SKTextAlign.Left, metaFont, mutedPaint);
        }

        return EncodePng(surface);
    }

    // -------------------------------------------------------------------------
    // 2. Bilibili Native Card (600px mobile-friendly, vector TV logo)
    // -------------------------------------------------------------------------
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
        var titleLines = WrapTextSmart(displayTitle, titleFont, contentW, maxLines: 2);
        var descLines = WrapTextSmart(result.Summary, bodyFont, contentW, maxLines: 2);
        List<string> stats = BuildBilibiliStats(result);

        float infoH = pad
            + titleLines.Count * 30
            + 12 + 32 // UP row
            + (descLines.Count > 0 ? 10 + descLines.Count * 22 : 0)
            + 14 + 26 // divider + stats bar
            + pad;

        int h = (int)Math.Ceiling(coverH + infoH);
        using var surface = CreateTransparentCardSurface(width, h, p.CardBg, out var canvas);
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

            var overlayParts = new List<string>();
            if (result.Stats.TryGetValue("views", out string? vw)) overlayParts.Add($"▶ {vw}");
            if (result.Stats.TryGetValue("danmaku", out string? dm)) overlayParts.Add($"弹幕 {dm}");
            if (overlayParts.Count > 0)
            {
                using var white = MakePaint(SKColors.White);
                canvas.DrawText(string.Join("   ", overlayParts), pad, coverH - 15, SKTextAlign.Left, statFont, white);
            }

            if (!string.IsNullOrWhiteSpace(result.DurationText))
            {
                float durW = pillFont.MeasureText(result.DurationText) + 16;
                var durRect = new SKRect(width - pad - durW, coverH - 34, width - pad, coverH - 10);
                using var durBg = MakePaint(new SKColor(0, 0, 0, 190));
                using var white = MakePaint(SKColors.White);
                canvas.DrawRoundRect(new SKRoundRect(durRect, 6, 6), durBg);
                canvas.DrawText(result.DurationText, durRect.MidX, durRect.Bottom - 6, SKTextAlign.Center, pillFont, white);
            }

            y = coverH;
        }

        y += pad;
        using var primaryPaint = MakePaint(p.TextPrimary);
        using var secondaryPaint = MakePaint(p.TextSecondary);
        using var mutedPaint = MakePaint(p.TextMuted);

        foreach (string line in titleLines)
        {
            DrawTextWithEmoji(canvas, line, pad, y + 21, titleFont, primaryPaint);
            y += 30;
        }

        // UP row
        y += 12;
        const float upAv = 32;
        string upName = !string.IsNullOrWhiteSpace(result.Author) ? result.Author : "bilibili";
        DrawCircleAvatar(canvas, avatar, pad, y, upAv, p.Accent, upName, bold);

        float ux = pad + upAv + 10;
        DrawPill(canvas, "UP", ux, y + 5, pillFont, p.TagBg, p.Accent, out float upPillW);
        ux += upPillW + 8;
        DrawTextWithEmoji(canvas, TruncateToWidth(upName, upFont, contentW - upAv - 150), ux, y + 21, upFont, primaryPaint);

        if (result.Tags.Count > 0)
        {
            string tname = result.Tags[0];
            float tw = pillFont.MeasureText(tname) + 18;
            DrawPill(canvas, tname, pad + contentW - tw, y + 5, pillFont, p.TagBg, p.Accent, out _);
        }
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

        y += 14;
        using var divPaint = new SKPaint { Color = p.Divider, StrokeWidth = 1 };
        canvas.DrawLine(pad, y, pad + contentW, y, divPaint);
        y += 22;

        // Vector Bilibili TV logo + stats + date
        DrawBilibiliLogo(canvas, pad, y - 15, 22, p.Accent);
        if (stats.Count > 0)
        {
            canvas.DrawText(string.Join("  ·  ", stats), pad + 30, y, SKTextAlign.Left, statFont, secondaryPaint);
        }
        if (!string.IsNullOrWhiteSpace(result.PublishedAt))
        {
            canvas.DrawText(result.PublishedAt, pad + contentW, y, SKTextAlign.Right, metaFont, mutedPaint);
        }

        return EncodePng(surface);
    }

    // -------------------------------------------------------------------------
    // 3. Pixiv Native Card (600px mobile-friendly, vector P badge)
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
        if (images.Count > 0)
        {
            var bmp = images[0];
            float ratio = (float)bmp.Height / Math.Max(1, bmp.Width);
            artH = Math.Clamp(MathF.Round(width * ratio), 260, 520);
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

        float infoH = pad
            + titleLines.Count * 29
            + 12 + 24
            + (hasTags ? 12 + 26 : 0)
            + 14 + 26
            + pad;

        int h = (int)Math.Ceiling(artH + infoH);
        using var surface = CreateTransparentCardSurface(width, h, p.CardBg, out var canvas);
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
                DrawPill(canvas, "R-18", bx, 14, pillFont, new SKColor(235, 58, 92), SKColors.White, out float w1);
                bx += w1 + 8;
            }
            if (result.Tags.Any(t => string.Equals(t, "AI生成", StringComparison.OrdinalIgnoreCase)))
            {
                DrawPill(canvas, "AI", bx, 14, pillFont, new SKColor(115, 92, 230), SKColors.White, out _);
            }

            if (result.MediaCount > 1)
            {
                string pg = $"1/{result.MediaCount}";
                float pgW = pillFont.MeasureText(pg) + 18;
                DrawPill(canvas, pg, width - pad - pgW, 14, pillFont, new SKColor(0, 0, 0, 180), SKColors.White, out _);
            }

            y = artH;
        }

        y += pad;
        using var primaryPaint = MakePaint(p.TextPrimary);
        using var secondaryPaint = MakePaint(p.TextSecondary);
        using var mutedPaint = MakePaint(p.TextMuted);
        using var accentPaint = MakePaint(p.Accent);

        foreach (string line in titleLines)
        {
            DrawTextWithEmoji(canvas, line, pad, y + 21, titleFont, primaryPaint);
            y += 29;
        }

        y += 12;
        string artist = !string.IsNullOrWhiteSpace(result.Author) ? result.Author : "Pixiv";
        DrawTextWithEmoji(canvas, TruncateToWidth(artist, authorFont, contentW * 0.48f), pad, y + 17, authorFont, accentPaint);

        var pStats = BuildPixivStats(result);
        if (pStats.Count > 0)
        {
            canvas.DrawText(string.Join("  ·  ", pStats), pad + contentW, y + 17, SKTextAlign.Right, statFont, secondaryPaint);
        }
        y += 24;

        if (hasTags)
        {
            y += 12;
            float tx = pad;
            foreach (string tag in displayTags)
            {
                string label = $"#{tag}";
                float pw = pillFont.MeasureText(label) + 16;
                if (tx + pw > pad + contentW) break;
                DrawPill(canvas, label, tx, y, pillFont, p.TagBg, p.TagText, out _);
                tx += pw + 8;
            }
            y += 26;
        }

        y += 14;
        using var divPaint = new SKPaint { Color = p.Divider, StrokeWidth = 1 };
        canvas.DrawLine(pad, y, pad + contentW, y, divPaint);
        y += 22;

        // Vector Pixiv P logo
        DrawPixivLogo(canvas, pad, y - 16, 22, p.Accent, bold);
        string rightFooter = !string.IsNullOrWhiteSpace(result.PublishedAt)
            ? result.PublishedAt
            : TruncateToWidth(result.CanonicalUrl, metaFont, contentW - 40);
        canvas.DrawText(rightFooter, pad + contentW, y, SKTextAlign.Right, metaFont, mutedPaint);

        return EncodePng(surface);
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
        var bodyLines = WrapTextSmart(result.Summary, bodyFont, textW, maxLines: 4);

        float textH = 26 + 10 + titleLines.Count * 28
            + (string.IsNullOrWhiteSpace(result.Author) ? 0 : 22)
            + (bodyLines.Count > 0 ? 8 + bodyLines.Count * 22 : 0);
        float contentH = Math.Max(textH, hasThumb ? thumbSize : 0);
        int h = (int)Math.Ceiling(pad * 2 + contentH + 30);

        using var surface = CreateTransparentCardSurface(width, h, p.CardBg, out var canvas);
        float y = pad;

        using var primaryPaint = MakePaint(p.TextPrimary);
        using var secondaryPaint = MakePaint(p.TextSecondary);
        using var mutedPaint = MakePaint(p.TextMuted);

        string siteLabel = string.IsNullOrWhiteSpace(result.Site) ? "WEB" : result.Site.ToUpperInvariant();
        DrawPill(canvas, siteLabel, pad, y, siteFont, p.TagBg, p.Accent, out _);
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

        float footerY = h - pad - 2;
        using var divPaint = new SKPaint { Color = p.Divider, StrokeWidth = 1 };
        canvas.DrawLine(pad, footerY - 16, width - pad, footerY - 16, divPaint);
        canvas.DrawText(TruncateToWidth(result.CanonicalUrl, metaFont, width - pad * 2), pad, footerY, SKTextAlign.Left, metaFont, mutedPaint);

        return EncodePng(surface);
    }

    // -------------------------------------------------------------------------
    // Transparent Rounded Surface & Platform Vector Logos
    // -------------------------------------------------------------------------
    private static SKSurface CreateTransparentCardSurface(int width, int height, SKColor cardBg, out SKCanvas canvas)
    {
        var surface = SKSurface.Create(new SKImageInfo(width, height, SKColorType.Rgba8888, SKAlphaType.Premul));
        canvas = surface.Canvas;
        canvas.Clear(SKColors.Transparent);
        var cardRect = new SKRoundRect(new SKRect(0, 0, width, height), CardCornerRadius, CardCornerRadius);
        canvas.ClipRoundRect(cardRect, antialias: true);
        using var fill = MakePaint(cardBg);
        canvas.DrawRect(new SKRect(0, 0, width, height), fill);
        return surface;
    }

    private static void DrawXLogo(SKCanvas canvas, float x, float y, float size, SKColor color)
    {
        // Classic X mark: one thick hollow-feel diagonal ribbon + one crisp counter diagonal.
        using var stroke = new SKPaint { Color = color, IsAntialias = true, IsStroke = true, StrokeWidth = size * 0.13f, StrokeCap = SKStrokeCap.Butt };
        using var fill = MakePaint(color);

        using var ribbon = new SKPathBuilder();
        ribbon.MoveTo(x + size * 0.08f, y + size * 0.06f);
        ribbon.LineTo(x + size * 0.34f, y + size * 0.06f);
        ribbon.LineTo(x + size * 0.92f, y + size * 0.94f);
        ribbon.LineTo(x + size * 0.66f, y + size * 0.94f);
        ribbon.Close();
        using var rPath = ribbon.Detach();
        canvas.DrawPath(rPath, fill);

        canvas.DrawLine(x + size * 0.86f, y + size * 0.08f, x + size * 0.14f, y + size * 0.92f, stroke);
    }

    private static void DrawBilibiliLogo(SKCanvas canvas, float x, float y, float size, SKColor pink)
    {
        // Signature Bilibili small TV icon: two angled antennae + rounded TV body + slanted eyes.
        using var stroke = new SKPaint { Color = pink, IsAntialias = true, IsStroke = true, StrokeWidth = 2.1f, StrokeCap = SKStrokeCap.Round, StrokeJoin = SKStrokeJoin.Round };
        float w = size;
        float h = size * 0.74f;
        float bodyY = y + size * 0.24f;

        // Antennae
        canvas.DrawLine(x + w * 0.26f, y + size * 0.02f, x + w * 0.42f, bodyY, stroke);
        canvas.DrawLine(x + w * 0.74f, y + size * 0.02f, x + w * 0.58f, bodyY, stroke);

        // Rounded TV screen
        canvas.DrawRoundRect(new SKRoundRect(new SKRect(x + 1, bodyY, x + w - 1, bodyY + h), 4.5f, 4.5f), stroke);

        // Slanted eyes
        canvas.DrawLine(x + w * 0.28f, bodyY + h * 0.46f, x + w * 0.40f, bodyY + h * 0.36f, stroke);
        canvas.DrawLine(x + w * 0.72f, bodyY + h * 0.46f, x + w * 0.60f, bodyY + h * 0.36f, stroke);
    }

    private static void DrawPixivLogo(SKCanvas canvas, float x, float y, float size, SKColor blue, SKTypeface bold)
    {
        var rect = new SKRect(x, y, x + size, y + size);
        using var bg = MakePaint(blue);
        canvas.DrawRoundRect(new SKRoundRect(rect, 6, 6), bg);
        using var f = new SKFont(bold, size * 0.72f);
        using var white = MakePaint(SKColors.White);
        canvas.DrawText("P", rect.MidX, rect.Bottom - size * 0.22f, SKTextAlign.Center, f, white);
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
    private static void DrawCircleAvatar(SKCanvas canvas, SKBitmap? avatar, float x, float y, float size, SKColor fallbackBg, string name, SKTypeface bold)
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
            canvas.DrawText(ch, rect.MidX, rect.MidY + size * 0.16f, SKTextAlign.Center, f, white);
        }
        canvas.Restore();
    }

    private static void DrawPill(SKCanvas canvas, string text, float x, float y, SKFont font, SKColor bg, SKColor fg, out float pillWidth)
    {
        pillWidth = font.MeasureText(text) + 16;
        const float h = 23;
        using var bgPaint = MakePaint(bg);
        using var fgPaint = MakePaint(fg);
        canvas.DrawRoundRect(new SKRoundRect(new SKRect(x, y, x + pillWidth, y + h), 7, 7), bgPaint);
        canvas.DrawText(text, x + 8, y + 16, SKTextAlign.Left, font, fgPaint);
    }

    private static float ComputeMediaGridHeight(List<SKBitmap> images, float width, float maxSingleHeight)
    {
        if (images.Count == 0) return 0;
        if (images.Count == 1)
        {
            float ratio = (float)images[0].Height / Math.Max(1, images[0].Width);
            return Math.Clamp(MathF.Round(width * ratio), 200, maxSingleHeight);
        }
        return images.Count == 2 ? MathF.Round(width * 0.54f) : MathF.Round(width * 0.64f);
    }

    private static void DrawMediaGrid(SKCanvas canvas, List<SKBitmap> images, SKRect area, float radius, SKColor slotBg, bool isVideo, SKColor accent)
    {
        const float gap = 4;
        canvas.Save();
        canvas.ClipRoundRect(new SKRoundRect(area, radius, radius), antialias: true);
        using var bg = MakePaint(slotBg);
        canvas.DrawRect(area, bg);

        if (images.Count == 1)
        {
            DrawCenterCropped(canvas, images[0], area);
        }
        else if (images.Count == 2)
        {
            float halfW = (area.Width - gap) / 2f;
            DrawCenterCropped(canvas, images[0], new SKRect(area.Left, area.Top, area.Left + halfW, area.Bottom));
            DrawCenterCropped(canvas, images[1], new SKRect(area.Left + halfW + gap, area.Top, area.Right, area.Bottom));
        }
        else if (images.Count == 3)
        {
            float halfW = (area.Width - gap) / 2f;
            float halfH = (area.Height - gap) / 2f;
            DrawCenterCropped(canvas, images[0], new SKRect(area.Left, area.Top, area.Left + halfW, area.Bottom));
            DrawCenterCropped(canvas, images[1], new SKRect(area.Left + halfW + gap, area.Top, area.Right, area.Top + halfH));
            DrawCenterCropped(canvas, images[2], new SKRect(area.Left + halfW + gap, area.Top + halfH + gap, area.Right, area.Bottom));
        }
        else
        {
            float halfW = (area.Width - gap) / 2f;
            float halfH = (area.Height - gap) / 2f;
            DrawCenterCropped(canvas, images[0], new SKRect(area.Left, area.Top, area.Left + halfW, area.Top + halfH));
            DrawCenterCropped(canvas, images[1], new SKRect(area.Left + halfW + gap, area.Top, area.Right, area.Top + halfH));
            DrawCenterCropped(canvas, images[2], new SKRect(area.Left, area.Top + halfH + gap, area.Left + halfW, area.Bottom));
            DrawCenterCropped(canvas, images[3], new SKRect(area.Left + halfW + gap, area.Top + halfH + gap, area.Right, area.Bottom));
        }

        if (isVideo)
        {
            float cx = area.MidX;
            float cy = area.MidY;
            using var circle = MakePaint(accent.WithAlpha(220));
            using var ring = new SKPaint { Color = SKColors.White, IsAntialias = true, IsStroke = true, StrokeWidth = 2.5f };
            canvas.DrawCircle(cx, cy, 28, circle);
            canvas.DrawCircle(cx, cy, 28, ring);
            using var triBuilder = new SKPathBuilder();
            triBuilder.MoveTo(cx - 7, cy - 11);
            triBuilder.LineTo(cx + 13, cy);
            triBuilder.LineTo(cx - 7, cy + 11);
            triBuilder.Close();
            using var tri = triBuilder.Detach();
            using var white = MakePaint(SKColors.White);
            canvas.DrawPath(tri, white);
        }

        canvas.Restore();
    }

    private static List<string> BuildXStats(LinkParseResult r)
    {
        var list = new List<string>();
        if (r.Stats.TryGetValue("replies", out string? rep)) list.Add($"回复 {rep}");
        if (r.Stats.TryGetValue("retweets", out string? rt)) list.Add($"转发 {rt}");
        if (r.Stats.TryGetValue("likes", out string? lk)) list.Add($"喜欢 {lk}");
        if (r.Stats.TryGetValue("views", out string? vw)) list.Add($"浏览 {vw}");
        return list;
    }

    private static List<string> BuildBilibiliStats(LinkParseResult r)
    {
        var list = new List<string>();
        if (r.Stats.TryGetValue("likes", out string? lk)) list.Add($"赞 {lk}");
        if (r.Stats.TryGetValue("coin", out string? cn)) list.Add($"币 {cn}");
        if (r.Stats.TryGetValue("favorite", out string? fav)) list.Add($"藏 {fav}");
        return list;
    }

    private static List<string> BuildPixivStats(LinkParseResult r)
    {
        var list = new List<string>();
        if (r.Stats.TryGetValue("bookmarks", out string? bm)) list.Add($"收藏 {bm}");
        if (r.Stats.TryGetValue("likes", out string? lk)) list.Add($"赞 {lk}");
        if (r.Stats.TryGetValue("views", out string? vw)) list.Add($"浏览 {vw}");
        return list;
    }

    private static CardPalette GetPalette(string? site, bool isDark)
    {
        string s = (site ?? "").Trim().ToLowerInvariant();
        SKColor accent = s switch
        {
            "bilibili" => new SKColor(251, 114, 153),
            "pixiv" => new SKColor(0, 150, 250),
            "x" or "twitter" => new SKColor(29, 155, 240),
            "booth" => new SKColor(252, 77, 80),
            _ => new SKColor(45, 136, 255),
        };

        if (isDark)
        {
            SKColor cardBg = s is "x" or "twitter" ? new SKColor(21, 32, 43) : new SKColor(26, 29, 36);
            return new CardPalette(
                CardBg: cardBg,
                Divider: new SKColor(44, 51, 63),
                MediaSlotBg: new SKColor(15, 18, 24),
                TextPrimary: new SKColor(238, 241, 246),
                TextSecondary: new SKColor(154, 165, 181),
                TextMuted: new SKColor(122, 134, 150),
                Accent: accent,
                TagBg: accent.WithAlpha(36),
                TagText: new SKColor(210, 224, 242));
        }

        return new CardPalette(
            CardBg: SKColors.White,
            Divider: new SKColor(235, 238, 242),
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

    private List<string> WrapTextSmart(string? text, SKFont font, float maxWidth, int maxLines)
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

                while (idx + len < para.Length)
                {
                    int step = char.IsHighSurrogate(para[idx + len]) && idx + len + 1 < para.Length ? 2 : 1;
                    string slice = para.Substring(idx, len + step);
                    if (MeasureTextWithEmoji(slice, font) > maxWidth)
                    {
                        break;
                    }
                    char ch = para[idx + len];
                    if (char.IsWhiteSpace(ch) || ch > 0x2E80)
                    {
                        lastSafeBreak = len + step;
                    }
                    len += step;
                }

                if (len == 0) len = char.IsHighSurrogate(para[idx]) && idx + 1 < para.Length ? 2 : 1;

                if (idx + len < para.Length && lastSafeBreak > 0 && IsAsciiWordChar(para[idx + len]) && IsAsciiWordChar(para[idx + len - 1]))
                {
                    len = lastSafeBreak;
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

    private static byte[] EncodePng(SKSurface surface)
    {
        using var img = surface.Snapshot();
        using var data = img.Encode(SKEncodedImageFormat.Png, 95);
        return data.ToArray();
    }
}
