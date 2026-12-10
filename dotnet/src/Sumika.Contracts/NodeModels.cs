namespace Sumika.Contracts;

public sealed record NodeSpec
{
    public string Id { get; init; } = "";
    public string Name { get; init; } = "";
    public string Description { get; init; } = "";

    /// <summary>
    /// "managed" (started/stopped by Hub), "worker" (managed automation worker, supports rebuild),
    /// or "external" (externally managed process observed via HealthUrl / proxied via WebUrl).
    /// </summary>
    public string Kind { get; init; } = "worker";

    /// <summary>
    /// Logical UI group: "core", "capability", or "automation".
    /// </summary>
    public string Group { get; init; } = "automation";

    public string Command { get; init; } = "";
    public List<string> Args { get; init; } = [];
    public string WorkingDirectory { get; init; } = "";
    public Dictionary<string, string> Env { get; init; } = new(StringComparer.OrdinalIgnoreCase);

    /// <summary>
    /// Optional build step executed before restarting this individual node (e.g. "dotnet" + ["build", ...]).
    /// If the build fails, the currently running node instance is kept untouched.
    /// </summary>
    public string BuildCommand { get; init; } = "";
    public List<string> BuildArgs { get; init; } = [];

    public string HealthUrl { get; init; } = "";
    public string WebUrl { get; init; } = "";
    public bool AutoStart { get; init; }
    public bool RestartOnCrash { get; init; }
    public int RestartBackoffSec { get; init; } = 3;
}

public sealed record NodesDocument
{
    public int Version { get; init; } = 1;
    public List<NodeSpec> Nodes { get; init; } = [];
}

public sealed record NodeStatusSnapshot(
    string Id,
    string Name,
    string Description,
    string Kind,
    string Group,
    string State,
    bool Managed,
    bool Running,
    bool Healthy,
    int? Pid,
    long? StartedAtMs,
    int? LastExitCode,
    int RestartCount,
    bool Building,
    string LastBuildStatus,
    string LastError,
    string HealthUrl,
    string WebUrl,
    string ProxyUrl,
    bool CanRebuild,
    bool AutoStart,
    bool RestartOnCrash);

public sealed record NodeLogLine(
    string NodeId,
    long TimestampMs,
    string Stream,
    string Text);

public sealed record RebuildResult(
    bool Ok,
    string NodeId,
    bool BuildSucceeded,
    bool Restarted,
    string Message,
    string BuildOutput);
