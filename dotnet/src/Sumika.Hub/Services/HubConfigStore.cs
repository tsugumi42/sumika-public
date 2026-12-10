using System.Text.Json;
using Sumika.Contracts;

namespace Sumika.Hub.Services;

public sealed class HubConfigStore
{
    private readonly object _ioLock = new();

    public string RepoRoot { get; }
    public string DataDir { get; }
    public string NodesFilePath { get; }
    public string AutoSourceFilePath { get; }
    public string SeenImagesFilePath { get; }
    public string HubBaseUrl { get; }

    public HubConfigStore(string hubBaseUrl, string? dataDirOverride = null, string? repoRootOverride = null)
    {
        HubBaseUrl = hubBaseUrl.TrimEnd('/');
        RepoRoot = !string.IsNullOrWhiteSpace(repoRootOverride)
            ? Path.GetFullPath(repoRootOverride)
            : DetectRepoRoot();

        DataDir = !string.IsNullOrWhiteSpace(dataDirOverride)
            ? Path.GetFullPath(dataDirOverride)
            : Path.Combine(RepoRoot, "data", "hub");

        Directory.CreateDirectory(DataDir);
        NodesFilePath = Path.Combine(DataDir, "nodes.json");
        AutoSourceFilePath = Path.Combine(DataDir, "autosource.json");
        SeenImagesFilePath = Path.Combine(DataDir, "qq-image-seen.json");
    }

    public NodesDocument LoadOrCreateNodes()
    {
        lock (_ioLock)
        {
            if (!File.Exists(NodesFilePath))
            {
                var def = CreateDefaultNodes();
                WriteAtomicJson(NodesFilePath, def);
                return def;
            }
            string raw = File.ReadAllText(NodesFilePath);
            var parsed = JsonSerializer.Deserialize<NodesDocument>(raw, SumikaJson.Options) ?? new NodesDocument();
            return NormalizeNodes(parsed);
        }
    }

    public NodesDocument SaveNodes(NodesDocument doc)
    {
        var normalized = NormalizeNodes(doc);
        ValidateNodes(normalized);
        lock (_ioLock)
        {
            WriteAtomicJson(NodesFilePath, normalized);
        }
        return normalized;
    }

    public DateTime GetNodesLastWriteUtc()
    {
        try
        {
            return File.Exists(NodesFilePath) ? File.GetLastWriteTimeUtc(NodesFilePath) : DateTime.MinValue;
        }
        catch
        {
            return DateTime.MinValue;
        }
    }

    public AutoSourceConfig LoadAutoSourceConfig()
    {
        lock (_ioLock)
        {
            if (!File.Exists(AutoSourceFilePath))
            {
                return new AutoSourceConfig();
            }
            string raw = File.ReadAllText(AutoSourceFilePath);
            var parsed = JsonSerializer.Deserialize<AutoSourceConfig>(raw, SumikaJson.Options) ?? new AutoSourceConfig();
            return NormalizeAutoSource(parsed);
        }
    }

    public AutoSourceConfig SaveAutoSourceConfig(AutoSourceConfig cfg)
    {
        var valid = NormalizeAutoSource(cfg);
        lock (_ioLock)
        {
            WriteAtomicJson(AutoSourceFilePath, valid);
        }
        return valid;
    }

    public string ResolvePath(string rawPath)
    {
        if (string.IsNullOrWhiteSpace(rawPath))
        {
            return RepoRoot;
        }
        string trimmed = rawPath.Trim();
        return Path.IsPathRooted(trimmed)
            ? Path.GetFullPath(trimmed)
            : Path.GetFullPath(Path.Combine(RepoRoot, trimmed));
    }

    public static NodesDocument CreateDefaultNodes() => new()
    {
        Version = 1,
        Nodes =
        [
            new NodeSpec
            {
                Id = "sumika-qq",
                Name = "Sumika QQ 网关 (Go)",
                Description = "现役 Go 版 QQ 协议连接、链接解析、媒体历史与关键词回复节点。支持外部独立运行或由控台拉起。",
                Kind = "external",
                Group = "core",
                Command = "native/sumika.exe",
                WorkingDirectory = "native",
                HealthUrl = "http://127.0.0.1:7720/api/status",
                WebUrl = "http://127.0.0.1:7720",
                AutoStart = false,
                RestartOnCrash = false,
            },
            new NodeSpec
            {
                Id = "pixiv-matcher",
                Name = "Pixiv Matcher (C# GPU)",
                Description = "本地二次元判别、41k 向量搜图、多平台在线查源与 Wild Inbox 服务。",
                Kind = "external",
                Group = "capability",
                HealthUrl = "http://127.0.0.1:8785/api/status",
                WebUrl = "http://127.0.0.1:8785",
                AutoStart = false,
                RestartOnCrash = false,
            },
            new NodeSpec
            {
                Id = "worker-autosource",
                Name = "自动识图 Worker (C#)",
                Description = "独立常驻子进程：订阅 qq.image.ready，过滤二次元图、搜源、入库并按规则回发。可单独重编重启，零中断其他节点。",
                Kind = "worker",
                Group = "automation",
                Command = "dotnet",
                Args = ["run", "--no-build", "--project", "dotnet/src/Sumika.Worker.AutoSource/Sumika.Worker.AutoSource.csproj"],
                BuildCommand = "dotnet",
                BuildArgs = ["build", "--no-restore", "dotnet/src/Sumika.Worker.AutoSource/Sumika.Worker.AutoSource.csproj", "-v:m"],
                WorkingDirectory = ".",
                AutoStart = true,
                RestartOnCrash = true,
                RestartBackoffSec = 3,
            },
        ],
    };

    private static NodesDocument NormalizeNodes(NodesDocument doc)
    {
        var list = new List<NodeSpec>();
        var seen = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
        foreach (var n in doc.Nodes ?? [])
        {
            string id = (n.Id ?? "").Trim();
            if (id.Length == 0 || !seen.Add(id))
            {
                continue;
            }
            string kind = (n.Kind ?? "worker").Trim().ToLowerInvariant();
            if (kind is not ("managed" or "worker" or "external"))
            {
                kind = "worker";
            }
            string grp = (n.Group ?? "automation").Trim().ToLowerInvariant();
            if (grp is not ("core" or "capability" or "automation"))
            {
                grp = "automation";
            }
            list.Add(n with
            {
                Id = id,
                Name = string.IsNullOrWhiteSpace(n.Name) ? id : n.Name.Trim(),
                Description = (n.Description ?? "").Trim(),
                Kind = kind,
                Group = grp,
                Command = (n.Command ?? "").Trim(),
                Args = (n.Args ?? []).Where(a => a is not null).ToList(),
                WorkingDirectory = (n.WorkingDirectory ?? "").Trim(),
                Env = new Dictionary<string, string>(n.Env ?? [], StringComparer.OrdinalIgnoreCase),
                BuildCommand = (n.BuildCommand ?? "").Trim(),
                BuildArgs = (n.BuildArgs ?? []).Where(a => a is not null).ToList(),
                HealthUrl = (n.HealthUrl ?? "").Trim(),
                WebUrl = (n.WebUrl ?? "").Trim().TrimEnd('/'),
                RestartBackoffSec = Math.Clamp(n.RestartBackoffSec <= 0 ? 3 : n.RestartBackoffSec, 1, 120),
            });
        }
        return new NodesDocument { Version = 1, Nodes = list };
    }

    private static void ValidateNodes(NodesDocument doc)
    {
        foreach (var n in doc.Nodes)
        {
            if (n.Id.Length > 48 || !n.Id.All(ch => char.IsAsciiLetterOrDigit(ch) || ch is '-' or '_'))
            {
                throw new ArgumentException($"节点 ID 仅允许字母、数字、- 和 _：{n.Id}");
            }
            if (n.WebUrl.Length > 0 && !IsLoopbackUrl(n.WebUrl))
            {
                throw new ArgumentException($"节点 WebUrl 仅允许本机回环地址：{n.WebUrl}");
            }
            if (n.HealthUrl.Length > 0 && !IsLoopbackUrl(n.HealthUrl))
            {
                throw new ArgumentException($"节点 HealthUrl 仅允许本机回环地址：{n.HealthUrl}");
            }
        }
    }

    private static AutoSourceConfig NormalizeAutoSource(AutoSourceConfig cfg)
    {
        string scope = (cfg.ScopeMode ?? "whitelist").Trim().ToLowerInvariant();
        if (scope is not ("whitelist" or "blacklist" or "all"))
        {
            scope = "whitelist";
        }
        var convs = (cfg.Conversations ?? [])
            .Select(c => (c ?? "").Trim())
            .Where(c => c.Length > 0)
            .Distinct(StringComparer.OrdinalIgnoreCase)
            .ToList();

        string qqUrl = string.IsNullOrWhiteSpace(cfg.QqNodeBaseUrl) ? "http://127.0.0.1:7725" : cfg.QqNodeBaseUrl.Trim().TrimEnd('/');
        string pmUrl = string.IsNullOrWhiteSpace(cfg.PixivMatcherBaseUrl) ? "http://127.0.0.1:8785" : cfg.PixivMatcherBaseUrl.Trim().TrimEnd('/');
        if (!IsLoopbackUrl(qqUrl))
        {
            throw new ArgumentException($"QQ 节点地址仅允许本机回环地址：{qqUrl}");
        }
        if (!IsLoopbackUrl(pmUrl))
        {
            throw new ArgumentException($"PixivMatcher 地址仅允许本机回环地址：{pmUrl}");
        }

        return cfg with
        {
            ScopeMode = scope,
            Conversations = convs,
            QqNodeBaseUrl = qqUrl,
            PixivMatcherBaseUrl = pmUrl,
            NonPaintingThreshold = Math.Clamp(cfg.NonPaintingThreshold, 0.1, 0.99),
            OnlineMinScore = Math.Clamp(cfg.OnlineMinScore, 0.45, 0.99),
            CooldownSec = Math.Clamp(cfg.CooldownSec, 0, 86400),
            ReplyPrefix = string.IsNullOrWhiteSpace(cfg.ReplyPrefix) ? "来源" : cfg.ReplyPrefix.Trim(),
        };
    }

    public static bool IsLoopbackUrl(string raw)
    {
        if (!Uri.TryCreate(raw, UriKind.Absolute, out var uri))
        {
            return false;
        }
        if (uri.Scheme is not ("http" or "https"))
        {
            return false;
        }
        if (string.Equals(uri.Host, "localhost", StringComparison.OrdinalIgnoreCase))
        {
            return true;
        }
        return System.Net.IPAddress.TryParse(uri.Host, out var ip) && System.Net.IPAddress.IsLoopback(ip);
    }

    private static string DetectRepoRoot()
    {
        string? envRoot = Environment.GetEnvironmentVariable("SUMIKA_REPO_ROOT");
        if (!string.IsNullOrWhiteSpace(envRoot) && Directory.Exists(envRoot))
        {
            return Path.GetFullPath(envRoot);
        }
        var probes = new[] { Directory.GetCurrentDirectory(), AppContext.BaseDirectory };
        foreach (string start in probes)
        {
            var cur = new DirectoryInfo(start);
            while (cur is not null)
            {
                if (File.Exists(Path.Combine(cur.FullName, "dotnet", "Sumika.slnx"))
                    || File.Exists(Path.Combine(cur.FullName, "native", "go.mod")))
                {
                    return cur.FullName;
                }
                cur = cur.Parent;
            }
        }
        return Directory.GetCurrentDirectory();
    }

    private static void WriteAtomicJson<T>(string path, T value)
    {
        string dir = Path.GetDirectoryName(path) ?? ".";
        Directory.CreateDirectory(dir);
        string tmp = Path.Combine(dir, $"{Path.GetFileName(path)}.{Guid.NewGuid():N}.tmp");
        string json = JsonSerializer.Serialize(value, SumikaJson.IndentedOptions) + "\n";
        File.WriteAllText(tmp, json, new System.Text.UTF8Encoding(false));
        File.Move(tmp, path, overwrite: true);
    }
}
