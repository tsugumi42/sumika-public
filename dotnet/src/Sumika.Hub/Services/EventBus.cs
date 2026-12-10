using System.Collections.Concurrent;
using System.Text.Json;
using System.Threading.Channels;
using Sumika.Contracts;

namespace Sumika.Hub.Services;

public sealed class EventBus
{
    private const int MaxHistory = 500;
    private const int MaxAutoSourceHistory = 120;

    private readonly object _lock = new();
    private readonly Queue<BusEvent> _history = new();
    private readonly Queue<AutoSourceResultRecord> _autoSourceHistory = new();
    private readonly ConcurrentDictionary<long, Subscriber> _subscribers = new();
    private long _seq;
    private long _subId;

    private sealed record Subscriber(string? TopicPrefix, Channel<BusEvent> Channel);

    public BusEvent Publish<T>(string topic, string source, T payload)
    {
        JsonElement elem = payload is JsonElement je
            ? je.Clone()
            : JsonSerializer.SerializeToElement(payload, SumikaJson.Options);
        return PublishRaw(topic, source, elem);
    }

    public BusEvent PublishRaw(string topic, string source, JsonElement payload)
    {
        string cleanTopic = (topic ?? "").Trim();
        if (cleanTopic.Length == 0)
        {
            throw new ArgumentException("topic is required", nameof(topic));
        }
        string cleanSource = string.IsNullOrWhiteSpace(source) ? "hub" : source.Trim();
        long seq = Interlocked.Increment(ref _seq);
        var ev = new BusEvent(
            Seq: seq,
            Id: $"{seq}-{Guid.NewGuid().ToString("N")[..8]}",
            Topic: cleanTopic,
            Source: cleanSource,
            CreatedAtMs: DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
            Payload: payload.Clone());

        lock (_lock)
        {
            _history.Enqueue(ev);
            while (_history.Count > MaxHistory)
            {
                _history.Dequeue();
            }

            if (string.Equals(cleanTopic, BusTopics.AutoSourceResult, StringComparison.OrdinalIgnoreCase))
            {
                try
                {
                    var rec = ev.Payload.Deserialize<AutoSourceResultRecord>(SumikaJson.Options);
                    if (rec is not null)
                    {
                        _autoSourceHistory.Enqueue(rec);
                        while (_autoSourceHistory.Count > MaxAutoSourceHistory)
                        {
                            _autoSourceHistory.Dequeue();
                        }
                    }
                }
                catch
                {
                    // Ignore malformed external autosource payload in convenience ring buffer.
                }
            }
        }

        foreach (var (_, sub) in _subscribers)
        {
            if (MatchesTopic(cleanTopic, sub.TopicPrefix))
            {
                sub.Channel.Writer.TryWrite(ev);
            }
        }

        return ev;
    }

    public IReadOnlyList<BusEvent> GetRecent(string? topicPrefix = null, int limit = 100)
    {
        int cap = Math.Clamp(limit, 1, MaxHistory);
        lock (_lock)
        {
            return _history
                .Where(e => MatchesTopic(e.Topic, topicPrefix))
                .TakeLast(cap)
                .ToList();
        }
    }

    public IReadOnlyList<AutoSourceResultRecord> GetRecentAutoSourceResults(int limit = 60)
    {
        int cap = Math.Clamp(limit, 1, MaxAutoSourceHistory);
        lock (_lock)
        {
            return _autoSourceHistory.TakeLast(cap).Reverse().ToList();
        }
    }

    public IDisposable Subscribe(string? topicPrefix, out ChannelReader<BusEvent> reader)
    {
        string? normalized = string.IsNullOrWhiteSpace(topicPrefix) ? null : topicPrefix.Trim();
        var ch = Channel.CreateBounded<BusEvent>(new BoundedChannelOptions(256)
        {
            FullMode = BoundedChannelFullMode.DropOldest,
            SingleReader = true,
            SingleWriter = false,
        });
        long id = Interlocked.Increment(ref _subId);
        _subscribers[id] = new Subscriber(normalized, ch);
        reader = ch.Reader;
        return new Subscription(() =>
        {
            if (_subscribers.TryRemove(id, out var removed))
            {
                removed.Channel.Writer.TryComplete();
            }
        });
    }

    public static bool MatchesTopic(string topic, string? prefix)
    {
        if (string.IsNullOrWhiteSpace(prefix) || prefix == "*")
        {
            return true;
        }
        if (prefix.EndsWith('*'))
        {
            return topic.StartsWith(prefix[..^1], StringComparison.OrdinalIgnoreCase);
        }
        if (prefix.EndsWith('.'))
        {
            return topic.StartsWith(prefix, StringComparison.OrdinalIgnoreCase);
        }
        return string.Equals(topic, prefix, StringComparison.OrdinalIgnoreCase)
            || topic.StartsWith(prefix + ".", StringComparison.OrdinalIgnoreCase);
    }

    private sealed class Subscription(Action dispose) : IDisposable
    {
        private int _disposed;
        public void Dispose()
        {
            if (Interlocked.Exchange(ref _disposed, 1) == 0)
            {
                dispose();
            }
        }
    }
}
