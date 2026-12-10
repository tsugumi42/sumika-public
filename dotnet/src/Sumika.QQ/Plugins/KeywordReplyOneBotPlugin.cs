using System.Collections.Concurrent;
using System.Text.RegularExpressions;
using Sumika.QQ.OneBot;

namespace Sumika.QQ.Plugins;

public sealed class KeywordReplyOneBotPlugin : IOneBotPlugin
{
    private readonly ConcurrentDictionary<string, DateTimeOffset> _cooldowns = new(StringComparer.OrdinalIgnoreCase);
    private readonly Func<int, int, int> _randomRange;

    public string Name => "keyword-reply";

    public KeywordReplyOneBotPlugin(Func<int, int, int>? randomRange = null)
    {
        _randomRange = randomRange ?? ((min, max) => Random.Shared.Next(min, max + 1));
    }

    public async Task OnMessageAsync(OneBotMessageEvent ev, OneBotPluginContext ctx, CancellationToken ct)
    {
        var kwCfg = ctx.Config.KeywordReply;
        if (ev.IsBackfill || !kwCfg.Enabled || string.IsNullOrWhiteSpace(ev.PlainText))
        {
            return;
        }

        if (!ctx.Guard.CanSendReply(ev, ctx.Config, out _))
        {
            return;
        }

        long groupId = ev.GroupId!.Value;
        if (kwCfg.AllowedGroups.Count > 0 && !kwCfg.AllowedGroups.Contains(groupId))
        {
            return;
        }

        foreach (var rule in kwCfg.Rules)
        {
            if (!rule.Enabled || rule.Keywords.Count == 0)
            {
                continue;
            }
            if (rule.Groups.Count > 0 && !rule.Groups.Contains(groupId))
            {
                continue;
            }
            if (!IsMatch(ev.PlainText, rule))
            {
                continue;
            }

            string replyText = PickReply(rule);
            if (string.IsNullOrWhiteSpace(replyText))
            {
                continue;
            }

            string coolKey = $"{ev.ConversationKey}|{rule.Id}";
            if (!TryReserveCooldown(coolKey, Math.Clamp(rule.CooldownSec, 0, 86400)))
            {
                continue;
            }

            int minMs = Math.Clamp(rule.DelayMinMs, 0, 30000);
            int maxMs = Math.Clamp(Math.Max(minMs, rule.DelayMaxMs), minMs, 30000);
            int delayMs = maxMs > minMs ? _randomRange(minMs, maxMs) : minMs;
            if (delayMs > 0)
            {
                await Task.Delay(delayMs, ct);
            }

            await ctx.Sender.SendGroupTextAsync(groupId, replyMessageId: null, replyText, ct);
            return; // At most one keyword rule replies per message.
        }
    }

    private bool TryReserveCooldown(string key, int cooldownSec)
    {
        if (cooldownSec <= 0)
        {
            return true;
        }
        var now = DateTimeOffset.UtcNow;
        if (_cooldowns.TryGetValue(key, out var expiresAt) && expiresAt > now)
        {
            return false;
        }
        _cooldowns[key] = now.AddSeconds(cooldownSec);
        return true;
    }

    private string PickReply(KeywordReplyRule rule)
    {
        if (string.Equals(rule.ReplyType, "random", StringComparison.OrdinalIgnoreCase) && rule.Replies.Count > 0)
        {
            var valid = rule.Replies.Where(r => !string.IsNullOrWhiteSpace(r)).ToList();
            if (valid.Count > 0)
            {
                int idx = Math.Clamp(_randomRange(0, valid.Count - 1), 0, valid.Count - 1);
                return valid[idx].Trim();
            }
        }
        return (rule.Reply ?? "").Trim();
    }

    private static bool IsMatch(string text, KeywordReplyRule rule)
    {
        StringComparison cmp = rule.CaseSensitive ? StringComparison.Ordinal : StringComparison.OrdinalIgnoreCase;
        string trimmed = text.Trim();

        foreach (string kw in rule.Keywords)
        {
            if (string.IsNullOrWhiteSpace(kw)) continue;
            string needle = kw.Trim();

            switch ((rule.MatchType ?? "contains").ToLowerInvariant())
            {
                case "exact":
                    if (string.Equals(trimmed, needle, cmp)) return true;
                    break;
                case "prefix":
                    if (trimmed.StartsWith(needle, cmp)) return true;
                    break;
                case "suffix":
                    if (trimmed.EndsWith(needle, cmp)) return true;
                    break;
                case "regex":
                    try
                    {
                        var opts = rule.CaseSensitive ? RegexOptions.None : RegexOptions.IgnoreCase;
                        if (Regex.IsMatch(trimmed, needle, opts, TimeSpan.FromMilliseconds(150))) return true;
                    }
                    catch
                    {
                        // Ignore invalid user regex.
                    }
                    break;
                default: // contains
                    if (trimmed.Contains(needle, cmp)) return true;
                    break;
            }
        }
        return false;
    }
}
