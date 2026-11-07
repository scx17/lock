using System;
using System.Diagnostics;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;

namespace QuizLock.Windows
{
    public struct PlaybackDecision
    {
        public bool Holding;
        public bool PressSpace;
    }

    public sealed class PlaybackPause
    {
        public static PlaybackDecision Decide(bool holding, bool playerFound, bool locked, bool onUserDesktop)
        {
            if (!onUserDesktop) return new PlaybackDecision { Holding = holding, PressSpace = false };
            if (locked)
            {
                if (holding || !playerFound) return new PlaybackDecision { Holding = holding, PressSpace = false };
                return new PlaybackDecision { Holding = true, PressSpace = true };
            }
            if (!holding || !playerFound) return new PlaybackDecision { Holding = false, PressSpace = false };
            return new PlaybackDecision { Holding = false, PressSpace = true };
        }

        private readonly string path;
        private bool resumeSent;

        public PlaybackPause() : this(Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "QuizLock", "playback-pause.txt")) { }

        public PlaybackPause(string path) { this.path = path; }

        public void Apply(bool locked, bool onUserDesktop)
        {
            try
            {
                var holding = File.Exists(path);
                var window = onUserDesktop ? FindPlayer() : IntPtr.Zero;
                var decision = Decide(holding, window != IntPtr.Zero, locked, onUserDesktop);
                if (decision.PressSpace && !(resumeSent && !locked))
                {
                    if (!PressSpace(window)) return;
                    if (decision.Holding) Remember();
                    else resumeSent = true;
                }
                if (!decision.Holding) Forget();
            }
            catch (IOException) { }
            catch (UnauthorizedAccessException) { }
        }

        public static string Diagnose()
        {
            var report = new StringBuilder();
            var found = FindPlayer();
            if (found == IntPtr.Zero) report.AppendLine("NONE");
            else
            {
                uint pid;
                GetWindowThreadProcessId(found, out pid);
                report.AppendLine("FOUND process=" + ProcessName(pid) + " title=" + WindowTitle(found));
            }
            var listed = 0;
            EnumWindows((hwnd, l) =>
            {
                if (listed >= 12 || !IsWindowVisible(hwnd)) return true;
                uint pid;
                GetWindowThreadProcessId(hwnd, out pid);
                var name = ProcessName(pid);
                var title = WindowTitle(hwnd);
                if (name.IndexOf("bili", StringComparison.OrdinalIgnoreCase) < 0 && name.IndexOf("哔哩", StringComparison.OrdinalIgnoreCase) < 0 && title.IndexOf("bili", StringComparison.OrdinalIgnoreCase) < 0 && title.IndexOf("哔哩", StringComparison.OrdinalIgnoreCase) < 0) return true;
                listed++;
                report.AppendLine("WIN process=" + name + " title=" + title);
                return true;
            }, IntPtr.Zero);
            return report.ToString();
        }

        public static bool PressSpaceOnPlayer()
        {
            var window = FindPlayer();
            return window != IntPtr.Zero && PressSpace(window);
        }

        private void Remember()
        {
            var directory = Path.GetDirectoryName(path);
            if (!string.IsNullOrEmpty(directory)) Directory.CreateDirectory(directory);
            File.WriteAllText(path, "1");
        }

        private void Forget()
        {
            if (File.Exists(path)) File.Delete(path);
            resumeSent = false;
        }

        private static bool PressSpace(IntPtr window)
        {
            if (!Focus(window)) return false;
            Thread.Sleep(120);
            if (!SameProcess(window, GetForegroundWindow())) return false;
            keybd_event(0x20, 0x39, 0, UIntPtr.Zero);
            keybd_event(0x20, 0x39, 2, UIntPtr.Zero);
            Thread.Sleep(80);
            return true;
        }

        private static bool Focus(IntPtr window)
        {
            if (IsIconic(window)) ShowWindow(window, 9);
            var foreground = GetForegroundWindow();
            var thisThread = GetCurrentThreadId();
            var foreThread = GetWindowThreadProcessId(foreground, out _);
            var targetThread = GetWindowThreadProcessId(window, out _);
            var attachedFore = false;
            var attachedTarget = false;
            if (foreThread != 0 && foreThread != thisThread) attachedFore = AttachThreadInput(thisThread, foreThread, true);
            if (targetThread != 0 && targetThread != thisThread && targetThread != foreThread) attachedTarget = AttachThreadInput(thisThread, targetThread, true);
            BringWindowToTop(window);
            SetForegroundWindow(window);
            if (attachedTarget) AttachThreadInput(thisThread, targetThread, false);
            if (attachedFore) AttachThreadInput(thisThread, foreThread, false);
            if (SameProcess(window, GetForegroundWindow())) return true;
            keybd_event(0x12, 0, 0, UIntPtr.Zero);
            keybd_event(0x12, 0, 2, UIntPtr.Zero);
            SetForegroundWindow(window);
            return SameProcess(window, GetForegroundWindow());
        }

        private static bool SameProcess(IntPtr left, IntPtr right)
        {
            uint leftPid, rightPid;
            GetWindowThreadProcessId(left, out leftPid);
            GetWindowThreadProcessId(right, out rightPid);
            return leftPid != 0 && leftPid == rightPid;
        }

        private static IntPtr FindPlayer()
        {
            IntPtr best = IntPtr.Zero;
            var bestScore = -1;
            EnumWindows((hwnd, l) =>
            {
                if (!IsWindowVisible(hwnd)) return true;
                uint pid;
                GetWindowThreadProcessId(hwnd, out pid);
                var name = ProcessName(pid);
                var title = WindowTitle(hwnd);
                if (!IsPlayer(name, title)) return true;
                RECT rect;
                GetWindowRect(hwnd, out rect);
                var width = rect.Right - rect.Left;
                var height = rect.Bottom - rect.Top;
                int score;
                if (IsIconic(hwnd)) score = 800 * 600;
                else if (width < 160 || height < 120) return true;
                else score = width * height;
                if (IsPlayerProcess(name)) score += 10000000;
                if (score > bestScore)
                {
                    bestScore = score;
                    best = hwnd;
                }
                return true;
            }, IntPtr.Zero);
            return best;
        }

        private static bool IsPlayer(string process, string title)
        {
            if (IsPlayerProcess(process)) return true;
            if (string.IsNullOrEmpty(title)) return false;
            if (title.IndexOf("哔哩哔哩", StringComparison.OrdinalIgnoreCase) >= 0) return true;
            return title.IndexOf("bilibili", StringComparison.OrdinalIgnoreCase) >= 0;
        }

        private static bool IsPlayerProcess(string process)
        {
            return string.Equals(process, "哔哩哔哩", StringComparison.OrdinalIgnoreCase) || string.Equals(process, "Bilibili", StringComparison.OrdinalIgnoreCase);
        }

        private static string ProcessName(uint pid)
        {
            try { return Process.GetProcessById((int)pid).ProcessName; }
            catch (ArgumentException) { return ""; }
            catch (InvalidOperationException) { return ""; }
        }

        private static string WindowTitle(IntPtr hwnd)
        {
            var title = new StringBuilder(512);
            GetWindowText(hwnd, title, title.Capacity);
            return title.ToString();
        }

        private delegate bool EnumProc(IntPtr hwnd, IntPtr lParam);

        [DllImport("user32.dll")] private static extern bool EnumWindows(EnumProc proc, IntPtr lParam);
        [DllImport("user32.dll")] private static extern bool IsWindowVisible(IntPtr hwnd);
        [DllImport("user32.dll")] private static extern bool IsIconic(IntPtr hwnd);
        [DllImport("user32.dll")] private static extern bool ShowWindow(IntPtr hwnd, int command);
        [DllImport("user32.dll")] private static extern bool SetForegroundWindow(IntPtr hwnd);
        [DllImport("user32.dll")] private static extern bool BringWindowToTop(IntPtr hwnd);
        [DllImport("user32.dll")] private static extern IntPtr GetForegroundWindow();
        [DllImport("user32.dll")] private static extern uint GetWindowThreadProcessId(IntPtr hwnd, out uint pid);
        [DllImport("user32.dll")] private static extern bool AttachThreadInput(uint from, uint to, bool attach);
        [DllImport("user32.dll")] private static extern bool GetWindowRect(IntPtr hwnd, out RECT rect);
        [DllImport("user32.dll", CharSet = CharSet.Unicode)] private static extern int GetWindowText(IntPtr hwnd, StringBuilder text, int count);
        [DllImport("kernel32.dll")] private static extern uint GetCurrentThreadId();
        [DllImport("user32.dll")] private static extern void keybd_event(byte key, byte scan, uint flags, UIntPtr extra);

        private struct RECT
        {
            public int Left;
            public int Top;
            public int Right;
            public int Bottom;
        }
    }
}
