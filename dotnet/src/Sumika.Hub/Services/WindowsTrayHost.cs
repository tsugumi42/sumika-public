using System.Diagnostics;
using System.Reflection;

namespace Sumika.Hub.Services;

public sealed class WindowsTrayHost : IDisposable
{
    private readonly string _hubUrl;
    private readonly string _dataDir;
    private readonly string _nodesFilePath;
    private readonly Action _onExitRequested;
    private readonly bool _openBrowserOnStart;

#if WINDOWS
    private Thread? _uiThread;
    private System.Windows.Forms.ApplicationContext? _appContext;
    private System.Windows.Forms.NotifyIcon? _notifyIcon;
    private readonly ManualResetEventSlim _ready = new(false);
#endif
    private int _disposed;

    public WindowsTrayHost(
        string hubUrl,
        string dataDir,
        string nodesFilePath,
        Action onExitRequested,
        bool openBrowserOnStart)
    {
        _hubUrl = hubUrl;
        _dataDir = dataDir;
        _nodesFilePath = nodesFilePath;
        _onExitRequested = onExitRequested;
        _openBrowserOnStart = openBrowserOnStart;
    }

    public void Start()
    {
#if WINDOWS
        if (!OperatingSystem.IsWindows())
        {
            return;
        }

        _uiThread = new Thread(RunMessageLoop)
        {
            IsBackground = true,
            Name = "Sumika.Hub.TrayUI",
        };
        _uiThread.SetApartmentState(ApartmentState.STA);
        _uiThread.Start();
        _ready.Wait(TimeSpan.FromSeconds(5));

        if (_openBrowserOnStart)
        {
            OpenUrl(_hubUrl);
        }
#endif
    }

    public static void OpenUrl(string url)
    {
        try
        {
            Process.Start(new ProcessStartInfo
            {
                FileName = url,
                UseShellExecute = true,
            });
        }
        catch
        {
            // Ignore shell launch errors on headless environments.
        }
    }

    public static void OpenPath(string path)
    {
        try
        {
            if (Directory.Exists(path) || File.Exists(path))
            {
                Process.Start(new ProcessStartInfo
                {
                    FileName = path,
                    UseShellExecute = true,
                });
            }
        }
        catch
        {
            // Ignore shell launch errors.
        }
    }

#if WINDOWS
    private void RunMessageLoop()
    {
        try
        {
            System.Windows.Forms.Application.SetHighDpiMode(System.Windows.Forms.HighDpiMode.PerMonitorV2);
            System.Windows.Forms.Application.EnableVisualStyles();
            System.Windows.Forms.Application.SetCompatibleTextRenderingDefault(false);

            var menu = new System.Windows.Forms.ContextMenuStrip();

            var openItem = new System.Windows.Forms.ToolStripMenuItem("打开 Sumika Hub 控台");
            openItem.Font = new System.Drawing.Font(openItem.Font, System.Drawing.FontStyle.Bold);
            openItem.Click += (_, _) => OpenUrl(_hubUrl);
            menu.Items.Add(openItem);

            var copyItem = new System.Windows.Forms.ToolStripMenuItem($"复制控台地址 ({_hubUrl})");
            copyItem.Click += (_, _) =>
            {
                try { System.Windows.Forms.Clipboard.SetText(_hubUrl); } catch { }
            };
            menu.Items.Add(copyItem);

            menu.Items.Add(new System.Windows.Forms.ToolStripSeparator());

            var dataDirItem = new System.Windows.Forms.ToolStripMenuItem("打开数据目录");
            dataDirItem.Click += (_, _) => OpenPath(_dataDir);
            menu.Items.Add(dataDirItem);

            var nodesItem = new System.Windows.Forms.ToolStripMenuItem("打开节点配置 (nodes.json)");
            nodesItem.Click += (_, _) => OpenPath(_nodesFilePath);
            menu.Items.Add(nodesItem);

            menu.Items.Add(new System.Windows.Forms.ToolStripSeparator());

            var exitItem = new System.Windows.Forms.ToolStripMenuItem("退出 Sumika Hub");
            exitItem.Click += (_, _) =>
            {
                _onExitRequested();
                _appContext?.ExitThread();
            };
            menu.Items.Add(exitItem);

            using var trayIcon = LoadTrayIcon();
            _notifyIcon = new System.Windows.Forms.NotifyIcon
            {
                Icon = trayIcon,
                Text = $"Sumika Hub ({_hubUrl})",
                ContextMenuStrip = menu,
                Visible = true,
            };

            _notifyIcon.MouseClick += (_, e) =>
            {
                if (e.Button == System.Windows.Forms.MouseButtons.Left)
                {
                    OpenUrl(_hubUrl);
                }
            };
            _notifyIcon.DoubleClick += (_, _) => OpenUrl(_hubUrl);

            _appContext = new System.Windows.Forms.ApplicationContext();
            _ready.Set();
            System.Windows.Forms.Application.Run(_appContext);
        }
        catch
        {
            _ready.Set();
        }
        finally
        {
            CleanupNotifyIcon();
        }
    }

    private static System.Drawing.Icon LoadTrayIcon()
    {
        var asm = Assembly.GetExecutingAssembly();
        using Stream? s = asm.GetManifestResourceStream("Sumika.Hub.Assets.tray.ico")
            ?? asm.GetManifestResourceStream("Sumika.Hub.Assets.app.ico");
        if (s is not null)
        {
            return new System.Drawing.Icon(s);
        }
        return System.Drawing.SystemIcons.Application;
    }

    private void CleanupNotifyIcon()
    {
        var icon = Interlocked.Exchange(ref _notifyIcon, null);
        if (icon is not null)
        {
            try
            {
                icon.Visible = false;
                icon.Dispose();
            }
            catch
            {
                // Best-effort cleanup.
            }
        }
    }
#endif

    public void Dispose()
    {
        if (Interlocked.Exchange(ref _disposed, 1) != 0)
        {
            return;
        }
#if WINDOWS
        try
        {
            _appContext?.ExitThread();
        }
        catch
        {
            // Ignore shutdown races.
        }
        CleanupNotifyIcon();
        _ready.Dispose();
#endif
    }
}
