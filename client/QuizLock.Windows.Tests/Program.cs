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

        private static int Main()
        {
            var directory = Path.Combine(Path.GetTempPath(), "quizlock-native-test-" + Guid.NewGuid().ToString("N"));
            try
            {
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
                }
                Console.WriteLine("PASS: SYSTEM 身份校验、外部令牌拒绝及真实 SEB 配置解析映射");
                return 0;
            }
            catch (Exception exception) { Console.Error.WriteLine(exception); return 1; }
        }
    }
}
