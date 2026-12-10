using System.Net;
using System.Net.Sockets;
using System.Text.RegularExpressions;

namespace Sumika.LinkReader;

public static partial class UrlExtractor
{
    private static readonly char[] TrailingTrimChars =
        ['.', ',', ';', '!', '?', ')', ']', '}', '>', '"', '\'', '。', '，', '！', '？', '）', '】', '」', '』'];

    [GeneratedRegex(@"https?://[^\s<>""'\\]+", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex HttpUrlRegex();

    [GeneratedRegex(@"(?<![A-Za-z0-9/_-])BV1[A-Za-z0-9]{9}(?![A-Za-z0-9])", RegexOptions.Compiled)]
    private static partial Regex BareBvRegex();

    public static IReadOnlyList<string> ExtractUrls(string? text, int maxCount = 5, bool includeBareBiliId = true)
    {
        if (string.IsNullOrWhiteSpace(text) || maxCount <= 0)
        {
            return [];
        }

        var result = new List<string>();
        var seen = new HashSet<string>(StringComparer.OrdinalIgnoreCase);

        foreach (Match match in HttpUrlRegex().Matches(text))
        {
            string candidate = match.Value.TrimEnd(TrailingTrimChars);
            if (TryNormalizeUrl(candidate, out string canonical) && seen.Add(canonical))
            {
                result.Add(canonical);
                if (result.Count >= maxCount)
                {
                    break;
                }
            }
        }

        if (includeBareBiliId && result.Count < maxCount)
        {
            string textWithoutUrls = HttpUrlRegex().Replace(text, " ");
            foreach (Match m in BareBvRegex().Matches(textWithoutUrls))
            {
                string canonical = $"https://www.bilibili.com/video/{m.Value}";
                if (seen.Add(canonical))
                {
                    result.Add(canonical);
                    if (result.Count >= maxCount) break;
                }
            }
        }

        return result;
    }

    public static bool TryNormalizeUrl(string? raw, out string canonical)
    {
        canonical = "";
        if (string.IsNullOrWhiteSpace(raw))
        {
            return false;
        }

        string trimmed = raw.Trim();
        if (!Uri.TryCreate(trimmed, UriKind.Absolute, out var uri))
        {
            return false;
        }

        if (uri.Scheme is not ("http" or "https") || string.IsNullOrWhiteSpace(uri.Host))
        {
            return false;
        }

        var builder = new UriBuilder(uri)
        {
            Fragment = "",
        };
        if ((builder.Scheme == "http" && builder.Port == 80) || (builder.Scheme == "https" && builder.Port == 443))
        {
            builder.Port = -1;
        }

        canonical = builder.Uri.AbsoluteUri;
        return true;
    }

    public static bool IsSafePublicTarget(Uri uri, bool allowLoopbackForTesting, out string? reason)
    {
        reason = null;
        if (uri.Scheme is not ("http" or "https"))
        {
            reason = "unsupported scheme";
            return false;
        }

        string host = uri.Host.Trim().Trim('[', ']');
        if (string.IsNullOrWhiteSpace(host))
        {
            reason = "empty host";
            return false;
        }

        if (string.Equals(host, "localhost", StringComparison.OrdinalIgnoreCase)
            || host.EndsWith(".local", StringComparison.OrdinalIgnoreCase)
            || host.EndsWith(".internal", StringComparison.OrdinalIgnoreCase))
        {
            if (allowLoopbackForTesting && string.Equals(host, "localhost", StringComparison.OrdinalIgnoreCase))
            {
                return true;
            }
            reason = "local host blocked";
            return false;
        }

        if (IPAddress.TryParse(host, out var ip))
        {
            if (IPAddress.IsLoopback(ip))
            {
                if (allowLoopbackForTesting)
                {
                    return true;
                }
                reason = "loopback address blocked";
                return false;
            }

            if (IsPrivateOrReservedIp(ip))
            {
                reason = "private network address blocked";
                return false;
            }
        }

        return true;
    }

    private static bool IsPrivateOrReservedIp(IPAddress ip)
    {
        if (ip.IsIPv4MappedToIPv6)
        {
            ip = ip.MapToIPv4();
        }

        byte[] b = ip.GetAddressBytes();
        if (ip.AddressFamily == AddressFamily.InterNetwork && b.Length == 4)
        {
            return b[0] == 10
                || b[0] == 0
                || b[0] == 127
                || (b[0] == 169 && b[1] == 254)
                || (b[0] == 172 && b[1] >= 16 && b[1] <= 31)
                || (b[0] == 192 && b[1] == 168)
                || (b[0] == 100 && b[1] >= 64 && b[1] <= 127);
        }

        if (ip.AddressFamily == AddressFamily.InterNetworkV6 && b.Length == 16)
        {
            return ip.IsIPv6LinkLocal
                || ip.IsIPv6SiteLocal
                || ip.IsIPv6Multicast
                || (b[0] & 0xFE) == 0xFC; // fc00::/7 unique local
        }

        return false;
    }
}
