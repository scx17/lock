using System;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Media;

namespace QuizLock.Windows
{
    public sealed class LicenseWindow : Window
    {
        private readonly TextBlock status = new TextBlock { TextWrapping = TextWrapping.Wrap };
        private readonly TextBox machine = new TextBox { IsReadOnly = true, FontFamily = new FontFamily("Consolas"), FontSize = 13, Margin = new Thickness(0, 6, 0, 6) };
        private readonly TextBox code = new TextBox { AcceptsReturn = true, TextWrapping = TextWrapping.Wrap, VerticalScrollBarVisibility = ScrollBarVisibility.Auto, MinHeight = 110, MaxLength = 4096, Margin = new Thickness(0, 6, 0, 12) };
        private readonly Button activate = new Button { Content = "验证并激活", Height = 36 };

        public LicenseWindow()
        {
            Title = "产品授权"; Width = 620; Height = 500; MinWidth = 480; MinHeight = 450;
            WindowStartupLocation = WindowStartupLocation.CenterScreen;
            var panel = new StackPanel { Margin = new Thickness(24) };
            panel.Children.Add(status);
            panel.Children.Add(new TextBlock { Text = "本机机器码", Margin = new Thickness(0, 18, 0, 0) });
            panel.Children.Add(machine);
            var copy = new Button { Content = "复制机器码", HorizontalAlignment = HorizontalAlignment.Left, Padding = new Thickness(12, 5, 12, 5) };
            copy.Click += (sender, args) => { if (!string.IsNullOrEmpty(machine.Text)) { try { Clipboard.SetText(machine.Text); } catch { machine.SelectAll(); machine.Focus(); } } };
            panel.Children.Add(copy);
            panel.Children.Add(new TextBlock { Text = "粘贴服务端生成的授权码", Margin = new Thickness(0, 18, 0, 0) });
            panel.Children.Add(code); panel.Children.Add(activate);
            panel.Children.Add(new TextBlock { Text = "支持1个月、半年、1年和永久授权，首次激活也无需联网。激活不改变当前锁屏或持续停用状态。", TextWrapping = TextWrapping.Wrap, Margin = new Thickness(0, 12, 0, 0) });
            Content = new ScrollViewer { Content = panel, VerticalScrollBarVisibility = ScrollBarVisibility.Auto };
            activate.Click += Activate;
            Loaded += async (sender, args) => await Refresh();
        }

        private async Task Refresh()
        {
            var reply = await Task.Run(() => ControlClient.Send(new Request { op = "status" }));
            if (!reply.ok || reply.status?.license == null) { status.Text = reply.error ?? "无法读取本机授权"; activate.IsEnabled = false; return; }
            var info = reply.status.license;
            machine.Text = info.machineId ?? "";
            status.Text = info.label + " · " + (info.term == "perpetual" ? "永久" : DateLabel(info.expiresAt));
            if (!string.IsNullOrEmpty(info.lastCalibratedAt)) status.Text += "\n上次校时：" + DateLabel(info.lastCalibratedAt);
            activate.IsEnabled = machine.Text.Length > 0;
        }

        private static string DateLabel(string value)
        {
            DateTimeOffset date;
            return DateTimeOffset.TryParse(value, out date) ? date.ToLocalTime().ToString("yyyy-MM-dd HH:mm:ss") + "（本地时间）" : "尚无到期时间";
        }

        private async void Activate(object sender, RoutedEventArgs args)
        {
            activate.IsEnabled = false;
            var input = code.Text;
            var reply = await Task.Run(() => ControlClient.Send(new Request { op = "activate", licenseCode = input }));
            if (reply.ok) { code.Clear(); await Refresh(); MessageBox.Show(this, "授权已保存，下一周期生效。已停用的设备仍保持停用。", "激活完成"); }
            else { status.Text = reply.error ?? "激活未成功"; activate.IsEnabled = true; }
        }
    }
}
