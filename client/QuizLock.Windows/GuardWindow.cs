using System;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Threading;

namespace QuizLock.Windows
{
    public sealed class GuardWindow : Window
    {
        private readonly TextBlock state = new TextBlock { FontSize = 22, TextWrapping = TextWrapping.Wrap, Margin = new Thickness(0, 0, 0, 12) };
        private readonly TextBlock details = new TextBlock { TextWrapping = TextWrapping.Wrap };
        private readonly TextBlock message = new TextBlock { TextWrapping = TextWrapping.Wrap, Margin = new Thickness(0, 12, 0, 0) };
        private readonly Button enable = new Button { Content = "启动定时锁屏（无需密码）", Height = 42, Margin = new Thickness(0, 18, 0, 0), IsEnabled = false };
        private readonly DispatcherTimer timer = new DispatcherTimer { Interval = TimeSpan.FromSeconds(1) };
        private bool refreshing;
        private bool starting;
        private bool closed;

        public GuardWindow(Action suspend)
        {
            Title = "答题锁屏控制面板";
            Width = Math.Min(520, SystemParameters.WorkArea.Width); Height = Math.Min(620, SystemParameters.WorkArea.Height);
            MinWidth = Math.Min(440, Width); MinHeight = Math.Min(480, Height);
            WindowStartupLocation = WindowStartupLocation.CenterScreen;
            var panel = new StackPanel { Margin = new Thickness(24) };
            panel.Children.Add(state); panel.Children.Add(details); panel.Children.Add(enable);
            Add(panel, "管理密码停用", suspend);
            Add(panel, "锁屏间隔与选题范围", () => new SettingsWindow { Owner = this }.ShowDialog());
            Add(panel, "版本更新", () => new UpdateWindow { Owner = this }.ShowDialog());
            Add(panel, "产品授权", () => new LicenseWindow { Owner = this }.ShowDialog());
            panel.Children.Add(message);
            panel.Children.Add(new TextBlock { Text = "停用仅对本次运行有效，程序重新启动后自动开启守护；也可直接启动，无需验证密码。关闭此窗口不会停止后台守护。", TextWrapping = TextWrapping.Wrap, Margin = new Thickness(0, 16, 0, 0) });
            var shell = new DockPanel();
            var close = new Button { Content = "关闭", Height = 34, MinWidth = 100, HorizontalAlignment = HorizontalAlignment.Right, Margin = new Thickness(24, 8, 24, 16), IsCancel = true };
            close.Click += (sender, args) => Close();
            DockPanel.SetDock(close, Dock.Bottom); shell.Children.Add(close);
            shell.Children.Add(new ScrollViewer { Content = panel, VerticalScrollBarVisibility = ScrollBarVisibility.Auto });
            Content = shell;
            enable.Click += async (sender, args) => await Enable();
            timer.Tick += async (sender, args) => await Refresh();
            Loaded += async (sender, args) => { timer.Start(); await Refresh(); };
            Closed += (sender, args) => { closed = true; timer.Stop(); };
        }

        private static void Add(Panel panel, string title, Action action)
        {
            var button = new Button { Content = title, Height = 36, Margin = new Thickness(0, 8, 0, 0) };
            button.Click += (sender, args) => action();
            panel.Children.Add(button);
        }

        public async Task Enable()
        {
            if (starting) return;
            starting = true; enable.IsEnabled = false;
            try
            {
                var reply = await Task.Run(() => ControlClient.Send(new Request { op = "enable" }));
                if (!closed) message.Text = reply.ok ? "已启用，到达设定间隔后自动锁屏。" : reply.error ?? "暂时无法启用，请重试。";
            }
            finally { starting = false; }
            await Refresh();
        }

        private async Task Refresh()
        {
            if (closed || refreshing || starting) return;
            refreshing = true;
            try
            {
                var reply = await Task.Run(() => ControlClient.Send(new Request { op = "status" }));
                if (closed) return;
                if (!reply.ok || reply.status == null)
                {
                    state.Text = "正在连接系统服务"; details.Text = reply.error ?? "服务恢复后自动刷新。"; enable.IsEnabled = false;
                    return;
                }
                var current = reply.status;
                state.Text = current.mode == "suspended" ? "定时锁屏已停用" : current.phase == "Counting" ? "守护中 · " + current.remainingSeconds + " 秒后锁屏" : current.phase == "Locked" || current.phase == "StartingQuiz" ? "本轮锁屏中" : current.phase == "Restoring" ? "正在恢复桌面" : "守护已启用 · 正在准备";
                details.Text = "当前版本：" + current.update?.currentVersion + "\n锁屏间隔：" + current.intervalSeconds + " 秒\n" + (current.license?.label ?? "未授权") + (current.connected ? " · 在线" : " · 离线使用本机配置");
                enable.Content = current.mode == "enabled" ? "定时锁屏已启用" : "启动定时锁屏（无需密码）";
                enable.IsEnabled = !starting && current.mode == "suspended" && current.phase == "Exempt" && current.passwordReady && current.update?.state != "installing";
                if (!string.IsNullOrEmpty(current.lastError)) details.Text += "\n" + current.lastError;
            }
            finally { refreshing = false; }
        }
    }
}
