using System.Diagnostics;
using System.Reflection;

namespace Sumika.Hub.Services;

public sealed class WindowsTrayHost : IDisposable
{
    private readonly string _hubUrl;
    private readonly string _dataDir;
    private readonly string _nodesFilePath;
    private readonly Action _onExitRequested;
    private readonly bool _openOnStart;
    private readonly bool _preferBrowser;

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
        bool openOnStart,
        bool preferBrowser = false)
    {
        _hubUrl = hubUrl;
        _dataDir = dataDir;
        _nodesFilePath = nodesFilePath;
        _onExitRequested = onExitRequested;
        _openOnStart = openOnStart;
        _preferBrowser = preferBrowser;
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

        if (_openOnStart)
        {
            OpenPrimary(_hubUrl, _preferBrowser);
        }
#endif
    }

    public static void OpenPrimary(string url, bool preferBrowser = false)
    {
        if (preferBrowser)
        {
            OpenUrl(url);
            return;
        }
        OpenAppWindow(url);
    }

    public static void OpenAppWindow(string url)
    {
#if WINDOWS
        if (OperatingSystem.IsWindows())
        {
            string? browserExe = FindChromiumAppExecutable();
            if (!string.IsNullOrWhiteSpace(browserExe))
            {
                try
                {
                    var psi = new ProcessStartInfo
                    {
                        FileName = browserExe,
                        UseShellExecute = false,
                    };
                    psi.ArgumentList.Add($"--app={url}");
                    psi.ArgumentList.Add("--window-size=1440,920");
                    Process.Start(psi);
                    return;
                }
                catch
                {
                    // Fall back to default shell browser below.
                }
            }
        }
#endif
        OpenUrl(url);
    }

#if WINDOWS
    private static string? FindChromiumAppExecutable()
    {
        string[] names = ["msedge.exe", "chrome.exe", "brave.exe"];
        foreach (string exe in names)
        {
            string? fromReg = ReadAppPathFromRegistry(exe);
            if (!string.IsNullOrWhiteSpace(fromReg) && File.Exists(fromReg))
            {
                return fromReg;
            }
        }

        string programFiles = Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles);
        string programFilesX86 = Environment.GetFolderPath(Environment.SpecialFolder.ProgramFilesX86);
        string localAppData = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);

        string[] fallbacks =
        [
            Path.Combine(programFilesX86, "Microsoft", "Edge", "Application", "msedge.exe"),
            Path.Combine(programFiles, "Microsoft", "Edge", "Application", "msedge.exe"),
            Path.Combine(programFiles, "Google", "Chrome", "Application", "chrome.exe"),
            Path.Combine(programFilesX86, "Google", "Chrome", "Application", "chrome.exe"),
            Path.Combine(localAppData, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
            Path.Combine(programFiles, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
        ];

        foreach (string candidate in fallbacks)
        {
            if (!string.IsNullOrWhiteSpace(candidate) && File.Exists(candidate))
            {
                return candidate;
            }
        }

        return null;
    }

    private static string? ReadAppPathFromRegistry(string exeName)
    {
        string subKey = $@"SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\{exeName}";
        foreach (var root in new[] { Microsoft.Win32.Registry.CurrentUser, Microsoft.Win32.Registry.LocalMachine })
        {
            try
            {
                using var key = root.OpenSubKey(subKey);
                if (key?.GetValue(null) is string val && !string.IsNullOrWhiteSpace(val))
                {
                    return val.Trim().Trim('"');
                }
            }
            catch
            {
                // Ignore registry access issues.
            }
        }
        return null;
    }
#endif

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

            var openItem = new System.Windows.Forms.ToolStripMenuItem("打开 Sumika Hub 窗口");
            openItem.Font = new System.Drawing.Font(openItem.Font, System.Drawing.FontStyle.Bold);
            openItem.Click += (_, _) => OpenPrimary(_hubUrl, _preferBrowser);
            menu.Items.Add(openItem);

            var openBrowserItem = new System.Windows.Forms.ToolStripMenuItem("在默认浏览器中打开");
            openBrowserItem.Click += (_, _) => OpenUrl(_hubUrl);
            menu.Items.Add(openBrowserItem);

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
                    OpenPrimary(_hubUrl, _preferBrowser);
                }
            };
            _notifyIcon.DoubleClick += (_, _) => OpenPrimary(_hubUrl, _preferBrowser);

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
