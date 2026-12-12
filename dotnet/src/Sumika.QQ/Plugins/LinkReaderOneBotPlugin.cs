using Sumika.LinkReader;
using Sumika.QQ.OneBot;
using Sumika.QQ.Services;

namespace Sumika.QQ.Plugins;

public sealed class LinkReaderOneBotPlugin : IOneBotPlugin
{
    private readonly LinkReaderService _reader;
    private readonly MediaCacheService _mediaCache;
    private readonly LinkCardRenderer _cardRenderer;
    private readonly QqStore _store;
    private readonly LinkTranslationService? _translator;

    public string Name => "link-reader";

    public LinkReaderOneBotPlugin(
        LinkReaderService reader,
        MediaCacheService mediaCache,
        LinkCardRenderer cardRenderer,
        QqStore store,
        LinkTranslationService? translator = null)
    {
        _reader = reader;
        _mediaCache = mediaCache;
        _cardRenderer = cardRenderer;
        _store = store;
        _translator = translator;
    }

    public async Task OnMessageAsync(OneBotMessageEvent ev, OneBotPluginContext ctx, CancellationToken ct)
    {
        // Never auto-reply to backfilled offline history messages.
        if (ev.IsBackfill || !ctx.Config.LinkParseEnabled || ev.Urls.Count == 0)
        {
            return;
        }

        if (!ctx.Guard.ShouldProcessInbound(ev, out _))
        {
            return;
        }

        // Ignore unsupported sites silently (no network request, no emoji reaction).
        var targetUrls = ev.Urls.Where(u => _reader.CanHandle(u)).Take(3).ToList();
        if (targetUrls.Count == 0)
        {
            return;
        }

        bool canReplyHere = ctx.Guard.CanSendLinkReply(ev, ctx.Config, out string primaryDenyReason);
        var crossTargets = ctx.Guard.ResolveCrossForwardTargets(ev, ctx.Config);
        bool canSendGroupEmoji = ev.MessageType == "group" && ev.GroupId.HasValue && (canReplyHere || crossTargets.Count > 0);
        string startEmoji = (ctx.Config.LinkStartEmoji ?? "").Trim();
        string doneEmoji = (ctx.Config.LinkDoneEmoji ?? "").Trim();
        string failEmoji = (ctx.Config.LinkFailEmoji ?? "").Trim();
        Task<bool>? startEmojiTask = canSendGroupEmoji && !string.IsNullOrEmpty(startEmoji)
            ? ctx.Sender.SetMsgEmojiLikeAsync(ev.MessageId, startEmoji, set: true, ct)
            : null;

        bool anyReplied = false;
        bool anyFailed = false;

        try
        {
        foreach (string url in targetUrls)
        {
            var parsed = await _reader.ParseAsync(url, ct);
            bool replied = false;
            string decision = "send_failed";

            if (!parsed.Ok)
            {
                decision = $"parse_failed:{parsed.Error}";
                if (!string.Equals(parsed.Error, "no parser matched", StringComparison.OrdinalIgnoreCase))
                {
                    anyFailed = true;
                }
            }
            else if (!canReplyHere && crossTargets.Count == 0)
            {
                decision = primaryDenyReason;
            }
            else if (!ctx.Guard.TryReserveLinkCooldown(ev.ConversationKey, parsed.CanonicalUrl, ctx.Config.LinkCooldownSec))
            {
                decision = "cooldown_skipped";
            }
            else
            {
                byte[]? cardPng = null;
                byte[]? fullCardCached = null;
                Func<byte[]>? renderFullCard = null;
                List<byte[]> originalImages = [];

                // Pipeline translation, card asset downloads, and background video prefetch in parallel.
                Task<LinkParseResult> translateTask = _translator is not null && ctx.Config.LinkTranslateEnabled
                    ? _translator.TranslateLinkResultAsync(parsed, ctx.Config.ToTranslationConfig(), ct)
                    : Task.FromResult(parsed);

                Task<(byte[]? Avatar, List<byte[]> CardImages, List<byte[]> OriginalPhotos, byte[]? QuoteAvatar, byte[]? QuoteThumb, byte[]? LinkCardImage, byte[]? ArticleCover)>? assetsTask = ctx.Config.LinkSendCardImage
                    ? FetchCardAssetsAsync(parsed, ct)
                    : null;

                Task<byte[]?>[] videoPrefetchTasks = ctx.Config.LinkSendVideo && parsed.VideoUrls.Count > 0
                    ? parsed.VideoUrls.Take(4).Select(u => TryFetchBytesAsync(u, ct)).ToArray()
                    : [];

                Task<(byte[]? GifBytes, byte[]? FallbackMp4)>[] gifPrefetchTasks = ctx.Config.LinkAttachOriginalImages && parsed.GifUrls.Count > 0
                    ? parsed.GifUrls.Take(4).Select(u => FetchAndConvertGifAsync(u, ct)).ToArray()
                    : [];

                var gifFallbackVideos = new List<byte[]>();
                if (assetsTask is not null)
                {
                    await Task.WhenAll(gifPrefetchTasks.Cast<Task>().Concat([translateTask, assetsTask]));
                    parsed = translateTask.Result;
                    var (avatarBytes, mediaImages, photoImages, quoteAvatarBytes, quoteThumbBytes, linkCardImageBytes, articleCoverBytes) = assetsTask.Result;
                    var fullCardOpts = new CardRenderOptions
                    {
                        Theme = "auto",
                        XBrandStyle = ctx.Config.LinkXBrandStyle,
                        TranslationDisplayMode = ctx.Config.LinkTranslationDisplayMode,
                        AvatarBytes = avatarBytes,
                        MediaImages = mediaImages,
                        QuoteAvatarBytes = quoteAvatarBytes,
                        QuoteThumbBytes = quoteThumbBytes,
                        LinkCardImageBytes = linkCardImageBytes,
                        ArticleCoverBytes = articleCoverBytes,
                    };
                    if (ctx.Config.LinkAttachOriginalImages && photoImages.Count > 0)
                    {
                        originalImages = photoImages.Select(b => MediaCacheService.PrepareImageForQq(b)).ToList();
                    }
                    foreach (var gTask in gifPrefetchTasks)
                    {
                        var (gifBytes, fallbackMp4) = gTask.Result;
                        if (gifBytes is { Length: > 0 }) originalImages.Add(gifBytes);
                        else if (ctx.Config.LinkSendVideo && fallbackMp4 is { Length: > 0 }) gifFallbackVideos.Add(fallbackMp4);
                    }
                    // For single-photo inline posts, omit the duplicate photo from the primary card;
                    // keep full embedded media for 2+ photo collages, videos/GIFs, forward splits, and card-only fallbacks.
                    bool omitSinglePhotoOnCard = ctx.Config.LinkAttachOriginalImages
                        && photoImages.Count == 1
                        && mediaImages.Count == 1
                        && originalImages.Count == 1
                        && parsed.VideoUrls.Count == 0
                        && parsed.GifUrls.Count == 0;
                    if (omitSinglePhotoOnCard)
                    {
                        cardPng = _cardRenderer.RenderPng(parsed, fullCardOpts with { MediaImages = [] });
                        renderFullCard = () => fullCardCached ??= _cardRenderer.RenderPng(parsed, fullCardOpts);
                    }
                    else
                    {
                        cardPng = _cardRenderer.RenderPng(parsed, fullCardOpts);
                    }
                }
                else
                {
                    parsed = await translateTask;
                }

                string replyText = cardPng is { Length: > 0 }
                    ? parsed.FormatCompactCaption()
                    : parsed.FormatPlainText();

                var fwdDisplay = BuildForwardDisplay(parsed, originalImages.Count, ctx.Config);

                // 1. Primary reply (source group or owner private)
                if (canReplyHere)
                {
                    if (ev.MessageType == "group" && ev.GroupId.HasValue)
                    {
                        (replied, decision) = await DeliverToGroupAsync(
                            ctx.Sender, ctx.Config, ev.GroupId.Value, ev.MessageId, parsed, replyText, cardPng, originalImages, fwdDisplay, renderFullCard, ct);
                    }
                    else
                    {
                        (replied, decision) = await DeliverToPrivateAsync(
                            ctx.Sender, ctx.Config, ev.UserId, ev.MessageId, parsed, replyText, cardPng, originalImages, fwdDisplay, renderFullCard, ct);
                    }
                }

                // Collect prefetched videos once so both primary and cross-forwarded groups reuse the same bytes.
                var readyVideos = new List<byte[]>(gifFallbackVideos);
                if (videoPrefetchTasks.Length > 0 && (replied || crossTargets.Count > 0))
                {
                    foreach (var vTask in videoPrefetchTasks)
                    {
                        byte[]? vb = await vTask;
                        if (vb is { Length: > 0 }) readyVideos.Add(vb);
                    }
                }

                if (replied && readyVideos.Count > 0)
                {
                    foreach (byte[] vb in readyVideos)
                    {
                        await Task.Delay(350, ct);
                        if (ev.MessageType == "group" && ev.GroupId.HasValue)
                            await ctx.Sender.SendGroupVideoAsync(ev.GroupId.Value, vb, ct);
                        else
                            await ctx.Sender.SendPrivateVideoAsync(ev.UserId, vb, ct);
                    }
                }

                // 2. Keyword-triggered cross-group forwarding (reuses rendered card/images/videos)
                int crossSent = 0;
                foreach (long targetGroupId in crossTargets)
                {
                    await Task.Delay(400, ct);
                    var (cOk, _) = await DeliverToGroupAsync(
                        ctx.Sender, ctx.Config, targetGroupId, replyMessageId: null, parsed, replyText, cardPng, originalImages, fwdDisplay, renderFullCard, ct);
                    if (cOk)
                    {
                        crossSent++;
                        foreach (byte[] vb in readyVideos)
                        {
                            await Task.Delay(350, ct);
                            await ctx.Sender.SendGroupVideoAsync(targetGroupId, vb, ct);
                        }
                    }
                }

                if (crossSent > 0)
                {
                    replied = true;
                    decision = canReplyHere ? $"{decision}+cross:{crossSent}" : $"cross_forwarded:{crossSent}";
                }

                if (replied) anyReplied = true;
                else anyFailed = true;
            }

            _store.AppendLinkResult(new LinkParseRecord
            {
                Id = $"lnk:{Guid.NewGuid().ToString("N")[..10]}",
                ConversationKey = ev.ConversationKey,
                SourceMessageId = ev.MessageId,
                SourceUserId = ev.UserId,
                Result = parsed,
                Replied = replied,
                ReplyDecision = decision,
                RecordedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
            });
        }
        }
        finally
        {
            if (canSendGroupEmoji)
            {
                bool postedStartEmoji = startEmojiTask is not null && await startEmojiTask;
                if (postedStartEmoji)
                {
                    await ctx.Sender.SetMsgEmojiLikeAsync(ev.MessageId, startEmoji, set: false, ct);
                }
                if (anyReplied && !string.IsNullOrEmpty(doneEmoji))
                {
                    await ctx.Sender.SetMsgEmojiLikeAsync(ev.MessageId, doneEmoji, set: true, ct);
                }
                else if (anyFailed && !anyReplied && !string.IsNullOrEmpty(failEmoji))
                {
                    await ctx.Sender.SetMsgEmojiLikeAsync(ev.MessageId, failEmoji, set: true, ct);
                }
            }
        }
    }

    private static ForwardDisplayOptions? BuildForwardDisplay(LinkParseResult parsed, int imageCount, QqHostConfig cfg)
    {
        if (string.IsNullOrWhiteSpace(cfg.LinkForwardNodeName)
            && string.IsNullOrWhiteSpace(cfg.LinkForwardPromptTemplate)
            && string.IsNullOrWhiteSpace(cfg.LinkForwardSummaryTemplate))
        {
            return null;
        }
        string title = !string.IsNullOrWhiteSpace(parsed.Title) ? parsed.Title : parsed.Site;
        string author = !string.IsNullOrWhiteSpace(parsed.Author) ? parsed.Author : parsed.Site;
        string textForCount = !string.IsNullOrWhiteSpace(parsed.TranslatedSummary) ? parsed.TranslatedSummary : parsed.Summary;
        string Expand(string tpl)
        {
            if (string.IsNullOrWhiteSpace(tpl)) return "";
            return tpl.Trim()
                .Replace("$标题", title, StringComparison.Ordinal)
                .Replace("$作者", author, StringComparison.Ordinal)
                .Replace("$UP主", author, StringComparison.Ordinal)
                .Replace("$站点", parsed.Site, StringComparison.Ordinal)
                .Replace("$图片数", $"{imageCount} 张图", StringComparison.Ordinal)
                .Replace("$字数", $"{textForCount.Length} 字", StringComparison.Ordinal);
        }
        return new ForwardDisplayOptions(
            NodeName: string.IsNullOrWhiteSpace(cfg.LinkForwardNodeName) ? null : cfg.LinkForwardNodeName.Trim(),
            Prompt: string.IsNullOrWhiteSpace(cfg.LinkForwardPromptTemplate) ? null : Expand(cfg.LinkForwardPromptTemplate),
            Summary: string.IsNullOrWhiteSpace(cfg.LinkForwardSummaryTemplate) ? null : Expand(cfg.LinkForwardSummaryTemplate));
    }

    private static async Task<(bool Ok, string Decision)> DeliverToGroupAsync(
        IOneBotSender sender,
        QqHostConfig cfg,
        long groupId,
        long? replyMessageId,
        LinkParseResult parsed,
        string replyText,
        byte[]? cardPng,
        List<byte[]> originalImages,
        ForwardDisplayOptions? fwdDisplay,
        Func<byte[]>? renderFullCard,
        CancellationToken ct)
    {
        int totalImages = (cardPng is { Length: > 0 } ? 1 : 0) + originalImages.Count;
        int forwardThreshold = cfg.ResolveForwardThreshold(groupId);
        bool splitToForward = cardPng is { Length: > 0 }
            && originalImages.Count > 0
            && forwardThreshold > 0
            && totalImages >= forwardThreshold;

        string fwdTitle = !string.IsNullOrWhiteSpace(parsed.Author) ? $"{parsed.Site} · {parsed.Author}" : parsed.Site;

        if (splitToForward)
        {
            // Never clean-reencode or rotate the rendered card image; only original attachments get transformed on retry.
            byte[] splitCard = renderFullCard?.Invoke() ?? cardPng!;
            bool sentCard = await sender.SendGroupRichAsync(groupId, replyMessageId, replyText, [splitCard], ct);
            await Task.Delay(350, ct);
            bool sentFwd = await sender.SendGroupForwardImagesAsync(groupId, fwdTitle, originalImages, fwdDisplay, ct);
            bool fwdRecovered = false;
            if (!sentFwd)
            {
                var cleanOrig = ReencodeImagesClean(originalImages);
                if (cleanOrig.Count > 0)
                {
                    await Task.Delay(350, ct);
                    sentFwd = await sender.SendGroupForwardImagesAsync(groupId, fwdTitle, cleanOrig, fwdDisplay, ct);
                    if (sentFwd) fwdRecovered = true;
                }
            }
            if (!sentFwd && cfg.LinkRotateOnReject)
            {
                var rotOrig = RotateImages180(originalImages);
                if (rotOrig.Count > 0)
                {
                    await Task.Delay(350, ct);
                    sentFwd = await sender.SendGroupForwardImagesAsync(groupId, $"{fwdTitle} (已旋转)", rotOrig, fwdDisplay, ct);
                    fwdRecovered = sentFwd;
                }
            }
            if (!sentCard && !sentFwd)
            {
                bool okText = await sender.SendGroupTextAsync(groupId, replyMessageId, parsed.FormatPlainText(), ct);
                return (okText, okText ? "replied_text_fallback" : "send_failed");
            }
            return (true, fwdRecovered ? "replied_card_and_forward_recovered" : "replied_card_and_forward");
        }

        var inlineImages = new List<byte[]>();
        if (cardPng is { Length: > 0 }) inlineImages.Add(cardPng);
        inlineImages.AddRange(originalImages);

        if (await sender.SendGroupRichAsync(groupId, replyMessageId, replyText, inlineImages, ct))
        {
            return (true, originalImages.Count > 0 ? "replied_card_with_images" : "replied");
        }
        if (inlineImages.Count == 0)
        {
            return (false, "send_failed");
        }

        // Only clean-reencode or rotate original attachments; keep cardPng completely untouched.
        if (originalImages.Count > 0)
        {
            var cleanOrig = ReencodeImagesClean(originalImages);
            if (cleanOrig.Count > 0)
            {
                var cleanBatch = new List<byte[]>(cleanOrig.Count + 1);
                if (cardPng is { Length: > 0 }) cleanBatch.Add(cardPng);
                cleanBatch.AddRange(cleanOrig);
                await Task.Delay(350, ct);
                if (await sender.SendGroupRichAsync(groupId, replyMessageId, replyText, cleanBatch, ct))
                {
                    return (true, "replied_clean_reencode");
                }
            }
            if (cfg.LinkRotateOnReject)
            {
                var rotOrig = RotateImages180(originalImages);
                if (rotOrig.Count > 0)
                {
                    var rotBatch = new List<byte[]>(rotOrig.Count + 1);
                    if (cardPng is { Length: > 0 }) rotBatch.Add(cardPng);
                    rotBatch.AddRange(rotOrig);
                    await Task.Delay(350, ct);
                    if (await sender.SendGroupRichAsync(groupId, replyMessageId, replyText, rotBatch, ct))
                    {
                        return (true, "replied_rotated_inline");
                    }
                }
            }
        }
        if (cardPng is { Length: > 0 } && originalImages.Count > 0)
        {
            await Task.Delay(350, ct);
            byte[] fallbackCard = renderFullCard?.Invoke() ?? cardPng;
            if (await sender.SendGroupRichAsync(groupId, replyMessageId, replyText, [fallbackCard], ct))
            {
                return (true, "replied_card_only_fallback");
            }
        }
        bool fallbackText = await sender.SendGroupTextAsync(groupId, replyMessageId, parsed.FormatPlainText(), ct);
        return (fallbackText, fallbackText ? "replied_text_fallback" : "send_failed");
    }

    private static async Task<(bool Ok, string Decision)> DeliverToPrivateAsync(
        IOneBotSender sender,
        QqHostConfig cfg,
        long userId,
        long? replyMessageId,
        LinkParseResult parsed,
        string replyText,
        byte[]? cardPng,
        List<byte[]> originalImages,
        ForwardDisplayOptions? fwdDisplay,
        Func<byte[]>? renderFullCard,
        CancellationToken ct)
    {
        int totalImages = (cardPng is { Length: > 0 } ? 1 : 0) + originalImages.Count;
        int forwardThreshold = cfg.LinkForwardThreshold;
        bool splitToForward = cardPng is { Length: > 0 }
            && originalImages.Count > 0
            && forwardThreshold > 0
            && totalImages >= forwardThreshold;

        string fwdTitle = !string.IsNullOrWhiteSpace(parsed.Author) ? $"{parsed.Site} · {parsed.Author}" : parsed.Site;

        if (splitToForward)
        {
            byte[] splitCard = renderFullCard?.Invoke() ?? cardPng!;
            bool sentCard = await sender.SendPrivateRichAsync(userId, replyMessageId, replyText, [splitCard], ct);
            await Task.Delay(350, ct);
            bool sentFwd = await sender.SendPrivateForwardImagesAsync(userId, fwdTitle, originalImages, fwdDisplay, ct);
            if (!sentCard && !sentFwd)
            {
                bool okText = await sender.SendPrivateTextAsync(userId, replyMessageId, parsed.FormatPlainText(), ct);
                return (okText, okText ? "replied_private_text_fallback" : "send_failed");
            }
            return (true, "replied_private_card_and_forward");
        }

        var inlineImages = new List<byte[]>();
        if (cardPng is { Length: > 0 }) inlineImages.Add(cardPng);
        inlineImages.AddRange(originalImages);

        if (await sender.SendPrivateRichAsync(userId, replyMessageId, replyText, inlineImages, ct))
        {
            return (true, "replied_private");
        }
        if (cardPng is { Length: > 0 } && originalImages.Count > 0)
        {
            await Task.Delay(350, ct);
            byte[] fallbackCard = renderFullCard?.Invoke() ?? cardPng;
            if (await sender.SendPrivateRichAsync(userId, replyMessageId, replyText, [fallbackCard], ct))
            {
                return (true, "replied_private_card_only");
            }
        }
        bool fallbackText = await sender.SendPrivateTextAsync(userId, replyMessageId, parsed.FormatPlainText(), ct);
        return (fallbackText, fallbackText ? "replied_private_text_fallback" : "send_failed");
    }

    private static List<byte[]> ReencodeImagesClean(IReadOnlyList<byte[]> images)
    {
        var result = new List<byte[]>(images.Count);
        foreach (byte[] img in images)
        {
            byte[]? clean = MediaCacheService.ReencodeCleanForQq(img);
            result.Add(clean is { Length: > 0 } ? clean : img);
        }
        return result;
    }

    private static List<byte[]> RotateImages180(IReadOnlyList<byte[]> images)
    {
        var result = new List<byte[]>(images.Count);
        foreach (byte[] img in images)
        {
            byte[]? rot = MediaCacheService.Rotate180(img);
            if (rot is { Length: > 0 }) result.Add(rot);
        }
        return result;
    }

    private static bool IsImageCentricSite(LinkParseResult parsed)
    {
        string s = (parsed.Site ?? "").Trim().ToLowerInvariant();
        if (s is "x" or "twitter" or "pixiv") return true;
        return s == "bilibili" && parsed.Tags.Contains("动态") && !parsed.IsVideo;
    }

    private async Task<(byte[]? Avatar, List<byte[]> CardImages, List<byte[]> OriginalPhotos, byte[]? QuoteAvatar, byte[]? QuoteThumb, byte[]? LinkCardImage, byte[]? ArticleCover)> FetchCardAssetsAsync(LinkParseResult parsed, CancellationToken ct)
    {
        Task<byte[]?> avatarTask = TryFetchBytesAsync(parsed.AuthorAvatarUrl, ct);
        Task<byte[]?> qAvatarTask = TryFetchBytesAsync(parsed.QuotedPost?.AuthorAvatarUrl, ct);
        Task<byte[]?> qThumbTask = TryFetchBytesAsync(parsed.QuotedPost?.ThumbnailUrl, ct);
        Task<byte[]?> lcImgTask = TryFetchBytesAsync(parsed.LinkCard?.ImageUrl, ct);
        Task<byte[]?> artCoverTask = TryFetchBytesAsync(parsed.Article?.CoverImageUrl, ct);
        var imageTasks = parsed.ImageUrls.Take(9).Select(u => TryFetchBytesAsync(u, ct)).ToArray();

        await Task.WhenAll(imageTasks.Concat([avatarTask, qAvatarTask, qThumbTask, lcImgTask, artCoverTask]));

        var cardImages = new List<byte[]>();
        var originalPhotos = new List<byte[]>();
        bool imageCentric = IsImageCentricSite(parsed);
        bool hasSlots = parsed.MediaSlots.Count > 0;
        bool fallbackAttachAll = imageCentric && !(parsed.IsVideo && parsed.VideoUrls.Count > 0);

        for (int i = 0; i < imageTasks.Length; i++)
        {
            if (imageTasks[i].Result is not { Length: > 0 } bytes) continue;
            cardImages.Add(bytes);
            if (!imageCentric) continue;

            if (hasSlots)
            {
                // For mixed photo+video posts, attach only real photos and skip video cover thumbnails.
                if (i < parsed.MediaSlots.Count && !parsed.MediaSlots[i].IsVideo)
                {
                    originalPhotos.Add(bytes);
                }
            }
            else if (fallbackAttachAll)
            {
                originalPhotos.Add(bytes);
            }
        }
        return (avatarTask.Result, cardImages, originalPhotos, qAvatarTask.Result, qThumbTask.Result, lcImgTask.Result, artCoverTask.Result);
    }

    private async Task<(byte[]? GifBytes, byte[]? FallbackMp4)> FetchAndConvertGifAsync(string url, CancellationToken ct)
    {
        byte[]? mp4 = await TryFetchBytesAsync(url, ct);
        if (mp4 is not { Length: > 0 }) return (null, null);
        byte[]? gif = await _mediaCache.TryConvertMp4ToGifAsync(mp4, ct: ct);
        return gif is { Length: > 0 } ? (gif, null) : (null, mp4);
    }

    private async Task<byte[]?> TryFetchBytesAsync(string? url, CancellationToken ct)
    {
        if (string.IsNullOrWhiteSpace(url)) return null;
        try
        {
            var cached = await _mediaCache.FetchOrGetAsync(url, ct);
            return cached.Bytes;
        }
        catch
        {
            return null;
        }
    }
}
