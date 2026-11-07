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

        [STAThread]
        private static void Main()
        {
            bool created;
            using (var mutex = new Mutex(true, "Local\\QuizLock.Agent." + Process.GetCurrentProcess().SessionId, out created))
            {
                if (!created) return;
                new Program().Run();
            }
        }

        protected override void OnStartup(StartupEventArgs args)
        {
            ShutdownMode = ShutdownMode.OnExplicitShutdown;
            var menu = new Forms.ContextMenuStrip();
            menu.Items.Add("产品授权", null, (sender, e) => Dispatcher.BeginInvoke(new Action(() => new LicenseWindow().ShowDialog())));
            menu.Items.Add("版本更新", null, (sender, e) => Dispatcher.BeginInvoke(new Action(() => new UpdateWindow().ShowDialog())));
            menu.Items.Add("锁屏间隔与选题范围", null, (sender, e) => Dispatcher.BeginInvoke(new Action(() => new SettingsWindow().ShowDialog())));
            menu.Items.Add("修改管理密码", null, (sender, e) => Dispatcher.BeginInvoke(new Action(() => new PasswordChangeWindow().ShowDialog())));
            menu.Items.Add("管理密码并停止定时锁屏", null, (sender, e) => Dispatcher.BeginInvoke(new Action(Password)));
            tray.Icon = System.Drawing.SystemIcons.Information;
            tray.Text = "答题锁屏 · 正在连接本机服务";
            tray.ContextMenuStrip = menu;
            tray.Visible = true;
            timer.Interval = TimeSpan.FromSeconds(1);
            timer.Tick += Poll;
            timer.Start();
            base.OnStartup(args);
        }

        private async void Poll(object sender, EventArgs args)
        {
            if (busy) return;
            busy = true;
            try
            {
                var reply = await Task.Run(() => ControlClient.Send(new Request { op = "status" }));
                if (!reply.ok || reply.status == null) { tray.Text = "答题锁屏 · 本机服务暂不可用"; return; }
                var state = reply.status;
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
                var phase = state.mode == "suspended" ? "持续停用" : state.phase == "Counting" ? "剩余 " + state.remainingSeconds + " 秒" : state.phase == "NotReady" ? "待就绪" : state.lockOnly ? "锁屏中" : "答题中";
                tray.Text = "答题锁屏 · " + phase + " · " + state.questionCount + "题" + (state.connected ? " · 在线" : " · 离线");
                if (state.license?.authorized != true) tray.Text = "答题锁屏 · " + phase + " · " + (state.license?.label ?? "未授权") + " · 不出题";
                else if (state.license.state == "expiring") tray.Text = "答题锁屏 · " + phase + " · 授权即将到期";
                var locked = state.phase == "StartingQuiz" || state.phase == "Locked";
                systemMute.Apply(locked);
                playback.Apply(locked, !ExamShellRunning());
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
            var window = new Window { Title = "持续停用定时锁屏", Width = 430, Height = 250, WindowStartupLocation = WindowStartupLocation.CenterScreen, Topmost = true };
            var panel = new StackPanel { Margin = new Thickness(24) };
            panel.Children.Add(new TextBlock { Text = "密码正确后会持续停用定时锁屏，重启或断网后保持；需在后台明确重新启用。", TextWrapping = TextWrapping.Wrap });
            var input = new PasswordBox { Margin = new Thickness(0, 18, 0, 18), FontSize = 18 };
            panel.Children.Add(input);
            var button = new Button { Content = "验证并持续停用", Height = 36 };
            button.Click += (sender, args) =>
            {
                if (ControlClient.Password(input.Password)) window.Close();
                else MessageBox.Show(window, "密码错误或验证暂不可用，请稍后重试。", "验证未通过");
                input.Clear();
            };
            panel.Children.Add(button); window.Content = panel; window.ShowDialog();
        }

        protected override void OnExit(ExitEventArgs args) { timer.Stop(); tray.Dispose(); runtime?.Dispose(); base.OnExit(args); }
    }
}
