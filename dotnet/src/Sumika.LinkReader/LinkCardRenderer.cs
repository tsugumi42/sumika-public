using SkiaSharp;

namespace Sumika.LinkReader;

public sealed record CardRenderOptions
{
    /// <summary>"auto" (light 07:00-19:00, dark 19:00-07:00) | "light" | "dark"</summary>
    public string Theme { get; init; } = "auto";
    public int Width { get; init; } = 760;
    public byte[]? AvatarBytes { get; init; }
    public IReadOnlyList<byte[]>? MediaImages { get; init; }
    public DateTimeOffset? LocalNowOverride { get; init; }
}

public sealed class LinkCardRenderer
{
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

    private sealed record CardPalette(
        SKColor OuterBg,
        SKColor CardBg,
        SKColor Border,
        SKColor Divider,
        SKColor MediaSlotBg,
        SKColor TextPrimary,
        SKColor TextSecondary,
        SKColor TextMuted,
        SKColor Accent,
        SKColor TagBg,
        SKColor TagText);

    public byte[] RenderPng(LinkParseResult result, byte[]? thumbnailBytes = null, int width = 760)
    {
        var media = thumbnailBytes is { Length: > 0 } ? new[] { thumbnailBytes } : [];
        return RenderPng(result, new CardRenderOptions { Width = width, MediaImages = media });
    }

    public byte[] RenderPng(LinkParseResult result, CardRenderOptions? options)
    {
        var opt = options ?? new CardRenderOptions();
        int width = Math.Clamp(opt.Width, 560, 1080);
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
    // 1. X / Twitter Native Style Card
    // -------------------------------------------------------------------------
    private static byte[] RenderXCard(
        LinkParseResult result,
        SKBitmap? avatar,
        List<SKBitmap> images,
        int width,
        bool isDark,
        SKTypeface regular,
        SKTypeface bold)
    {
        var p = GetPalette("x", isDark);
        const float outerPad = 14;
        const float pad = 26;
        const float avatarSize = 46;
        float innerX = outerPad + pad;
        float contentW = width - (outerPad + pad) * 2;

        using var nameFont = new SKFont(bold, 19);
        using var handleFont = new SKFont(regular, 15);
        using var bodyFont = new SKFont(regular, 19);
        using var metaFont = new SKFont(regular, 14);
        using var statFont = new SKFont(bold, 14.5f);

        string bodyText = !string.IsNullOrWhiteSpace(result.Summary) ? result.Summary : result.Title;
        var bodyLines = WrapTextSmart(bodyText, bodyFont, contentW, maxLines: 8);
        float bodyLineH = 29;
        float mediaH = ComputeMediaGridHeight(images, contentW, maxSingleHeight: 460);

        List<string> stats = BuildXStats(result);
        float height = outerPad * 2 + pad * 2
            + avatarSize
            + (bodyLines.Count > 0 ? 16 + bodyLines.Count * bodyLineH : 0)
            + (mediaH > 0 ? 16 + mediaH : 0)
            + (!string.IsNullOrWhiteSpace(result.PublishedAt) ? 28 : 0)
            + (stats.Count > 0 ? 38 : 22);

        using var surface = SKSurface.Create(new SKImageInfo(width, (int)Math.Ceiling(height), SKColorType.Rgba8888, SKAlphaType.Premul));
        var canvas = surface.Canvas;
        DrawCardShell(canvas, width, (int)Math.Ceiling(height), outerPad, 18, p);

        float y = outerPad + pad;

        // Avatar + Name + @handle + X mark
        string authorDisplay = !string.IsNullOrWhiteSpace(result.Author) ? result.Author : "X User";
        DrawCircleAvatar(canvas, avatar, innerX, y, avatarSize, p.Accent, authorDisplay, bold);

        float nameX = innerX + avatarSize + 14;
        using var primaryPaint = MakePaint(p.TextPrimary);
        using var secondaryPaint = MakePaint(p.TextSecondary);
        using var mutedPaint = MakePaint(p.TextMuted);
        using var accentPaint = MakePaint(p.Accent);

        canvas.DrawText(TruncateToWidth(authorDisplay, nameFont, contentW - avatarSize - 64), nameX, y + 20, SKTextAlign.Left, nameFont, primaryPaint);
        if (!string.IsNullOrWhiteSpace(result.AuthorHandle))
        {
            canvas.DrawText(TruncateToWidth(result.AuthorHandle, handleFont, contentW - avatarSize - 64), nameX, y + 40, SKTextAlign.Left, handleFont, secondaryPaint);
        }

        // Top-right X badge
        using var xMarkFont = new SKFont(bold, 22);
        canvas.DrawText("𝕏", width - outerPad - pad, y + 26, SKTextAlign.Right, xMarkFont, primaryPaint);

        y += avatarSize;

        // Tweet body with #tag / @mention highlighting
        if (bodyLines.Count > 0)
        {
            y += 16;
            foreach (string line in bodyLines)
            {
                DrawHighlightedLine(canvas, line, innerX, y + 20, bodyFont, primaryPaint, accentPaint);
                y += bodyLineH;
            }
        }

        // 1-4 image native grid
        if (mediaH > 0)
        {
            y += 16;
            DrawMediaGrid(canvas, images, new SKRect(innerX, y, innerX + contentW, y + mediaH), 14, p.MediaSlotBg, result.IsVideo, p.Accent);
            y += mediaH;
        }

        // Published timestamp
        if (!string.IsNullOrWhiteSpace(result.PublishedAt))
        {
            y += 22;
            canvas.DrawText($"{result.PublishedAt} · X", innerX, y, SKTextAlign.Left, metaFont, mutedPaint);
            y += 6;
        }

        // Divider + stats / URL footer
        y += 12;
        using var divPaint = new SKPaint { Color = p.Divider, StrokeWidth = 1 };
        canvas.DrawLine(innerX, y, innerX + contentW, y, divPaint);
        y += 22;

        if (stats.Count > 0)
        {
            float sx = innerX;
            foreach (string st in stats)
            {
                canvas.DrawText(st, sx, y, SKTextAlign.Left, statFont, secondaryPaint);
                sx += statFont.MeasureText(st) + 26;
            }
        }
        else
        {
            canvas.DrawText(TruncateToWidth(result.CanonicalUrl, metaFont, contentW), innerX, y, SKTextAlign.Left, metaFont, mutedPaint);
        }

        return EncodePng(surface);
    }

    // -------------------------------------------------------------------------
    // 2. Bilibili Native Style Card
    // -------------------------------------------------------------------------
    private static byte[] RenderBilibiliCard(
        LinkParseResult result,
        SKBitmap? avatar,
        List<SKBitmap> images,
        int width,
        bool isDark,
        SKTypeface regular,
        SKTypeface bold)
    {
        var p = GetPalette("bilibili", isDark);
        const float outerPad = 14;
        const float pad = 24;
        float cardX = outerPad;
        float cardW = width - outerPad * 2;
        float innerX = outerPad + pad;
        float contentW = width - (outerPad + pad) * 2;

        bool hasCover = images.Count > 0;
        float coverH = hasCover ? MathF.Round(cardW * 9f / 16f) : 0;

        using var titleFont = new SKFont(bold, 22);
        using var upFont = new SKFont(bold, 15.5f);
        using var bodyFont = new SKFont(regular, 15.5f);
        using var pillFont = new SKFont(bold, 13);
        using var metaFont = new SKFont(regular, 13.5f);

        string displayTitle = !string.IsNullOrWhiteSpace(result.Title) ? result.Title : result.CanonicalUrl;
        var titleLines = WrapTextSmart(displayTitle, titleFont, contentW, maxLines: 2);
        var descLines = WrapTextSmart(result.Summary, bodyFont, contentW, maxLines: 2);

        List<string> stats = BuildBilibiliStats(result);
        float infoH = pad
            + titleLines.Count * 31
            + 14 + 34 // UP row
            + (descLines.Count > 0 ? 12 + descLines.Count * 23 : 0)
            + 16 + 26 // divider + bottom bar
            + pad;

        int height = (int)Math.Ceiling(outerPad * 2 + coverH + infoH);
        using var surface = SKSurface.Create(new SKImageInfo(width, height, SKColorType.Rgba8888, SKAlphaType.Premul));
        var canvas = surface.Canvas;
        DrawCardShell(canvas, width, height, outerPad, 18, p);

        float y = outerPad;

        // Top 16:9 cover with soft bottom scrim + play/danmaku + duration badge
        if (hasCover)
        {
            var coverRect = new SKRect(cardX, y, cardX + cardW, y + coverH);
            canvas.Save();
            var topRound = new SKRoundRect();
            topRound.SetRectRadii(coverRect, [new SKPoint(18, 18), new SKPoint(18, 18), new SKPoint(0, 0), new SKPoint(0, 0)]);
            canvas.ClipRoundRect(topRound, antialias: true);
            DrawCenterCropped(canvas, images[0], coverRect);

            // Bottom gradient scrim for readable overlay stats
            var scrimRect = new SKRect(cardX, y + coverH - 86, cardX + cardW, y + coverH);
            using var scrimPaint = new SKPaint
            {
                Shader = SKShader.CreateLinearGradient(
                    new SKPoint(0, scrimRect.Top),
                    new SKPoint(0, scrimRect.Bottom),
                    [SKColors.Transparent, new SKColor(0, 0, 0, 175)],
                    SKShaderTileMode.Clamp),
            };
            canvas.DrawRect(scrimRect, scrimPaint);

            // Left overlay: views & danmaku
            var overlayParts = new List<string>();
            if (result.Stats.TryGetValue("views", out string? vw)) overlayParts.Add($"▶ {vw}");
            if (result.Stats.TryGetValue("danmaku", out string? dm)) overlayParts.Add($"弹幕 {dm}");
            if (overlayParts.Count > 0)
            {
                using var whitePaint = MakePaint(SKColors.White);
                canvas.DrawText(string.Join("   ", overlayParts), innerX, y + coverH - 16, SKTextAlign.Left, pillFont, whitePaint);
            }

            // Right overlay: duration capsule
            if (!string.IsNullOrWhiteSpace(result.DurationText))
            {
                float durW = pillFont.MeasureText(result.DurationText) + 18;
                var durRect = new SKRect(cardX + cardW - pad - durW, y + coverH - 34, cardX + cardW - pad, y + coverH - 10);
                using var durBg = MakePaint(new SKColor(0, 0, 0, 185));
                using var whitePaint = MakePaint(SKColors.White);
                canvas.DrawRoundRect(new SKRoundRect(durRect, 6, 6), durBg);
                canvas.DrawText(result.DurationText, durRect.MidX, durRect.Bottom - 6, SKTextAlign.Center, pillFont, whitePaint);
            }

            canvas.Restore();
            y += coverH;
        }

        y += pad;

        using var primaryPaint = MakePaint(p.TextPrimary);
        using var secondaryPaint = MakePaint(p.TextSecondary);
        using var mutedPaint = MakePaint(p.TextMuted);

        // Title
        foreach (string line in titleLines)
        {
            canvas.DrawText(line, innerX, y + 22, SKTextAlign.Left, titleFont, primaryPaint);
            y += 31;
        }

        // UP row: avatar + UP badge + author + category tag
        y += 14;
        const float upAv = 32;
        string upName = !string.IsNullOrWhiteSpace(result.Author) ? result.Author : "bilibili";
        DrawCircleAvatar(canvas, avatar, innerX, y, upAv, p.Accent, upName, bold);

        float ux = innerX + upAv + 10;
        DrawPill(canvas, "UP", ux, y + 6, pillFont, p.TagBg, p.Accent, out float upPillW);
        ux += upPillW + 8;
        canvas.DrawText(TruncateToWidth(upName, upFont, contentW - upAv - 180), ux, y + 22, SKTextAlign.Left, upFont, primaryPaint);

        if (result.Tags.Count > 0)
        {
            string tname = result.Tags[0];
            float tw = pillFont.MeasureText(tname) + 18;
            DrawPill(canvas, tname, innerX + contentW - tw, y + 6, pillFont, p.TagBg, p.Accent, out _);
        }

        y += upAv;

        // Description
        if (descLines.Count > 0)
        {
            y += 12;
            foreach (string line in descLines)
            {
                canvas.DrawText(line, innerX, y + 17, SKTextAlign.Left, bodyFont, secondaryPaint);
                y += 23;
            }
        }

        // Bottom divider + stats + published time
        y += 14;
        using var divPaint = new SKPaint { Color = p.Divider, StrokeWidth = 1 };
        canvas.DrawLine(innerX, y, innerX + contentW, y, divPaint);
        y += 22;

        if (stats.Count > 0)
        {
            canvas.DrawText(string.Join("   ·   ", stats), innerX, y, SKTextAlign.Left, metaFont, secondaryPaint);
        }
        else
        {
            canvas.DrawText("BILIBILI", innerX, y, SKTextAlign.Left, pillFont, MakePaint(p.Accent));
        }

        if (!string.IsNullOrWhiteSpace(result.PublishedAt))
        {
            canvas.DrawText(result.PublishedAt, innerX + contentW, y, SKTextAlign.Right, metaFont, mutedPaint);
        }

        return EncodePng(surface);
    }

    // -------------------------------------------------------------------------
    // 3. Pixiv Native Style Card
    // -------------------------------------------------------------------------
    private static byte[] RenderPixivCard(
        LinkParseResult result,
        List<SKBitmap> images,
        int width,
        bool isDark,
        SKTypeface regular,
        SKTypeface bold)
    {
        var p = GetPalette("pixiv", isDark);
        const float outerPad = 14;
        const float pad = 24;
        float cardX = outerPad;
        float cardW = width - outerPad * 2;
        float innerX = outerPad + pad;
        float contentW = width - (outerPad + pad) * 2;

        float artH = 0;
        if (images.Count > 0)
        {
            var bmp = images[0];
            float ratio = (float)bmp.Height / Math.Max(1, bmp.Width);
            artH = Math.Clamp(MathF.Round(cardW * ratio), 260, 560);
        }

        using var titleFont = new SKFont(bold, 22);
        using var authorFont = new SKFont(bold, 16);
        using var pillFont = new SKFont(bold, 13);
        using var metaFont = new SKFont(regular, 14);

        string displayTitle = !string.IsNullOrWhiteSpace(result.Title) ? result.Title : result.CanonicalUrl;
        var titleLines = WrapTextSmart(displayTitle, titleFont, contentW, maxLines: 2);
        var displayTags = result.Tags.Where(t => !string.Equals(t, "R-18", StringComparison.OrdinalIgnoreCase) && !string.Equals(t, "AI生成", StringComparison.OrdinalIgnoreCase)).Take(6).ToList();
        bool hasTags = displayTags.Count > 0;

        float infoH = pad
            + titleLines.Count * 30
            + 12 + 24 // artist + stats row
            + (hasTags ? 14 + 28 : 0)
            + 14 + 22 // footer
            + pad;

        int height = (int)Math.Ceiling(outerPad * 2 + artH + infoH);
        using var surface = SKSurface.Create(new SKImageInfo(width, height, SKColorType.Rgba8888, SKAlphaType.Premul));
        var canvas = surface.Canvas;
        DrawCardShell(canvas, width, height, outerPad, 18, p);

        float y = outerPad;

        if (artH > 0)
        {
            var artRect = new SKRect(cardX, y, cardX + cardW, y + artH);
            canvas.Save();
            var topRound = new SKRoundRect();
            topRound.SetRectRadii(artRect, [new SKPoint(18, 18), new SKPoint(18, 18), new SKPoint(0, 0), new SKPoint(0, 0)]);
            canvas.ClipRoundRect(topRound, antialias: true);
            using var slotPaint = MakePaint(p.MediaSlotBg);
            canvas.DrawRect(artRect, slotPaint);
            DrawCenterCropped(canvas, images[0], artRect);

            // Top-left R-18 / AI badges
            float bx = innerX;
            if (result.Tags.Any(t => string.Equals(t, "R-18", StringComparison.OrdinalIgnoreCase)))
            {
                DrawPill(canvas, "R-18", bx, y + 14, pillFont, new SKColor(235, 58, 92), SKColors.White, out float w1);
                bx += w1 + 8;
            }
            if (result.Tags.Any(t => string.Equals(t, "AI生成", StringComparison.OrdinalIgnoreCase)))
            {
                DrawPill(canvas, "AI", bx, y + 14, pillFont, new SKColor(115, 92, 230), SKColors.White, out _);
            }

            // Top-right page count badge (e.g. 1/6)
            if (result.MediaCount > 1)
            {
                string pg = $"1/{result.MediaCount}";
                float pgW = pillFont.MeasureText(pg) + 20;
                DrawPill(canvas, pg, cardX + cardW - pad - pgW, y + 14, pillFont, new SKColor(0, 0, 0, 175), SKColors.White, out _);
            }

            canvas.Restore();
            y += artH;
        }

        y += pad;
        using var primaryPaint = MakePaint(p.TextPrimary);
        using var secondaryPaint = MakePaint(p.TextSecondary);
        using var mutedPaint = MakePaint(p.TextMuted);
        using var accentPaint = MakePaint(p.Accent);

        foreach (string line in titleLines)
        {
            canvas.DrawText(line, innerX, y + 22, SKTextAlign.Left, titleFont, primaryPaint);
            y += 30;
        }

        // Artist + Stats
        y += 12;
        string artist = !string.IsNullOrWhiteSpace(result.Author) ? result.Author : "Pixiv";
        canvas.DrawText(TruncateToWidth(artist, authorFont, contentW * 0.5f), innerX, y + 17, SKTextAlign.Left, authorFont, accentPaint);

        var pStats = BuildPixivStats(result);
        if (pStats.Count > 0)
        {
            canvas.DrawText(string.Join("  ·  ", pStats), innerX + contentW, y + 17, SKTextAlign.Right, metaFont, secondaryPaint);
        }
        y += 24;

        // Tag capsules
        if (hasTags)
        {
            y += 14;
            float tx = innerX;
            foreach (string tag in displayTags)
            {
                string label = $"#{tag}";
                float pw = pillFont.MeasureText(label) + 18;
                if (tx + pw > innerX + contentW) break;
                DrawPill(canvas, label, tx, y, pillFont, p.TagBg, p.TagText, out _);
                tx += pw + 8;
            }
            y += 28;
        }

        // Footer
        y += 12;
        using var divPaint = new SKPaint { Color = p.Divider, StrokeWidth = 1 };
        canvas.DrawLine(innerX, y, innerX + contentW, y, divPaint);
        y += 20;
        canvas.DrawText("pixiv", innerX, y, SKTextAlign.Left, pillFont, accentPaint);
        string rightFooter = !string.IsNullOrWhiteSpace(result.PublishedAt) ? result.PublishedAt : TruncateToWidth(result.CanonicalUrl, metaFont, contentW - 80);
        canvas.DrawText(rightFooter, innerX + contentW, y, SKTextAlign.Right, metaFont, mutedPaint);

        return EncodePng(surface);
    }

    // -------------------------------------------------------------------------
    // 4. Generic / BOOTH Card
    // -------------------------------------------------------------------------
    private static byte[] RenderGenericCard(
        LinkParseResult result,
        List<SKBitmap> images,
        int width,
        bool isDark,
        SKTypeface regular,
        SKTypeface bold)
    {
        var p = GetPalette(result.Site, isDark);
        const float outerPad = 14;
        const float pad = 26;
        const float thumbSize = 152;
        const float thumbGap = 22;
        float innerX = outerPad + pad;
        bool hasThumb = images.Count > 0;
        float textW = width - (outerPad + pad) * 2 - (hasThumb ? thumbSize + thumbGap : 0);

        using var siteFont = new SKFont(bold, 13.5f);
        using var titleFont = new SKFont(bold, 21);
        using var authorFont = new SKFont(regular, 15);
        using var bodyFont = new SKFont(regular, 16);
        using var metaFont = new SKFont(regular, 13.5f);

        string displayTitle = !string.IsNullOrWhiteSpace(result.Title) ? result.Title : (!string.IsNullOrWhiteSpace(result.Author) ? result.Author : result.CanonicalUrl);
        var titleLines = WrapTextSmart(displayTitle, titleFont, textW, maxLines: 2);
        var bodyLines = WrapTextSmart(result.Summary, bodyFont, textW, maxLines: 4);

        float textH = 26 + 12 + titleLines.Count * 29
            + (string.IsNullOrWhiteSpace(result.Author) ? 0 : 24)
            + (bodyLines.Count > 0 ? 10 + bodyLines.Count * 23 : 0);
        float contentH = Math.Max(textH, hasThumb ? thumbSize : 0);
        int height = (int)Math.Ceiling(outerPad * 2 + pad * 2 + contentH + 34);

        using var surface = SKSurface.Create(new SKImageInfo(width, height, SKColorType.Rgba8888, SKAlphaType.Premul));
        var canvas = surface.Canvas;
        DrawCardShell(canvas, width, height, outerPad, 18, p);

        float y = outerPad + pad;
        using var primaryPaint = MakePaint(p.TextPrimary);
        using var secondaryPaint = MakePaint(p.TextSecondary);
        using var mutedPaint = MakePaint(p.TextMuted);

        string siteLabel = string.IsNullOrWhiteSpace(result.Site) ? "WEB" : result.Site.ToUpperInvariant();
        DrawPill(canvas, siteLabel, innerX, y, siteFont, p.TagBg, p.Accent, out _);
        y += 38;

        foreach (string line in titleLines)
        {
            canvas.DrawText(line, innerX, y + 20, SKTextAlign.Left, titleFont, primaryPaint);
            y += 29;
        }

        if (!string.IsNullOrWhiteSpace(result.Author))
        {
            canvas.DrawText(TruncateToWidth(result.Author, authorFont, textW), innerX, y + 16, SKTextAlign.Left, authorFont, secondaryPaint);
            y += 24;
        }

        if (bodyLines.Count > 0)
        {
            y += 8;
            foreach (string line in bodyLines)
            {
                canvas.DrawText(line, innerX, y + 16, SKTextAlign.Left, bodyFont, secondaryPaint);
                y += 23;
            }
        }

        if (hasThumb)
        {
            float tx = width - outerPad - pad - thumbSize;
            float ty = outerPad + pad + 4;
            var dst = new SKRect(tx, ty, tx + thumbSize, ty + thumbSize);
            canvas.Save();
            canvas.ClipRoundRect(new SKRoundRect(dst, 12, 12), antialias: true);
            DrawCenterCropped(canvas, images[0], dst);
            canvas.Restore();
        }

        float footerY = height - outerPad - pad - 4;
        using var divPaint = new SKPaint { Color = p.Divider, StrokeWidth = 1 };
        canvas.DrawLine(innerX, footerY - 16, width - outerPad - pad, footerY - 16, divPaint);
        canvas.DrawText(TruncateToWidth(result.CanonicalUrl, metaFont, width - (outerPad + pad) * 2), innerX, footerY + 2, SKTextAlign.Left, metaFont, mutedPaint);

        return EncodePng(surface);
    }

    // -------------------------------------------------------------------------
    // Shared Drawing & Typography Helpers
    // -------------------------------------------------------------------------
    private static void DrawCardShell(SKCanvas canvas, int width, int height, float outerPad, float radius, CardPalette p)
    {
        canvas.Clear(p.OuterBg);
        var cardRect = new SKRoundRect(new SKRect(outerPad, outerPad, width - outerPad, height - outerPad), radius, radius);
        using var fill = MakePaint(p.CardBg);
        using var stroke = new SKPaint { Color = p.Border, IsAntialias = true, IsStroke = true, StrokeWidth = 1.25f };
        canvas.DrawRoundRect(cardRect, fill);
        canvas.DrawRoundRect(cardRect, stroke);
    }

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
        pillWidth = font.MeasureText(text) + 18;
        const float h = 24;
        using var bgPaint = MakePaint(bg);
        using var fgPaint = MakePaint(fg);
        canvas.DrawRoundRect(new SKRoundRect(new SKRect(x, y, x + pillWidth, y + h), 7, 7), bgPaint);
        canvas.DrawText(text, x + 9, y + 17, SKTextAlign.Left, font, fgPaint);
    }

    private static float ComputeMediaGridHeight(List<SKBitmap> images, float width, float maxSingleHeight)
    {
        if (images.Count == 0) return 0;
        if (images.Count == 1)
        {
            float ratio = (float)images[0].Height / Math.Max(1, images[0].Width);
            return Math.Clamp(MathF.Round(width * ratio), 220, maxSingleHeight);
        }
        return images.Count == 2 ? MathF.Round(width * 0.52f) : MathF.Round(width * 0.62f);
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
            canvas.DrawCircle(cx, cy, 30, circle);
            canvas.DrawCircle(cx, cy, 30, ring);
            using var triBuilder = new SKPathBuilder();
            triBuilder.MoveTo(cx - 8, cy - 12);
            triBuilder.LineTo(cx + 14, cy);
            triBuilder.LineTo(cx - 8, cy + 12);
            triBuilder.Close();
            using var tri = triBuilder.Detach();
            using var white = MakePaint(SKColors.White);
            canvas.DrawPath(tri, white);
        }

        canvas.Restore();
    }

    private static void DrawHighlightedLine(SKCanvas canvas, string line, float x, float y, SKFont font, SKPaint normalPaint, SKPaint highlightPaint)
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
            canvas.DrawText(seg, cx, y, SKTextAlign.Left, font, isToken ? highlightPaint : normalPaint);
            cx += font.MeasureText(seg);
        }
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
            SKColor outerBg = s is "x" or "twitter" ? new SKColor(14, 21, 29) : new SKColor(16, 18, 23);
            return new CardPalette(
                OuterBg: outerBg,
                CardBg: cardBg,
                Border: new SKColor(47, 54, 66),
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
            OuterBg: new SKColor(242, 244, 247),
            CardBg: SKColors.White,
            Border: new SKColor(227, 231, 237),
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

        // 1. Check user-installed Sarasa UI SC directly (Windows per-user fonts directory).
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

        // 2. Fallback through preferred system font families.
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

    private static List<string> WrapTextSmart(string? text, SKFont font, float maxWidth, int maxLines)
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
                    string slice = para.Substring(idx, len + 1);
                    if (font.MeasureText(slice) > maxWidth)
                    {
                        break;
                    }
                    char ch = para[idx + len];
                    if (char.IsWhiteSpace(ch) || ch > 0x2E80)
                    {
                        lastSafeBreak = len + 1;
                    }
                    len++;
                }

                if (len == 0) len = 1;

                // Avoid splitting ASCII words mid-token when a prior word boundary exists.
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

    private static string TruncateToWidth(string text, SKFont font, float maxWidth)
    {
        if (font.MeasureText(text) <= maxWidth) return text;
        for (int len = text.Length - 1; len > 1; len--)
        {
            string cand = text[..len].TrimEnd() + "…";
            if (font.MeasureText(cand) <= maxWidth) return cand;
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
