using System;
using System.Diagnostics;
using System.IO;
using System.Threading;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Threading;
using QuizLock.Windows;
using Forms = System.Windows.Forms;

namespace QuizLock.Agent
{
    internal sealed class Program : Application
    {
        private readonly Forms.NotifyIcon tray = new Forms.NotifyIcon();
        private readonly DispatcherTimer timer = new DispatcherTimer();
        private readonly SystemMute systemMute = new SystemMute();
        private readonly PlaybackPause playback = new PlaybackPause();
        private Process runtime;
        private bool busy;
        private bool licensePrompted;
        private string updatePrompted;
        private readonly EventWaitHandle showWindow;
        private readonly bool openWindow;
        private GuardWindow control;
        private Forms.ToolStripItem enableMenu;

        private Program(EventWaitHandle showWindow, bool openWindow)
        {
            this.showWindow = showWindow;
            this.openWindow = openWindow;
        }

        [STAThread]
        private static void Main(string[] args)
        {
            bool created;
            var session = Process.GetCurrentProcess().SessionId;
            var showName = "Local\\QuizLock.Agent.Show." + session;
            var open = Array.IndexOf(args, "--settings") >= 0;
            using (var mutex = new Mutex(true, "Local\\QuizLock.Agent." + session, out created))
            {
                if (!created)
                {
                    if (open)
                    {
                        try { using (var signal = EventWaitHandle.OpenExisting(showName)) signal.Set(); }
                        catch (WaitHandleCannotBeOpenedException) { }
                    }
                    return;
                }
                using (var signal = new EventWaitHandle(false, EventResetMode.AutoReset, showName)) new Program(signal, open).Run();
            }
        }

        protected override void OnStartup(StartupEventArgs args)
        {
            ShutdownMode = ShutdownMode.OnExplicitShutdown;
            var menu = new Forms.ContextMenuStrip();
            menu.Items.Add("打开控制面板", null, (sender, e) => Dispatcher.BeginInvoke(new Action(ShowControl)));
            enableMenu = menu.Items.Add("启动定时锁屏（无需密码）", null, (sender, e) => Dispatcher.BeginInvoke(new Action(async () => { ShowControl(); await control.Enable(); })));
            enableMenu.Enabled = false;
            menu.Items.Add(new Forms.ToolStripSeparator());
            menu.Items.Add("产品授权", null, (sender, e) => Dispatcher.BeginInvoke(new Action(() => new LicenseWindow().ShowDialog())));
            menu.Items.Add("版本更新", null, (sender, e) => Dispatcher.BeginInvoke(new Action(() => new UpdateWindow().ShowDialog())));
            menu.Items.Add("锁屏间隔与选题范围", null, (sender, e) => Dispatcher.BeginInvoke(new Action(() => new SettingsWindow().ShowDialog())));
            menu.Items.Add("修改管理密码", null, (sender, e) => Dispatcher.BeginInvoke(new Action(() => new PasswordChangeWindow().ShowDialog())));
            menu.Items.Add("管理密码并停止定时锁屏", null, (sender, e) => Dispatcher.BeginInvoke(new Action(Password)));
            tray.Icon = System.Drawing.SystemIcons.Information;
            tray.Text = "答题锁屏 · 正在连接本机服务";
            tray.ContextMenuStrip = menu;
            tray.DoubleClick += (sender, e) => Dispatcher.BeginInvoke(new Action(ShowControl));
            tray.Visible = true;
            timer.Interval = TimeSpan.FromSeconds(1);
            timer.Tick += Poll;
            timer.Start();
            base.OnStartup(args);
            if (openWindow) ShowControl();
        }

        private void ShowControl()
        {
            if (control == null)
            {
                control = new GuardWindow(Password);
                control.Closed += (sender, args) => control = null;
                control.Show();
            }
            if (control.WindowState == WindowState.Minimized) control.WindowState = WindowState.Normal;
            control.Activate();
        }

        private async void Poll(object sender, EventArgs args)
        {
            if (showWindow.WaitOne(0)) ShowControl();
            if (busy) return;
            busy = true;
            try
            {
                var reply = await Task.Run(() => ControlClient.Send(new Request { op = "status" }));
                if (!reply.ok || reply.status == null) { enableMenu.Enabled = false; tray.Text = "答题锁屏 · 本机服务暂不可用"; return; }
                var state = reply.status;
                enableMenu.Enabled = state.mode == "suspended" && state.phase == "Exempt" && state.passwordReady && state.update?.state != "installing";
                if (state.update?.state == "available" && state.update.release?.id != updatePrompted && state.phase != "Locked" && state.phase != "StartingQuiz")
                {
                    updatePrompted = state.update.release.id;
                    tray.ShowBalloonTip(8000, "客户端有新版本", "版本 " + state.update.release.version + " 已发布，请从托盘“版本更新”输入管理密码后更新。", Forms.ToolTipIcon.Info);
                }
                if (!licensePrompted)
                {
                    licensePrompted = true;
                    if (state.license?.authorized != true && state.phase != "Locked" && state.phase != "StartingQuiz") tray.ShowBalloonTip(8000, "设备未授权", "到点仅锁屏，不出题。可从托盘“产品授权”粘贴授权码。", Forms.ToolTipIcon.Info);
                }
                var phase = state.mode == "suspended" ? "本次已停用" : state.phase == "Counting" ? "剩余 " + state.remainingSeconds + " 秒" : state.phase == "NotReady" ? "待就绪" : state.lockOnly ? "锁屏中" : "答题中";
                tray.Text = "答题锁屏 · " + phase + " · " + state.questionCount + "题" + (state.connected ? " · 在线" : " · 离线");
                if (state.license?.authorized != true) tray.Text = "答题锁屏 · " + phase + " · " + (state.license?.label ?? "未授权") + " · 不出题";
                else if (state.license.state == "expiring") tray.Text = "答题锁屏 · " + phase + " · 授权即将到期";
                var locked = state.phase == "StartingQuiz" || state.phase == "Locked";
                systemMute.Apply(locked);
                if (!locked) ReminderWindow.Present(state.reminders);
                if (locked && !string.IsNullOrEmpty(state.playUrl) && (runtime == null || runtime.HasExited))
                {
                    var profile = state.profilePath;
                    if (string.IsNullOrEmpty(profile)) return;
                    var root = Directory.GetParent(AppDomain.CurrentDomain.BaseDirectory.TrimEnd(Path.DirectorySeparatorChar)).FullName;
                    runtime?.Dispose();
                    runtime = Process.Start(new ProcessStartInfo(Path.Combine(root, "Runtime", "SafeExamBrowser.exe"), "\"" + profile + "\"") { UseShellExecute = false });
                    ControlClient.Send(new Request { op = "started", token = state.token, cycleId = state.cycleId, runtimePid = runtime.Id });
                }
                if (state.phase == "Restoring" && state.restoreAuthorized && !state.sessionRunning && (runtime == null || runtime.HasExited))
                {
                    ControlClient.Send(new Request { op = "restored", token = state.token, cycleId = state.cycleId });
                }
                await playback.Apply(locked, !ExamShellRunning());
            }
            catch (Exception) { tray.Text = "答题锁屏 · 等待恢复当前周期"; }
            finally { busy = false; }
        }

        private bool ExamShellRunning()
        {
            if (runtime != null && !runtime.HasExited) return true;
            return Process.GetProcessesByName("SafeExamBrowser").Length > 0 || Process.GetProcessesByName("SafeExamBrowser.Client").Length > 0;
        }

        private void Password()
        {
            var window = new Window { Title = "停用定时锁屏", Width = 430, Height = 300, WindowStartupLocation = WindowStartupLocation.CenterScreen, Topmost = true };
            var panel = new StackPanel { Margin = new Thickness(24) };
            panel.Children.Add(new TextBlock { Text = "密码正确后停用本次运行的定时锁屏。程序重新启动后自动开启守护；也可从控制面板或托盘立即启动，无需再次验证密码。", TextWrapping = TextWrapping.Wrap });
            var input = new PasswordBox { Margin = new Thickness(0, 18, 0, 18), FontSize = 18 };
            panel.Children.Add(input);
            var button = new Button { Content = "验证并停用本次守护", Height = 36 };
            button.Click += (sender, args) =>
            {
                if (ControlClient.Password(input.Password)) window.Close();
                else MessageBox.Show(window, "密码错误或验证暂不可用，请稍后重试。", "验证未通过");
                input.Clear();
            };
            panel.Children.Add(button);
            var cancel = new Button { Content = "关闭", Height = 32, Margin = new Thickness(0, 8, 0, 0), IsCancel = true };
            cancel.Click += (sender, args) => window.Close();
            panel.Children.Add(cancel); window.Content = panel; window.ShowDialog();
        }

        protected override void OnExit(ExitEventArgs args) { timer.Stop(); tray.Dispose(); runtime?.Dispose(); base.OnExit(args); }
    }
}
