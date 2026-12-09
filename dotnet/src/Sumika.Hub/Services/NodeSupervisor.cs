using System.Collections.Concurrent;
using System.Diagnostics;
using System.Text;
using System.Threading.Channels;
using Sumika.Contracts;

namespace Sumika.Hub.Services;

/// <summary>
/// Manages independent child worker processes and observes external local services.
/// Each node owns its own lock and Job Object so rebuilding or restarting one worker never interrupts siblings.
/// </summary>
public sealed class NodeSupervisor : IHostedService, IDisposable
{
    private const int MaxLogLinesPerNode = 500;

    private readonly HubConfigStore _config;
    private readonly EventBus _bus;
    private readonly HttpClient _probeClient;
    private readonly ConcurrentDictionary<string, NodeRuntime> _nodes = new(StringComparer.OrdinalIgnoreCase);
    private readonly ConcurrentDictionary<long, LogSubscriber> _logSubscribers = new();
    private long _logSubId;

    private CancellationTokenSource? _cts;
    private Task? _monitorLoop;
    private DateTime _lastNodesWriteUtc;
    private bool _disposed;

    private sealed record LogSubscriber(string? NodeId, Channel<NodeLogLine> Channel);

    private sealed class NodeRuntime
    {
        public readonly SemaphoreSlim OpLock = new(1, 1);
        public readonly object StateLock = new();
        public readonly Queue<NodeLogLine> Logs = new();

        public NodeSpec Spec;
        public Process? Process;
        public WindowsJobObject? Job;
        public string State = "stopped";
        public bool Healthy;
        public long? StartedAtMs;
        public int? LastExitCode;
        public int RestartCount;
        public bool Building;
        public string LastBuildStatus = "";
        public string LastError = "";
        public bool StopRequested;

        public NodeRuntime(NodeSpec spec) => Spec = spec;

        public bool IsManaged => !string.Equals(Spec.Kind, "external", StringComparison.OrdinalIgnoreCase);
        public bool IsProcessAlive
        {
            get
            {
                try { return Process is not null && !Process.HasExited; }
                catch { return false; }
            }
        }
    }

    public NodeSupervisor(HubConfigStore config, EventBus bus)
    {
        _config = config;
        _bus = bus;
        _probeClient = new HttpClient { Timeout = TimeSpan.FromSeconds(2) };
    }

    public Task StartAsync(CancellationToken cancellationToken)
    {
        var doc = _config.LoadOrCreateNodes();
        _lastNodesWriteUtc = _config.GetNodesLastWriteUtc();
        ApplySpecs(doc);

        _cts = new CancellationTokenSource();
        var token = _cts.Token;

        foreach (var rt in _nodes.Values)
        {
            if (rt.IsManaged && rt.Spec.AutoStart)
            {
                _ = Task.Run(() => StartNodeInternalAsync(rt, token), token);
            }
        }

        _monitorLoop = Task.Run(() => MonitorLoopAsync(token), token);
        return Task.CompletedTask;
    }

    public async Task StopAsync(CancellationToken cancellationToken)
    {
        if (_cts is not null)
        {
            await _cts.CancelAsync();
        }
        if (_monitorLoop is not null)
        {
            try { await _monitorLoop.WaitAsync(TimeSpan.FromSeconds(3), cancellationToken); }
            catch { }
        }

        var stopTasks = _nodes.Values
            .Where(rt => rt.IsManaged)
            .Select(rt => StopNodeInternalAsync(rt, CancellationToken.None));
        await Task.WhenAll(stopTasks);
    }

    public void Dispose()
    {
        if (_disposed)
        {
            return;
        }
        _disposed = true;
        foreach (var rt in _nodes.Values)
        {
            try { rt.Job?.Dispose(); } catch { }
            try { rt.Process?.Dispose(); } catch { }
            rt.OpLock.Dispose();
        }
        _probeClient.Dispose();
        _cts?.Dispose();
    }

    public IReadOnlyList<NodeSpec> GetSpecs()
    {
        return _nodes.Values.Select(rt =>
        {
            lock (rt.StateLock) return rt.Spec;
        }).OrderBy(GroupOrder).ThenBy(n => n.Id, StringComparer.OrdinalIgnoreCase).ToList();
    }

    public NodeSpec? GetSpec(string nodeId)
    {
        if (_nodes.TryGetValue(nodeId, out var rt))
        {
            lock (rt.StateLock) return rt.Spec;
        }
        return null;
    }

    public IReadOnlyList<NodeStatusSnapshot> GetSnapshots()
    {
        return _nodes.Values
            .Select(BuildSnapshot)
            .OrderBy(s => GroupOrder(s.Group))
            .ThenBy(s => s.Id, StringComparer.OrdinalIgnoreCase)
            .ToList();
    }

    public NodeStatusSnapshot? GetSnapshot(string nodeId)
    {
        return _nodes.TryGetValue(nodeId, out var rt) ? BuildSnapshot(rt) : null;
    }

    public IReadOnlyList<NodeLogLine> GetLogs(string? nodeId = null, int limit = 200)
    {
        int cap = Math.Clamp(limit, 1, 2000);
        if (!string.IsNullOrWhiteSpace(nodeId))
        {
            if (!_nodes.TryGetValue(nodeId.Trim(), out var rt))
            {
                return [];
            }
            lock (rt.StateLock)
            {
                return rt.Logs.TakeLast(cap).ToList();
            }
        }

        var merged = new List<NodeLogLine>();
        foreach (var rt in _nodes.Values)
        {
            lock (rt.StateLock)
            {
                merged.AddRange(rt.Logs);
            }
        }
        return merged.OrderBy(l => l.TimestampMs).TakeLast(cap).ToList();
    }

    public IDisposable SubscribeLogs(string? nodeId, out ChannelReader<NodeLogLine> reader)
    {
        string? filter = string.IsNullOrWhiteSpace(nodeId) ? null : nodeId.Trim();
        var ch = Channel.CreateBounded<NodeLogLine>(new BoundedChannelOptions(256)
        {
            FullMode = BoundedChannelFullMode.DropOldest,
            SingleReader = true,
            SingleWriter = false,
        });
        long id = Interlocked.Increment(ref _logSubId);
        _logSubscribers[id] = new LogSubscriber(filter, ch);
        reader = ch.Reader;
        return new LogSubscription(() =>
        {
            if (_logSubscribers.TryRemove(id, out var sub))
            {
                sub.Channel.Writer.TryComplete();
            }
        });
    }

    public async Task<NodesDocument> SaveAndReloadNodesAsync(NodesDocument doc, CancellationToken ct)
    {
        var saved = _config.SaveNodes(doc);
        _lastNodesWriteUtc = _config.GetNodesLastWriteUtc();
        var removed = ApplySpecs(saved);
        foreach (var rt in removed)
        {
            if (rt.IsManaged)
            {
                await StopNodeInternalAsync(rt, ct);
            }
            rt.Job?.Dispose();
            rt.Process?.Dispose();
        }
        return saved;
    }

    public async Task<NodeStatusSnapshot> StartNodeAsync(string nodeId, CancellationToken ct)
    {
        if (!_nodes.TryGetValue(nodeId, out var rt))
        {
            throw new KeyNotFoundException($"未找到节点：{nodeId}");
        }
        await StartNodeInternalAsync(rt, ct);
        return BuildSnapshot(rt);
    }

    public async Task<NodeStatusSnapshot> StopNodeAsync(string nodeId, CancellationToken ct)
    {
        if (!_nodes.TryGetValue(nodeId, out var rt))
        {
            throw new KeyNotFoundException($"未找到节点：{nodeId}");
        }
        await StopNodeInternalAsync(rt, ct);
        return BuildSnapshot(rt);
    }

    public async Task<NodeStatusSnapshot> RestartNodeAsync(string nodeId, CancellationToken ct)
    {
        if (!_nodes.TryGetValue(nodeId, out var rt))
        {
            throw new KeyNotFoundException($"未找到节点：{nodeId}");
        }
        await StopNodeInternalAsync(rt, ct);
        await StartNodeInternalAsync(rt, ct);
        return BuildSnapshot(rt);
    }

    /// <summary>
    /// Rebuilds a single node first while keeping the currently running process alive.
    /// Only stops and starts the new binary if the build exits with code 0.
    /// </summary>
    public async Task<RebuildResult> RebuildAndRestartAsync(string nodeId, CancellationToken ct)
    {
        if (!_nodes.TryGetValue(nodeId, out var rt))
        {
            throw new KeyNotFoundException($"未找到节点：{nodeId}");
        }

        await rt.OpLock.WaitAsync(ct);
        try
        {
            NodeSpec spec;
            lock (rt.StateLock)
            {
                spec = rt.Spec;
                if (string.IsNullOrWhiteSpace(spec.BuildCommand))
                {
                    return new RebuildResult(false, nodeId, false, false, "该节点未配置独立编译命令（buildCommand）", "");
                }
                rt.Building = true;
                rt.LastBuildStatus = "building";
                rt.LastError = "";
            }
            PublishNodeState(rt);
            AppendLog(rt, "hub", $"开始独立编译：{spec.BuildCommand} {string.Join(' ', spec.BuildArgs)}");

            var (ok, output) = await RunBuildCommandAsync(rt, spec, ct);

            lock (rt.StateLock)
            {
                rt.Building = false;
                rt.LastBuildStatus = ok ? "ok" : "failed";
                if (!ok)
                {
                    rt.LastError = "独立编译失败，旧运行实例保持未中断";
                }
            }

            if (!ok)
            {
                AppendLog(rt, "hub", "独立编译失败，已保留原运行进程（其余节点零受影响）");
                PublishNodeState(rt);
                return new RebuildResult(false, nodeId, false, false, "编译失败，已保持原运行进程", output);
            }

            AppendLog(rt, "hub", "独立编译成功，开始热重启该节点...");
            await StopProcessUnlockedAsync(rt);
            await StartProcessUnlockedAsync(rt);
            PublishNodeState(rt);
            return new RebuildResult(true, nodeId, true, true, "编译成功并已独立重启该节点", output);
        }
        finally
        {
            rt.OpLock.Release();
        }
    }

    private List<NodeRuntime> ApplySpecs(NodesDocument doc)
    {
        var activeIds = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
        foreach (var spec in doc.Nodes)
        {
            activeIds.Add(spec.Id);
            if (_nodes.TryGetValue(spec.Id, out var existing))
            {
                lock (existing.StateLock)
                {
                    existing.Spec = spec;
                    if (!existing.IsManaged && !existing.IsProcessAlive)
                    {
                        existing.State = existing.Healthy ? "online" : "offline";
                    }
                }
            }
            else
            {
                var rt = new NodeRuntime(spec)
                {
                    State = string.Equals(spec.Kind, "external", StringComparison.OrdinalIgnoreCase) ? "offline" : "stopped",
                };
                _nodes[spec.Id] = rt;
            }
        }

        var removed = new List<NodeRuntime>();
        foreach (string id in _nodes.Keys.ToList())
        {
            if (!activeIds.Contains(id) && _nodes.TryRemove(id, out var old))
            {
                removed.Add(old);
            }
        }
        return removed;
    }

    private async Task StartNodeInternalAsync(NodeRuntime rt, CancellationToken ct)
    {
        await rt.OpLock.WaitAsync(ct);
        try
        {
            await StartProcessUnlockedAsync(rt);
            PublishNodeState(rt);
        }
        finally
        {
            rt.OpLock.Release();
        }
    }

    private async Task StopNodeInternalAsync(NodeRuntime rt, CancellationToken ct)
    {
        await rt.OpLock.WaitAsync(ct);
        try
        {
            await StopProcessUnlockedAsync(rt);
            PublishNodeState(rt);
        }
        finally
        {
            rt.OpLock.Release();
        }
    }

    private Task StartProcessUnlockedAsync(NodeRuntime rt)
    {
        NodeSpec spec;
        lock (rt.StateLock)
        {
            spec = rt.Spec;
            if (rt.IsProcessAlive)
            {
                return Task.CompletedTask;
            }
            if (string.IsNullOrWhiteSpace(spec.Command))
            {
                rt.LastError = "该节点未配置启动命令（command）";
                return Task.CompletedTask;
            }
            rt.StopRequested = false;
            rt.LastError = "";
        }

        string cwd = _config.ResolvePath(spec.WorkingDirectory);
        if (!Directory.Exists(cwd))
        {
            lock (rt.StateLock)
            {
                rt.State = "error";
                rt.LastError = $"工作目录不存在：{cwd}";
            }
            AppendLog(rt, "hub", $"启动失败：工作目录不存在 ({cwd})");
            return Task.CompletedTask;
        }

        string fileName = ResolveCommand(spec.Command, cwd);
        var psi = new ProcessStartInfo
        {
            FileName = fileName,
            WorkingDirectory = cwd,
            UseShellExecute = false,
            CreateNoWindow = true,
            RedirectStandardOutput = true,
            RedirectStandardError = true,
            StandardOutputEncoding = Encoding.UTF8,
            StandardErrorEncoding = Encoding.UTF8,
        };
        foreach (string arg in spec.Args)
        {
            psi.ArgumentList.Add(arg);
        }
        psi.Environment["SUMIKA_HUB_URL"] = _config.HubBaseUrl;
        psi.Environment["SUMIKA_HUB_DATA_DIR"] = _config.DataDir;
        psi.Environment["SUMIKA_NODE_ID"] = spec.Id;
        foreach (var (k, v) in spec.Env)
        {
            psi.Environment[k] = v;
        }

        try
        {
            var proc = new Process { StartInfo = psi, EnableRaisingEvents = true };
            proc.OutputDataReceived += (_, e) =>
            {
                if (e.Data is not null) AppendLog(rt, "stdout", e.Data);
            };
            proc.ErrorDataReceived += (_, e) =>
            {
                if (e.Data is not null) AppendLog(rt, "stderr", e.Data);
            };
            proc.Exited += (_, _) => OnProcessExited(rt, proc);

            if (!proc.Start())
            {
                proc.Dispose();
                lock (rt.StateLock)
                {
                    rt.State = "error";
                    rt.LastError = "进程启动返回 false";
                }
                return Task.CompletedTask;
            }

            var job = new WindowsJobObject();
            job.TryAssign(proc);
            proc.BeginOutputReadLine();
            proc.BeginErrorReadLine();

            lock (rt.StateLock)
            {
                rt.Job?.Dispose();
                rt.Process = proc;
                rt.Job = job;
                rt.State = "running";
                rt.StartedAtMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds();
                rt.LastError = "";
            }
            AppendLog(rt, "hub", $"节点已启动（PID {proc.Id}）");
        }
        catch (Exception ex)
        {
            lock (rt.StateLock)
            {
                rt.State = "error";
                rt.LastError = ex.Message;
            }
            AppendLog(rt, "hub", $"启动异常：{ex.Message}");
        }

        return Task.CompletedTask;
    }

    private async Task StopProcessUnlockedAsync(NodeRuntime rt)
    {
        Process? proc;
        WindowsJobObject? job;
        lock (rt.StateLock)
        {
            rt.StopRequested = true;
            proc = rt.Process;
            job = rt.Job;
            rt.Process = null;
            rt.Job = null;
        }

        if (proc is not null)
        {
            try
            {
                if (!proc.HasExited)
                {
                    proc.Kill(entireProcessTree: true);
                    using var waitCts = new CancellationTokenSource(TimeSpan.FromSeconds(4));
                    await proc.WaitForExitAsync(waitCts.Token);
                }
            }
            catch
            {
                // Process already exited or kill timed out; JobObject close will finish tree cleanup.
            }
            finally
            {
                proc.Dispose();
            }
        }
        job?.Dispose();

        lock (rt.StateLock)
        {
            rt.State = rt.IsManaged ? "stopped" : (rt.Healthy ? "online" : "offline");
            rt.StartedAtMs = null;
            if (rt.IsManaged)
            {
                rt.Healthy = false;
            }
        }
        AppendLog(rt, "hub", "节点已停止");
    }

    private void OnProcessExited(NodeRuntime rt, Process exitedProc)
    {
        bool shouldRestart = false;
        int backoffSec = 3;
        int exitCode = -1;
        try { exitCode = exitedProc.ExitCode; } catch { }

        lock (rt.StateLock)
        {
            if (!ReferenceEquals(rt.Process, exitedProc))
            {
                return;
            }
            rt.Process = null;
            rt.Job?.Dispose();
            rt.Job = null;
            rt.LastExitCode = exitCode;
            rt.StartedAtMs = null;
            rt.Healthy = false;

            if (rt.StopRequested)
            {
                rt.State = "stopped";
            }
            else
            {
                rt.State = exitCode == 0 ? "stopped" : "crashed";
                if (rt.Spec.RestartOnCrash && exitCode != 0)
                {
                    shouldRestart = true;
                    backoffSec = rt.Spec.RestartBackoffSec;
                    rt.RestartCount++;
                }
            }
        }

        AppendLog(rt, "hub", $"节点进程退出（exit={exitCode}）");
        PublishNodeState(rt);

        if (shouldRestart && _cts is { IsCancellationRequested: false })
        {
            var token = _cts.Token;
            AppendLog(rt, "hub", $"{backoffSec} 秒后自动拉起该节点...");
            _ = Task.Run(async () =>
            {
                try
                {
                    await Task.Delay(TimeSpan.FromSeconds(backoffSec), token);
                    if (!token.IsCancellationRequested)
                    {
                        await StartNodeInternalAsync(rt, token);
                    }
                }
                catch (OperationCanceledException) { }
            }, token);
        }
    }

    private async Task<(bool Ok, string Output)> RunBuildCommandAsync(NodeRuntime rt, NodeSpec spec, CancellationToken ct)
    {
        string cwd = _config.ResolvePath(spec.WorkingDirectory);
        string fileName = ResolveCommand(spec.BuildCommand, cwd);
        var psi = new ProcessStartInfo
        {
            FileName = fileName,
            WorkingDirectory = cwd,
            UseShellExecute = false,
            CreateNoWindow = true,
            RedirectStandardOutput = true,
            RedirectStandardError = true,
            StandardOutputEncoding = Encoding.UTF8,
            StandardErrorEncoding = Encoding.UTF8,
        };
        foreach (string arg in spec.BuildArgs)
        {
            psi.ArgumentList.Add(arg);
        }

        var sb = new StringBuilder();
        using var proc = new Process { StartInfo = psi };
        proc.OutputDataReceived += (_, e) =>
        {
            if (e.Data is not null)
            {
                lock (sb) sb.AppendLine(e.Data);
                AppendLog(rt, "build", e.Data);
            }
        };
        proc.ErrorDataReceived += (_, e) =>
        {
            if (e.Data is not null)
            {
                lock (sb) sb.AppendLine(e.Data);
                AppendLog(rt, "build", e.Data);
            }
        };

        try
        {
            if (!proc.Start())
            {
                return (false, "无法启动编译进程");
            }
            proc.BeginOutputReadLine();
            proc.BeginErrorReadLine();
            using var timeoutCts = CancellationTokenSource.CreateLinkedTokenSource(ct);
            timeoutCts.CancelAfter(TimeSpan.FromSeconds(120));
            await proc.WaitForExitAsync(timeoutCts.Token);
            return (proc.ExitCode == 0, sb.ToString());
        }
        catch (Exception ex)
        {
            try { if (!proc.HasExited) proc.Kill(entireProcessTree: true); } catch { }
            return (false, $"{sb}\n{ex.Message}".Trim());
        }
    }

    private async Task MonitorLoopAsync(CancellationToken ct)
    {
        using var timer = new PeriodicTimer(TimeSpan.FromSeconds(2));
        while (await timer.WaitForNextTickAsync(ct))
        {
            // Hot-reload nodes.json when edited on disk.
            try
            {
                DateTime mtime = _config.GetNodesLastWriteUtc();
                if (mtime > _lastNodesWriteUtc)
                {
                    _lastNodesWriteUtc = mtime;
                    var reloaded = _config.LoadOrCreateNodes();
                    ApplySpecs(reloaded);
                }
            }
            catch
            {
                // Ignore transient partial writes during external edits.
            }

            // Probe HealthUrl concurrently across nodes.
            var probeTasks = _nodes.Values.Select(rt => ProbeNodeHealthAsync(rt, ct));
            await Task.WhenAll(probeTasks);
        }
    }

    private async Task ProbeNodeHealthAsync(NodeRuntime rt, CancellationToken ct)
    {
        string healthUrl;
        bool isManaged;
        bool alive;
        lock (rt.StateLock)
        {
            healthUrl = rt.Spec.HealthUrl;
            isManaged = rt.IsManaged;
            alive = rt.IsProcessAlive;
        }
        if (string.IsNullOrWhiteSpace(healthUrl))
        {
            bool changed = false;
            lock (rt.StateLock)
            {
                if (rt.Healthy != alive)
                {
                    rt.Healthy = alive;
                    changed = true;
                }
            }
            if (changed) PublishNodeState(rt);
            return;
        }

        bool healthy = false;
        try
        {
            using var resp = await _probeClient.GetAsync(healthUrl, ct);
            healthy = resp.IsSuccessStatusCode;
        }
        catch
        {
            healthy = false;
        }

        bool stateChanged = false;
        lock (rt.StateLock)
        {
            if (rt.Healthy != healthy)
            {
                rt.Healthy = healthy;
                stateChanged = true;
            }
            if (!isManaged && !rt.IsProcessAlive)
            {
                string next = healthy ? "online" : "offline";
                if (rt.State != next)
                {
                    rt.State = next;
                    stateChanged = true;
                }
            }
        }
        if (stateChanged)
        {
            PublishNodeState(rt);
        }
    }

    private void AppendLog(NodeRuntime rt, string stream, string text)
    {
        var line = new NodeLogLine(rt.Spec.Id, DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(), stream, text);
        lock (rt.StateLock)
        {
            rt.Logs.Enqueue(line);
            while (rt.Logs.Count > MaxLogLinesPerNode)
            {
                rt.Logs.Dequeue();
            }
        }
        foreach (var (_, sub) in _logSubscribers)
        {
            if (sub.NodeId is null || string.Equals(sub.NodeId, rt.Spec.Id, StringComparison.OrdinalIgnoreCase))
            {
                sub.Channel.Writer.TryWrite(line);
            }
        }
    }

    private void PublishNodeState(NodeRuntime rt)
    {
        var snap = BuildSnapshot(rt);
        _bus.Publish(BusTopics.NodeState, "hub", snap);
    }

    private static NodeStatusSnapshot BuildSnapshot(NodeRuntime rt)
    {
        lock (rt.StateLock)
        {
            bool running = rt.IsProcessAlive;
            int? pid = null;
            if (running && rt.Process is not null)
            {
                try { pid = rt.Process.Id; } catch { }
            }
            string proxyUrl = rt.Spec.WebUrl.Length > 0 ? $"/n/{rt.Spec.Id}/" : "";
            return new NodeStatusSnapshot(
                Id: rt.Spec.Id,
                Name: rt.Spec.Name,
                Description: rt.Spec.Description,
                Kind: rt.Spec.Kind,
                Group: rt.Spec.Group,
                State: rt.State,
                Managed: rt.IsManaged,
                Running: running,
                Healthy: rt.Healthy,
                Pid: pid,
                StartedAtMs: rt.StartedAtMs,
                LastExitCode: rt.LastExitCode,
                RestartCount: rt.RestartCount,
                Building: rt.Building,
                LastBuildStatus: rt.LastBuildStatus,
                LastError: rt.LastError,
                HealthUrl: rt.Spec.HealthUrl,
                WebUrl: rt.Spec.WebUrl,
                ProxyUrl: proxyUrl,
                CanRebuild: !string.IsNullOrWhiteSpace(rt.Spec.BuildCommand),
                AutoStart: rt.Spec.AutoStart,
                RestartOnCrash: rt.Spec.RestartOnCrash);
        }
    }

    private static string ResolveCommand(string command, string cwd)
    {
        if (Path.IsPathRooted(command))
        {
            return command;
        }
        if (command.Contains('/') || command.Contains('\\'))
        {
            string candidate = Path.GetFullPath(Path.Combine(cwd, command));
            if (File.Exists(candidate))
            {
                return candidate;
            }
        }
        return command;
    }

    private static int GroupOrder(NodeSpec n) => GroupOrder(n.Group);
    private static int GroupOrder(string grp) => grp switch
    {
        "core" => 0,
        "capability" => 1,
        "automation" => 2,
        _ => 3,
    };

    private sealed class LogSubscription(Action dispose) : IDisposable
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
