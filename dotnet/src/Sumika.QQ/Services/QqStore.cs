using System.Text;
using System.Text.Json;
using Microsoft.Data.Sqlite;
using Sumika.Contracts;
using Sumika.LinkReader;
using Sumika.QQ.OneBot;

namespace Sumika.QQ.Services;

public sealed class QqStore : IDisposable
{
    private readonly object _lock = new();
    private readonly SqliteConnection _db;
    private QqHostConfig _config;

    public string DataDir { get; }
    public string ConfigPath { get; }
    public string DbPath { get; }

    public QqStore(string dataDir)
    {
        DataDir = Path.GetFullPath(dataDir);
        Directory.CreateDirectory(DataDir);
        ConfigPath = Path.Combine(DataDir, "config.json");
        DbPath = Path.Combine(DataDir, "chat.db");

        _db = new SqliteConnection($"Data Source={DbPath};Pooling=False");
        _db.Open();
        InitSchema();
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
            BackfillGroups = (incoming.BackfillGroups ?? []).Where(g => g > 0).Distinct().ToList(),
            LinkCacheTtlSec = Math.Clamp(incoming.LinkCacheTtlSec, 0, 3600),
            MediaCacheTtlSec = Math.Clamp(incoming.MediaCacheTtlSec, 10, 3600),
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

    public bool AppendMessage(OneBotMessageEvent ev)
    {
        lock (_lock)
        {
            using var cmd = _db.CreateCommand();
            cmd.CommandText = """
                INSERT OR IGNORE INTO messages (
                    event_id, conversation_key, message_type, group_id, user_id, self_id,
                    message_id, sender_name, plain_text, image_urls_json, urls_json,
                    occurred_at_ms, received_at_ms, is_backfill
                ) VALUES (
                    $event_id, $conv, $type, $gid, $uid, $sid,
                    $mid, $sender, $text, $imgs, $urls,
                    $occ, $recv, $bf
                );
                """;
            cmd.Parameters.AddWithValue("$event_id", ev.EventId);
            cmd.Parameters.AddWithValue("$conv", ev.ConversationKey);
            cmd.Parameters.AddWithValue("$type", ev.MessageType);
            cmd.Parameters.AddWithValue("$gid", ev.GroupId.HasValue ? ev.GroupId.Value : DBNull.Value);
            cmd.Parameters.AddWithValue("$uid", ev.UserId);
            cmd.Parameters.AddWithValue("$sid", ev.SelfId);
            cmd.Parameters.AddWithValue("$mid", ev.MessageId);
            cmd.Parameters.AddWithValue("$sender", ev.SenderName);
            cmd.Parameters.AddWithValue("$text", ev.PlainText);
            cmd.Parameters.AddWithValue("$imgs", JsonSerializer.Serialize(ev.ImageUrls, SumikaJson.Options));
            cmd.Parameters.AddWithValue("$urls", JsonSerializer.Serialize(ev.Urls, SumikaJson.Options));
            cmd.Parameters.AddWithValue("$occ", ev.OccurredAtMs > 0 ? ev.OccurredAtMs : ev.ReceivedAtMs);
            cmd.Parameters.AddWithValue("$recv", ev.ReceivedAtMs);
            cmd.Parameters.AddWithValue("$bf", ev.IsBackfill ? 1 : 0);
            return cmd.ExecuteNonQuery() > 0;
        }
    }

    public int AppendMessagesBatch(IEnumerable<OneBotMessageEvent> items)
    {
        int inserted = 0;
        lock (_lock)
        {
            using var tx = _db.BeginTransaction();
            foreach (var ev in items)
            {
                using var cmd = _db.CreateCommand();
                cmd.Transaction = tx;
                cmd.CommandText = """
                    INSERT OR IGNORE INTO messages (
                        event_id, conversation_key, message_type, group_id, user_id, self_id,
                        message_id, sender_name, plain_text, image_urls_json, urls_json,
                        occurred_at_ms, received_at_ms, is_backfill
                    ) VALUES (
                        $event_id, $conv, $type, $gid, $uid, $sid,
                        $mid, $sender, $text, $imgs, $urls,
                        $occ, $recv, $bf
                    );
                    """;
                cmd.Parameters.AddWithValue("$event_id", ev.EventId);
                cmd.Parameters.AddWithValue("$conv", ev.ConversationKey);
                cmd.Parameters.AddWithValue("$type", ev.MessageType);
                cmd.Parameters.AddWithValue("$gid", ev.GroupId.HasValue ? ev.GroupId.Value : DBNull.Value);
                cmd.Parameters.AddWithValue("$uid", ev.UserId);
                cmd.Parameters.AddWithValue("$sid", ev.SelfId);
                cmd.Parameters.AddWithValue("$mid", ev.MessageId);
                cmd.Parameters.AddWithValue("$sender", ev.SenderName);
                cmd.Parameters.AddWithValue("$text", ev.PlainText);
                cmd.Parameters.AddWithValue("$imgs", JsonSerializer.Serialize(ev.ImageUrls, SumikaJson.Options));
                cmd.Parameters.AddWithValue("$urls", JsonSerializer.Serialize(ev.Urls, SumikaJson.Options));
                cmd.Parameters.AddWithValue("$occ", ev.OccurredAtMs > 0 ? ev.OccurredAtMs : ev.ReceivedAtMs);
                cmd.Parameters.AddWithValue("$recv", ev.ReceivedAtMs);
                cmd.Parameters.AddWithValue("$bf", ev.IsBackfill ? 1 : 0);
                inserted += cmd.ExecuteNonQuery();
            }
            tx.Commit();
        }
        return inserted;
    }

    public long? GetLastMessageId(string conversationKey)
    {
        lock (_lock)
        {
            using var cmd = _db.CreateCommand();
            cmd.CommandText = """
                SELECT message_id FROM messages
                WHERE conversation_key = $conv AND message_id != 0
                ORDER BY occurred_at_ms DESC, seq DESC
                LIMIT 1;
                """;
            cmd.Parameters.AddWithValue("$conv", conversationKey);
            object? val = cmd.ExecuteScalar();
            return val is long id ? id : null;
        }
    }

    public List<long> GetKnownGroupIds()
    {
        lock (_lock)
        {
            using var cmd = _db.CreateCommand();
            cmd.CommandText = "SELECT DISTINCT group_id FROM messages WHERE group_id IS NOT NULL AND group_id > 0;";
            using var reader = cmd.ExecuteReader();
            var list = new List<long>();
            while (reader.Read())
            {
                list.Add(reader.GetInt64(0));
            }
            return list;
        }
    }

    public List<OneBotMessageEvent> GetRecentMessages(int limit = 50) =>
        QueryMessages(conversationKey: null, keyword: null, beforeSeq: null, limit: limit);

    public List<OneBotMessageEvent> QueryMessages(string? conversationKey, string? keyword, long? beforeSeq, int limit = 50)
    {
        lock (_lock)
        {
            var where = new List<string>();
            using var cmd = _db.CreateCommand();
            if (!string.IsNullOrWhiteSpace(conversationKey))
            {
                where.Add("conversation_key = $conv");
                cmd.Parameters.AddWithValue("$conv", conversationKey.Trim());
            }
            if (!string.IsNullOrWhiteSpace(keyword))
            {
                where.Add("(plain_text LIKE $kw OR sender_name LIKE $kw)");
                cmd.Parameters.AddWithValue("$kw", $"%{keyword.Trim()}%");
            }
            if (beforeSeq.HasValue && beforeSeq.Value > 0)
            {
                where.Add("seq < $before");
                cmd.Parameters.AddWithValue("$before", beforeSeq.Value);
            }

            string whereSql = where.Count > 0 ? "WHERE " + string.Join(" AND ", where) : "";
            cmd.CommandText = $"""
                SELECT seq, event_id, message_id, self_id, user_id, group_id, message_type,
                       sender_name, plain_text, image_urls_json, urls_json,
                       occurred_at_ms, received_at_ms, is_backfill
                FROM messages
                {whereSql}
                ORDER BY seq DESC
                LIMIT $limit;
                """;
            cmd.Parameters.AddWithValue("$limit", Math.Clamp(limit, 1, 200));

            using var r = cmd.ExecuteReader();
            var items = new List<OneBotMessageEvent>();
            while (r.Read())
            {
                items.Add(new OneBotMessageEvent
                {
                    Seq = r.GetInt64(0),
                    EventId = r.GetString(1),
                    MessageId = r.GetInt64(2),
                    SelfId = r.GetInt64(3),
                    UserId = r.GetInt64(4),
                    GroupId = r.IsDBNull(5) ? null : r.GetInt64(5),
                    MessageType = r.GetString(6),
                    SenderName = r.GetString(7),
                    PlainText = r.GetString(8),
                    ImageUrls = JsonSerializer.Deserialize<List<string>>(r.GetString(9), SumikaJson.Options) ?? [],
                    Urls = JsonSerializer.Deserialize<List<string>>(r.GetString(10), SumikaJson.Options) ?? [],
                    OccurredAtMs = r.GetInt64(11),
                    ReceivedAtMs = r.GetInt64(12),
                    IsBackfill = r.GetInt32(13) != 0,
                });
            }
            return items;
        }
    }

    public List<ConversationSummary> ListConversations()
    {
        lock (_lock)
        {
            using var cmd = _db.CreateCommand();
            cmd.CommandText = """
                SELECT m.conversation_key, m.message_type, m.group_id, m.message_id, m.occurred_at_ms, m.plain_text, c.cnt
                FROM messages m
                INNER JOIN (
                    SELECT conversation_key, MAX(seq) AS max_seq, COUNT(*) AS cnt
                    FROM messages
                    GROUP BY conversation_key
                ) c ON m.conversation_key = c.conversation_key AND m.seq = c.max_seq
                ORDER BY m.occurred_at_ms DESC;
                """;
            using var r = cmd.ExecuteReader();
            var list = new List<ConversationSummary>();
            while (r.Read())
            {
                string preview = r.GetString(5);
                if (preview.Length > 80) preview = preview[..80] + "…";
                list.Add(new ConversationSummary
                {
                    ConversationKey = r.GetString(0),
                    MessageType = r.GetString(1),
                    GroupId = r.IsDBNull(2) ? null : r.GetInt64(2),
                    LastMessageId = r.GetInt64(3),
                    LastOccurredAtMs = r.GetInt64(4),
                    LastPreview = preview,
                    MessageCount = r.GetInt32(6),
                });
            }
            return list;
        }
    }

    public void AppendLinkResult(LinkParseRecord rec)
    {
        lock (_lock)
        {
            using var cmd = _db.CreateCommand();
            cmd.CommandText = """
                INSERT INTO link_results (
                    id, conversation_key, source_message_id, source_user_id,
                    result_json, replied, reply_decision, recorded_at_ms
                ) VALUES (
                    $id, $conv, $mid, $uid,
                    $json, $replied, $decision, $at
                );
                """;
            cmd.Parameters.AddWithValue("$id", rec.Id);
            cmd.Parameters.AddWithValue("$conv", rec.ConversationKey);
            cmd.Parameters.AddWithValue("$mid", rec.SourceMessageId);
            cmd.Parameters.AddWithValue("$uid", rec.SourceUserId);
            cmd.Parameters.AddWithValue("$json", JsonSerializer.Serialize(rec.Result, SumikaJson.Options));
            cmd.Parameters.AddWithValue("$replied", rec.Replied ? 1 : 0);
            cmd.Parameters.AddWithValue("$decision", rec.ReplyDecision);
            cmd.Parameters.AddWithValue("$at", rec.RecordedAtMs);
            cmd.ExecuteNonQuery();
        }
    }

    public List<LinkParseRecord> GetRecentLinks(int limit = 50)
    {
        lock (_lock)
        {
            using var cmd = _db.CreateCommand();
            cmd.CommandText = """
                SELECT id, conversation_key, source_message_id, source_user_id,
                       result_json, replied, reply_decision, recorded_at_ms
                FROM link_results
                ORDER BY rowid DESC
                LIMIT $limit;
                """;
            cmd.Parameters.AddWithValue("$limit", Math.Clamp(limit, 1, 200));
            using var r = cmd.ExecuteReader();
            var list = new List<LinkParseRecord>();
            while (r.Read())
            {
                list.Add(new LinkParseRecord
                {
                    Id = r.GetString(0),
                    ConversationKey = r.GetString(1),
                    SourceMessageId = r.GetInt64(2),
                    SourceUserId = r.GetInt64(3),
                    Result = JsonSerializer.Deserialize<LinkParseResult>(r.GetString(4), SumikaJson.Options) ?? new(),
                    Replied = r.GetInt32(5) != 0,
                    ReplyDecision = r.GetString(6),
                    RecordedAtMs = r.GetInt64(7),
                });
            }
            return list;
        }
    }

    public void RecordBackfill(BackfillReport report)
    {
        lock (_lock)
        {
            using var cmd = _db.CreateCommand();
            cmd.CommandText = """
                INSERT INTO backfill_runs (
                    conversation_key, anchor_message_id, fetched_count, inserted_count,
                    reached_latest, error, finished_at_ms
                ) VALUES ($conv, $anchor, $fetched, $inserted, $reached, $err, $at);
                """;
            cmd.Parameters.AddWithValue("$conv", report.ConversationKey);
            cmd.Parameters.AddWithValue("$anchor", report.AnchorMessageId.HasValue ? report.AnchorMessageId.Value : DBNull.Value);
            cmd.Parameters.AddWithValue("$fetched", report.FetchedCount);
            cmd.Parameters.AddWithValue("$inserted", report.InsertedCount);
            cmd.Parameters.AddWithValue("$reached", report.ReachedLatest ? 1 : 0);
            cmd.Parameters.AddWithValue("$err", report.Error ?? "");
            cmd.Parameters.AddWithValue("$at", report.FinishedAtMs);
            cmd.ExecuteNonQuery();
        }
    }

    private void InitSchema()
    {
        using var cmd = _db.CreateCommand();
        cmd.CommandText = """
            PRAGMA journal_mode=WAL;
            PRAGMA synchronous=NORMAL;
            PRAGMA busy_timeout=5000;

            CREATE TABLE IF NOT EXISTS messages (
                seq INTEGER PRIMARY KEY AUTOINCREMENT,
                event_id TEXT NOT NULL,
                conversation_key TEXT NOT NULL,
                message_type TEXT NOT NULL,
                group_id INTEGER NULL,
                user_id INTEGER NOT NULL,
                self_id INTEGER NOT NULL,
                message_id INTEGER NOT NULL,
                sender_name TEXT NOT NULL,
                plain_text TEXT NOT NULL,
                image_urls_json TEXT NOT NULL,
                urls_json TEXT NOT NULL,
                occurred_at_ms INTEGER NOT NULL,
                received_at_ms INTEGER NOT NULL,
                is_backfill INTEGER NOT NULL DEFAULT 0,
                UNIQUE(conversation_key, message_id)
            );
            CREATE INDEX IF NOT EXISTS idx_messages_conv_time ON messages(conversation_key, occurred_at_ms DESC, seq DESC);

            CREATE TABLE IF NOT EXISTS link_results (
                id TEXT PRIMARY KEY,
                conversation_key TEXT NOT NULL,
                source_message_id INTEGER NOT NULL,
                source_user_id INTEGER NOT NULL,
                result_json TEXT NOT NULL,
                replied INTEGER NOT NULL,
                reply_decision TEXT NOT NULL,
                recorded_at_ms INTEGER NOT NULL
            );

            CREATE TABLE IF NOT EXISTS backfill_runs (
                id INTEGER PRIMARY KEY AUTOINCREMENT,
                conversation_key TEXT NOT NULL,
                anchor_message_id INTEGER NULL,
                fetched_count INTEGER NOT NULL,
                inserted_count INTEGER NOT NULL,
                reached_latest INTEGER NOT NULL,
                error TEXT NOT NULL,
                finished_at_ms INTEGER NOT NULL
            );
            """;
        cmd.ExecuteNonQuery();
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

    public void Dispose()
    {
        lock (_lock)
        {
            _db.Dispose();
        }
    }
}
