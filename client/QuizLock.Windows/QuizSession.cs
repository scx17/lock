using System;
using System.Threading;
using System.Threading.Tasks;
using System.Windows;

namespace QuizLock.Windows
{
    public sealed class QuizSession : IDisposable
    {
        private readonly string token;
        private readonly Func<bool> shutdown;
        private readonly Timer timer;
        private int busy;
        private bool disposed;

        public QuizSession(string url, Func<bool> shutdown)
        {
            token = ControlClient.Token(url);
            this.shutdown = shutdown;
            timer = new Timer(Poll, null, 500, 1000);
        }

        private async void Poll(object ignored)
        {
            if (disposed || string.IsNullOrEmpty(token) || Interlocked.Exchange(ref busy, 1) != 0) return;
            try
            {
                var reply = await Task.Run(() => ControlClient.Send(new Request { op = "status" }));
                var app = Application.Current;
                if (!reply.ok || reply.status == null || app == null || app.Dispatcher.HasShutdownStarted) return;
                var state = reply.status;
                if (state.token != token) return;
                if (state.phase == "StartingQuiz") ControlClient.Send(new Request { op = "ready", token = token, cycleId = state.cycleId });
                await app.Dispatcher.InvokeAsync(new Action(() =>
                {
                    if (disposed) return;
                    ReminderWindow.Present(state.reminders);
                    if (state.restoreAuthorized && ControlClient.Authorized("http://127.0.0.1/play/" + token)) shutdown();
                }));
            }
            catch (InvalidOperationException) { }
            catch (OperationCanceledException) { }
            finally { Interlocked.Exchange(ref busy, 0); }
        }

        public void Dispose() { disposed = true; timer.Dispose(); }
    }
}
