using System.Text.Json;
using System.Text.Json.Serialization;

namespace Sumika.Contracts;

public static class SumikaJson
{
    public static readonly JsonSerializerOptions Options = new()
    {
        PropertyNamingPolicy = JsonNamingPolicy.CamelCase,
        PropertyNameCaseInsensitive = true,
        DefaultIgnoreCondition = JsonIgnoreCondition.WhenWritingNull,
        WriteIndented = false,
    };

    public static readonly JsonSerializerOptions IndentedOptions = new(Options)
    {
        WriteIndented = true,
    };
}

public static class BusTopics
{
    public const string NodeState = "node.state";
    public const string QqImageReady = "qq.image.ready";
    public const string AutoSourceResult = "autosource.result";
}

public sealed record BusEvent(
    long Seq,
    string Id,
    string Topic,
    string Source,
    long CreatedAtMs,
    JsonElement Payload);

public sealed record BusPublishRequest(
    string Topic,
    string Source,
    JsonElement Payload);

public sealed record QqImageEventPayload(
    string Conversation,
    string Title,
    string Scene,
    string EventId,
    long Seq,
    long CreatedAt,
    string ActorKind,
    string ActorId,
    string SenderName,
    string Text,
    string Hash,
    int Width,
    int Height,
    bool Animated,
    bool Sticker,
    string MediaUrl,
    string ThumbUrl);

public sealed record ExtReplyRequest(
    string Conversation,
    string Text,
    long SourceSeq = 0,
    string? QuoteEventId = null,
    string? DedupeKey = null,
    string? Source = null);

public sealed record ExtReplyResponse(
    bool Ok,
    string? Error = null,
    ExtReplyResultData? Result = null);

public sealed record ExtReplyResultData(
    bool Accepted,
    string Conversation,
    long SourceSeq,
    bool Quoted,
    string? DedupeKey);
