using System.Net.WebSockets;
using System.Text;
using System.Text.Json;
using Sumika.Contracts;

namespace Sumika.QQ.OneBot;

public sealed class OneBotWsClient : BackgroundService, IOneBotSender
{
    private readonly Func<QqHostConfig> _configProvider;
    private readonly Func<OneBotMessageEvent, CancellationToken, Task> _onMessage;
    private readonly SemaphoreSlim _sendLock = new(1, 1);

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
        Func<OneBotMessageEvent, CancellationToken, Task> onMessage)
    {
        _configProvider = configProvider;
        _onMessage = onMessage;
    }

    public async Task<bool> SendGroupTextAsync(long groupId, long? replyMessageId, string text, CancellationToken ct)
    {
        var ws = _ws;
        if (ws is null || ws.State != WebSocketState.Open)
        {
            return false;
        }

        var segments = new List<object>();
        if (replyMessageId.HasValue && replyMessageId.Value > 0)
        {
            segments.Add(new { type = "reply", data = new { id = replyMessageId.Value.ToString() } });
        }
        segments.Add(new { type = "text", data = new { text } });

        var payload = new
        {
            action = "send_group_msg",
            @params = new
            {
                group_id = groupId,
                message = segments,
            },
            echo = $"sumika-{Guid.NewGuid():N}",
        };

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
                var ev = OneBotEventParser.TryParseMessage(raw);
                if (ev is not null)
                {
                    if (ev.SelfId > 0)
                    {
                        Interlocked.Exchange(ref _selfId, ev.SelfId);
                    }
                    await _onMessage(ev, ct);
                }
            }
            catch (Exception ex) when (ex is not OperationCanceledException)
            {
                _lastError = ex.Message;
            }
        }
    }
}
