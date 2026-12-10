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
