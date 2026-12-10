using System.Diagnostics;
using System.Text;
using System.Text.Json;
using System.Text.RegularExpressions;
using Microsoft.Data.Sqlite;

namespace Sumika.DevTool;

internal static class Program
{
    private static readonly Regex DigitRunRegex = new(@"(?<![0-9A-Za-z_])[1-9][0-9]{4,11}(?![0-9A-Za-z_])", RegexOptions.Compiled);
    private static readonly Regex ConflictMarkerRegex = new(@"^(<{7}\s|={7}$|>{7}\s)", RegexOptions.Compiled);

    public static int Main(string[] args)
    {
        Console.OutputEncoding = Encoding.UTF8;
        if (args.Length == 0)
        {
            PrintUsage();
            return 1;
        }

        string repoRoot = FindRepoRoot(Directory.GetCurrentDirectory());
        return (args[0], args.Length > 1 ? args[1] : "") switch
        {
            ("hook", "pre-commit") => RunPreCommit(repoRoot),
            ("hook", "commit-msg") => RunCommitMsg(args.Length > 2 ? args[2] : ""),
            ("hook", "pre-push") => RunPrePush(repoRoot),
            ("check", "conflicts") => CheckStagedConflicts(repoRoot),
            ("check", "private") => CheckPrivateCli(repoRoot, args[2..]),
            _ => PrintUsage(),
        };
    }

    private static int PrintUsage()
    {
        Console.WriteLine("Sumika.DevTool - Pure C# git hook & repository guard");
        Console.WriteLine("  hook pre-commit | commit-msg <file> | pre-push");
        Console.WriteLine("  check conflicts | private [--staged | --range A..B]");
        return 1;
    }

    private static int RunPreCommit(string repoRoot)
    {
        int c1 = CheckStagedConflicts(repoRoot);
        int c2 = ScanDiffForSecrets(repoRoot, staged: true, rangeSpec: null);
        return (c1 == 0 && c2 == 0) ? 0 : 1;
    }

    private static int RunCommitMsg(string msgPath)
    {
        if (string.IsNullOrWhiteSpace(msgPath) || !File.Exists(msgPath))
        {
            Console.Error.WriteLine("commit-msg: missing commit message file");
            return 1;
        }

        string? firstLine = File.ReadLines(msgPath, Encoding.UTF8)
            .Select(l => l.Trim())
            .FirstOrDefault(l => l.Length > 0 && !l.StartsWith('#'));

        if (string.IsNullOrWhiteSpace(firstLine))
        {
            Console.Error.WriteLine("commit-msg: empty commit title");
            return 1;
        }

        if (firstLine.StartsWith("Merge ", StringComparison.Ordinal)
            || firstLine.StartsWith("Revert ", StringComparison.Ordinal)
            || firstLine.StartsWith("fixup! ", StringComparison.Ordinal)
            || firstLine.StartsWith("squash! ", StringComparison.Ordinal))
        {
            return 0;
        }

        int len = firstLine.EnumerateRunes().Count();
        if (len > 40)
        {
            Console.Error.WriteLine($"commit-msg: title too long ({len} > 40 chars): {firstLine}");
            return 1;
        }

        return 0;
    }

    private static int RunPrePush(string repoRoot)
    {
        var ranges = new List<string>();
        string? line;
        while ((line = Console.ReadLine()) is not null)
        {
            string[] parts = line.Trim().Split(' ', StringSplitOptions.RemoveEmptyEntries);
            if (parts.Length < 4) continue;
            string localSha = parts[1];
            string remoteSha = parts[3];
            if (localSha.All(c => c == '0')) continue; // deleting remote ref
            string range = remoteSha.All(c => c == '0') ? $"{localSha}~1..{localSha}" : $"{remoteSha}..{localSha}";
            ranges.Add(range);
        }

        foreach (string range in ranges)
        {
            int rc = ScanDiffForSecrets(repoRoot, staged: false, rangeSpec: range);
            if (rc != 0) return rc;
        }

        string dotnetDir = Path.Combine(repoRoot, "dotnet");
        string slnx = Path.Combine(dotnetDir, "Sumika.slnx");
        if (File.Exists(slnx))
        {
            Console.WriteLine("pre-push: running dotnet test Sumika.slnx -c Release ...");
            var (code, stdout, stderr) = RunProcess("dotnet", "test Sumika.slnx -c Release --no-restore -v:m", dotnetDir, clearMsBuildSdks: true);
            if (code != 0)
            {
                Console.Error.WriteLine(stdout);
                Console.Error.WriteLine(stderr);
                Console.Error.WriteLine("pre-push: dotnet test failed");
                return 1;
            }
            Console.WriteLine("pre-push: dotnet test passed");
        }

        return 0;
    }

    private static int CheckPrivateCli(string repoRoot, string[] extraArgs)
    {
        string? range = null;
        for (int i = 0; i < extraArgs.Length; i++)
        {
            if (extraArgs[i] == "--range" && i + 1 < extraArgs.Length)
            {
                range = extraArgs[i + 1];
            }
        }
        return ScanDiffForSecrets(repoRoot, staged: range is null, rangeSpec: range);
    }

    private static int CheckStagedConflicts(string repoRoot)
    {
        var (code, stdout, stderr) = RunProcess("git", "diff --cached --unified=0 --no-color", repoRoot);
        if (code != 0)
        {
            Console.Error.WriteLine($"conflicts: git diff failed: {stderr}");
            return 1;
        }

        string currentFile = "";
        var hits = new List<string>();
        foreach (string rawLine in stdout.Split('\n'))
        {
            string line = rawLine.TrimEnd('\r');
            if (line.StartsWith("+++ b/", StringComparison.Ordinal))
            {
                currentFile = line[6..];
                continue;
            }
            if (line.StartsWith('+') && !line.StartsWith("+++", StringComparison.Ordinal))
            {
                string added = line[1..];
                if (ConflictMarkerRegex.IsMatch(added))
                {
                    hits.Add($"{currentFile}: {added}");
                }
            }
        }

        if (hits.Count > 0)
        {
            Console.Error.WriteLine("conflicts: unresolved merge conflict markers detected:");
            foreach (string h in hits.Take(20)) Console.Error.WriteLine("  " + h);
            return 1;
        }

        return 0;
    }

    private static int ScanDiffForSecrets(string repoRoot, bool staged, string? rangeSpec)
    {
        var (knownNumbers, privateStrings) = LoadLocalPrivacySet(repoRoot);
        string gitArgs = staged
            ? "diff --cached --unified=0 --no-color"
            : $"diff --unified=0 --no-color {rangeSpec}";

        var (code, stdout, stderr) = RunProcess("git", gitArgs, repoRoot);
        if (code != 0)
        {
            Console.Error.WriteLine($"private-scan: git diff failed: {stderr}");
            return 1;
        }

        string currentFile = "";
        int addedLines = 0;
        var hits = new List<string>();

        foreach (string rawLine in stdout.Split('\n'))
        {
            string line = rawLine.TrimEnd('\r');
            if (line.StartsWith("+++ b/", StringComparison.Ordinal))
            {
                currentFile = line[6..];
                continue;
            }
            if (!line.StartsWith('+') || line.StartsWith("+++", StringComparison.Ordinal))
            {
                continue;
            }

            addedLines++;
            string content = line[1..];

            foreach (Match m in DigitRunRegex.Matches(content))
            {
                if (knownNumbers.Contains(m.Value))
                {
                    hits.Add($"{currentFile}: matched local QQ/group number ({Mask(m.Value)})");
                }
            }

            foreach (string secret in privateStrings)
            {
                if (content.Contains(secret, StringComparison.OrdinalIgnoreCase))
                {
                    hits.Add($"{currentFile}: matched private string ({Mask(secret)})");
                }
            }
        }

        if (hits.Count > 0)
        {
            Console.Error.WriteLine($"private-scan: BLOCKED ({hits.Count} hits across {addedLines} added lines):");
            foreach (string h in hits.Take(20)) Console.Error.WriteLine("  - " + h);
            return 1;
        }

        Console.WriteLine($"private-scan: OK ({addedLines} added lines; {knownNumbers.Count} known numbers, {privateStrings.Count} private strings)");
        return 0;
    }

    private static (HashSet<string> Numbers, HashSet<string> PrivateStrings) LoadLocalPrivacySet(string repoRoot)
    {
        var numbers = new HashSet<string>(StringComparer.Ordinal);
        var secrets = new HashSet<string>(StringComparer.OrdinalIgnoreCase);

        // 1. Read known QQ user/group IDs from C# chat.db (read-only).
        string chatDb = Path.Combine(repoRoot, "data", "qq-cs", "chat.db");
        if (File.Exists(chatDb))
        {
            try
            {
                using var conn = new SqliteConnection($"Data Source={chatDb};Mode=ReadOnly;Pooling=False");
                conn.Open();
                using var cmd = conn.CreateCommand();
                cmd.CommandText = """
                    SELECT DISTINCT CAST(group_id AS TEXT) FROM conversations WHERE group_id IS NOT NULL AND group_id >= 10000
                    UNION
                    SELECT DISTINCT CAST(user_id AS TEXT) FROM messages WHERE user_id >= 10000
                    UNION
                    SELECT DISTINCT CAST(self_id AS TEXT) FROM messages WHERE self_id >= 10000;
                    """;
                using var r = cmd.ExecuteReader();
                while (r.Read())
                {
                    if (!r.IsDBNull(0)) numbers.Add(r.GetString(0));
                }
            }
            catch { }
        }

        // 2. Read OwnerUin / AccessToken from data/qq-cs/config.json.
        string qqCfg = Path.Combine(repoRoot, "data", "qq-cs", "config.json");
        if (File.Exists(qqCfg))
        {
            try
            {
                using var doc = JsonDocument.Parse(File.ReadAllText(qqCfg));
                if (doc.RootElement.TryGetProperty("ownerUin", out var ou))
                {
                    string v = (ou.GetString() ?? "").Trim();
                    if (v.Length >= 5) numbers.Add(v);
                }
                if (doc.RootElement.TryGetProperty("accessToken", out var at))
                {
                    string v = (at.GetString() ?? "").Trim();
                    if (v.Length >= 8) secrets.Add(v);
                }
            }
            catch { }
        }

        // 3. Optional user custom private strings list.
        string[] customFiles =
        [
            Path.Combine(repoRoot, "data", "hub", "private-strings.json"),
            Path.Combine(repoRoot, "data", "dev", "private-strings.json"),
        ];
        foreach (string path in customFiles)
        {
            if (!File.Exists(path)) continue;
            try
            {
                var list = JsonSerializer.Deserialize<List<string>>(File.ReadAllText(path));
                if (list is null) continue;
                foreach (string s in list)
                {
                    string trimmed = (s ?? "").Trim();
                    if (trimmed.Length >= 3) secrets.Add(trimmed);
                }
            }
            catch { }
        }

        return (numbers, secrets);
    }

    private static string Mask(string value)
    {
        if (value.Length <= 4) return "****";
        return $"{value[..2]}***{value[^2..]}";
    }

    private static string FindRepoRoot(string startDir)
    {
        var cur = new DirectoryInfo(startDir);
        while (cur is not null)
        {
            if (Directory.Exists(Path.Combine(cur.FullName, ".git")))
            {
                return cur.FullName;
            }
            cur = cur.Parent;
        }
        return startDir;
    }

    private static (int Code, string Stdout, string Stderr) RunProcess(string file, string args, string workDir, bool clearMsBuildSdks = false)
    {
        var psi = new ProcessStartInfo
        {
            FileName = file,
            Arguments = args,
            WorkingDirectory = workDir,
            RedirectStandardOutput = true,
            RedirectStandardError = true,
            UseShellExecute = false,
            StandardOutputEncoding = Encoding.UTF8,
            StandardErrorEncoding = Encoding.UTF8,
        };
        if (clearMsBuildSdks)
        {
            psi.Environment.Remove("MSBuildSDKsPath");
        }
        using var proc = Process.Start(psi)!;
        string stdout = proc.StandardOutput.ReadToEnd();
        string stderr = proc.StandardError.ReadToEnd();
        proc.WaitForExit();
        return (proc.ExitCode, stdout, stderr);
    }
}
