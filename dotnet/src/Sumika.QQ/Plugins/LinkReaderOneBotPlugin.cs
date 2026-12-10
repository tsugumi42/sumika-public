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

        bool canSendGroup = ev.MessageType == "group" && ev.GroupId.HasValue && ctx.Guard.CanSendReply(ev, ctx.Config, out _);
        string startEmoji = (ctx.Config.LinkStartEmoji ?? "").Trim();
        string doneEmoji = (ctx.Config.LinkDoneEmoji ?? "").Trim();
        string failEmoji = (ctx.Config.LinkFailEmoji ?? "").Trim();
        Task<bool>? startEmojiTask = canSendGroup && !string.IsNullOrEmpty(startEmoji)
            ? ctx.Sender.SetMsgEmojiLikeAsync(ev.MessageId, startEmoji, set: true, ct)
            : null;

        bool anyReplied = false;
        bool anyFailed = false;

        try
        {
        foreach (string url in ev.Urls.Take(3))
        {
            var parsed = await _reader.ParseAsync(url, ct);
            bool replied = false;
            string decision;

            if (!parsed.Ok)
            {
                decision = $"parse_failed:{parsed.Error}";
                anyFailed = true;
            }
            else if (!ctx.Guard.CanSendReply(ev, ctx.Config, out string denyReason))
            {
                decision = denyReason;
            }
            else if (!ctx.Guard.TryReserveLinkCooldown(ev.ConversationKey, parsed.CanonicalUrl, ctx.Config.LinkCooldownSec))
            {
                decision = "cooldown_skipped";
            }
            else
            {
                byte[]? cardPng = null;
                List<byte[]> originalImages = [];

                // Pipeline translation, card asset downloads, and background video prefetch in parallel.
                Task<LinkParseResult> translateTask = _translator is not null && ctx.Config.LinkTranslateEnabled
                    ? _translator.TranslateLinkResultAsync(parsed, ctx.Config.ToTranslationConfig(), ct)
                    : Task.FromResult(parsed);

                Task<(byte[]? Avatar, List<byte[]> CardImages, List<byte[]> OriginalPhotos, byte[]? QuoteAvatar, byte[]? QuoteThumb)>? assetsTask = ctx.Config.LinkSendCardImage
                    ? FetchCardAssetsAsync(parsed, ct)
                    : null;

                Task<byte[]?>[] videoPrefetchTasks = ctx.Config.LinkSendVideo && parsed.VideoUrls.Count > 0
                    ? parsed.VideoUrls.Take(4).Select(u => TryFetchBytesAsync(u, ct)).ToArray()
                    : [];

                if (assetsTask is not null)
                {
                    await Task.WhenAll(translateTask, assetsTask);
                    parsed = translateTask.Result;
                    var (avatarBytes, mediaImages, photoImages, quoteAvatarBytes, quoteThumbBytes) = assetsTask.Result;
                    cardPng = _cardRenderer.RenderPng(parsed, new CardRenderOptions
                    {
                        Theme = "auto",
                        XBrandStyle = ctx.Config.LinkXBrandStyle,
                        TranslationDisplayMode = ctx.Config.LinkTranslationDisplayMode,
                        AvatarBytes = avatarBytes,
                        MediaImages = mediaImages,
                        QuoteAvatarBytes = quoteAvatarBytes,
                        QuoteThumbBytes = quoteThumbBytes,
                    });
                    if (ctx.Config.LinkAttachOriginalImages && photoImages.Count > 0)
                    {
                        originalImages = photoImages.Select(b => MediaCacheService.PrepareImageForQq(b)).ToList();
                    }
                }
                else
                {
                    parsed = await translateTask;
                }

                long groupId = ev.GroupId!.Value;
                string replyText = cardPng is { Length: > 0 }
                    ? parsed.FormatCompactCaption()
                    : parsed.FormatPlainText();

                int totalImages = (cardPng is { Length: > 0 } ? 1 : 0) + originalImages.Count;
                int forwardThreshold = ctx.Config.ResolveForwardThreshold(groupId);
                bool splitToForward = cardPng is { Length: > 0 }
                    && originalImages.Count > 0
                    && forwardThreshold > 0
                    && totalImages >= forwardThreshold;

                if (splitToForward)
                {
                    // Message 1: card + compact URL; slight pacing delay; Message 2: forward album of normalized original images.
                    bool sentCard = await ctx.Sender.SendGroupRichAsync(groupId, ev.MessageId, replyText, [cardPng!], ct);
                    await Task.Delay(350, ct);
                    string fwdTitle = !string.IsNullOrWhiteSpace(parsed.Author) ? $"{parsed.Site} · {parsed.Author}" : parsed.Site;
                    bool sentFwd = await ctx.Sender.SendGroupForwardImagesAsync(groupId, fwdTitle, originalImages, ct);
                    replied = sentCard || sentFwd;
                    decision = replied ? "replied_card_and_forward" : "send_failed";
                }
                else
                {
                    var inlineImages = new List<byte[]>();
                    if (cardPng is { Length: > 0 }) inlineImages.Add(cardPng);
                    inlineImages.AddRange(originalImages);
                    replied = await ctx.Sender.SendGroupRichAsync(groupId, ev.MessageId, replyText, inlineImages, ct);
                    decision = replied ? (originalImages.Count > 0 ? "replied_card_with_images" : "replied") : "send_failed";
                }

                if (replied) anyReplied = true;
                else anyFailed = true;

                // QQ cannot inline video with images in the same message; await prefetched videos and send sequentially after card/photos land.
                if (replied && videoPrefetchTasks.Length > 0)
                {
                    foreach (var vTask in videoPrefetchTasks)
                    {
                        byte[]? videoBytes = await vTask;
                        if (videoBytes is { Length: > 0 })
                        {
                            await Task.Delay(350, ct);
                            await ctx.Sender.SendGroupVideoAsync(groupId, videoBytes, ct);
                        }
                    }
                }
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
            if (canSendGroup)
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

    private static bool IsImageCentricSite(LinkParseResult parsed)
    {
        string s = (parsed.Site ?? "").Trim().ToLowerInvariant();
        return s is "x" or "twitter" or "pixiv";
    }

    private async Task<(byte[]? Avatar, List<byte[]> CardImages, List<byte[]> OriginalPhotos, byte[]? QuoteAvatar, byte[]? QuoteThumb)> FetchCardAssetsAsync(LinkParseResult parsed, CancellationToken ct)
    {
        Task<byte[]?> avatarTask = TryFetchBytesAsync(parsed.AuthorAvatarUrl, ct);
        Task<byte[]?> qAvatarTask = TryFetchBytesAsync(parsed.QuotedPost?.AuthorAvatarUrl, ct);
        Task<byte[]?> qThumbTask = TryFetchBytesAsync(parsed.QuotedPost?.ThumbnailUrl, ct);
        var imageTasks = parsed.ImageUrls.Take(9).Select(u => TryFetchBytesAsync(u, ct)).ToArray();

        await Task.WhenAll(imageTasks.Concat([avatarTask, qAvatarTask, qThumbTask]));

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
        return (avatarTask.Result, cardImages, originalPhotos, qAvatarTask.Result, qThumbTask.Result);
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
