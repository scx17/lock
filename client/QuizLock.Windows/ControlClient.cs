using System;
using System.Diagnostics;
using System.IdentityModel.Claims;
using System.Net.Security;
using System.Security.Principal;
using System.ServiceModel;
using System.Web.Script.Serialization;
using SafeExamBrowser.Communication.Contracts.QuizLock;

namespace QuizLock.Windows
{
    public static class ControlClient
    {
        public static Reply Send(Request request)
        {
            request.pid = Process.GetCurrentProcess().Id;
            var serializer = new JavaScriptSerializer { MaxJsonLength = 1024 * 1024 };
            var binding = new NetNamedPipeBinding(NetNamedPipeSecurityMode.Transport)
            {
                OpenTimeout = TimeSpan.FromSeconds(2),
                SendTimeout = TimeSpan.FromSeconds(5),
                ReceiveTimeout = TimeSpan.FromSeconds(5),
                MaxReceivedMessageSize = 1024 * 1024
            };
            binding.Security.Transport.ProtectionLevel = ProtectionLevel.EncryptAndSign;
            binding.ReaderQuotas.MaxStringContentLength = 1024 * 1024;
            var system = new SecurityIdentifier(WellKnownSidType.LocalSystemSid, null);
            var identity = EndpointIdentity.CreateIdentity(Claim.CreateWindowsSidClaim(system));
            var endpoint = new EndpointAddress(new Uri("net.pipe://localhost/quizlock/service/quizlock"), identity);
            var factory = new ChannelFactory<IQuizLockCommunication>(binding, endpoint);
            IClientChannel channel = null;
            try
            {
                var service = factory.CreateChannel();
                channel = (IClientChannel)service;
                var reply = serializer.Deserialize<Reply>(service.Exchange(serializer.Serialize(request)));
                channel.Close();
                factory.Close();
                return reply ?? new Reply { error = "系统服务未返回状态" };
            }
            catch
            {
                channel?.Abort();
                factory.Abort();
                return new Reply { error = "无法连接本机系统服务" };
            }
        }

        public static string Token(string url)
        {
            Uri uri;
            if (!Uri.TryCreate(url, UriKind.Absolute, out uri) || uri.Host != "127.0.0.1" || !uri.AbsolutePath.StartsWith("/play/", StringComparison.Ordinal)) return null;
            return uri.AbsolutePath.Substring(6);
        }

        public static bool Authorized(string url)
        {
            var token = Token(url);
            return token != null && Send(new Request { op = "authorize", token = token }).authorized;
        }

        public static bool Password(string password)
        {
            return Send(new Request { op = "password", password = password }).authorized;
        }

        public static bool Profile(string path)
        {
            return Send(new Request { op = "profile", profilePath = path }).authorized;
        }
    }
}
