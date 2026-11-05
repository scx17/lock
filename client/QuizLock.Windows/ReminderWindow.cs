using System;
using System.Collections.Generic;
using System.Windows;
using System.Windows.Controls;

namespace QuizLock.Windows
{
    public sealed class ReminderWindow : Window
    {
        private static readonly HashSet<string> shown = new HashSet<string>();

        private ReminderWindow(ReminderInfo info)
        {
            Title = "答题锁屏 · 提醒";
            Width = 440;
            Height = 280;
            WindowStartupLocation = WindowStartupLocation.CenterScreen;
            Topmost = true;
            var panel = new DockPanel { Margin = new Thickness(24) };
            var close = new Button { Content = "知道了", Height = 36, Margin = new Thickness(0, 18, 0, 0) };
            close.Click += (sender, args) => Close();
            DockPanel.SetDock(close, Dock.Bottom);
            panel.Children.Add(close);
            panel.Children.Add(new ScrollViewer { Content = new TextBlock { Text = info.content, TextWrapping = TextWrapping.Wrap, FontSize = 18 } });
            Content = panel;
            Loaded += (sender, args) => ControlClient.Send(new Request { op = "displayed", deliveryId = info.deliveryId });
        }

        public static void Present(IEnumerable<ReminderInfo> reminders)
        {
            if (reminders == null) return;
            foreach (var info in reminders)
            {
                DateTime expires;
                if (string.IsNullOrEmpty(info.deliveryId) || !DateTime.TryParse(info.expiresAt, out expires) || DateTime.UtcNow >= expires.ToUniversalTime() || !shown.Add(info.deliveryId)) continue;
                new ReminderWindow(info).Show();
            }
        }
    }
}
