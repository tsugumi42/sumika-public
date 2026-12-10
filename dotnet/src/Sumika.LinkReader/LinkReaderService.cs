using System.Net;

namespace Sumika.LinkReader;

public sealed class LinkReaderService : IDisposable
{
    private readonly LinkReaderOptions _options;
    private readonly LinkCache _cache;
    private readonly HttpClient _http;
    private readonly bool _ownsHttp;
    private readonly IReadOnlyList<ILinkSiteParser> _parsers;

    public LinkReaderService(
        LinkReaderOptions? options = null,
        HttpMessageHandler? handler = null,
        IEnumerable<ILinkSiteParser>? customParsers = null)
    {
        _options = options ?? new LinkReaderOptions();
        _cache = new LinkCache(_options.CacheTtl);

        if (handler is not null)
        {
            _http = new HttpClient(handler, disposeHandler: false) { Timeout = _options.RequestTimeout };
            _ownsHttp = true;
        }
        else
        {
            var sockets = new SocketsHttpHandler
            {
                AutomaticDecompression = DecompressionMethods.GZip | DecompressionMethods.Deflate | DecompressionMethods.Brotli,
                AllowAutoRedirect = true,
                MaxAutomaticRedirections = 5,
            };
            if (!string.IsNullOrWhiteSpace(_options.ProxyUrl))
            {
                sockets.Proxy = new WebProxy(_options.ProxyUrl);
                sockets.UseProxy = true;
            }
            _http = new HttpClient(sockets, disposeHandler: true) { Timeout = _options.RequestTimeout };
            _ownsHttp = true;
        }

        _http.DefaultRequestHeaders.UserAgent.ParseAdd("SumikaLinkReader/1.0");
        _parsers = customParsers?.ToList() ??
        [
            new XTwitterSiteParser(),
            new B23ShortLinkParser(),
            new BilibiliSiteParser(),
            new PixivSiteParser(),
            new BoothSiteParser(),
            new GenericHtmlSiteParser(),
        ];
    }

    public async Task<LinkParseResult> ParseAsync(string rawUrl, CancellationToken ct = default)
    {
        if (!UrlExtractor.TryNormalizeUrl(rawUrl, out string canonical) || !Uri.TryCreate(canonical, UriKind.Absolute, out var uri))
        {
            return new LinkParseResult
            {
                Ok = false,
                InputUrl = rawUrl,
                CanonicalUrl = rawUrl,
                Error = "invalid url",
                FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
            };
        }

        if (!UrlExtractor.IsSafePublicTarget(uri, _options.AllowLoopbackForTesting, out string? blockReason))
        {
            return new LinkParseResult
            {
                Ok = false,
                InputUrl = rawUrl,
                CanonicalUrl = canonical,
                Site = uri.Host,
                Error = blockReason ?? "blocked target",
                FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
            };
        }

        if (_cache.TryGet(canonical, out var cached))
        {
            return cached with { InputUrl = rawUrl };
        }

        foreach (var parser in _parsers)
        {
            if (!parser.CanHandle(uri))
            {
                continue;
            }

            try
            {
                var parsed = await parser.ParseAsync(uri, _http, _options, ct);
                if (parsed is not null)
                {
                    if (parsed.Ok)
                    {
                        _cache.Set(canonical, parsed);
                    }
                    return parsed with { InputUrl = rawUrl };
                }
            }
            catch (Exception ex) when (ex is not OperationCanceledException)
            {
                // Fall through to generic parser if a specialized site parser fails.
                if (parser is GenericHtmlSiteParser)
                {
                    return new LinkParseResult
                    {
                        Ok = false,
                        InputUrl = rawUrl,
                        CanonicalUrl = canonical,
                        Site = uri.Host,
                        Error = ex.Message,
                        FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
                    };
                }
            }
        }

        return new LinkParseResult
        {
            Ok = false,
            InputUrl = rawUrl,
            CanonicalUrl = canonical,
            Site = uri.Host,
            Error = "no parser matched",
            FetchedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
        };
    }

    public void Dispose()
    {
        if (_ownsHttp)
        {
            _http.Dispose();
        }
    }
}
