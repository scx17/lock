using System;
using System.Collections.Generic;
using System.Linq;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;

namespace QuizLock.Windows
{
    public sealed class SettingsWindow : Window
    {
        private sealed class Choice
        {
            public long id;
            public string text;
            public override string ToString() => text;
        }

        private readonly CheckBox local = new CheckBox { Content = "使用本机设置（优先于后台）", Margin = new Thickness(0, 12, 0, 12) };
        private readonly TextBox interval = new TextBox { Text = "300" };
        private readonly ComboBox grade = new ComboBox();
        private readonly ComboBox subject = new ComboBox();
        private readonly ComboBox semester = new ComboBox();
        private readonly ComboBox book = new ComboBox();
        private readonly ComboBox mode = new ComboBox();
        private readonly ComboBox from = new ComboBox();
        private readonly ComboBox to = new ComboBox();
        private readonly PasswordBox password = new PasswordBox();
        private readonly TextBlock status = new TextBlock { TextWrapping = TextWrapping.Wrap, Margin = new Thickness(0, 12, 0, 12) };
        private readonly Button save = new Button { Content = "验证密码并保存设置", Height = 36, IsEnabled = false };
        private SettingsView view;
        private bool loading;

        public SettingsWindow()
        {
            Title = "锁屏间隔与选题范围";
            Width = Math.Min(620, SystemParameters.WorkArea.Width); Height = Math.Min(740, SystemParameters.WorkArea.Height);
            MinWidth = Math.Min(500, Width); MinHeight = Math.Min(560, Height);
            WindowStartupLocation = WindowStartupLocation.CenterScreen;
            var panel = new StackPanel { Margin = new Thickness(24) };
            panel.Children.Add(new TextBlock { Text = "设置下一周期生效，不重置当前计时。取消本机设置后使用后台策略。未授权时按所选间隔锁屏，但不出题。", TextWrapping = TextWrapping.Wrap });
            panel.Children.Add(local);
            Add(panel, "锁屏间隔（秒，30～86400）", interval);
            Add(panel, "年级", grade); Add(panel, "科目", subject); Add(panel, "上下册", semester);
            Add(panel, "教材分册", book); Add(panel, "课次范围", mode); Add(panel, "起始课次", from); Add(panel, "结束课次", to);
            Add(panel, "本地管理密码", password);
            panel.Children.Add(status); panel.Children.Add(save);
            var change = new Button { Content = "修改管理密码", Height = 32, Margin = new Thickness(0, 12, 0, 0) };
            change.Click += (sender, args) => new PasswordChangeWindow { Owner = this }.ShowDialog();
            panel.Children.Add(change);
            var shell = new DockPanel();
            var close = new Button { Content = "关闭", Height = 34, MinWidth = 100, HorizontalAlignment = HorizontalAlignment.Right, Margin = new Thickness(24, 8, 24, 16), IsCancel = true };
            close.Click += (sender, args) => Close();
            DockPanel.SetDock(close, Dock.Bottom); shell.Children.Add(close);
            shell.Children.Add(new ScrollViewer { Content = panel, VerticalScrollBarVisibility = ScrollBarVisibility.Auto });
            Content = shell;
            grade.SelectionChanged += FiltersChanged; subject.SelectionChanged += FiltersChanged; semester.SelectionChanged += FiltersChanged;
            book.SelectionChanged += (sender, args) => { if (!loading) UpdateLessons(0, 0); };
            mode.SelectionChanged += (sender, args) => { if (!loading) { UpdateBooks(Selected(book), Selected(from), Selected(to)); UpdateEnabled(); } };
            local.Checked += (sender, args) => UpdateEnabled(); local.Unchecked += (sender, args) => UpdateEnabled();
            save.Click += Save;
            Loaded += Load;
        }

        private static void Add(Panel panel, string title, Control input)
        {
            panel.Children.Add(new TextBlock { Text = title, Margin = new Thickness(0, 10, 0, 4) });
            input.MinHeight = 30; panel.Children.Add(input);
        }

        private static long Selected(ComboBox input) => (input.SelectedItem as Choice)?.id ?? 0;
        private static void Fill(ComboBox input, IEnumerable<Choice> choices, long selected)
        {
            input.ItemsSource = choices.ToList();
            input.SelectedItem = input.Items.OfType<Choice>().FirstOrDefault(item => item.id == selected) ?? input.Items.OfType<Choice>().FirstOrDefault();
        }
        private static string SubjectName(int value) => value == 1 ? "语文" : value == 2 ? "数学" : value == 3 ? "英语" : value == 10 ? "科学" : "道德与法治";

        private async void Load(object sender, RoutedEventArgs args)
        {
            var reply = await Task.Run(() => ControlClient.Send(new Request { op = "settings" }));
            if (!reply.ok || reply.settings == null) { status.Text = reply.error ?? "无法读取本机设置"; return; }
            view = reply.settings; loading = true;
            var policy = view.policy ?? new PolicyInfo { intervalSeconds = 300 };
            var scope = policy.questionScopes?.FirstOrDefault() ?? new ScopeInfo();
            interval.Text = policy.intervalSeconds.ToString();
            Fill(grade, new[] { new Choice { id = 0, text = "不限年级" } }.Concat(Enumerable.Range(2, 5).Select(value => new Choice { id = value, text = value + "年级" })), scope.grades?.FirstOrDefault() ?? 0);
            Fill(subject, new[] { 0, 1, 2, 3, 10, 11 }.Select(value => new Choice { id = value, text = value == 0 ? "不限科目" : SubjectName(value) }), scope.subjectIds?.FirstOrDefault() ?? 0);
            Fill(semester, new[] { new Choice { id = 0, text = "上下册不限" }, new Choice { id = 1, text = "上册" }, new Choice { id = 2, text = "下册" } }, scope.semesters?.FirstOrDefault() == "upper" ? 1 : scope.semesters?.FirstOrDefault() == "lower" ? 2 : 0);
            Fill(mode, new[] { new Choice { id = 0, text = "不限课次" }, new Choice { id = 1, text = "单课" }, new Choice { id = 2, text = "课程范围（包含首尾）" } }, scope.lessonRange == null ? 0 : scope.lessonRange.fromLessonId == scope.lessonRange.toLessonId ? 1 : 2);
            UpdateBooks(scope.lessonRange?.textbookId ?? scope.textbookIds?.FirstOrDefault() ?? 0, scope.lessonRange?.fromLessonId ?? 0, scope.lessonRange?.toLessonId ?? 0);
            local.IsChecked = view.useLocal;
            loading = false; save.IsEnabled = true; UpdateEnabled();
            if ((view.books?.Count ?? 0) == 0) status.Text = "当前仅有离线起步题库，尚无教材课次目录；联网同步后可选择具体课次。年级、科目和上下册可先设置。";
            else if ((policy.questionScopes?.Count ?? 0) > 1) status.Text = "后台使用多组选题范围；启用本机设置后，将使用此处选择的一组范围。";
        }

        private void FiltersChanged(object sender, SelectionChangedEventArgs args)
        {
            if (!loading && view != null) UpdateBooks(0, 0, 0);
        }

        private void UpdateBooks(long selectedBook, long first, long last)
        {
            if (view == null) return;
            var prior = loading; loading = true;
            var items = (view.books ?? new List<BookInfo>()).Where(item => (Selected(grade) == 0 || item.grade == Selected(grade)) && (Selected(subject) == 0 || item.subjectId == Selected(subject)) && (Selected(semester) == 0 || item.semester == (Selected(semester) == 1 ? "upper" : "lower"))).ToList();
            if (selectedBook == 0 && Selected(mode) != 0 && items.Count == 1) selectedBook = items[0].id;
            Fill(book, new[] { new Choice { id = 0, text = "不限教材" } }.Concat(items.Select(item => new Choice { id = item.id, text = item.grade + "年级 " + SubjectName(item.subjectId) + " " + (item.semester == "upper" ? "上册" : "下册") + " · " + item.edition })), selectedBook);
            UpdateLessons(first, last);
            loading = prior; UpdateEnabled();
        }

        private void UpdateLessons(long first, long last)
        {
            if (view == null) return;
            var lessons = (view.lessons ?? new List<LessonInfo>()).Where(item => item.textbookId == Selected(book)).OrderBy(item => item.position).Select(item => new Choice { id = item.id, text = item.position + ". " + item.name }).ToList();
            Fill(from, lessons, first); Fill(to, lessons, last); UpdateEnabled();
        }

        private void UpdateEnabled()
        {
            var enabled = local.IsChecked == true;
            foreach (var input in new Control[] { interval, grade, subject, semester, book, mode }) input.IsEnabled = enabled;
            from.IsEnabled = enabled && Selected(mode) != 0;
            to.IsEnabled = enabled && Selected(mode) == 2;
        }

        private async void Save(object sender, RoutedEventArgs args)
        {
            int seconds;
            if (!int.TryParse(interval.Text, out seconds) || seconds < 30 || seconds > 86400) { status.Text = "间隔需为30～86400秒"; return; }
            var scope = new ScopeInfo();
            if (Selected(grade) != 0) scope.grades = new List<int> { (int)Selected(grade) };
            if (Selected(subject) != 0) scope.subjectIds = new List<int> { (int)Selected(subject) };
            if (Selected(semester) != 0) scope.semesters = new List<string> { Selected(semester) == 1 ? "upper" : "lower" };
            if (Selected(book) != 0) scope.textbookIds = new List<long> { Selected(book) };
            if (local.IsChecked == true && Selected(mode) != 0)
            {
                if (Selected(book) == 0 || Selected(from) == 0 || Selected(to) == 0) { status.Text = "请先选择教材和完整课次"; return; }
                scope.lessonRange = new RangeInfo { textbookId = Selected(book), fromLessonId = Selected(from), toLessonId = Selected(mode) == 1 ? Selected(from) : Selected(to) };
            }
            var input = new SettingsInput { useLocal = local.IsChecked == true, policy = new PolicyInfo { intervalSeconds = seconds, questionScopes = new List<ScopeInfo> { scope } } };
            var secret = password.Password; password.Clear(); save.IsEnabled = false;
            var reply = await Task.Run(() => ControlClient.Send(new Request { op = "saveSettings", password = secret, settings = input }));
            status.Text = reply.ok ? "设置已保存，下一周期生效；当前计时和启停状态保持。" : reply.error ?? "设置未保存";
            save.IsEnabled = true;
        }
    }

    public sealed class PasswordChangeWindow : Window
    {
        public PasswordChangeWindow()
        {
            Title = "修改本地管理密码"; Width = 440; Height = 410; WindowStartupLocation = WindowStartupLocation.CenterOwner;
            var panel = new StackPanel { Margin = new Thickness(24) };
            var old = new PasswordBox(); var next = new PasswordBox(); var confirm = new PasswordBox();
            foreach (var item in new[] { Tuple.Create("原管理密码", old), Tuple.Create("新管理密码", next), Tuple.Create("再次输入新密码", confirm) })
            {
                panel.Children.Add(new TextBlock { Text = item.Item1, Margin = new Thickness(0, 10, 0, 4) }); item.Item2.Height = 30; panel.Children.Add(item.Item2);
            }
            var status = new TextBlock { Text = "密码长度为6～72个UTF-8字节。忘记密码时，可由Windows管理员运行配置脚本重置。", TextWrapping = TextWrapping.Wrap, Margin = new Thickness(0, 12, 0, 12) };
            var save = new Button { Content = "验证旧密码并更改", Height = 36 };
            panel.Children.Add(status); panel.Children.Add(save); Content = panel;
            save.Click += async (sender, args) =>
            {
                if (next.Password != confirm.Password) { status.Text = "两次新密码不一致"; return; }
                var current = old.Password; var value = next.Password; old.Clear(); next.Clear(); confirm.Clear(); save.IsEnabled = false;
                var reply = await Task.Run(() => ControlClient.Send(new Request { op = "changePassword", password = current, newPassword = value }));
                status.Text = reply.ok ? "密码已更改，当前锁屏与启停状态保持。" : reply.error ?? "密码未更改"; save.IsEnabled = true;
            };
        }
    }
}
