using System.Collections.Concurrent;
using System.Text.RegularExpressions;
using Sumika.QQ.OneBot;
using Sumika.QQ.Services;

namespace Sumika.QQ.Plugins;

public sealed class RepeaterOneBotPlugin : IOneBotPlugin
{
    private readonly QqStore _store;
    private readonly Func<double> _nextDouble;
    private readonly ConcurrentDictionary<string, DateTimeOffset> _groupCooldowns = new(StringComparer.OrdinalIgnoreCase);

    public string Name => "repeater";

    public RepeaterOneBotPlugin(QqStore store, Func<double>? nextDouble = null)
    {
        _store = store;
        _nextDouble = nextDouble ?? (() => Random.Shared.NextDouble());
    }

    public async Task OnMessageAsync(OneBotMessageEvent ev, OneBotPluginContext ctx, CancellationToken ct)
    {
        var repCfg = ctx.Config.Repeater;
        if (ev.IsBackfill || !repCfg.Enabled || string.IsNullOrWhiteSpace(ev.PlainText))
        {
            return;
        }

        if (!ctx.Guard.CanSendReply(ev, ctx.Config, out _))
        {
            return;
        }

        long groupId = ev.GroupId!.Value;
        if (repCfg.AllowedGroups.Count > 0 && !repCfg.AllowedGroups.Contains(groupId))
        {
            return;
        }

        string currentKey = NormalizeKey(ev.PlainText, repCfg.Homophones);
        if (string.IsNullOrWhiteSpace(currentKey))
        {
            return;
        }

        // Read recent messages from SQLite (newest first) to keep repeat state consistent across restarts.
        var recent = _store.QueryMessages(ev.ConversationKey, keyword: null, beforeSeq: null, limit: 30);

        // Count distinct non-self speakers in the contiguous matching run immediately preceding this message.
        var priorSpeakers = new HashSet<long>();
        bool skippedCurrent = false;
        foreach (var msg in recent)
        {
            if (!skippedCurrent && msg.MessageId == ev.MessageId && msg.UserId == ev.UserId)
            {
                skippedCurrent = true;
                continue;
            }
            if (ev.SelfId > 0 && msg.UserId == ev.SelfId)
            {
                // Own echoes do not break or contribute to the streak.
                continue;
            }

            string msgKey = NormalizeKey(msg.PlainText, repCfg.Homophones);
            if (!string.Equals(msgKey, currentKey, StringComparison.Ordinal))
            {
                break;
            }

            priorSpeakers.Add(msg.UserId);
            if (priorSpeakers.Count > 1)
            {
                break;
            }
        }

        // Trigger ONLY when exactly 1 distinct other speaker preceded this message (making this the 2nd distinct speaker).
        if (priorSpeakers.Count != 1 || priorSpeakers.Contains(ev.UserId))
        {
            return;
        }

        double chance = Math.Clamp(repCfg.Chance, 0.0, 1.0);
        if (chance <= 0 || _nextDouble() >= chance)
        {
            return;
        }

        int cooldownSec = Math.Clamp(repCfg.CooldownSec, 0, 86400);
        if (cooldownSec > 0)
        {
            var now = DateTimeOffset.UtcNow;
            if (_groupCooldowns.TryGetValue(ev.ConversationKey, out var expiresAt) && expiresAt > now)
            {
                return;
            }
            _groupCooldowns[ev.ConversationKey] = now.AddSeconds(cooldownSec);
        }

        await ctx.Sender.SendGroupTextAsync(groupId, replyMessageId: null, ev.PlainText.Trim(), ct);
    }

    private static string NormalizeKey(string? raw, List<List<string>> homophones)
    {
        if (string.IsNullOrWhiteSpace(raw))
        {
            return "";
        }
        string clean = Regex.Replace(raw.Trim(), @"\s+", " ").ToLowerInvariant();
        if (homophones is { Count: > 0 })
        {
            for (int i = 0; i < homophones.Count; i++)
            {
                var grp = homophones[i];
                if (grp is null || grp.Count < 2) continue;
                foreach (string variant in grp)
                {
                    string v = Regex.Replace((variant ?? "").Trim(), @"\s+", " ").ToLowerInvariant();
                    if (v.Length > 0 && string.Equals(clean, v, StringComparison.Ordinal))
                    {
                        return $"homophone:{i}";
                    }
                }
            }
        }
        return clean;
    }
}
