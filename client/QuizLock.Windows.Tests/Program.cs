using System;
using System.Collections.Generic;
using System.IdentityModel.Claims;
using System.IdentityModel.Policy;
using System.IO;
using System.Reflection;
using System.Security.Principal;
using System.ServiceModel.Security;
using QuizLock.Windows;
using SafeExamBrowser.Configuration.Contracts;
using SafeExamBrowser.Configuration.DataCompression;
using SafeExamBrowser.Configuration.DataFormats;
using SafeExamBrowser.Logging;
using SafeExamBrowser.Settings;
using SafeExamBrowser.Settings.Security;
using SafeExamBrowser.Settings.Service;
using PlaybackStatus = Windows.Media.Control.GlobalSystemMediaTransportControlsSessionPlaybackStatus;

namespace QuizLock.Windows.Tests
{
    internal sealed class SidPolicy : IAuthorizationPolicy
    {
        private readonly SecurityIdentifier sid;
        public SidPolicy(SecurityIdentifier sid) { this.sid = sid; }
        public string Id => sid.Value;
        public ClaimSet Issuer => ClaimSet.System;
        public bool Evaluate(EvaluationContext context, ref object state) { context.AddClaimSet(this, new DefaultClaimSet(ClaimSet.System, Claim.CreateWindowsSidClaim(sid))); return true; }
    }

    internal static class Program
    {
        private static void Require(bool condition, string message) { if (!condition) throw new InvalidOperationException(message); }

        private static void TestMuteRecord(string directory)
        {
            Directory.CreateDirectory(directory);
            var path = Path.Combine(directory, "lock-mute.txt");
            var audio = new SystemMute(path);
            var muted = false;
            Func<bool, bool> setMuted = value => { muted = value; return true; };
            audio.Apply(true, muted, value =>
            {
                Require(File.ReadAllText(path) == "0", "静音前没有保存原状态");
                return setMuted(value);
            });
            Require(muted, "进入锁屏后没有静音");
            File.SetLastWriteTimeUtc(path, new DateTime(2000, 1, 1, 0, 0, 0, DateTimeKind.Utc));
            var savedAt = File.GetLastWriteTimeUtc(path);
            audio.Apply(true, muted, setMuted);
            Require(File.GetLastWriteTimeUtc(path) == savedAt, "锁屏轮询重写了静音恢复记录");

            File.WriteAllBytes(path, new byte[] { 0 });
            audio.Apply(true, muted, setMuted);
            Require(muted && File.ReadAllText(path) == "0", "锁屏期间未修复损坏记录或提前打开了声音");
            File.WriteAllBytes(path, new byte[] { 0 });
            audio.Apply(false, muted, value => false);
            Require(muted && File.Exists(path), "声音恢复失败后丢失了重试所需的记录");
            audio.Apply(false, muted, setMuted);
            Require(!muted && !File.Exists(path), "解锁后没有从损坏记录恢复声音");

            muted = true;
            audio.Apply(true, muted, setMuted);
            audio.Apply(false, muted, setMuted);
            Require(muted && !File.Exists(path), "解锁时取消了锁屏前主动设置的静音");
        }

        private static int Main()
        {
            var directory = Path.Combine(Path.GetTempPath(), "quizlock-native-test-" + Guid.NewGuid().ToString("N"));
            try
            {
                TestMuteRecord(directory);
                var engaged = LockMute.Decide(false, false, true, false);
                Require(engaged.Holding && !engaged.PreviousMuted && engaged.WriteMute && engaged.Mute, "锁屏没有记下原来有声音并静音");
                var kept = LockMute.Decide(true, false, true, true);
                Require(kept.Holding && !kept.PreviousMuted && !kept.WriteMute, "锁屏期间覆盖了原来的静音状态");
                var forced = LockMute.Decide(true, false, true, false);
                Require(forced.WriteMute && forced.Mute && !forced.PreviousMuted, "锁屏中被取消静音后没有再次静音");
                var restored = LockMute.Decide(true, false, false, true);
                Require(!restored.Holding && restored.WriteMute && !restored.Mute, "解锁没有恢复锁屏前的声音");
                var already = LockMute.Decide(false, false, true, true);
                Require(already.Holding && already.PreviousMuted && !already.WriteMute, "锁屏前已经静音时不应改记成有声音");
                var unchanged = LockMute.Decide(true, true, false, true);
                Require(!unchanged.Holding && !unchanged.WriteMute, "锁屏前已静音时解锁不应打开声音");
                Require(!LockMute.Decide(false, false, false, false).WriteMute, "未锁屏时改动了系统静音");
                Require(PlaybackPause.Decide(true, false, false, PlaybackStatus.Playing) == PlaybackAction.Pause, "锁屏时没有暂停正在播放的视频");
                Require(PlaybackPause.Decide(true, false, true, PlaybackStatus.Playing) == PlaybackAction.Pause, "锁屏期间恢复播放后没有再次暂停");
                Require(PlaybackPause.Decide(true, false, false, PlaybackStatus.Paused) == PlaybackAction.None, "锁屏时动了原本已暂停的视频");
                Require(PlaybackPause.Decide(false, false, true, PlaybackStatus.Paused) == PlaybackAction.None, "还在锁屏桌面时就恢复了播放");
                Require(PlaybackPause.Decide(false, true, true, PlaybackStatus.Paused) == PlaybackAction.Resume, "解锁后没有恢复已暂停的视频");
                Require(PlaybackPause.Decide(false, true, true, null) == PlaybackAction.Forget, "播放器已关闭时没有清理记录");
                Require(PlaybackPause.Decide(false, true, true, PlaybackStatus.Changing) == PlaybackAction.None, "播放状态转换时没有等待回执");
                Require(PlaybackPause.Decide(false, true, false, PlaybackStatus.Paused) == PlaybackAction.None, "解锁时恢复了用户主动暂停的视频");
                var system = new SecurityIdentifier(WellKnownSidType.LocalSystemSid, null);
                var expected = System.ServiceModel.EndpointIdentity.CreateIdentity(Claim.CreateWindowsSidClaim(system));
                var verifier = IdentityVerifier.CreateDefault();
                var trusted = AuthorizationContext.CreateDefaultAuthorizationContext(new List<IAuthorizationPolicy> { new SidPolicy(system) });
                var other = AuthorizationContext.CreateDefaultAuthorizationContext(new List<IAuthorizationPolicy> { new SidPolicy(new SecurityIdentifier(WellKnownSidType.BuiltinUsersSid, null)) });
                Require(verifier.CheckAccess(expected, trusted), "SYSTEM 身份校验不被框架支持");
                Require(!verifier.CheckAccess(expected, other), "普通账户可以伪装 SYSTEM 服务");
                Require(ControlClient.Token("https://example.invalid/play/fake") == null, "外部页面被作为本机授权令牌");
                Require(ControlClient.Token("http://127.0.0.1:1234/play/current") == "current", "本机令牌解析错误");

                var status = new ClientStatus { cycleId = Guid.NewGuid().ToString(), playUrl = "http://127.0.0.1:1234/play/current" };
                var profile = ProfileWriter.Write(directory, status);
                var logger = new Logger();
                var parser = new XmlParser(new GZipCompressor(logger), logger);
                using (var stream = File.OpenRead(profile))
                {
                    Require(parser.CanParse(stream), "SEB 不接受配置编码");
                    stream.Position = 0;
                    var result = parser.TryParse(stream);
                    Require(result.Status == LoadStatus.Success, "SEB 配置解析失败");
                    var assembly = typeof(XmlParser).Assembly;
                    var values = Activator.CreateInstance(assembly.GetType("SafeExamBrowser.Configuration.ConfigurationData.DataValues"), true);
                    var settings = (AppSettings)values.GetType().GetMethod("LoadDefaultSettings", BindingFlags.Instance | BindingFlags.NonPublic).Invoke(values, null);
                    var mapper = Activator.CreateInstance(assembly.GetType("SafeExamBrowser.Configuration.ConfigurationData.DataMapper"), true);
                    mapper.GetType().GetMethod("Map", BindingFlags.Instance | BindingFlags.NonPublic).Invoke(mapper, new object[] { result.RawData, settings });
                    Require(settings.Browser.StartUrl == status.playUrl, "答题地址未进入 SEB 设置");
                    Require(settings.Security.KioskMode == KioskMode.CreateNewDesktop, "未使用独立答题桌面");
                    Require(settings.Service.Policy == ServicePolicy.Mandatory, "未要求系统服务");
                    Require(settings.ConfigurationMode == ConfigurationMode.Exam, "配置不是答题模式");
                    Require(!settings.Security.VerifySessionIntegrity, "仍启用旧的独立会话检查状态");
                    var allowedClient = false;
                    foreach (var application in settings.Applications.Whitelist)
                    {
                        if (application.ExecutableName == "SafeExamBrowser.Client.exe" && application.AllowRunning && string.IsNullOrWhiteSpace(application.Signature) && string.IsNullOrWhiteSpace(application.OriginalName) && application.ExecutablePath != null && application.ExecutablePath.EndsWith("Runtime")) allowedClient = true;
                    }
                    Require(allowedClient, "自建客户端未按忽略签名加入白名单");
                }
                Console.WriteLine("PASS: 静音记录恢复、视频暂停判定、SYSTEM 身份校验、外部令牌拒绝及真实 SEB 配置解析映射");
                return 0;
            }
            catch (Exception exception) { Console.Error.WriteLine(exception); return 1; }
        }
    }
}
