using Sumika.LinkReader;
using Sumika.QQ.OneBot;
using Sumika.QQ.Services;

namespace Sumika.QQ.Plugins;

public sealed class LinkReaderOneBotPlugin : IOneBotPlugin
{
    private readonly LinkReaderService _reader;
    private readonly QqStore _store;

    public string Name => "link-reader";

    public LinkReaderOneBotPlugin(LinkReaderService reader, QqStore store)
    {
        _reader = reader;
        _store = store;
    }

    public async Task OnMessageAsync(OneBotMessageEvent ev, OneBotPluginContext ctx, CancellationToken ct)
    {
        if (!ctx.Config.LinkParseEnabled || ev.Urls.Count == 0)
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
                string replyText = parsed.FormatPlainText();
                replied = await ctx.Sender.SendGroupTextAsync(ev.GroupId!.Value, ev.MessageId, replyText, ct);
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
