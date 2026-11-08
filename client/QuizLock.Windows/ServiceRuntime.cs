using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Security.Principal;
using System.ServiceModel;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Web.Script.Serialization;

namespace QuizLock.Windows
{
    public sealed class HostConfiguration
    {
        public string installRoot;
        public string dataDirectory;
        public string managedUserSid;
    }

    public sealed class ServiceRuntime : IDisposable
    {
        private static ServiceRuntime current;
        private readonly object workerGate = new object();
        private readonly JavaScriptSerializer json = new JavaScriptSerializer { MaxJsonLength = 1024 * 1024 };
        private readonly HostConfiguration config;
        private readonly Func<bool> sessionRunning;
        private readonly Timer timer;
        private Process worker;
        private StreamWriter input;
        private StreamReader output;
        private Process agent;
        private int runtimePid;
        private int polling;
        private bool stopping;
        private bool disposed;

        private ServiceRuntime(Func<bool> sessionRunning)
        {
            this.sessionRunning = sessionRunning;
            var path = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.CommonApplicationData), "QuizLock", "client", "host.json");
            config = json.Deserialize<HostConfiguration>(File.ReadAllText(path, Encoding.UTF8));
            if (config == null || !Path.IsPathRooted(config.installRoot) || !Path.IsPathRooted(config.dataDirectory)) throw new InvalidDataException("客户端安装路径无效");
            new SecurityIdentifier(config.managedUserSid);
            timer = new Timer(Poll, null, Timeout.Infinite, Timeout.Infinite);
        }

        public static bool Active => current != null;
        public static void Start(Func<bool> sessionRunning)
        {
            var instance = new ServiceRuntime(sessionRunning);
            var initial = instance.Invoke(new Request { op = "status" });
            var updateDirectory = Path.Combine(instance.config.dataDirectory, "updates");
            Directory.CreateDirectory(updateDirectory);
            File.WriteAllText(Path.Combine(updateDirectory, "health.json"), instance.json.Serialize(new { version = initial.status?.update?.currentVersion, pid = Process.GetCurrentProcess().Id }), new UTF8Encoding(false));
            current = instance;
            instance.timer.Change(0, 1000);
        }

        private void EnsureWorker()
        {
            if (disposed) throw new ObjectDisposedException(nameof(ServiceRuntime));
            if (worker != null && !worker.HasExited) return;
            input?.Dispose(); output?.Dispose(); worker?.Dispose();
            var filename = Path.Combine(config.installRoot, "Engine", "quizlock-client.exe");
            worker = new Process
            {
                StartInfo = new ProcessStartInfo(filename, "--data-dir \"" + config.dataDirectory + "\"")
                {
                    UseShellExecute = false, CreateNoWindow = true,
                    RedirectStandardInput = true, RedirectStandardOutput = true, RedirectStandardError = true,
                    StandardOutputEncoding = Encoding.UTF8, StandardErrorEncoding = Encoding.UTF8
                }
            };
            worker.ErrorDataReceived += (sender, args) =>
            {
                if (args.Data == null) return;
                try { File.AppendAllText(Path.Combine(config.dataDirectory, "engine.log"), args.Data + Environment.NewLine, Encoding.UTF8); } catch (IOException) { }
            };
            worker.Start(); worker.BeginErrorReadLine();
            input = new StreamWriter(worker.StandardInput.BaseStream, new UTF8Encoding(false)) { AutoFlush = true };
            output = new StreamReader(worker.StandardOutput.BaseStream, Encoding.UTF8);
        }

        private Reply Invoke(Request request)
        {
            lock (workerGate)
            {
                EnsureWorker();
                var payload = new Dictionary<string, object> { { "op", request.op } };
                if (request.token != null) payload["token"] = request.token;
                if (request.cycleId != null) payload["cycleId"] = request.cycleId;
                if (request.password != null) payload["password"] = request.password;
                if (request.deliveryId != null) payload["deliveryId"] = request.deliveryId;
                if (request.licenseCode != null) payload["licenseCode"] = request.licenseCode;
                if (request.newPassword != null) payload["newPassword"] = request.newPassword;
                if (request.settings != null) payload["settings"] = request.settings;
                if (request.releaseId != null) payload["releaseId"] = request.releaseId;
                var serializer = new JavaScriptSerializer { MaxJsonLength = 1024 * 1024 };
                input.WriteLine(serializer.Serialize(payload));
                var response = output.ReadLineAsync();
                if (!response.Wait(5000)) { worker.Kill(); throw new TimeoutException("本地题库引擎无响应"); }
                var line = response.Result;
                if (line == null || line.Length > 1024 * 1024) throw new IOException("本地题库引擎响应无效");
                return serializer.Deserialize<Reply>(line);
            }
        }

        private bool TokenMatches(string token)
        {
            var state = Invoke(new Request { op = "status" }).status;
            return !string.IsNullOrEmpty(token) && state != null && state.token == token;
        }

        public static bool MatchesSession(string sid, string url)
        {
            var instance = current;
            if (instance == null) return false;
            try
            {
                var status = instance.Invoke(new Request { op = "status" }).status;
                return !instance.stopping && sid == instance.config.managedUserSid && status != null && !string.IsNullOrEmpty(status.playUrl) && string.Equals(status.playUrl, url, StringComparison.Ordinal);
            }
            catch { return false; }
        }

        public static bool AllowStop()
        {
            var instance = current;
            if (instance == null) return false;
            if (instance.stopping) return true;
            try { return instance.Invoke(new Request { op = "status" }).status?.restoreAuthorized == true; }
            catch { return false; }
        }

        public static string Exchange(string payload)
        {
            var instance = current;
            if (instance == null) throw new FaultException("本机客户端未初始化");
            var identity = ServiceSecurityContext.Current?.WindowsIdentity;
            if (identity == null || !identity.IsAuthenticated || identity.User?.Value != instance.config.managedUserSid) throw new FaultException("调用者不是受管账户");
            if (payload == null || payload.Length > 16384) throw new FaultException("本机请求过大");
            Request request;
            lock (instance.json) { request = instance.json.Deserialize<Request>(payload); }
            if (request == null || !SessionAgent.OwnedBy(request.pid, instance.config.managedUserSid)) throw new FaultException("调用进程身份无效");
            try
            {
                Reply reply;
                switch (request.op)
                {
                    case "status":
                        reply = instance.Invoke(new Request { op = "status" });
                        if (reply.status != null)
                        {
                            reply.status.sessionRunning = instance.sessionRunning();
                            if (!string.IsNullOrEmpty(reply.status.playUrl)) reply.status.profilePath=ProfileWriter.Write(instance.config.installRoot,reply.status);
                            if (instance.stopping) { reply.status.phase = "Restoring"; reply.status.restoreAuthorized = true; }
                        }
                        break;
                    case "profile":
                        var expectedRuntime = Path.Combine(instance.config.installRoot,"Runtime","SafeExamBrowser.exe");
                        var state = instance.Invoke(new Request { op="status" }).status;
                        var profile = state!=null&&!string.IsNullOrEmpty(state.playUrl)?ProfileWriter.Write(instance.config.installRoot,state):null;
                        reply=new Reply { ok=true,authorized=profile!=null&&SessionAgent.ExpectedProcess(request.pid,request.pid,expectedRuntime,instance.config.managedUserSid)&&string.Equals(Path.GetFullPath(request.profilePath??""),profile,StringComparison.OrdinalIgnoreCase) };
                        break;
                    case "authorize":
                        reply = instance.stopping && instance.TokenMatches(request.token) ? new Reply { ok = true, authorized = true } : instance.Invoke(request);
                        break;
                    case "enable": case "password": case "displayed": case "activate": case "settings": case "saveSettings": case "changePassword": case "checkUpdate": case "requestUpdate":
                        reply = instance.Invoke(request);
                        break;
                    case "started":
                        var expected = Path.Combine(instance.config.installRoot, "Runtime", "SafeExamBrowser.exe");
                        if (!SessionAgent.ExpectedProcess(request.runtimePid, request.pid, expected, instance.config.managedUserSid) || !instance.TokenMatches(request.token)) throw new InvalidOperationException("答题进程不匹配");
                        instance.runtimePid = request.runtimePid;
                        reply = new Reply { ok = true };
                        break;
                    case "ready":
                        if (!instance.sessionRunning() || !instance.TokenMatches(request.token)) throw new InvalidOperationException("答题桌面尚未就绪");
                        reply = instance.Invoke(new Request { op = "started", cycleId = request.cycleId });
                        break;
                    case "restored":
                        if (instance.stopping) { reply = new Reply { ok = true }; break; }
                        if (instance.sessionRunning() || SessionAgent.Running(instance.runtimePid)) throw new InvalidOperationException("答题桌面尚未恢复");
                        reply = instance.Invoke(request);
                        break;
                    default:
                        throw new InvalidOperationException("本机界面无权执行该操作");
                }
                lock (instance.json) { return instance.json.Serialize(reply); }
            }
            catch { return "{\"ok\":false,\"error\":\"本机状态已改变，请重试\"}"; }
        }

        private void Poll(object ignored)
        {
            if (stopping || Interlocked.Exchange(ref polling, 1) != 0) return;
            try
            {
                var status = Invoke(new Request { op = "status" }).status;
                if (status?.update?.state == "ready" && !sessionRunning() && !SessionAgent.Running(runtimePid))
                {
                    lock (workerGate)
                    {
                        if (Invoke(new Request { op = "beginUpdate" }).ok)
                        {
                            try
                            {
                                var updater = Path.Combine(config.dataDirectory, "updates", "updater.exe");
                                File.Copy(Path.Combine(config.installRoot, "Engine", "quizlock-client.exe"), updater, true);
                                Process.Start(new ProcessStartInfo(updater, "update-install --data-dir \"" + config.dataDirectory + "\" --install-root \"" + config.installRoot + "\"") { UseShellExecute = false, CreateNoWindow = true, WorkingDirectory = Path.GetDirectoryName(updater) })?.Dispose();
                            }
                            catch { Invoke(new Request { op = "updateLaunchFailed" }); }
                        }
                    }
                    return;
                }
                if (status?.update?.state == "installing") return;
                if (agent == null || agent.HasExited)
                {
                    agent?.Dispose();
                    var filename=Path.Combine(config.installRoot,"Agent","QuizLock.Agent.exe");
                    agent = SessionAgent.Existing(filename,config.managedUserSid) ?? SessionAgent.Start(filename,config.managedUserSid);
                }
            }
            catch { }
            finally { Interlocked.Exchange(ref polling, 0); }
        }

        public static void Stop()
        {
            var instance = current;
            if (instance == null) return;
            instance.stopping = true;
            instance.timer.Change(Timeout.Infinite, Timeout.Infinite);
            var deadline = DateTime.UtcNow.AddSeconds(10);
            while (instance.sessionRunning() && DateTime.UtcNow < deadline) Thread.Sleep(100);
            instance.Dispose();
            current = null;
        }

        public void Dispose()
        {
            timer.Dispose();
            lock (workerGate)
            {
                if (disposed) return;
                disposed = true;
                input?.Close();
                if (worker != null && !worker.HasExited && !worker.WaitForExit(5000)) worker.Kill();
                output?.Dispose(); worker?.Dispose(); agent?.Dispose();
            }
        }
    }
}
