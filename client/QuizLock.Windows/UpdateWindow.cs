using System;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Threading;

namespace QuizLock.Windows
{
    public sealed class UpdateWindow : Window
    {
        private readonly TextBlock versions = new TextBlock { TextWrapping = TextWrapping.Wrap };
        private readonly TextBlock notes = new TextBlock { TextWrapping = TextWrapping.Wrap, Margin = new Thickness(0, 12, 0, 12) };
        private readonly TextBlock message = new TextBlock { TextWrapping = TextWrapping.Wrap, Margin = new Thickness(0, 12, 0, 12) };
        private readonly PasswordBox password = new PasswordBox { Margin = new Thickness(0, 8, 0, 12) };
        private readonly Button install = new Button { Content = "验证密码并更新", Height = 34, IsEnabled = false };
        private readonly DispatcherTimer timer = new DispatcherTimer { Interval = TimeSpan.FromSeconds(1) };
        private string releaseId;
        private bool busy;
        private string actionError;

        public UpdateWindow()
        {
            Title = "客户端版本更新";
            Width = 520; Height = 510; MinWidth = 430; MinHeight = 410;
            WindowStartupLocation = WindowStartupLocation.CenterScreen;
            var panel = new StackPanel { Margin = new Thickness(24) };
            panel.Children.Add(versions);
            panel.Children.Add(notes);
            panel.Children.Add(new TextBlock { Text = "更新保留题库、授权、密码和设置。正在锁屏答题时会等待桌面恢复后安装，安装期间客户端会暂时重启。", TextWrapping = TextWrapping.Wrap });
            panel.Children.Add(message);
            panel.Children.Add(new TextBlock { Text = "本机管理密码" });
            panel.Children.Add(password);
            panel.Children.Add(install);
            var check = new Button { Content = "检查新版本", Height = 34, Margin = new Thickness(0, 10, 0, 0) };
            panel.Children.Add(check);
            Content = new ScrollViewer { Content = panel, VerticalScrollBarVisibility = ScrollBarVisibility.Auto };
            install.Click += async (sender, args) =>
            {
                if (busy || releaseId == null) return;
                busy = true; install.IsEnabled = false;
                var value = password.Password; password.Clear();
                try
                {
                    var reply = await Task.Run(() => ControlClient.Send(new Request { op = "requestUpdate", password = value, releaseId = releaseId }));
                    actionError = reply.ok ? null : reply.error;
                }
                catch { actionError = "本机服务暂不可用，请稍后重试。"; }
                finally { busy = false; }
                await Refresh();
            };
            check.Click += async (sender, args) =>
            {
                if (busy) return;
                busy = true; check.IsEnabled = false;
                try
                {
                    var reply = await Task.Run(() => ControlClient.Send(new Request { op = "checkUpdate" }));
                    actionError = reply.ok ? null : reply.error;
                }
                catch { actionError = "本机服务暂不可用，请稍后重试。"; }
                finally { busy = false; check.IsEnabled = true; }
                await Refresh();
            };
            timer.Tick += async (sender, args) => await Refresh();
            Loaded += async (sender, args) => { timer.Start(); await Refresh(); };
            Closed += (sender, args) => timer.Stop();
        }

        private async Task Refresh()
        {
            if (busy) return;
            busy = true;
            try
            {
                var reply = await Task.Run(() => ControlClient.Send(new Request { op = "status" }));
                var update = reply.status?.update;
                if (!reply.ok || update == null) throw new InvalidOperationException();
                versions.Text = "当前版本：" + update.currentVersion + (update.release == null ? "" : "\n可用版本：" + update.release.version);
                notes.Text = update.release?.notes ?? "联网后将自动检查可用版本。";
                releaseId = update.release?.id;
                var labels = new System.Collections.Generic.Dictionary<string, string> { { "idle", "暂无新版本" }, { "available", "输入管理密码即可下载并更新" }, { "downloading", "正在下载，原客户端继续运行" }, { "ready", "下载完成，等待答题桌面恢复后安装" }, { "installing", "正在安装，请稍候" }, { "succeeded", "更新成功" }, { "error", "更新失败，可输入管理密码重试" } };
                message.Text = actionError ?? (!string.IsNullOrEmpty(update.error) ? update.error : !string.IsNullOrEmpty(update.checkError) ? update.checkError : labels.ContainsKey(update.state) ? labels[update.state] : "正在检查版本");
                if (!reply.status.connected) message.Text += "\n当前离线，继续使用已有版本。";
                install.IsEnabled = releaseId != null && (update.state == "available" || update.state == "error");
            }
            catch { message.Text = "本机服务正在重启或暂不可用，恢复后自动刷新。"; install.IsEnabled = false; }
            finally { busy = false; }
        }
    }
}
