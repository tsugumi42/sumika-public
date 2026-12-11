using System.Collections.Concurrent;
using System.Net;
using System.Net.Http.Headers;
using System.Text;
using System.Text.Json;
using System.Text.RegularExpressions;

namespace Sumika.LinkReader;

public sealed record TranslationConfig
{
    public bool Enabled { get; init; } = false;
    /// <summary>"google" | "edge" | "fxtwitter" | "ai"</summary>
    public string Engine { get; init; } = "google";
    public string TargetLanguage { get; init; } = "zh-CN";
    public string AiBaseUrl { get; init; } = "";
    public string AiApiKey { get; init; } = "";
    public string AiModel { get; init; } = "";
    /// <summary>Optional custom system prompt override for AI translation (inspired by KISS Translator / FluentRead / Read Frog).</summary>
    public string AiSystemPrompt { get; init; } = "";
    /// <summary>Optional Chrome translateHtml API key for the translate-pa.googleapis.com endpoint.</summary>
    public string GoogleHtmlApiKey { get; init; } = "";
    public string? ProxyUrl { get; init; }
}

public sealed record TranslationOutput(string TranslatedText, string EngineLabel);

public sealed partial class LinkTranslationService : IDisposable
{
    private const string BrowserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36";
    private const string GoogleHtmlUrl = "https://translate-pa.googleapis.com/v1/translateHtml";
    private const string GoogleChromeExUrl = "https://clients5.google.com/translate_a/t";
    private const string GoogleGtxUrl = "https://translate.googleapis.com/translate_a/single";
    private const string EdgeTranslateUrl = "https://edge.microsoft.com/translate/translatetext";
    private static readonly TimeSpan TransportStickyDuration = TimeSpan.FromMinutes(10);

    private readonly HttpClient _http;
    private readonly bool _ownsHttp;
    private readonly ConcurrentDictionary<string, (TranslationOutput Output, DateTimeOffset ExpiresAt)> _cache = new(StringComparer.Ordinal);
    private readonly object _transportLock = new();
    private string _preferredFreeTransport = "";
    private DateTimeOffset _preferredFreeTransportExpiresAt = DateTimeOffset.MinValue;

    public LinkTranslationService(string? proxyUrl = null, HttpMessageHandler? handler = null)
    {
        if (handler is not null)
        {
            _http = new HttpClient(handler, disposeHandler: false) { Timeout = TimeSpan.FromSeconds(60) };
            _ownsHttp = true;
        }
        else
        {
            var sockets = new SocketsHttpHandler { AutomaticDecompression = DecompressionMethods.GZip | DecompressionMethods.Deflate };
            if (!string.IsNullOrWhiteSpace(proxyUrl))
            {
                sockets.Proxy = new WebProxy(proxyUrl, BypassOnLocal: true, BypassList: [@"^https?://(127\.0\.0\.1|localhost|\[::1\])(:|/|$)"]);
                sockets.UseProxy = true;
            }
            _http = new HttpClient(sockets, disposeHandler: true) { Timeout = TimeSpan.FromSeconds(60) };
            _ownsHttp = true;
        }
        _http.DefaultRequestHeaders.UserAgent.ParseAdd(BrowserUserAgent);
    }

    public static bool NeedsTranslation(string? text, string? sourceLang)
    {
        if (string.IsNullOrWhiteSpace(text)) return false;
        if (string.Equals(sourceLang?.Trim(), "中文", StringComparison.OrdinalIgnoreCase)) return false;

        string stripped = StripNonProseForLangDetect(text);
        int cjk = 0;
        int letters = 0;
        foreach (char c in stripped)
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

        // Skip if text is predominantly Chinese and has no Japanese kana.
        bool hasKana = stripped.Any(c => c is (>= '\u3040' and <= '\u30FF'));
        if (!hasKana && letters > 0 && (double)cjk / letters >= 0.45)
        {
            return false;
        }
        return letters > 0;
    }

    public async Task<LinkParseResult> TranslateLinkResultAsync(LinkParseResult result, TranslationConfig config, CancellationToken ct = default)
    {
        if (!result.Ok || !config.Enabled) return result;

        bool needMain = NeedsTranslation(result.Summary, result.SourceLanguage);
        bool needQuote = result.QuotedPost is not null && !result.QuotedPost.IsTombstone && NeedsTranslation(result.QuotedPost.Text, result.QuotedPost.SourceLanguage);
        if (!needMain && !needQuote) return result;

        string engineKey = (config.Engine ?? "google").Trim().ToLowerInvariant();

        // For AI models when both main and quote need translation, translate them in a single
        // context-aware structured JSON call for consistent terminology, pronoun resolution,
        // and half the latency/cost.
        if (engineKey == "ai" && needMain && needQuote && result.QuotedPost is not null)
        {
            var paired = await TranslatePairedViaAiAsync(result.Summary, result.QuotedPost.Text, config, ct);
            if (paired is not null)
            {
                var updatedPaired = result;
                if (!string.IsNullOrWhiteSpace(paired.Value.Main))
                {
                    updatedPaired = updatedPaired with
                    {
                        TranslatedSummary = paired.Value.Main,
                        TranslationEngine = paired.Value.EngineLabel,
                        SourceLanguage = string.IsNullOrWhiteSpace(updatedPaired.SourceLanguage) && !string.IsNullOrWhiteSpace(paired.Value.SourceLang)
                            ? paired.Value.SourceLang
                            : updatedPaired.SourceLanguage,
                    };
                }
                if (!string.IsNullOrWhiteSpace(paired.Value.Quote) && updatedPaired.QuotedPost is not null)
                {
                    updatedPaired = updatedPaired with
                    {
                        QuotedPost = updatedPaired.QuotedPost with
                        {
                            TranslatedText = paired.Value.Quote,
                            TranslationEngine = paired.Value.EngineLabel,
                        },
                    };
                }
                return updatedPaired;
            }
        }

        Task<TranslationOutput?> mainTask = needMain
            ? (engineKey == "fxtwitter"
                ? TranslateMainViaFxTwitterOrFallbackAsync(result, config, ct)
                : TranslateAsync(result.Summary, config, ct))
            : Task.FromResult<TranslationOutput?>(null);

        Task<TranslationOutput?> quoteTask = needQuote && result.QuotedPost is not null
            ? TranslateAsync(result.QuotedPost.Text, engineKey == "fxtwitter" ? config with { Engine = "google" } : config, ct)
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

    [GeneratedRegex(@"/(?<user>[A-Za-z0-9_]+)/status/(?<id>\d+)", RegexOptions.IgnoreCase | RegexOptions.Compiled)]
    private static partial Regex FxStatusRegex();

    private async Task<TranslationOutput?> TranslateMainViaFxTwitterOrFallbackAsync(LinkParseResult result, TranslationConfig config, CancellationToken ct)
    {
        string site = (result.Site ?? "").Trim().ToLowerInvariant();
        if (site is "x" or "twitter" && !string.IsNullOrWhiteSpace(result.CanonicalUrl))
        {
            var m = FxStatusRegex().Match(result.CanonicalUrl);
            if (m.Success)
            {
                string fxLang = MapFxTwitterLang(config.TargetLanguage);
                string apiUrl = $"https://api.fxtwitter.com/{m.Groups["user"].Value}/status/{m.Groups["id"].Value}/{fxLang}";
                try
                {
                    using var req = new HttpRequestMessage(HttpMethod.Get, apiUrl);
                    req.Headers.TryAddWithoutValidation("Accept", "application/json");
                    using var resp = await _http.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, ct);
                    if (resp.IsSuccessStatusCode)
                    {
                        string json = await resp.Content.ReadAsStringAsync(ct);
                        using var doc = JsonDocument.Parse(json);
                        if (doc.RootElement.TryGetProperty("tweet", out var tw) && tw.ValueKind == JsonValueKind.Object
                            && tw.TryGetProperty("translation", out var tr) && tr.ValueKind == JsonValueKind.Object)
                        {
                            string trText = tr.TryGetProperty("text", out var tt) ? (tt.GetString() ?? "").Trim() : "";
                            if (!string.IsNullOrWhiteSpace(trText))
                            {
                                string prov = tr.TryGetProperty("provider", out var pr) ? (pr.GetString() ?? "").Trim().ToLowerInvariant() : "";
                                string label = prov == "grok" ? "Grok" : "FxTwitter";
                                return new TranslationOutput(trText, label);
                            }
                        }
                    }
                }
                catch
                {
                    // Fall through to free Google/Edge chain on transient FxTwitter translation failures.
                }
            }
        }
        return await TranslateAsync(result.Summary, config with { Engine = "google" }, ct);
    }

    private static string MapFxTwitterLang(string? targetLang)
    {
        string t = (targetLang ?? "zh-CN").Trim().ToLowerInvariant();
        return t switch
        {
            "zh-cn" or "zh" or "zh-hans" => "zh",
            "zh-tw" or "zh-hk" or "zh-hant" => "zh-tw",
            _ => t.Length > 0 ? t : "zh",
        };
    }

    public async Task<TranslationOutput?> TranslateAsync(string text, TranslationConfig config, CancellationToken ct = default)
    {
        string trimmed = (text ?? "").Trim();
        if (string.IsNullOrWhiteSpace(trimmed)) return null;

        string engineKey = (config.Engine ?? "google").Trim().ToLowerInvariant();
        string cacheKey = $"{engineKey}|{config.AiModel}|{config.TargetLanguage}|{config.AiSystemPrompt}|{trimmed}";
        if (_cache.TryGetValue(cacheKey, out var hit) && hit.ExpiresAt > DateTimeOffset.UtcNow)
        {
            return hit.Output;
        }

        TranslationOutput? output = engineKey switch
        {
            "ai" => await TranslateViaAiAsync(trimmed, config, ct)
                ?? await TranslateViaFreeChainAsync(trimmed, config, BuildGoogleCandidateOrder(config), ct),
            "edge" => await TranslateViaFreeChainAsync(trimmed, config, ["edge", "google-chrome-ex", "google-gtx"], ct),
            _ => await TranslateViaFreeChainAsync(trimmed, config, BuildGoogleCandidateOrder(config), ct),
        };

        if (output is not null && !string.IsNullOrWhiteSpace(output.TranslatedText))
        {
            _cache[cacheKey] = (output, DateTimeOffset.UtcNow.AddMinutes(30));
        }
        return output;
    }

    private List<string> BuildGoogleCandidateOrder(TranslationConfig config)
    {
        var baseOrder = new List<string>(4);
        if (!string.IsNullOrWhiteSpace(config.GoogleHtmlApiKey))
        {
            baseOrder.Add("google-html");
        }
        baseOrder.Add("google-chrome-ex");
        baseOrder.Add("google-gtx");
        baseOrder.Add("edge");

        lock (_transportLock)
        {
            if (!string.IsNullOrEmpty(_preferredFreeTransport)
                && DateTimeOffset.UtcNow < _preferredFreeTransportExpiresAt
                && baseOrder.Contains(_preferredFreeTransport))
            {
                baseOrder.Remove(_preferredFreeTransport);
                baseOrder.Insert(0, _preferredFreeTransport);
            }
        }
        return baseOrder;
    }

    private async Task<TranslationOutput?> TranslateViaFreeChainAsync(string text, TranslationConfig config, List<string> candidates, CancellationToken ct)
    {
        var (masked, tokens) = MaskSocialEntities(text);
        string tl = string.IsNullOrWhiteSpace(config.TargetLanguage) ? "zh-CN" : config.TargetLanguage.Trim();
        TranslationOutput? partialFallback = null;

        foreach (string transport in candidates)
        {
            if (ct.IsCancellationRequested) break;
            TranslationOutput? res = transport switch
            {
                "google-html" => await TranslateGoogleHtmlAsync(masked, tl, config.GoogleHtmlApiKey, ct),
                "google-chrome-ex" => await TranslateGoogleChromeExAsync(masked, tl, ct),
                "google-gtx" => await TranslateGoogleGtxAsync(masked, tl, ct),
                "edge" => await TranslateMicrosoftEdgeAsync(masked, tl, ct),
                _ => null,
            };

            if (res is null || string.IsNullOrWhiteSpace(res.TranslatedText)) continue;

            var (restored, intact) = UnmaskSocialEntities(res.TranslatedText, tokens);
            var restoredOutput = res with { TranslatedText = restored };
            if (intact)
            {
                lock (_transportLock)
                {
                    _preferredFreeTransport = transport;
                    _preferredFreeTransportExpiresAt = DateTimeOffset.UtcNow + TransportStickyDuration;
                }
                return restoredOutput;
            }

            partialFallback ??= restoredOutput;
        }

        return partialFallback;
    }

    private async Task<TranslationOutput?> TranslateGoogleHtmlAsync(string text, string targetLang, string apiKey, CancellationToken ct)
    {
        if (string.IsNullOrWhiteSpace(apiKey)) return null;
        try
        {
            string normalized = text.Replace("\r\n", "\n");
            string escapedHtml = WebUtility.HtmlEncode(normalized).Replace("\n", "<br>");
            string payload = JsonSerializer.Serialize(new object[]
            {
                new object[] { new[] { escapedHtml }, "auto", targetLang },
                "wt_lib",
            });

            using var req = new HttpRequestMessage(HttpMethod.Post, GoogleHtmlUrl);
            req.Headers.Add("X-Goog-API-Key", apiKey.Trim());
            req.Content = new StringContent(payload, Encoding.UTF8, "application/json+protobuf");
            using var resp = await _http.SendAsync(req, ct);
            if (!resp.IsSuccessStatusCode) return null;

            string raw = await resp.Content.ReadAsStringAsync(ct);
            using var doc = JsonDocument.Parse(raw);
            if (doc.RootElement.ValueKind != JsonValueKind.Array || doc.RootElement.GetArrayLength() == 0) return null;
            var first = doc.RootElement[0];
            string? translatedHtml = first.ValueKind == JsonValueKind.Array && first.GetArrayLength() > 0
                ? first[0].GetString()
                : first.ValueKind == JsonValueKind.String ? first.GetString() : null;
            if (string.IsNullOrWhiteSpace(translatedHtml)) return null;

            string decoded = WebUtility.HtmlDecode(BrTagRegex().Replace(translatedHtml, "\n")).Trim();
            return string.IsNullOrWhiteSpace(decoded) ? null : new TranslationOutput(decoded, "Google");
        }
        catch
        {
            return null;
        }
    }

    private async Task<TranslationOutput?> TranslateGoogleChromeExAsync(string text, string targetLang, CancellationToken ct)
    {
        try
        {
            string normalized = text.Replace("\r\n", "\n");
            string url = $"{GoogleChromeExUrl}?client=dict-chrome-ex&sl=auto&tl={Uri.EscapeDataString(targetLang)}";
            using var req = new HttpRequestMessage(HttpMethod.Post, url)
            {
                Content = new FormUrlEncodedContent([new KeyValuePair<string, string>("q", normalized)]),
            };
            using var resp = await _http.SendAsync(req, ct);
            if (!resp.IsSuccessStatusCode) return null;

            string raw = await resp.Content.ReadAsStringAsync(ct);
            using var doc = JsonDocument.Parse(raw);
            if (doc.RootElement.ValueKind != JsonValueKind.Array || doc.RootElement.GetArrayLength() == 0) return null;

            string? translated = null;
            var first = doc.RootElement[0];
            if (first.ValueKind == JsonValueKind.String)
            {
                translated = first.GetString();
            }
            else if (first.ValueKind == JsonValueKind.Array && first.GetArrayLength() > 0 && first[0].ValueKind == JsonValueKind.String)
            {
                translated = first[0].GetString();
            }

            translated = translated?.Trim();
            return string.IsNullOrWhiteSpace(translated) ? null : new TranslationOutput(translated, "Google");
        }
        catch
        {
            return null;
        }
    }

    private async Task<TranslationOutput?> TranslateGoogleGtxAsync(string text, string targetLang, CancellationToken ct)
    {
        try
        {
            string normalized = text.Replace("\r\n", "\n");
            string url = $"{GoogleGtxUrl}?client=gtx&sl=auto&tl={Uri.EscapeDataString(targetLang)}&dt=t";
            using var req = new HttpRequestMessage(HttpMethod.Post, url)
            {
                Content = new FormUrlEncodedContent([new KeyValuePair<string, string>("q", normalized)]),
            };
            using var resp = await _http.SendAsync(req, ct);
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

    private async Task<TranslationOutput?> TranslateMicrosoftEdgeAsync(string text, string targetLang, CancellationToken ct)
    {
        try
        {
            string edgeLang = MapEdgeLanguage(targetLang);
            string normalized = text.Replace("\r\n", "\n");
            string url = $"{EdgeTranslateUrl}?from=&to={Uri.EscapeDataString(edgeLang)}&isEnterpriseClient=false";
            using var req = new HttpRequestMessage(HttpMethod.Post, url)
            {
                Content = new StringContent(JsonSerializer.Serialize(new[] { normalized }), Encoding.UTF8, "application/json"),
            };
            using var resp = await _http.SendAsync(req, ct);
            if (!resp.IsSuccessStatusCode) return null;

            string raw = await resp.Content.ReadAsStringAsync(ct);
            using var doc = JsonDocument.Parse(raw);
            if (doc.RootElement.ValueKind != JsonValueKind.Array || doc.RootElement.GetArrayLength() == 0) return null;

            string? translated = null;
            var first = doc.RootElement[0];
            if (first.ValueKind == JsonValueKind.String)
            {
                translated = first.GetString();
            }
            else if (first.ValueKind == JsonValueKind.Object
                && first.TryGetProperty("translations", out var transArr)
                && transArr.ValueKind == JsonValueKind.Array
                && transArr.GetArrayLength() > 0
                && transArr[0].TryGetProperty("text", out var txtEl))
            {
                translated = txtEl.GetString();
            }

            translated = translated?.Trim();
            return string.IsNullOrWhiteSpace(translated) ? null : new TranslationOutput(translated, "Edge");
        }
        catch
        {
            return null;
        }
    }

    private async Task<TranslationOutput?> TranslateViaAiAsync(string text, TranslationConfig config, CancellationToken ct)
    {
        string systemPrompt = BuildAiSystemPrompt(config, paired: false);
        string userPrompt = JsonSerializer.Serialize(new { text });
        string? rawOut = await CallOpenAiCompatibleAsync(systemPrompt, userPrompt, config, preferJsonObject: true, ct);
        if (string.IsNullOrWhiteSpace(rawOut)) return null;

        string cleaned = CleanAiTranslationOutput(rawOut);
        if (TryExtractJsonObject(cleaned, out var root))
        {
            string? trans = GetJsonString(root, "translation") ?? GetJsonString(root, "main") ?? GetJsonString(root, "text");
            if (!string.IsNullOrWhiteSpace(trans))
            {
                return new TranslationOutput(trans.Trim(), FormatAiModelLabel(config.AiModel));
            }
        }

        // Graceful fallback if a model ignored JSON formatting and returned plain text.
        if (string.IsNullOrWhiteSpace(cleaned)) return null;
        return new TranslationOutput(cleaned, FormatAiModelLabel(config.AiModel));
    }

    private async Task<(string Main, string Quote, string EngineLabel, string SourceLang)?> TranslatePairedViaAiAsync(
        string mainText,
        string quoteText,
        TranslationConfig config,
        CancellationToken ct)
    {
        string cacheKey = $"ai-pair-json|{config.AiModel}|{config.TargetLanguage}|{config.AiSystemPrompt}|{mainText}\n---\n{quoteText}";
        if (_cache.TryGetValue(cacheKey, out var hit) && hit.ExpiresAt > DateTimeOffset.UtcNow)
        {
            var split = hit.Output.TranslatedText.Split("\u001E", 3);
            if (split.Length >= 2)
            {
                return (split[0], split[1], hit.Output.EngineLabel, split.Length > 2 ? split[2] : "");
            }
        }

        string systemPrompt = BuildAiSystemPrompt(config, paired: true);
        string userPrompt = JsonSerializer.Serialize(new { main = mainText.Trim(), quote = quoteText.Trim() });
        string? rawOut = await CallOpenAiCompatibleAsync(systemPrompt, userPrompt, config, preferJsonObject: true, ct);
        if (string.IsNullOrWhiteSpace(rawOut)) return null;

        string cleaned = CleanAiTranslationOutput(rawOut);
        string mainTrans = "";
        string quoteTrans = "";
        string sourceLang = "";

        if (TryExtractJsonObject(cleaned, out var root))
        {
            mainTrans = (GetJsonString(root, "main") ?? GetJsonString(root, "translation") ?? "").Trim();
            quoteTrans = (GetJsonString(root, "quote") ?? "").Trim();
            sourceLang = (GetJsonString(root, "source_lang") ?? GetJsonString(root, "sourceLanguage") ?? "").Trim();
        }
        else
        {
            var mainMatch = XmlMainRegex().Match(cleaned);
            var quoteMatch = XmlQuoteRegex().Match(cleaned);
            if (mainMatch.Success) mainTrans = mainMatch.Groups[1].Value.Trim();
            if (quoteMatch.Success) quoteTrans = quoteMatch.Groups[1].Value.Trim();
        }

        if (string.IsNullOrWhiteSpace(mainTrans) && string.IsNullOrWhiteSpace(quoteTrans)) return null;

        string label = FormatAiModelLabel(config.AiModel);
        _cache[cacheKey] = (new TranslationOutput($"{mainTrans}\u001E{quoteTrans}\u001E{sourceLang}", label), DateTimeOffset.UtcNow.AddMinutes(30));
        return (mainTrans, quoteTrans, label, sourceLang);
    }

    private async Task<string?> CallOpenAiCompatibleAsync(
        string systemPrompt,
        string userPrompt,
        TranslationConfig config,
        bool preferJsonObject,
        CancellationToken ct)
    {
        if (string.IsNullOrWhiteSpace(config.AiBaseUrl))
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

            bool isLoopback = Uri.TryCreate(endpoint, UriKind.Absolute, out var epUri) && epUri.IsLoopback;
            if (!isLoopback && string.IsNullOrWhiteSpace(config.AiApiKey))
            {
                return null;
            }

            string model = string.IsNullOrWhiteSpace(config.AiModel) ? "gpt-4o-mini" : config.AiModel.Trim();
            var (statusCode, content) = await SendChatCompletionAsync(endpoint, config.AiApiKey.Trim(), model, systemPrompt, userPrompt, useJsonMode: preferJsonObject, ct);

            // Auto-fallback without response_format if the provider/model rejects json_object mode (HTTP 400/422).
            if (preferJsonObject && content is null && statusCode is HttpStatusCode.BadRequest or HttpStatusCode.UnprocessableEntity)
            {
                (_, content) = await SendChatCompletionAsync(endpoint, config.AiApiKey.Trim(), model, systemPrompt, userPrompt, useJsonMode: false, ct);
            }
            return content;
        }
        catch
        {
            return null;
        }
    }

    private async Task<(HttpStatusCode StatusCode, string? Content)> SendChatCompletionAsync(
        string endpoint,
        string apiKey,
        string model,
        string systemPrompt,
        string userPrompt,
        bool useJsonMode,
        CancellationToken ct)
    {
        var payload = new Dictionary<string, object>
        {
            ["model"] = model,
            ["temperature"] = 0.2,
            ["messages"] = new object[]
            {
                new { role = "system", content = systemPrompt },
                new { role = "user", content = userPrompt },
            },
        };
        if (useJsonMode)
        {
            payload["response_format"] = new { type = "json_object" };
        }

        using var req = new HttpRequestMessage(HttpMethod.Post, endpoint);
        if (!string.IsNullOrWhiteSpace(apiKey))
        {
            req.Headers.Authorization = new AuthenticationHeaderValue("Bearer", apiKey);
        }
        req.Content = new StringContent(JsonSerializer.Serialize(payload), Encoding.UTF8, "application/json");
        using var resp = await _http.SendAsync(req, ct);
        if (!resp.IsSuccessStatusCode) return (resp.StatusCode, null);

        string raw = await resp.Content.ReadAsStringAsync(ct);
        using var doc = JsonDocument.Parse(raw);
        if (doc.RootElement.TryGetProperty("choices", out var choices)
            && choices.ValueKind == JsonValueKind.Array
            && choices.GetArrayLength() > 0
            && choices[0].TryGetProperty("message", out var msg)
            && msg.TryGetProperty("content", out var content))
        {
            return (resp.StatusCode, content.GetString());
        }
        return (resp.StatusCode, null);
    }

    public static string BuildAiSystemPrompt(TranslationConfig config, bool paired)
    {
        string targetLabel = config.TargetLanguage?.Trim() switch
        {
            "zh-TW" => "Traditional Chinese (zh-TW)",
            "en" => "English",
            "ja" => "Japanese",
            _ => "Simplified Chinese (zh-CN)",
        };

        string basePrompt = !string.IsNullOrWhiteSpace(config.AiSystemPrompt)
            ? config.AiSystemPrompt.Trim()
            : $"""
               You are an expert bilingual translator specializing in social media posts (X/Twitter, Pixiv, tech & ACG communities).
               Translate the user's JSON payload faithfully and idiomatically into natural {targetLabel}.
               Guidelines:
               1. Match the original tone (casual, humorous, excited, technical, or colloquial) — avoid stiff word-for-word machine translation.
               2. Keep @mentions, #hashtags, URLs, inline code, product/model/game proper nouns (e.g. Midjourney, Niji 7, WebGPU), and original line breaks (\n) intact.
               3. Use natural spacing between Chinese and Latin/numeric terms.
               4. Never add explanations, commentary, or extra keys outside the JSON object.
               """;

        string schema = paired
            ? """Return strictly a valid JSON object matching this exact schema (use both "main" and "quote" as shared context for consistent terminology and pronouns): {"main": "<translated main post>", "quote": "<translated quoted post>", "source_lang": "<source language name in Chinese, e.g. 英语/日语/韩语>"}"""
            : """Return strictly a valid JSON object matching this exact schema: {"translation": "<translated text>", "source_lang": "<source language name in Chinese, e.g. 英语/日语/韩语>"}""";

        return $"{basePrompt}\n\nOutput contract:\n{schema}";
    }

    private static bool TryExtractJsonObject(string text, out JsonElement root)
    {
        root = default;
        if (string.IsNullOrWhiteSpace(text)) return false;
        int start = text.IndexOf('{');
        int end = text.LastIndexOf('}');
        if (start < 0 || end <= start) return false;
        try
        {
            using var doc = JsonDocument.Parse(text[start..(end + 1)]);
            if (doc.RootElement.ValueKind != JsonValueKind.Object) return false;
            root = doc.RootElement.Clone();
            return true;
        }
        catch
        {
            return false;
        }
    }

    private static string? GetJsonString(JsonElement obj, string propName)
    {
        if (obj.TryGetProperty(propName, out var el) && el.ValueKind == JsonValueKind.String)
        {
            return el.GetString();
        }
        return null;
    }

    internal static string CleanAiTranslationOutput(string raw)
    {
        string s = ThinkBlockRegex().Replace(raw ?? "", "").Trim();
        // Strip outer markdown code fence if the model wrapped its reply.
        if (s.StartsWith("```", StringComparison.Ordinal) && s.EndsWith("```", StringComparison.Ordinal))
        {
            int firstNewline = s.IndexOf('\n');
            if (firstNewline > 0 && s.Length - firstNewline > 4)
            {
                s = s[(firstNewline + 1)..^3].Trim();
            }
        }
        return s;
    }

    internal static (string Masked, List<(int Index, string Value)> Tokens) MaskSocialEntities(string text)
    {
        var tokens = new List<(int Index, string Value)>();
        int nextIdx = 0;

        string Register(string value)
        {
            int idx = nextIdx++;
            tokens.Add((idx, value));
            return $"{{{{{idx}}}}}";
        }

        string masked = SocialEntityRegex().Replace(text, m => Register(m.Value));
        return (masked, tokens);
    }

    internal static (string Restored, bool Intact) UnmaskSocialEntities(string text, List<(int Index, string Value)> tokens)
    {
        if (tokens.Count == 0) return (text, true);
        var byIndex = tokens.ToDictionary(t => t.Index, t => t.Value);
        var found = new HashSet<int>();

        string restored = PlaceholderRestoreRegex().Replace(text, m =>
        {
            string rawDigits = m.Groups[1].Value;
            var sb = new StringBuilder(rawDigits.Length);
            foreach (char ch in rawDigits)
            {
                sb.Append(ch is >= '\uFF10' and <= '\uFF19' ? (char)(ch - 0xFEE0) : ch);
            }
            if (int.TryParse(sb.ToString(), out int idx) && byIndex.TryGetValue(idx, out string? original))
            {
                found.Add(idx);
                return original;
            }
            return m.Value;
        });

        return (restored, found.Count == tokens.Count);
    }

    private static string StripNonProseForLangDetect(string text)
    {
        string s = SocialEntityRegex().Replace(text, " ");
        s = ExtraNonProseRegex().Replace(s, " ");
        return s;
    }

    private static string MapEdgeLanguage(string targetLang) => (targetLang ?? "zh-CN").Trim().ToLowerInvariant() switch
    {
        "zh-tw" or "zh-hant" => "zh-Hant",
        "en" or "en-us" => "en",
        "ja" => "ja",
        "ko" => "ko",
        _ => "zh-Hans",
    };

    private static string FormatAiModelLabel(string? model)
    {
        string m = (model ?? "").Trim();
        if (string.IsNullOrEmpty(m)) return "AI";
        int slash = m.LastIndexOf('/');
        if (slash >= 0 && slash < m.Length - 1) m = m[(slash + 1)..];
        return m.Length <= 16 ? m : m[..16];
    }

    public void Dispose()
    {
        if (_ownsHttp)
        {
            _http.Dispose();
        }
    }

    [GeneratedRegex(@"<br\s*/?>", RegexOptions.IgnoreCase)]
    private static partial Regex BrTagRegex();

    [GeneratedRegex(@"<think>[\s\S]*?</think>", RegexOptions.IgnoreCase)]
    private static partial Regex ThinkBlockRegex();

    [GeneratedRegex(@"<main>([\s\S]*?)</main>", RegexOptions.IgnoreCase)]
    private static partial Regex XmlMainRegex();

    [GeneratedRegex(@"<quote>([\s\S]*?)</quote>", RegexOptions.IgnoreCase)]
    private static partial Regex XmlQuoteRegex();

    // Preserves URLs, inline code spans, @handles, and #hashtags across free MT engines.
    [GeneratedRegex(@"https?://[^\s<>""'`\])]+|`[^`\r\n]+`|(?<![A-Za-z0-9_])@[A-Za-z0-9_]{1,30}|(?<![A-Za-z0-9_])#[A-Za-z0-9_\u3040-\u30FF\u4E00-\u9FFF]{1,40}")]
    private static partial Regex SocialEntityRegex();

    // Extra stripping used only for language detection: fullwidth/unicode hashtags and shortened display URLs.
    [GeneratedRegex(@"[#＃][^\s#＃]+|\b[A-Za-z0-9-]+\.(?:com|org|net|io|dev|jp|cn|tv|me|gg|co|ai|app|xyz|net|uk|de|fr)(?:/[^\s]*)?", RegexOptions.IgnoreCase)]
    private static partial Regex ExtraNonProseRegex();

    [GeneratedRegex(@"(?:\{|｛)\s*(?:\{|｛)\s*([0-9\uFF10-\uFF19]+)\s*(?:\}|｝)\s*(?:\}|｝)")]
    private static partial Regex PlaceholderRestoreRegex();
}
