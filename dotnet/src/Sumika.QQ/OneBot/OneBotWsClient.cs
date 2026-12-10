using System.Collections.Concurrent;
using System.Net.WebSockets;
using System.Text;
using System.Text.Json;
using Sumika.Contracts;

namespace Sumika.QQ.OneBot;

public sealed class OneBotWsClient : BackgroundService, IOneBotSender
{
    private const int FileUriThresholdBytes = 4 * 1024 * 1024;

    private readonly Func<QqHostConfig> _configProvider;
    private readonly Func<OneBotMessageEvent, CancellationToken, Task> _onMessage;
    private readonly Func<CancellationToken, Task>? _onConnected;
    private readonly string? _outboundTmpDir;
    private readonly SemaphoreSlim _sendLock = new(1, 1);
    private readonly ConcurrentDictionary<string, TaskCompletionSource<JsonElement>> _pendingActions = new();

    private ClientWebSocket? _ws;
    private volatile bool _connected;
    private long _selfId;
    private string _lastError = "";
    private long _lastEventAtMs;

    public bool IsConnected => _connected;
    public long SelfId => Interlocked.Read(ref _selfId);
    public string LastError => _lastError;
    public long LastEventAtMs => Interlocked.Read(ref _lastEventAtMs);

    public OneBotWsClient(
        Func<QqHostConfig> configProvider,
        Func<OneBotMessageEvent, CancellationToken, Task> onMessage,
        Func<CancellationToken, Task>? onConnected = null,
        string? outboundTmpDir = null)
    {
        _configProvider = configProvider;
        _onMessage = onMessage;
        _onConnected = onConnected;
        _outboundTmpDir = string.IsNullOrWhiteSpace(outboundTmpDir) ? null : Path.GetFullPath(outboundTmpDir);
    }

    public Task<bool> SendGroupTextAsync(long groupId, long? replyMessageId, string text, CancellationToken ct) =>
        SendGroupRichAsync(groupId, replyMessageId, text, images: null, ct);

    public async Task<bool> SendGroupRichAsync(long groupId, long? replyMessageId, string text, IReadOnlyList<byte[]>? images, CancellationToken ct)
    {
        var ws = _ws;
        if (ws is null || ws.State != WebSocketState.Open)
        {
            return false;
        }

        var segments = new List<object>();
        if (replyMessageId.HasValue && replyMessageId.Value != 0)
        {
            segments.Add(new { type = "reply", data = new { id = replyMessageId.Value.ToString() } });
        }
        if (images is not null)
        {
            foreach (byte[] img in images)
            {
                if (img is { Length: > 0 })
                {
                    segments.Add(new { type = "image", data = new { file = EncodeMediaRef(img, isVideo: false) } });
                }
            }
        }
        if (!string.IsNullOrWhiteSpace(text))
        {
            segments.Add(new { type = "text", data = new { text } });
        }

        return await CallActionSucceededAsync("send_group_msg", new
        {
            group_id = groupId,
            message = segments,
        }, ct, timeoutMs: 60000);
    }

    public Task<bool> SendGroupForwardImagesAsync(long groupId, string title, IReadOnlyList<byte[]> images, CancellationToken ct) =>
        SendGroupForwardImagesAsync(groupId, title, images, display: null, ct);

    public async Task<bool> SendGroupForwardImagesAsync(long groupId, string title, IReadOnlyList<byte[]> images, ForwardDisplayOptions? display, CancellationToken ct)
    {
        var ws = _ws;
        if (ws is null || ws.State != WebSocketState.Open || images.Count == 0)
        {
            return false;
        }

        string uin = SelfId > 0 ? SelfId.ToString() : "10000";
        string nick = !string.IsNullOrWhiteSpace(display?.NodeName)
            ? display.NodeName.Trim()
            : (string.IsNullOrWhiteSpace(title) ? "原图" : title.Trim());
        var nodes = BuildForwardImageNodes(uin, nick, images);
        if (nodes.Count == 0) return false;

        string prompt = !string.IsNullOrWhiteSpace(display?.Prompt) ? display.Prompt.Trim() : $"[{nick}] 共 {nodes.Count} 张原图";
        string summary = !string.IsNullOrWhiteSpace(display?.Summary) ? display.Summary.Trim() : $"点击查看全部 {nodes.Count} 张原图";

        return await CallActionSucceededAsync("send_group_forward_msg", new
        {
            group_id = groupId,
            messages = nodes,
            prompt,
            summary,
        }, ct, timeoutMs: 90000);
    }

    public async Task<bool> SendGroupVideoAsync(long groupId, byte[] videoBytes, CancellationToken ct)
    {
        var ws = _ws;
        if (ws is null || ws.State != WebSocketState.Open || videoBytes.Length == 0)
        {
            return false;
        }

        return await CallActionSucceededAsync("send_group_msg", new
        {
            group_id = groupId,
            message = new object[]
            {
                new { type = "video", data = new { file = EncodeMediaRef(videoBytes, isVideo: true) } },
            },
        }, ct, timeoutMs: 90000);
    }

    public Task<bool> SendPrivateTextAsync(long userId, long? replyMessageId, string text, CancellationToken ct) =>
        SendPrivateRichAsync(userId, replyMessageId, text, images: null, ct);

    public async Task<bool> SendPrivateRichAsync(long userId, long? replyMessageId, string text, IReadOnlyList<byte[]>? images, CancellationToken ct)
    {
        var ws = _ws;
        if (ws is null || ws.State != WebSocketState.Open || userId <= 0)
        {
            return false;
        }

        var segments = new List<object>();
        if (replyMessageId.HasValue && replyMessageId.Value != 0)
        {
            segments.Add(new { type = "reply", data = new { id = replyMessageId.Value.ToString() } });
        }
        if (images is not null)
        {
            foreach (byte[] img in images)
            {
                if (img is { Length: > 0 })
                {
                    segments.Add(new { type = "image", data = new { file = EncodeMediaRef(img, isVideo: false) } });
                }
            }
        }
        if (!string.IsNullOrWhiteSpace(text))
        {
            segments.Add(new { type = "text", data = new { text } });
        }

        return await CallActionSucceededAsync("send_private_msg", new
        {
            user_id = userId,
            message = segments,
        }, ct, timeoutMs: 60000);
    }

    public async Task<bool> SendPrivateForwardImagesAsync(long userId, string title, IReadOnlyList<byte[]> images, ForwardDisplayOptions? display, CancellationToken ct)
    {
        var ws = _ws;
        if (ws is null || ws.State != WebSocketState.Open || userId <= 0 || images.Count == 0)
        {
            return false;
        }

        string uin = SelfId > 0 ? SelfId.ToString() : "10000";
        string nick = !string.IsNullOrWhiteSpace(display?.NodeName)
            ? display.NodeName.Trim()
            : (string.IsNullOrWhiteSpace(title) ? "原图" : title.Trim());
        var nodes = BuildForwardImageNodes(uin, nick, images);
        if (nodes.Count == 0) return false;

        string prompt = !string.IsNullOrWhiteSpace(display?.Prompt) ? display.Prompt.Trim() : $"[{nick}] 共 {nodes.Count} 张原图";
        string summary = !string.IsNullOrWhiteSpace(display?.Summary) ? display.Summary.Trim() : $"点击查看全部 {nodes.Count} 张原图";

        return await CallActionSucceededAsync("send_private_forward_msg", new
        {
            user_id = userId,
            messages = nodes,
            prompt,
            summary,
        }, ct, timeoutMs: 90000);
    }

    public async Task<bool> SendPrivateVideoAsync(long userId, byte[] videoBytes, CancellationToken ct)
    {
        var ws = _ws;
        if (ws is null || ws.State != WebSocketState.Open || userId <= 0 || videoBytes.Length == 0)
        {
            return false;
        }

        return await CallActionSucceededAsync("send_private_msg", new
        {
            user_id = userId,
            message = new object[]
            {
                new { type = "video", data = new { file = EncodeMediaRef(videoBytes, isVideo: true) } },
            },
        }, ct, timeoutMs: 90000);
    }

    private List<object> BuildForwardImageNodes(string uin, string nick, IReadOnlyList<byte[]> images)
    {
        var nodes = new List<object>(images.Count);
        foreach (byte[] img in images)
        {
            if (img is not { Length: > 0 }) continue;
            nodes.Add(new
            {
                type = "node",
                data = new
                {
                    uin,
                    name = nick,
                    content = new object[]
                    {
                        new { type = "image", data = new { file = EncodeMediaRef(img, isVideo: false) } },
                    },
                },
            });
        }
        return nodes;
    }

    public async Task<bool> SetMsgEmojiLikeAsync(long messageId, string emojiId, bool set = true, CancellationToken ct = default)
    {
        if (string.IsNullOrWhiteSpace(emojiId))
        {
            return false;
        }

        object parameters = set
            ? new { message_id = messageId, emoji_id = emojiId.Trim() }
            : new { message_id = messageId, emoji_id = emojiId.Trim(), set = false };

        return await CallActionSucceededAsync("set_msg_emoji_like", parameters, ct, timeoutMs: 8000);
    }

    private async Task<bool> CallActionSucceededAsync(string action, object parameters, CancellationToken ct, int timeoutMs)
    {
        var reply = await CallActionAsync(action, parameters, ct, timeoutMs);
        if (!reply.HasValue)
        {
            return false;
        }
        if (reply.Value.TryGetProperty("retcode", out var rc) && rc.TryGetInt32(out int code) && code != 0)
        {
            return false;
        }
        return true;
    }

    public async Task<JsonElement?> CallActionAsync(string action, object parameters, CancellationToken ct, int timeoutMs = 10000)
    {
        var ws = _ws;
        if (ws is null || ws.State != WebSocketState.Open)
        {
            return null;
        }

        string echo = $"sumika-q-{Guid.NewGuid():N}";
        var tcs = new TaskCompletionSource<JsonElement>(TaskCreationOptions.RunContinuationsAsynchronously);
        _pendingActions[echo] = tcs;

        try
        {
            bool sent = await SendRawAsync(ws, new { action, @params = parameters, echo }, ct);
            if (!sent)
            {
                return null;
            }

            using var timeoutCts = CancellationTokenSource.CreateLinkedTokenSource(ct);
            timeoutCts.CancelAfter(timeoutMs);
            using var reg = timeoutCts.Token.Register(() => tcs.TrySetCanceled());
            return await tcs.Task;
        }
        catch (OperationCanceledException)
        {
            return null;
        }
        finally
        {
            _pendingActions.TryRemove(echo, out _);
        }
    }

    public async Task<(List<OneBotMessageEvent> Messages, bool ReachedLatest, string? Error)> FetchGroupHistoryAfterAsync(
        long groupId,
        long? anchorMessageId,
        int pageSize = 50,
        int maxPages = 4,
        CancellationToken ct = default)
    {
        var all = new List<OneBotMessageEvent>();
        var seenIds = new HashSet<long>();
        long? cursor = anchorMessageId;
        bool reachedLatest = false;

        int pages = anchorMessageId.HasValue ? Math.Clamp(maxPages, 1, 10) : 1;
        for (int page = 0; page < pages; page++)
        {
            object reqParams = cursor.HasValue
                ? new { group_id = groupId, message_id = cursor.Value, count = pageSize, reverse_order = false }
                : new { group_id = groupId, count = pageSize, reverse_order = true };

            var reply = await CallActionAsync("get_group_msg_history", reqParams, ct);
            if (!reply.HasValue)
            {
                return (all, false, "timeout or disconnected");
            }

            if (reply.Value.TryGetProperty("retcode", out var rc) && rc.TryGetInt32(out int code) && code != 0)
            {
                return (all, false, $"retcode={code}");
            }

            if (!reply.Value.TryGetProperty("data", out var data)
                || data.ValueKind != JsonValueKind.Object
                || !data.TryGetProperty("messages", out var msgs)
                || msgs.ValueKind != JsonValueKind.Array)
            {
                return (all, false, "invalid history payload");
            }

            int pageCount = 0;
            long? lastId = null;
            foreach (var item in msgs.EnumerateArray())
            {
                pageCount++;
                var parsed = OneBotEventParser.TryParseHistoryItem(item, SelfId, groupId, "group");
                if (parsed is null) continue;
                lastId = parsed.MessageId;
                if (seenIds.Add(parsed.MessageId))
                {
                    all.Add(parsed);
                }
            }

            if (pageCount < pageSize || !lastId.HasValue || lastId == cursor)
            {
                reachedLatest = true;
                break;
            }
            cursor = lastId;
        }

        return (all, reachedLatest, null);
    }

    public async Task<(List<OneBotMessageEvent> Messages, string? Error)> FetchFriendHistoryLatestAsync(
        long userId,
        int count = 50,
        CancellationToken ct = default)
    {
        var reply = await CallActionAsync("get_friend_msg_history", new { user_id = userId, count, reverse_order = true }, ct);
        if (!reply.HasValue)
        {
            return ([], "timeout or disconnected");
        }

        if (reply.Value.TryGetProperty("retcode", out var rc) && rc.TryGetInt32(out int code) && code != 0)
        {
            return ([], $"retcode={code}");
        }

        if (!reply.Value.TryGetProperty("data", out var data)
            || data.ValueKind != JsonValueKind.Object
            || !data.TryGetProperty("messages", out var msgs)
            || msgs.ValueKind != JsonValueKind.Array)
        {
            return ([], "invalid friend history payload");
        }

        var list = new List<OneBotMessageEvent>();
        foreach (var item in msgs.EnumerateArray())
        {
            var parsed = OneBotEventParser.TryParseHistoryItem(item, SelfId, null, "private");
            if (parsed is not null)
            {
                list.Add(parsed);
            }
        }
        return (list, null);
    }

    private string EncodeMediaRef(byte[] bytes, bool isVideo)
    {
        // Hybrid transport: <= 4 MB stays pure in-memory base64:// (zero disk I/O);
        // > 4 MB uses local file:/// temp staging so huge photos/videos never bloat WS JSON frames.
        if (bytes.Length <= FileUriThresholdBytes || string.IsNullOrWhiteSpace(_outboundTmpDir))
        {
            return $"base64://{Convert.ToBase64String(bytes)}";
        }

        try
        {
            Directory.CreateDirectory(_outboundTmpDir);
            PruneOldTempFiles(_outboundTmpDir);
            string ext = isVideo ? ".mp4" : DetectImageExtension(bytes);
            string filePath = Path.Combine(_outboundTmpDir, $"{DateTimeOffset.UtcNow.ToUnixTimeMilliseconds()}-{Guid.NewGuid().ToString("N")[..8]}{ext}");
            File.WriteAllBytes(filePath, bytes);
            return new Uri(filePath).AbsoluteUri;
        }
        catch
        {
            return $"base64://{Convert.ToBase64String(bytes)}";
        }
    }

    private static string DetectImageExtension(byte[] b)
    {
        if (b.Length >= 8 && b[0] == 0x89 && b[1] == 0x50 && b[2] == 0x4E && b[3] == 0x47) return ".png";
        if (b.Length >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF) return ".jpg";
        if (b.Length >= 6 && b[0] == 0x47 && b[1] == 0x49 && b[2] == 0x46) return ".gif";
        return ".bin";
    }

    private static void PruneOldTempFiles(string dir)
    {
        try
        {
            var cutoff = DateTime.UtcNow.AddMinutes(-10);
            foreach (string file in Directory.EnumerateFiles(dir))
            {
                try
                {
                    if (File.GetLastWriteTimeUtc(file) < cutoff) File.Delete(file);
                }
                catch { }
            }
        }
        catch { }
    }

    private async Task<bool> SendRawAsync(ClientWebSocket ws, object payload, CancellationToken ct)
    {
        byte[] bytes = Encoding.UTF8.GetBytes(JsonSerializer.Serialize(payload, SumikaJson.Options));
        await _sendLock.WaitAsync(ct);
        try
        {
            if (ws.State != WebSocketState.Open)
            {
                return false;
            }
            await ws.SendAsync(bytes, WebSocketMessageType.Text, endOfMessage: true, ct);
            return true;
        }
        finally
        {
            _sendLock.Release();
        }
    }

    protected override async Task ExecuteAsync(CancellationToken stoppingToken)
    {
        int backoffSec = 1;
        while (!stoppingToken.IsCancellationRequested)
        {
            var cfg = _configProvider();
            if (!Uri.TryCreate(cfg.OneBotWsUrl, UriKind.Absolute, out var wsUri)
                || wsUri.Scheme is not ("ws" or "wss")
                || !string.IsNullOrEmpty(wsUri.Query))
            {
                _lastError = "invalid OneBotWsUrl (must be ws:// or wss:// without query token)";
                await Task.Delay(TimeSpan.FromSeconds(5), stoppingToken);
                continue;
            }

            using var ws = new ClientWebSocket();
            if (!string.IsNullOrWhiteSpace(cfg.AccessToken))
            {
                ws.Options.SetRequestHeader("Authorization", $"Bearer {cfg.AccessToken.Trim()}");
            }

            try
            {
                await ws.ConnectAsync(wsUri, stoppingToken);
                _ws = ws;
                _connected = true;
                _lastError = "";
                backoffSec = 1;

                if (_onConnected is not null)
                {
                    _ = Task.Run(async () =>
                    {
                        try { await _onConnected(stoppingToken); }
                        catch (Exception ex) when (ex is not OperationCanceledException) { _lastError = ex.Message; }
                    }, stoppingToken);
                }

                await ReceiveLoopAsync(ws, stoppingToken);
            }
            catch (OperationCanceledException) when (stoppingToken.IsCancellationRequested)
            {
                break;
            }
            catch (Exception ex)
            {
                _lastError = ex.Message;
            }
            finally
            {
                _connected = false;
                if (ReferenceEquals(_ws, ws))
                {
                    _ws = null;
                }
                foreach (var kv in _pendingActions)
                {
                    if (_pendingActions.TryRemove(kv.Key, out var tcs))
                    {
                        tcs.TrySetCanceled();
                    }
                }
            }

            try
            {
                await Task.Delay(TimeSpan.FromSeconds(backoffSec), stoppingToken);
                backoffSec = Math.Min(30, backoffSec * 2);
            }
            catch (OperationCanceledException)
            {
                break;
            }
        }
    }

    private async Task ReceiveLoopAsync(ClientWebSocket ws, CancellationToken ct)
    {
        var buffer = new byte[16 * 1024];
        using var ms = new MemoryStream();

        while (ws.State == WebSocketState.Open && !ct.IsCancellationRequested)
        {
            ms.SetLength(0);
            WebSocketReceiveResult result;
            do
            {
                result = await ws.ReceiveAsync(buffer, ct);
                if (result.MessageType == WebSocketMessageType.Close)
                {
                    return;
                }
                ms.Write(buffer, 0, result.Count);
            }
            while (!result.EndOfMessage);

            if (result.MessageType != WebSocketMessageType.Text || ms.Length == 0)
            {
                continue;
            }

            string raw = Encoding.UTF8.GetString(ms.GetBuffer(), 0, (int)ms.Length);
            Interlocked.Exchange(ref _lastEventAtMs, DateTimeOffset.UtcNow.ToUnixTimeMilliseconds());

            try
            {
                using var doc = JsonDocument.Parse(raw);
                var root = doc.RootElement;
                if (root.ValueKind == JsonValueKind.Object
                    && root.TryGetProperty("echo", out var echoEl)
                    && echoEl.ValueKind == JsonValueKind.String
                    && !string.IsNullOrWhiteSpace(echoEl.GetString())
                    && _pendingActions.TryRemove(echoEl.GetString()!, out var waiter))
                {
                    waiter.TrySetResult(root.Clone());
                    continue;
                }

                var ev = OneBotEventParser.TryParseMessage(raw);
                if (ev is not null)
                {
                    if (ev.SelfId > 0)
                    {
                        Interlocked.Exchange(ref _selfId, ev.SelfId);
                    }
                    _ = Task.Run(async () =>
                    {
                        try
                        {
                            await _onMessage(ev, ct);
                        }
                        catch (Exception ex) when (ex is not OperationCanceledException)
                        {
                            _lastError = ex.Message;
                        }
                    }, ct);
                }
            }
            catch (Exception ex) when (ex is not OperationCanceledException)
            {
                _lastError = ex.Message;
            }
        }
    }
}
