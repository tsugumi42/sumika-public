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

    public string Name => "link-reader";

    public LinkReaderOneBotPlugin(
        LinkReaderService reader,
        MediaCacheService mediaCache,
        LinkCardRenderer cardRenderer,
        QqStore store)
    {
        _reader = reader;
        _mediaCache = mediaCache;
        _cardRenderer = cardRenderer;
        _store = store;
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

        foreach (string url in ev.Urls.Take(3))
        {
            var parsed = await _reader.ParseAsync(url, ct);
            bool replied = false;
            string decision;

            if (!parsed.Ok)
            {
                decision = $"parse_failed:{parsed.Error}";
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
                if (ctx.Config.LinkSendCardImage)
                {
                    byte[]? thumb = null;
                    if (parsed.ImageUrls.Count > 0)
                    {
                        try
                        {
                            var cached = await _mediaCache.FetchOrGetAsync(parsed.ImageUrls[0], ct);
                            thumb = cached.Bytes;
                        }
                        catch
                        {
                            // Render card without thumbnail on media fetch failure.
                        }
                    }
                    cardPng = _cardRenderer.RenderPng(parsed, thumb);
                }

                string replyText = parsed.FormatPlainText();
                replied = await ctx.Sender.SendGroupRichAsync(ev.GroupId!.Value, ev.MessageId, replyText, cardPng, ct);
                decision = replied ? "replied" : "send_failed";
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
}
