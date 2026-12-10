namespace Sumika.QQ.OneBot;

public sealed record ForwardDisplayOptions(string? NodeName = null, string? Prompt = null, string? Summary = null);

public interface IOneBotSender
{
    Task<bool> SendGroupTextAsync(long groupId, long? replyMessageId, string text, CancellationToken ct);
    Task<bool> SendGroupRichAsync(long groupId, long? replyMessageId, string text, IReadOnlyList<byte[]>? images, CancellationToken ct);
    Task<bool> SendGroupForwardImagesAsync(long groupId, string title, IReadOnlyList<byte[]> images, CancellationToken ct);
    Task<bool> SendGroupForwardImagesAsync(long groupId, string title, IReadOnlyList<byte[]> images, ForwardDisplayOptions? display, CancellationToken ct) =>
        SendGroupForwardImagesAsync(groupId, title, images, ct);
    Task<bool> SendGroupVideoAsync(long groupId, byte[] videoBytes, CancellationToken ct);
    Task<bool> SendPrivateTextAsync(long userId, long? replyMessageId, string text, CancellationToken ct) => Task.FromResult(false);
    Task<bool> SendPrivateRichAsync(long userId, long? replyMessageId, string text, IReadOnlyList<byte[]>? images, CancellationToken ct) => Task.FromResult(false);
    Task<bool> SendPrivateForwardImagesAsync(long userId, string title, IReadOnlyList<byte[]> images, ForwardDisplayOptions? display, CancellationToken ct) => Task.FromResult(false);
    Task<bool> SendPrivateVideoAsync(long userId, byte[] videoBytes, CancellationToken ct) => Task.FromResult(false);
    Task<bool> SetMsgEmojiLikeAsync(long messageId, string emojiId, bool set = true, CancellationToken ct = default) => Task.FromResult(false);

    Task<bool> SendGroupRichAsync(long groupId, long? replyMessageId, string text, byte[]? cardPng, CancellationToken ct) =>
        SendGroupRichAsync(groupId, replyMessageId, text, cardPng is { Length: > 0 } ? [cardPng] : null, ct);
}

public sealed record OneBotPluginContext(
    QqHostConfig Config,
    OneBotGuard Guard,
    IOneBotSender Sender);

public interface IOneBotPlugin
{
    string Name { get; }
    Task OnMessageAsync(OneBotMessageEvent ev, OneBotPluginContext ctx, CancellationToken ct);
}

public sealed class OneBotPluginHost
{
    private readonly List<IOneBotPlugin> _plugins = [];

    public IReadOnlyList<string> PluginNames => _plugins.Select(p => p.Name).ToList();

    public void Register(IOneBotPlugin plugin)
    {
        _plugins.Add(plugin);
    }

    public async Task DispatchMessageAsync(OneBotMessageEvent ev, OneBotPluginContext ctx, CancellationToken ct)
    {
        foreach (var plugin in _plugins)
        {
            try
            {
                await plugin.OnMessageAsync(ev, ctx, ct);
            }
            catch (OperationCanceledException) when (ct.IsCancellationRequested)
            {
                throw;
            }
            catch (Exception ex)
            {
                Console.Error.WriteLine($"[Sumika.QQ] plugin '{plugin.Name}' error: {ex.Message}");
            }
        }
    }
}
