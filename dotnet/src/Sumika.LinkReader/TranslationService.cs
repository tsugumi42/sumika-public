using System.Collections.Concurrent;
using System.Net;
using System.Net.Http.Headers;
using System.Text;
using System.Text.Json;

namespace Sumika.LinkReader;

public sealed record TranslationConfig
{
    public bool Enabled { get; init; } = false;
    /// <summary>"google" | "ai"</summary>
    public string Engine { get; init; } = "google";
    public string TargetLanguage { get; init; } = "zh-CN";
    public string AiBaseUrl { get; init; } = "";
    public string AiApiKey { get; init; } = "";
    public string AiModel { get; init; } = "";
    public string? ProxyUrl { get; init; }
}

public sealed record TranslationOutput(string TranslatedText, string EngineLabel);

public sealed class LinkTranslationService : IDisposable
{
    private readonly HttpClient _http;
    private readonly bool _ownsHttp;
    private readonly ConcurrentDictionary<string, (TranslationOutput Output, DateTimeOffset ExpiresAt)> _cache = new(StringComparer.Ordinal);

    public LinkTranslationService(string? proxyUrl = null, HttpMessageHandler? handler = null)
    {
        if (handler is not null)
        {
            _http = new HttpClient(handler, disposeHandler: false) { Timeout = TimeSpan.FromSeconds(15) };
            _ownsHttp = true;
        }
        else
        {
            var sockets = new SocketsHttpHandler { AutomaticDecompression = DecompressionMethods.GZip | DecompressionMethods.Deflate };
            if (!string.IsNullOrWhiteSpace(proxyUrl))
            {
                sockets.Proxy = new WebProxy(proxyUrl);
                sockets.UseProxy = true;
            }
            _http = new HttpClient(sockets, disposeHandler: true) { Timeout = TimeSpan.FromSeconds(15) };
            _ownsHttp = true;
        }
        _http.DefaultRequestHeaders.UserAgent.ParseAdd("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36");
    }

    public static bool NeedsTranslation(string? text, string? sourceLang)
    {
        if (string.IsNullOrWhiteSpace(text)) return false;
        if (string.Equals(sourceLang?.Trim(), "中文", StringComparison.OrdinalIgnoreCase)) return false;

        int cjk = 0;
        int letters = 0;
        foreach (char c in text)
        {
            if (c is >= '\u4E00' and <= '\u9FFF')
            {
                cjk++;
                letters++;
            }
            else if (char.IsLetter(c))
            {
                letters++;
            }
        }

        // Skip if text is predominantly Chinese (and has no Japanese kana).
        bool hasKana = text.Any(c => c is (>= '\u3040' and <= '\u30FF'));
        if (!hasKana && letters > 0 && (double)cjk / letters >= 0.45)
        {
            return false;
        }
        return letters > 0;
    }

    public async Task<LinkParseResult> TranslateLinkResultAsync(LinkParseResult result, TranslationConfig config, CancellationToken ct = default)
    {
        if (!result.Ok || !config.Enabled) return result;

        Task<TranslationOutput?> mainTask = NeedsTranslation(result.Summary, result.SourceLanguage)
            ? TranslateAsync(result.Summary, config, ct)
            : Task.FromResult<TranslationOutput?>(null);

        Task<TranslationOutput?> quoteTask = result.QuotedPost is not null && NeedsTranslation(result.QuotedPost.Text, result.QuotedPost.SourceLanguage)
            ? TranslateAsync(result.QuotedPost.Text, config, ct)
            : Task.FromResult<TranslationOutput?>(null);

        await Task.WhenAll(mainTask, quoteTask);

        var updated = result;
        if (mainTask.Result is { } m && !string.IsNullOrWhiteSpace(m.TranslatedText))
        {
            updated = updated with
            {
                TranslatedSummary = m.TranslatedText,
                TranslationEngine = m.EngineLabel,
            };
        }
        if (quoteTask.Result is { } q && !string.IsNullOrWhiteSpace(q.TranslatedText) && updated.QuotedPost is not null)
        {
            updated = updated with
            {
                QuotedPost = updated.QuotedPost with
                {
                    TranslatedText = q.TranslatedText,
                    TranslationEngine = q.EngineLabel,
                },
            };
        }
        return updated;
    }

    public async Task<TranslationOutput?> TranslateAsync(string text, TranslationConfig config, CancellationToken ct = default)
    {
        string trimmed = (text ?? "").Trim();
        if (string.IsNullOrWhiteSpace(trimmed)) return null;

        string engineKey = (config.Engine ?? "google").Trim().ToLowerInvariant();
        string cacheKey = $"{engineKey}|{config.AiModel}|{config.TargetLanguage}|{trimmed}";
        if (_cache.TryGetValue(cacheKey, out var hit) && hit.ExpiresAt > DateTimeOffset.UtcNow)
        {
            return hit.Output;
        }

        TranslationOutput? output = engineKey == "ai"
            ? await TranslateViaAiAsync(trimmed, config, ct)
            : await TranslateViaGoogleAsync(trimmed, config.TargetLanguage, ct);

        if (output is not null && !string.IsNullOrWhiteSpace(output.TranslatedText))
        {
            _cache[cacheKey] = (output, DateTimeOffset.UtcNow.AddMinutes(30));
        }
        return output;
    }

    private async Task<TranslationOutput?> TranslateViaGoogleAsync(string text, string targetLang, CancellationToken ct)
    {
        try
        {
            string tl = string.IsNullOrWhiteSpace(targetLang) ? "zh-CN" : targetLang.Trim();
            string url = $"https://translate.googleapis.com/translate_a/single?client=gtx&sl=auto&tl={Uri.EscapeDataString(tl)}&dt=t&q={Uri.EscapeDataString(text)}";
            using var resp = await _http.GetAsync(url, ct);
            if (!resp.IsSuccessStatusCode) return null;
            string raw = await resp.Content.ReadAsStringAsync(ct);
            using var doc = JsonDocument.Parse(raw);
            if (doc.RootElement.ValueKind != JsonValueKind.Array || doc.RootElement.GetArrayLength() == 0) return null;
            var sentences = doc.RootElement[0];
            if (sentences.ValueKind != JsonValueKind.Array) return null;

            var sb = new StringBuilder();
            foreach (var seg in sentences.EnumerateArray())
            {
                if (seg.ValueKind == JsonValueKind.Array && seg.GetArrayLength() > 0 && seg[0].ValueKind == JsonValueKind.String)
                {
                    sb.Append(seg[0].GetString());
                }
            }
            string translated = sb.ToString().Trim();
            return string.IsNullOrWhiteSpace(translated) ? null : new TranslationOutput(translated, "Google");
        }
        catch
        {
            return null;
        }
    }

    private async Task<TranslationOutput?> TranslateViaAiAsync(string text, TranslationConfig config, CancellationToken ct)
    {
        if (string.IsNullOrWhiteSpace(config.AiBaseUrl) || string.IsNullOrWhiteSpace(config.AiApiKey))
        {
            return null;
        }
        try
        {
            string endpoint = config.AiBaseUrl.Trim().TrimEnd('/');
            if (!endpoint.EndsWith("/chat/completions", StringComparison.OrdinalIgnoreCase))
            {
                endpoint += "/chat/completions";
            }

            string model = string.IsNullOrWhiteSpace(config.AiModel) ? "gpt-4o-mini" : config.AiModel.Trim();
            var body = new
            {
                model,
                temperature = 0.2,
                messages = new object[]
                {
                    new { role = "system", content = "Translate the user's social media post into natural Simplified Chinese. Preserve line breaks, @mentions, #hashtags, and proper nouns. Output ONLY the translation without explanations." },
                    new { role = "user", content = text },
                },
            };

            using var req = new HttpRequestMessage(HttpMethod.Post, endpoint);
            req.Headers.Authorization = new AuthenticationHeaderValue("Bearer", config.AiApiKey.Trim());
            req.Content = new StringContent(JsonSerializer.Serialize(body), Encoding.UTF8, "application/json");
            using var resp = await _http.SendAsync(req, ct);
            if (!resp.IsSuccessStatusCode) return null;

            string raw = await resp.Content.ReadAsStringAsync(ct);
            using var doc = JsonDocument.Parse(raw);
            if (doc.RootElement.TryGetProperty("choices", out var choices)
                && choices.ValueKind == JsonValueKind.Array
                && choices.GetArrayLength() > 0
                && choices[0].TryGetProperty("message", out var msg)
                && msg.TryGetProperty("content", out var content))
            {
                string translated = (content.GetString() ?? "").Trim();
                if (!string.IsNullOrWhiteSpace(translated))
                {
                    string label = model.Length <= 14 ? model : "AI";
                    return new TranslationOutput(translated, label);
                }
            }
            return null;
        }
        catch
        {
            return null;
        }
    }

    public void Dispose()
    {
        if (_ownsHttp)
        {
            _http.Dispose();
        }
    }
}
