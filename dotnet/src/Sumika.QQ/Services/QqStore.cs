using System.IO.Compression;
using System.Text;
using System.Text.Json;
using Microsoft.Data.Sqlite;
using Sumika.Contracts;
using Sumika.LinkReader;
using Sumika.QQ.OneBot;

namespace Sumika.QQ.Services;

public sealed record QqStorageStats(
    long DbBytes,
    long WalBytes,
    long MessageCount,
    long ConversationCount,
    long LinkResultCount,
    int SchemaVersion);

public sealed record QqArchiveReport(
    int ArchivedCount,
    string? ArchivePath,
    long ArchiveBytes,
    long CutoffMs);

public sealed class QqStore : IDisposable
{
    private const int CurrentSchemaVersion = 2;
    private const int CodecPlainJson = 0;
    private const int CodecBrotliJson = 1;

    private readonly object _lock = new();
    private readonly SqliteConnection _db;
    private readonly Dictionary<string, long> _convIdCache = new(StringComparer.Ordinal);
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
            long convId = GetOrCreateConversationIdLocked(ev.ConversationKey, ev.MessageType, ev.GroupId);
            using var cmd = _db.CreateCommand();
            cmd.CommandText = """
                INSERT OR IGNORE INTO messages (
                    conv_id, user_id, self_id, message_id, sender_name,
                    plain_text, image_urls_json, urls_json, occurred_at_ms, is_backfill
                ) VALUES (
                    $cid, $uid, $sid, $mid, $sender,
                    $text, $imgs, $urls, $occ, $bf
                );
                """;
            BindMessageParams(cmd, convId, ev);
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
                long convId = GetOrCreateConversationIdLocked(ev.ConversationKey, ev.MessageType, ev.GroupId, tx);
                using var cmd = _db.CreateCommand();
                cmd.Transaction = tx;
                cmd.CommandText = """
                    INSERT OR IGNORE INTO messages (
                        conv_id, user_id, self_id, message_id, sender_name,
                        plain_text, image_urls_json, urls_json, occurred_at_ms, is_backfill
                    ) VALUES (
                        $cid, $uid, $sid, $mid, $sender,
                        $text, $imgs, $urls, $occ, $bf
                    );
                    """;
                BindMessageParams(cmd, convId, ev);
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
                SELECT m.message_id
                FROM messages m
                INNER JOIN conversations c ON c.id = m.conv_id
                WHERE c.key = $conv AND m.message_id != 0
                ORDER BY m.occurred_at_ms DESC, m.seq DESC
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
            cmd.CommandText = "SELECT DISTINCT group_id FROM conversations WHERE group_id IS NOT NULL AND group_id > 0;";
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
                where.Add("c.key = $conv");
                cmd.Parameters.AddWithValue("$conv", conversationKey.Trim());
            }
            if (!string.IsNullOrWhiteSpace(keyword))
            {
                where.Add("(m.plain_text LIKE $kw OR m.sender_name LIKE $kw)");
                cmd.Parameters.AddWithValue("$kw", $"%{keyword.Trim()}%");
            }
            if (beforeSeq.HasValue && beforeSeq.Value > 0)
            {
                where.Add("m.seq < $before");
                cmd.Parameters.AddWithValue("$before", beforeSeq.Value);
            }

            string whereSql = where.Count > 0 ? "WHERE " + string.Join(" AND ", where) : "";
            cmd.CommandText = $"""
                SELECT m.seq, m.message_id, m.self_id, m.user_id, c.group_id, c.message_type,
                       m.sender_name, m.plain_text, m.image_urls_json, m.urls_json,
                       m.occurred_at_ms, m.is_backfill
                FROM messages m
                INNER JOIN conversations c ON c.id = m.conv_id
                {whereSql}
                ORDER BY m.seq DESC
                LIMIT $limit;
                """;
            cmd.Parameters.AddWithValue("$limit", Math.Clamp(limit, 1, 200));

            using var r = cmd.ExecuteReader();
            var items = new List<OneBotMessageEvent>();
            while (r.Read())
            {
                long mid = r.GetInt64(1);
                long occ = r.GetInt64(10);
                items.Add(new OneBotMessageEvent
                {
                    Seq = r.GetInt64(0),
                    EventId = $"ob:{mid}",
                    MessageId = mid,
                    SelfId = r.GetInt64(2),
                    UserId = r.GetInt64(3),
                    GroupId = r.IsDBNull(4) ? null : r.GetInt64(4),
                    MessageType = r.GetInt32(5) == 1 ? "group" : "private",
                    SenderName = r.GetString(6),
                    PlainText = r.GetString(7),
                    ImageUrls = DeserializeStringList(r.IsDBNull(8) ? null : r.GetString(8)),
                    Urls = DeserializeStringList(r.IsDBNull(9) ? null : r.GetString(9)),
                    OccurredAtMs = occ,
                    ReceivedAtMs = occ,
                    IsBackfill = r.GetInt32(11) != 0,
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
                SELECT c.key, c.message_type, c.group_id, m.message_id, m.occurred_at_ms, m.plain_text, agg.cnt
                FROM conversations c
                INNER JOIN (
                    SELECT conv_id, MAX(seq) AS max_seq, COUNT(*) AS cnt
                    FROM messages
                    GROUP BY conv_id
                ) agg ON agg.conv_id = c.id
                INNER JOIN messages m ON m.seq = agg.max_seq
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
                    MessageType = r.GetInt32(1) == 1 ? "group" : "private",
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
            var (codec, blob) = EncodeLinkResult(rec.Result);
            using var cmd = _db.CreateCommand();
            cmd.CommandText = """
                INSERT INTO link_results (
                    id, conversation_key, source_message_id, source_user_id,
                    result_codec, result_blob, replied, reply_decision, recorded_at_ms
                ) VALUES (
                    $id, $conv, $mid, $uid,
                    $codec, $blob, $replied, $decision, $at
                );
                """;
            cmd.Parameters.AddWithValue("$id", rec.Id);
            cmd.Parameters.AddWithValue("$conv", rec.ConversationKey);
            cmd.Parameters.AddWithValue("$mid", rec.SourceMessageId);
            cmd.Parameters.AddWithValue("$uid", rec.SourceUserId);
            cmd.Parameters.AddWithValue("$codec", codec);
            cmd.Parameters.AddWithValue("$blob", blob);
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
                       result_codec, result_blob, replied, reply_decision, recorded_at_ms
                FROM link_results
                ORDER BY rowid DESC
                LIMIT $limit;
                """;
            cmd.Parameters.AddWithValue("$limit", Math.Clamp(limit, 1, 200));
            using var r = cmd.ExecuteReader();
            var list = new List<LinkParseRecord>();
            while (r.Read())
            {
                int codec = r.GetInt32(4);
                byte[] blob = (byte[])r.GetValue(5);
                list.Add(new LinkParseRecord
                {
                    Id = r.GetString(0),
                    ConversationKey = r.GetString(1),
                    SourceMessageId = r.GetInt64(2),
                    SourceUserId = r.GetInt64(3),
                    Result = DecodeLinkResult(codec, blob),
                    Replied = r.GetInt32(6) != 0,
                    ReplyDecision = r.GetString(7),
                    RecordedAtMs = r.GetInt64(8),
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

    public QqStorageStats GetStorageStats()
    {
        lock (_lock)
        {
            long msgCount = ExecuteCountLocked("SELECT COUNT(*) FROM messages;");
            long convCount = ExecuteCountLocked("SELECT COUNT(*) FROM conversations;");
            long linkCount = ExecuteCountLocked("SELECT COUNT(*) FROM link_results;");
            long dbBytes = File.Exists(DbPath) ? new FileInfo(DbPath).Length : 0;
            string walPath = DbPath + "-wal";
            long walBytes = File.Exists(walPath) ? new FileInfo(walPath).Length : 0;
            return new QqStorageStats(dbBytes, walBytes, msgCount, convCount, linkCount, CurrentSchemaVersion);
        }
    }

    public QqStorageStats Compact(bool fullVacuum = false)
    {
        lock (_lock)
        {
            using var cmd = _db.CreateCommand();
            cmd.CommandText = fullVacuum
                ? "PRAGMA wal_checkpoint(TRUNCATE); VACUUM; PRAGMA wal_checkpoint(TRUNCATE);"
                : "PRAGMA wal_checkpoint(TRUNCATE); PRAGMA incremental_vacuum;";
            cmd.ExecuteNonQuery();
            return GetStorageStats();
        }
    }

    public QqArchiveReport ArchiveOldMessages(int keepDays, string? archiveDir = null)
    {
        int clampedDays = Math.Clamp(keepDays, 1, 3650);
        long cutoffMs = DateTimeOffset.UtcNow.AddDays(-clampedDays).ToUnixTimeMilliseconds();
        string outDir = string.IsNullOrWhiteSpace(archiveDir) ? Path.Combine(DataDir, "archives") : Path.GetFullPath(archiveDir);

        lock (_lock)
        {
            var rows = new List<OneBotMessageEvent>();
            using (var q = _db.CreateCommand())
            {
                q.CommandText = """
                    SELECT m.seq, m.message_id, m.self_id, m.user_id, c.group_id, c.message_type,
                           m.sender_name, m.plain_text, m.image_urls_json, m.urls_json,
                           m.occurred_at_ms, m.is_backfill
                    FROM messages m
                    INNER JOIN conversations c ON c.id = m.conv_id
                    WHERE m.occurred_at_ms < $cutoff
                    ORDER BY m.occurred_at_ms ASC, m.seq ASC;
                    """;
                q.Parameters.AddWithValue("$cutoff", cutoffMs);
                using var r = q.ExecuteReader();
                while (r.Read())
                {
                    long mid = r.GetInt64(1);
                    long occ = r.GetInt64(10);
                    rows.Add(new OneBotMessageEvent
                    {
                        Seq = r.GetInt64(0),
                        EventId = $"ob:{mid}",
                        MessageId = mid,
                        SelfId = r.GetInt64(2),
                        UserId = r.GetInt64(3),
                        GroupId = r.IsDBNull(4) ? null : r.GetInt64(4),
                        MessageType = r.GetInt32(5) == 1 ? "group" : "private",
                        SenderName = r.GetString(6),
                        PlainText = r.GetString(7),
                        ImageUrls = DeserializeStringList(r.IsDBNull(8) ? null : r.GetString(8)),
                        Urls = DeserializeStringList(r.IsDBNull(9) ? null : r.GetString(9)),
                        OccurredAtMs = occ,
                        ReceivedAtMs = occ,
                        IsBackfill = r.GetInt32(11) != 0,
                    });
                }
            }

            if (rows.Count == 0)
            {
                return new QqArchiveReport(0, null, 0, cutoffMs);
            }

            Directory.CreateDirectory(outDir);
            string fileName = $"messages-before-{DateTimeOffset.FromUnixTimeMilliseconds(cutoffMs):yyyyMMdd-HHmmss}-{Guid.NewGuid().ToString("N")[..6]}.jsonl.br";
            string finalPath = Path.Combine(outDir, fileName);
            string tmpPath = finalPath + ".tmp";

            using (var fs = File.Create(tmpPath))
            using (var brotli = new BrotliStream(fs, CompressionLevel.Optimal, leaveOpen: false))
            using (var writer = new StreamWriter(brotli, new UTF8Encoding(false)))
            {
                foreach (var row in rows)
                {
                    writer.WriteLine(JsonSerializer.Serialize(row, SumikaJson.Options));
                }
            }
            File.Move(tmpPath, finalPath, overwrite: true);

            using (var tx = _db.BeginTransaction())
            {
                using var del = _db.CreateCommand();
                del.Transaction = tx;
                del.CommandText = "DELETE FROM messages WHERE occurred_at_ms < $cutoff;";
                del.Parameters.AddWithValue("$cutoff", cutoffMs);
                del.ExecuteNonQuery();
                tx.Commit();
            }

            using (var comp = _db.CreateCommand())
            {
                comp.CommandText = "PRAGMA wal_checkpoint(TRUNCATE); PRAGMA incremental_vacuum;";
                comp.ExecuteNonQuery();
            }

            long archiveBytes = new FileInfo(finalPath).Length;
            return new QqArchiveReport(rows.Count, finalPath, archiveBytes, cutoffMs);
        }
    }

    private void InitSchema()
    {
        using (var pragma = _db.CreateCommand())
        {
            pragma.CommandText = """
                PRAGMA auto_vacuum=INCREMENTAL;
                PRAGMA journal_mode=WAL;
                PRAGMA synchronous=NORMAL;
                PRAGMA busy_timeout=5000;
                """;
            pragma.ExecuteNonQuery();
        }

        if (TableHasColumn("messages", "conversation_key"))
        {
            MigrateV1ToV2();
            return;
        }

        using var cmd = _db.CreateCommand();
        cmd.CommandText = """
            CREATE TABLE IF NOT EXISTS conversations (
                id INTEGER PRIMARY KEY AUTOINCREMENT,
                key TEXT NOT NULL UNIQUE,
                message_type INTEGER NOT NULL,
                group_id INTEGER NULL
            );

            CREATE TABLE IF NOT EXISTS messages (
                seq INTEGER PRIMARY KEY AUTOINCREMENT,
                conv_id INTEGER NOT NULL,
                user_id INTEGER NOT NULL,
                self_id INTEGER NOT NULL,
                message_id INTEGER NOT NULL,
                sender_name TEXT NOT NULL,
                plain_text TEXT NOT NULL,
                image_urls_json TEXT NULL,
                urls_json TEXT NULL,
                occurred_at_ms INTEGER NOT NULL,
                is_backfill INTEGER NOT NULL DEFAULT 0,
                UNIQUE(conv_id, message_id)
            );
            CREATE INDEX IF NOT EXISTS idx_messages_conv_time ON messages(conv_id, occurred_at_ms DESC, seq DESC);

            CREATE TABLE IF NOT EXISTS link_results (
                id TEXT PRIMARY KEY,
                conversation_key TEXT NOT NULL,
                source_message_id INTEGER NOT NULL,
                source_user_id INTEGER NOT NULL,
                result_codec INTEGER NOT NULL DEFAULT 1,
                result_blob BLOB NOT NULL,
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

            PRAGMA user_version=2;
            """;
        cmd.ExecuteNonQuery();
    }

    private void MigrateV1ToV2()
    {
        using var tx = _db.BeginTransaction();

        using (var create = _db.CreateCommand())
        {
            create.Transaction = tx;
            create.CommandText = """
                CREATE TABLE IF NOT EXISTS conversations (
                    id INTEGER PRIMARY KEY AUTOINCREMENT,
                    key TEXT NOT NULL UNIQUE,
                    message_type INTEGER NOT NULL,
                    group_id INTEGER NULL
                );

                CREATE TABLE messages_v2 (
                    seq INTEGER PRIMARY KEY AUTOINCREMENT,
                    conv_id INTEGER NOT NULL,
                    user_id INTEGER NOT NULL,
                    self_id INTEGER NOT NULL,
                    message_id INTEGER NOT NULL,
                    sender_name TEXT NOT NULL,
                    plain_text TEXT NOT NULL,
                    image_urls_json TEXT NULL,
                    urls_json TEXT NULL,
                    occurred_at_ms INTEGER NOT NULL,
                    is_backfill INTEGER NOT NULL DEFAULT 0,
                    UNIQUE(conv_id, message_id)
                );

                INSERT OR IGNORE INTO conversations (key, message_type, group_id)
                SELECT DISTINCT
                    conversation_key,
                    CASE WHEN message_type = 'group' THEN 1 ELSE 2 END,
                    group_id
                FROM messages;

                INSERT OR IGNORE INTO messages_v2 (
                    seq, conv_id, user_id, self_id, message_id, sender_name,
                    plain_text, image_urls_json, urls_json, occurred_at_ms, is_backfill
                )
                SELECT
                    m.seq,
                    c.id,
                    m.user_id,
                    m.self_id,
                    m.message_id,
                    m.sender_name,
                    m.plain_text,
                    CASE WHEN m.image_urls_json IN ('', '[]') THEN NULL ELSE m.image_urls_json END,
                    CASE WHEN m.urls_json IN ('', '[]') THEN NULL ELSE m.urls_json END,
                    m.occurred_at_ms,
                    m.is_backfill
                FROM messages m
                INNER JOIN conversations c ON c.key = m.conversation_key;

                DROP TABLE messages;
                ALTER TABLE messages_v2 RENAME TO messages;
                CREATE INDEX IF NOT EXISTS idx_messages_conv_time ON messages(conv_id, occurred_at_ms DESC, seq DESC);
                """;
            create.ExecuteNonQuery();
        }

        if (TableHasColumn("link_results", "result_json"))
        {
            var oldLinks = new List<(string Id, string Conv, long Mid, long Uid, string Json, int Replied, string Decision, long At)>();
            using (var sel = _db.CreateCommand())
            {
                sel.Transaction = tx;
                sel.CommandText = "SELECT id, conversation_key, source_message_id, source_user_id, result_json, replied, reply_decision, recorded_at_ms FROM link_results;";
                using var r = sel.ExecuteReader();
                while (r.Read())
                {
                    oldLinks.Add((r.GetString(0), r.GetString(1), r.GetInt64(2), r.GetInt64(3), r.GetString(4), r.GetInt32(5), r.GetString(6), r.GetInt64(7)));
                }
            }

            using (var recreate = _db.CreateCommand())
            {
                recreate.Transaction = tx;
                recreate.CommandText = """
                    DROP TABLE link_results;
                    CREATE TABLE link_results (
                        id TEXT PRIMARY KEY,
                        conversation_key TEXT NOT NULL,
                        source_message_id INTEGER NOT NULL,
                        source_user_id INTEGER NOT NULL,
                        result_codec INTEGER NOT NULL DEFAULT 1,
                        result_blob BLOB NOT NULL,
                        replied INTEGER NOT NULL,
                        reply_decision TEXT NOT NULL,
                        recorded_at_ms INTEGER NOT NULL
                    );
                    """;
                recreate.ExecuteNonQuery();
            }

            foreach (var item in oldLinks)
            {
                var parsed = JsonSerializer.Deserialize<LinkParseResult>(item.Json, SumikaJson.Options) ?? new LinkParseResult();
                var (codec, blob) = EncodeLinkResult(parsed);
                using var ins = _db.CreateCommand();
                ins.Transaction = tx;
                ins.CommandText = """
                    INSERT INTO link_results (
                        id, conversation_key, source_message_id, source_user_id,
                        result_codec, result_blob, replied, reply_decision, recorded_at_ms
                    ) VALUES ($id, $conv, $mid, $uid, $codec, $blob, $replied, $decision, $at);
                    """;
                ins.Parameters.AddWithValue("$id", item.Id);
                ins.Parameters.AddWithValue("$conv", item.Conv);
                ins.Parameters.AddWithValue("$mid", item.Mid);
                ins.Parameters.AddWithValue("$uid", item.Uid);
                ins.Parameters.AddWithValue("$codec", codec);
                ins.Parameters.AddWithValue("$blob", blob);
                ins.Parameters.AddWithValue("$replied", item.Replied);
                ins.Parameters.AddWithValue("$decision", item.Decision);
                ins.Parameters.AddWithValue("$at", item.At);
                ins.ExecuteNonQuery();
            }
        }

        using (var ver = _db.CreateCommand())
        {
            ver.Transaction = tx;
            ver.CommandText = "PRAGMA user_version=2;";
            ver.ExecuteNonQuery();
        }

        tx.Commit();

        using var chk = _db.CreateCommand();
        chk.CommandText = "PRAGMA wal_checkpoint(TRUNCATE);";
        chk.ExecuteNonQuery();
    }

    private bool TableHasColumn(string tableName, string columnName)
    {
        using var cmd = _db.CreateCommand();
        cmd.CommandText = $"PRAGMA table_info({tableName});";
        using var r = cmd.ExecuteReader();
        while (r.Read())
        {
            if (string.Equals(r.GetString(1), columnName, StringComparison.OrdinalIgnoreCase))
            {
                return true;
            }
        }
        return false;
    }

    private long GetOrCreateConversationIdLocked(string conversationKey, string messageType, long? groupId, SqliteTransaction? tx = null)
    {
        if (_convIdCache.TryGetValue(conversationKey, out long cachedId))
        {
            return cachedId;
        }

        int typeCode = string.Equals(messageType, "group", StringComparison.OrdinalIgnoreCase) ? 1 : 2;
        using (var ins = _db.CreateCommand())
        {
            ins.Transaction = tx;
            ins.CommandText = """
                INSERT OR IGNORE INTO conversations (key, message_type, group_id)
                VALUES ($key, $type, $gid);
                """;
            ins.Parameters.AddWithValue("$key", conversationKey);
            ins.Parameters.AddWithValue("$type", typeCode);
            ins.Parameters.AddWithValue("$gid", groupId.HasValue ? groupId.Value : DBNull.Value);
            ins.ExecuteNonQuery();
        }

        using (var sel = _db.CreateCommand())
        {
            sel.Transaction = tx;
            sel.CommandText = "SELECT id FROM conversations WHERE key = $key;";
            sel.Parameters.AddWithValue("$key", conversationKey);
            long id = (long)sel.ExecuteScalar()!;
            _convIdCache[conversationKey] = id;
            return id;
        }
    }

    private static void BindMessageParams(SqliteCommand cmd, long convId, OneBotMessageEvent ev)
    {
        cmd.Parameters.AddWithValue("$cid", convId);
        cmd.Parameters.AddWithValue("$uid", ev.UserId);
        cmd.Parameters.AddWithValue("$sid", ev.SelfId);
        cmd.Parameters.AddWithValue("$mid", ev.MessageId);
        cmd.Parameters.AddWithValue("$sender", ev.SenderName);
        cmd.Parameters.AddWithValue("$text", ev.PlainText);
        cmd.Parameters.AddWithValue("$imgs", ev.ImageUrls.Count > 0 ? JsonSerializer.Serialize(ev.ImageUrls, SumikaJson.Options) : DBNull.Value);
        cmd.Parameters.AddWithValue("$urls", ev.Urls.Count > 0 ? JsonSerializer.Serialize(ev.Urls, SumikaJson.Options) : DBNull.Value);
        cmd.Parameters.AddWithValue("$occ", ev.OccurredAtMs > 0 ? ev.OccurredAtMs : ev.ReceivedAtMs);
        cmd.Parameters.AddWithValue("$bf", ev.IsBackfill ? 1 : 0);
    }

    private static List<string> DeserializeStringList(string? json)
    {
        if (string.IsNullOrWhiteSpace(json)) return [];
        return JsonSerializer.Deserialize<List<string>>(json, SumikaJson.Options) ?? [];
    }

    private static (int Codec, byte[] Blob) EncodeLinkResult(LinkParseResult result)
    {
        byte[] raw = JsonSerializer.SerializeToUtf8Bytes(result, SumikaJson.Options);
        using var ms = new MemoryStream();
        using (var br = new BrotliStream(ms, CompressionLevel.Optimal, leaveOpen: true))
        {
            br.Write(raw, 0, raw.Length);
        }
        byte[] compressed = ms.ToArray();
        return compressed.Length < raw.Length
            ? (CodecBrotliJson, compressed)
            : (CodecPlainJson, raw);
    }

    private static LinkParseResult DecodeLinkResult(int codec, byte[] blob)
    {
        if (blob.Length == 0) return new LinkParseResult();
        if (codec == CodecBrotliJson)
        {
            using var input = new MemoryStream(blob);
            using var br = new BrotliStream(input, CompressionMode.Decompress);
            return JsonSerializer.Deserialize<LinkParseResult>(br, SumikaJson.Options) ?? new LinkParseResult();
        }
        return JsonSerializer.Deserialize<LinkParseResult>(blob, SumikaJson.Options) ?? new LinkParseResult();
    }

    private long ExecuteCountLocked(string sql)
    {
        using var cmd = _db.CreateCommand();
        cmd.CommandText = sql;
        return Convert.ToInt64(cmd.ExecuteScalar());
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
