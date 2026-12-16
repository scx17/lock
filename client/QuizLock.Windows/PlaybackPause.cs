using System;
using System.IO;
using System.Linq;
using System.Runtime.InteropServices;
using System.Threading;
using System.Threading.Tasks;
using Windows.Foundation.Metadata;
using Windows.Media;
using Windows.Media.Control;
using PlaybackStatus = Windows.Media.Control.GlobalSystemMediaTransportControlsSessionPlaybackStatus;

namespace QuizLock.Windows
{
    internal enum PlaybackAction { None, Pause, Resume, Forget }

    public sealed class PlaybackPause
    {
        private readonly string path;
        private GlobalSystemMediaTransportControlsSessionManager manager;

        public PlaybackPause() : this(Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "QuizLock", "playback-pause.txt")) { }

        internal PlaybackPause(string path) { this.path = path; }

        internal static PlaybackAction Decide(bool locked, bool onUserDesktop, bool recorded, PlaybackStatus? status)
        {
            if (locked) return status == PlaybackStatus.Playing ? PlaybackAction.Pause : PlaybackAction.None;
            if (!recorded || !onUserDesktop) return PlaybackAction.None;
            switch (status)
            {
                case PlaybackStatus.Paused: return PlaybackAction.Resume;
                case PlaybackStatus.Changing:
                case PlaybackStatus.Opened: return PlaybackAction.None;
                default: return PlaybackAction.Forget;
            }
        }

        public async Task Apply(bool locked, bool onUserDesktop)
        {
            if (!locked && (!onUserDesktop || !File.Exists(path))) return;
            try
            {
                if (manager == null && !ApiInformation.IsTypePresent("Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager")) return;
                using (var timeout = new CancellationTokenSource(TimeSpan.FromSeconds(1)))
                {
                    var cancellation = timeout.Token;
                    if (manager == null) manager = await GlobalSystemMediaTransportControlsSessionManager.RequestAsync().AsTask(cancellation);
                    var recorded = File.Exists(path) ? File.ReadAllText(path).Trim() : null;
                    var sessions = manager.GetSessions();
                    var player = sessions.FirstOrDefault(session => session.SourceAppUserModelId == recorded);
                    if (locked && player == null) player = sessions.FirstOrDefault(IsPlayingVideo);
                    var info = player?.GetPlaybackInfo();

                    switch (Decide(locked, onUserDesktop, recorded != null, info?.PlaybackStatus))
                    {
                        case PlaybackAction.Pause:
                            if (info.Controls.IsPauseEnabled && await player.TryPauseAsync().AsTask(cancellation) &&
                                await WaitFor(player, PlaybackStatus.Paused, cancellation) && recorded != player.SourceAppUserModelId)
                                MediaStateFile.Write(path, player.SourceAppUserModelId);
                            break;
                        case PlaybackAction.Resume:
                            if (info.Controls.IsPlayEnabled && await player.TryPlayAsync().AsTask(cancellation) &&
                                await WaitFor(player, PlaybackStatus.Playing, cancellation)) File.Delete(path);
                            break;
                        case PlaybackAction.Forget:
                            File.Delete(path);
                            break;
                    }
                }
            }
            catch (COMException) { }
            catch (IOException) { }
            catch (UnauthorizedAccessException) { }
            catch (OperationCanceledException) { }
        }

        private static bool IsPlayingVideo(GlobalSystemMediaTransportControlsSession session)
        {
            var info = session.GetPlaybackInfo();
            return info.PlaybackStatus == PlaybackStatus.Playing && info.Controls.IsPauseEnabled &&
                (info.PlaybackType == MediaPlaybackType.Video ||
                 string.Equals(session.SourceAppUserModelId, "哔哩哔哩.exe", StringComparison.OrdinalIgnoreCase) ||
                 string.Equals(session.SourceAppUserModelId, "bilibili.exe", StringComparison.OrdinalIgnoreCase));
        }

        private static async Task<bool> WaitFor(GlobalSystemMediaTransportControlsSession session, PlaybackStatus status, CancellationToken cancellation)
        {
            // 媒体会话接受命令后仍会异步更新播放状态，等到播放器确认再保存恢复记录。
            for (var attempt = 0; attempt < 8; attempt++)
            {
                if (session.GetPlaybackInfo().PlaybackStatus == status) return true;
                await Task.Delay(75, cancellation);
            }
            return false;
        }
    }
}
