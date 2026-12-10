using System.Collections.Concurrent;

namespace Sumika.QQ.OneBot;

public sealed class OneBotGuard
{
    private readonly ConcurrentDictionary<string, DateTimeOffset> _linkCooldowns = new(StringComparer.OrdinalIgnoreCase);

    public bool ShouldProcessInbound(OneBotMessageEvent ev, out string reason)
    {
        if (ev.UserId <= 0)
        {
            reason = "invalid_user_id";
            return false;
        }
        if (ev.SelfId > 0 && ev.UserId == ev.SelfId)
        {
            reason = "self_echo";
            return false;
        }
        reason = "ok";
        return true;
    }

    public bool CanSendReply(OneBotMessageEvent ev, QqHostConfig cfg, out string reason)
    {
        if (!ShouldProcessInbound(ev, out reason))
        {
            return false;
        }

        if (!cfg.SendEnabled)
        {
            reason = "send_disabled";
            return false;
        }

        if (ev.MessageType != "group" || !ev.GroupId.HasValue)
        {
            if (!string.IsNullOrWhiteSpace(cfg.OwnerUin)
                && string.Equals(ev.UserId.ToString(), cfg.OwnerUin.Trim(), StringComparison.Ordinal))
            {
                reason = "owner_protected";
                return false;
            }
            reason = "private_send_not_enabled";
            return false;
        }

        if (cfg.AllowedGroups.Count == 0 || !cfg.AllowedGroups.Contains(ev.GroupId.Value))
        {
            reason = "group_not_whitelisted";
            return false;
        }

        reason = "allowed";
        return true;
    }

    public bool CanSendLinkReply(OneBotMessageEvent ev, QqHostConfig cfg, out string reason)
    {
        if (!ShouldProcessInbound(ev, out reason))
        {
            return false;
        }
        if (!cfg.SendEnabled)
        {
            reason = "send_disabled";
            return false;
        }

        bool isOwner = !string.IsNullOrWhiteSpace(cfg.OwnerUin)
            && string.Equals(ev.UserId.ToString(), cfg.OwnerUin.Trim(), StringComparison.Ordinal);

        if (ev.MessageType != "group" || !ev.GroupId.HasValue)
        {
            if (isOwner && cfg.AllowOwnerPrivateLinkReply)
            {
                reason = "owner_private_allowed";
                return true;
            }
            reason = isOwner ? "owner_protected" : "private_send_not_enabled";
            return false;
        }

        long gid = ev.GroupId.Value;
        if (cfg.AllowedGroups.Count == 0 || !cfg.AllowedGroups.Contains(gid))
        {
            reason = "group_not_whitelisted";
            return false;
        }

        if (cfg.LinkSendersByGroup is { Count: > 0 }
            && cfg.LinkSendersByGroup.TryGetValue(gid.ToString(), out var allowedSenders)
            && !isOwner
            && (allowedSenders is null || !allowedSenders.Contains(ev.UserId)))
        {
            reason = "sender_not_whitelisted";
            return false;
        }

        reason = "allowed";
        return true;
    }

    public List<long> ResolveCrossForwardTargets(OneBotMessageEvent ev, QqHostConfig cfg)
    {
        var targets = new List<long>();
        if (!ShouldProcessInbound(ev, out _) || !cfg.SendEnabled || cfg.LinkCrossForwardRules is not { Count: > 0 })
        {
            return targets;
        }
        if (string.IsNullOrWhiteSpace(ev.PlainText))
        {
            return targets;
        }

        var seen = new HashSet<long>();
        foreach (var rule in cfg.LinkCrossForwardRules)
        {
            if (rule is null || !rule.Enabled || rule.TargetGroups is not { Count: > 0 }) continue;
            if (rule.BlockedUsers is { Count: > 0 } && rule.BlockedUsers.Contains(ev.UserId)) continue;
            if (rule.AllowedUsers is { Count: > 0 } && !rule.AllowedUsers.Contains(ev.UserId)) continue;
            if (rule.SourceGroups is { Count: > 0 } && (!ev.GroupId.HasValue || !rule.SourceGroups.Contains(ev.GroupId.Value))) continue;
            if (rule.Keywords is not { Count: > 0 }) continue;

            bool kwMatched = rule.Keywords.Any(kw =>
                !string.IsNullOrWhiteSpace(kw)
                && ev.PlainText.Contains(kw.Trim(), StringComparison.OrdinalIgnoreCase));
            if (!kwMatched) continue;

            foreach (long tg in rule.TargetGroups)
            {
                if (tg > 0 && tg != ev.GroupId && seen.Add(tg))
                {
                    targets.Add(tg);
                }
            }
        }
        return targets;
    }

    public bool TryReserveLinkCooldown(string conversationKey, string canonicalUrl, int cooldownSec)
    {
        if (cooldownSec <= 0)
        {
            return true;
        }

        string key = $"{conversationKey}|{canonicalUrl}";
        var now = DateTimeOffset.UtcNow;
        var nextExpiry = now.AddSeconds(cooldownSec);

        if (_linkCooldowns.TryGetValue(key, out var expiresAt) && expiresAt > now)
        {
            return false;
        }

        _linkCooldowns[key] = nextExpiry;
        if (_linkCooldowns.Count > 512)
        {
            foreach (var kv in _linkCooldowns)
            {
                if (kv.Value <= now)
                {
                    _linkCooldowns.TryRemove(kv.Key, out _);
                }
            }
        }
        return true;
    }
}
