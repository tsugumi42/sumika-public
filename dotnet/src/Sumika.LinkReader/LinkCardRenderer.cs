using SkiaSharp;

namespace Sumika.LinkReader;

public sealed class LinkCardRenderer
{
    private static readonly string[] PreferredFonts =
    [
        "Microsoft YaHei UI",
        "Microsoft YaHei",
        "PingFang SC",
        "Noto Sans CJK SC",
        "Segoe UI",
    ];

    public byte[] RenderPng(LinkParseResult result, byte[]? thumbnailBytes = null, int width = 840)
    {
        width = Math.Clamp(width, 520, 1280);
        const int pad = 28;
        const int thumbSize = 164;
        const int thumbGap = 24;

        using var typeface = ResolveTypeface(SKFontStyle.Normal);
        using var boldTypeface = ResolveTypeface(SKFontStyle.Bold);

        using var siteFont = new SKFont(boldTypeface, 15);
        using var titleFont = new SKFont(boldTypeface, 24);
        using var authorFont = new SKFont(typeface, 16);
        using var bodyFont = new SKFont(typeface, 17);
        using var footerFont = new SKFont(typeface, 14);

        using SKBitmap? thumbBmp = TryDecodeThumbnail(thumbnailBytes);
        bool hasThumb = thumbBmp is not null;
        float textMaxWidth = width - pad * 2 - (hasThumb ? thumbSize + thumbGap : 0);

        string displayTitle = !string.IsNullOrWhiteSpace(result.Title)
            ? result.Title
            : (!string.IsNullOrWhiteSpace(result.Author) ? result.Author : result.CanonicalUrl);
        var titleLines = WrapText(displayTitle, titleFont, textMaxWidth, maxLines: 2);
        var bodyLines = WrapText(result.Summary, bodyFont, textMaxWidth, maxLines: 4);

        float textBlockHeight = 28
            + 12
            + titleLines.Count * 32
            + (string.IsNullOrWhiteSpace(result.Author) ? 0 : 28)
            + (bodyLines.Count > 0 ? 10 + bodyLines.Count * 24 : 0);

        float contentHeight = Math.Max(textBlockHeight, hasThumb ? thumbSize : 0);
        int height = (int)Math.Ceiling(pad + contentHeight + 22 + 24 + pad);

        var info = new SKImageInfo(width, height, SKColorType.Rgba8888, SKAlphaType.Premul);
        using var surface = SKSurface.Create(info);
        var canvas = surface.Canvas;
        canvas.Clear(new SKColor(18, 20, 26));

        // Card container
        using var cardPaint = new SKPaint { Color = new SKColor(28, 31, 40), IsAntialias = true };
        using var borderPaint = new SKPaint { Color = new SKColor(58, 65, 82), IsAntialias = true, IsStroke = true, StrokeWidth = 1.5f };
        var cardRect = new SKRoundRect(new SKRect(8, 8, width - 8, height - 8), 16, 16);
        canvas.DrawRoundRect(cardRect, cardPaint);
        canvas.DrawRoundRect(cardRect, borderPaint);

        // Site accent bar on the left
        SKColor accent = GetSiteAccent(result.Site);
        using var accentPaint = new SKPaint { Color = accent, IsAntialias = true };
        canvas.DrawRoundRect(new SKRoundRect(new SKRect(8, 22, 14, height - 22), 3, 3), accentPaint);

        float x = pad;
        float y = pad;

        // Site badge
        string siteLabel = string.IsNullOrWhiteSpace(result.Site) ? "WEB" : result.Site.ToUpperInvariant();
        float badgeWidth = siteFont.MeasureText(siteLabel) + 20;
        using var badgeBg = new SKPaint { Color = accent.WithAlpha(42), IsAntialias = true };
        using var badgeText = new SKPaint { Color = accent, IsAntialias = true };
        canvas.DrawRoundRect(new SKRoundRect(new SKRect(x, y, x + badgeWidth, y + 26), 6, 6), badgeBg);
        canvas.DrawText(siteLabel, x + 10, y + 18, SKTextAlign.Left, siteFont, badgeText);

        if (result.Tags.Count > 0)
        {
            string tagLine = string.Join("  ", result.Tags.Take(3).Select(t => $"#{t}"));
            using var tagPaint = new SKPaint { Color = new SKColor(150, 160, 180), IsAntialias = true };
            canvas.DrawText(tagLine, x + badgeWidth + 12, y + 18, SKTextAlign.Left, footerFont, tagPaint);
        }

        y += 40;

        // Title
        using var titlePaint = new SKPaint { Color = new SKColor(242, 245, 250), IsAntialias = true };
        foreach (string line in titleLines)
        {
            canvas.DrawText(line, x, y + 20, SKTextAlign.Left, titleFont, titlePaint);
            y += 32;
        }

        // Author
        if (!string.IsNullOrWhiteSpace(result.Author))
        {
            using var authorPaint = new SKPaint { Color = new SKColor(168, 178, 198), IsAntialias = true };
            canvas.DrawText(result.Author, x, y + 16, SKTextAlign.Left, authorFont, authorPaint);
            y += 28;
        }

        // Summary body
        if (bodyLines.Count > 0)
        {
            y += 8;
            using var bodyPaint = new SKPaint { Color = new SKColor(204, 212, 226), IsAntialias = true };
            foreach (string line in bodyLines)
            {
                canvas.DrawText(line, x, y + 16, SKTextAlign.Left, bodyFont, bodyPaint);
                y += 24;
            }
        }

        // Thumbnail on the right
        if (thumbBmp is not null)
        {
            float tx = width - pad - thumbSize;
            float ty = pad + 4;
            var dst = new SKRect(tx, ty, tx + thumbSize, ty + thumbSize);
            canvas.Save();
            canvas.ClipRoundRect(new SKRoundRect(dst, 12, 12), antialias: true);
            DrawCenterCropped(canvas, thumbBmp, dst);
            canvas.Restore();
        }

        // Footer divider + canonical URL
        float footerY = height - pad - 18;
        using var divPaint = new SKPaint { Color = new SKColor(48, 54, 68), StrokeWidth = 1 };
        canvas.DrawLine(pad, footerY - 12, width - pad, footerY - 12, divPaint);

        using var urlPaint = new SKPaint { Color = new SKColor(126, 138, 160), IsAntialias = true };
        string footerUrl = TruncateToWidth(result.CanonicalUrl, footerFont, width - pad * 2);
        canvas.DrawText(footerUrl, pad, footerY + 6, SKTextAlign.Left, footerFont, urlPaint);

        using var img = surface.Snapshot();
        using var data = img.Encode(SKEncodedImageFormat.Png, 95);
        return data.ToArray();
    }

    private static SKTypeface ResolveTypeface(SKFontStyle style)
    {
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

    private static SKColor GetSiteAccent(string? site) => (site ?? "").ToLowerInvariant() switch
    {
        "bilibili" => new SKColor(251, 114, 153),
        "pixiv" => new SKColor(0, 150, 250),
        "x" => new SKColor(135, 195, 255),
        "booth" => new SKColor(252, 77, 80),
        _ => new SKColor(116, 185, 255),
    };

    private static SKBitmap? TryDecodeThumbnail(byte[]? bytes)
    {
        if (bytes is null || bytes.Length == 0) return null;
        try
        {
            return SKBitmap.Decode(bytes);
        }
        catch
        {
            return null;
        }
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

    private static List<string> WrapText(string? text, SKFont font, float maxWidth, int maxLines)
    {
        var lines = new List<string>();
        if (string.IsNullOrWhiteSpace(text) || maxLines <= 0)
        {
            return lines;
        }

        string clean = text.Replace("\r\n", " ").Replace('\n', ' ').Trim();
        int idx = 0;
        while (idx < clean.Length && lines.Count < maxLines)
        {
            bool isLast = lines.Count == maxLines - 1;
            int len = 0;
            while (idx + len < clean.Length)
            {
                string slice = clean.Substring(idx, len + 1);
                if (font.MeasureText(slice) > maxWidth)
                {
                    break;
                }
                len++;
            }

            if (len == 0) len = 1;
            string line = clean.Substring(idx, len).Trim();
            idx += len;

            if (isLast && idx < clean.Length)
            {
                line = TruncateToWidth(line + "…", font, maxWidth);
            }
            lines.Add(line);
        }
        return lines;
    }

    private static string TruncateToWidth(string text, SKFont font, float maxWidth)
    {
        if (font.MeasureText(text) <= maxWidth)
        {
            return text;
        }
        for (int len = text.Length - 1; len > 1; len--)
        {
            string cand = text[..len].TrimEnd() + "…";
            if (font.MeasureText(cand) <= maxWidth)
            {
                return cand;
            }
        }
        return "…";
    }
}
