namespace Sumika.Hub.Services;

/// <summary>
/// Loopback-only reverse proxy for mounting registered nodes under /n/{nodeId}/{**path}.
/// </summary>
public sealed class NodeReverseProxy : IDisposable
{
    private static readonly HashSet<string> HopByHopHeaders = new(StringComparer.OrdinalIgnoreCase)
    {
        "Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization",
        "TE", "Trailers", "Transfer-Encoding", "Upgrade", "Host",
    };

    private readonly HttpClient _client;

    public NodeReverseProxy()
    {
        var handler = new SocketsHttpHandler
        {
            AllowAutoRedirect = false,
            AutomaticDecompression = System.Net.DecompressionMethods.None,
            PooledConnectionLifetime = TimeSpan.FromMinutes(2),
        };
        _client = new HttpClient(handler) { Timeout = Timeout.InfiniteTimeSpan };
    }

    public async Task ForwardAsync(HttpContext ctx, string targetBaseUrl, string? remainderPath)
    {
        if (!HubConfigStore.IsLoopbackUrl(targetBaseUrl))
        {
            ctx.Response.StatusCode = StatusCodes.Status403Forbidden;
            await ctx.Response.WriteAsJsonAsync(new { ok = false, error = "proxy target must be loopback" });
            return;
        }

        string path = string.IsNullOrEmpty(remainderPath) ? "/" : "/" + remainderPath.TrimStart('/');
        string query = ctx.Request.QueryString.HasValue ? ctx.Request.QueryString.Value! : "";
        var targetUri = new Uri(targetBaseUrl.TrimEnd('/') + path + query);

        using var reqMsg = new HttpRequestMessage(new HttpMethod(ctx.Request.Method), targetUri);
        if (!HttpMethods.IsGet(ctx.Request.Method) && !HttpMethods.IsHead(ctx.Request.Method) && !HttpMethods.IsTrace(ctx.Request.Method))
        {
            reqMsg.Content = new StreamContent(ctx.Request.Body);
        }

        foreach (var header in ctx.Request.Headers)
        {
            if (HopByHopHeaders.Contains(header.Key)) continue;
            if (!reqMsg.Headers.TryAddWithoutValidation(header.Key, header.Value.ToArray()) && reqMsg.Content is not null)
            {
                reqMsg.Content.Headers.TryAddWithoutValidation(header.Key, header.Value.ToArray());
            }
        }

        using HttpResponseMessage respMsg = await _client.SendAsync(reqMsg, HttpCompletionOption.ResponseHeadersRead, ctx.RequestAborted);
        ctx.Response.StatusCode = (int)respMsg.StatusCode;
        foreach (var header in respMsg.Headers)
        {
            if (!HopByHopHeaders.Contains(header.Key))
            {
                ctx.Response.Headers[header.Key] = header.Value.ToArray();
            }
        }
        foreach (var header in respMsg.Content.Headers)
        {
            if (!HopByHopHeaders.Contains(header.Key))
            {
                ctx.Response.Headers[header.Key] = header.Value.ToArray();
            }
        }

        await respMsg.Content.CopyToAsync(ctx.Response.Body, ctx.RequestAborted);
    }

    public void Dispose() => _client.Dispose();
}
