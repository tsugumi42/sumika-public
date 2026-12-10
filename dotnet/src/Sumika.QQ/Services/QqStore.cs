using System.Text;
using System.Text.Json;
using Sumika.Contracts;
using Sumika.QQ.OneBot;

namespace Sumika.QQ.Services;

public sealed class QqStore
{
    private readonly object _lock = new();
    private readonly Queue<OneBotMessageEvent> _messages = new();
    private readonly Queue<LinkParseRecord> _links = new();
    private readonly int _maxMemoryItems;
    private QqHostConfig _config;

    public string DataDir { get; }
    public string ConfigPath { get; }
    public string HistoryPath { get; }
    public string LinksPath { get; }

    public QqStore(string dataDir, int maxMemoryItems = 300)
    {
        DataDir = Path.GetFullPath(dataDir);
        Directory.CreateDirectory(DataDir);
        ConfigPath = Path.Combine(DataDir, "config.json");
        HistoryPath = Path.Combine(DataDir, "history.jsonl");
        LinksPath = Path.Combine(DataDir, "links.jsonl");
        _maxMemoryItems = Math.Max(50, maxMemoryItems);
        _config = LoadOrCreateConfig();
    }

    public QqHostConfig GetConfig()
    {
        lock (_lock)
        {
            return _config;
        }
    }

    public QqHostConfig SaveConfig(QqHostConfig incoming)
    {
        var normalized = incoming with
        {
            OneBotWsUrl = string.IsNullOrWhiteSpace(incoming.OneBotWsUrl) ? "ws://127.0.0.1:3001" : incoming.OneBotWsUrl.Trim(),
            AccessToken = (incoming.AccessToken ?? "").Trim(),
            OwnerUin = (incoming.OwnerUin ?? "").Trim(),
            AllowedGroups = (incoming.AllowedGroups ?? []).Where(g => g > 0).Distinct().ToList(),
            LinkCacheTtlSec = Math.Clamp(incoming.LinkCacheTtlSec, 0, 3600),
            LinkCooldownSec = Math.Clamp(incoming.LinkCooldownSec, 0, 3600),
            ProxyUrl = (incoming.ProxyUrl ?? "").Trim(),
        };

        lock (_lock)
        {
            _config = normalized;
            WriteAtomicJson(ConfigPath, normalized);
        }
        return normalized;
    }

    public void AppendMessage(OneBotMessageEvent ev)
    {
        lock (_lock)
        {
            _messages.Enqueue(ev);
            while (_messages.Count > _maxMemoryItems) _messages.Dequeue();
            AppendJsonLine(HistoryPath, ev);
        }
    }

    public void AppendLinkResult(LinkParseRecord rec)
    {
        lock (_lock)
        {
            _links.Enqueue(rec);
            while (_links.Count > _maxMemoryItems) _links.Dequeue();
            AppendJsonLine(LinksPath, rec);
        }
    }

    public List<OneBotMessageEvent> GetRecentMessages(int limit = 50)
    {
        lock (_lock)
        {
            return _messages.TakeLast(Math.Clamp(limit, 1, _maxMemoryItems)).Reverse().ToList();
        }
    }

    public List<LinkParseRecord> GetRecentLinks(int limit = 50)
    {
        lock (_lock)
        {
            return _links.TakeLast(Math.Clamp(limit, 1, _maxMemoryItems)).Reverse().ToList();
        }
    }

    private QqHostConfig LoadOrCreateConfig()
    {
        if (!File.Exists(ConfigPath))
        {
            var def = new QqHostConfig();
            WriteAtomicJson(ConfigPath, def);
            return def;
        }
        try
        {
            string raw = File.ReadAllText(ConfigPath);
            return JsonSerializer.Deserialize<QqHostConfig>(raw, SumikaJson.Options) ?? new QqHostConfig();
        }
        catch
        {
            return new QqHostConfig();
        }
    }

    private static void WriteAtomicJson<T>(string path, T value)
    {
        string tmp = $"{path}.{Guid.NewGuid():N}.tmp";
        string json = JsonSerializer.Serialize(value, SumikaJson.IndentedOptions) + "\n";
        File.WriteAllText(tmp, json, new UTF8Encoding(false));
        File.Move(tmp, path, overwrite: true);
    }

    private static void AppendJsonLine<T>(string path, T value)
    {
        try
        {
            string line = JsonSerializer.Serialize(value, SumikaJson.Options) + "\n";
            File.AppendAllText(path, line, new UTF8Encoding(false));
        }
        catch
        {
            // Keep runtime resilient on transient file IO errors.
        }
    }
}
