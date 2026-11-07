using System;
using System.IO;
using System.Text;
using System.Xml;

namespace QuizLock.Windows
{
    public static class ProfileWriter
    {
        private static readonly object gate=new object();
        public static string Write(string root, ClientStatus state)
        {
            lock(gate)
            {
            var directory = Path.Combine(root, "Profiles");
            Directory.CreateDirectory(directory);
            var path = Path.Combine(directory, state.cycleId + ".seb");
            if (File.Exists(path)) return path;
            using (var file = new FileStream(path, FileMode.CreateNew, FileAccess.Write, FileShare.Read))
            using (var writer = XmlWriter.Create(file, new XmlWriterSettings { Encoding = new UTF8Encoding(false), Indent = true }))
            {
                writer.WriteStartDocument(); writer.WriteStartElement("plist"); writer.WriteAttributeString("version", "1.0"); writer.WriteStartElement("dict");
                Value(writer, "startURL", "string", state.playUrl);
                Value(writer, "sebConfigPurpose", "integer", "0");
                Value(writer, "hashedQuitPassword", "string", Guid.NewGuid().ToString("N") + Guid.NewGuid().ToString("N"));
                Boolean(writer, "allowQuit", true);
                Boolean(writer, "createNewDesktop", true);
                Boolean(writer, "enableSessionVerification", false);
                // 发行版只把带官方证书指纹的进程当成 SEB 自己。本机构建对不上，窗口监视会杀掉客户端。
                // 不写 signature / originalName，SEB 就只按文件名放行，并且 runInBackground 避免启动时先把自己清掉。
                writer.WriteElementString("key", "permittedProcesses");
                writer.WriteStartElement("array");
                var runtime = Path.Combine(root, "Runtime");
                foreach (var executable in new[] { "SafeExamBrowser.Client.exe", "SafeExamBrowser.exe", "CefSharp.BrowserSubprocess.exe" }) Permitted(writer, executable, runtime);
                writer.WriteEndElement();
                writer.WriteEndElement(); writer.WriteEndElement(); writer.WriteEndDocument();
            }
            return path;
            }
        }
        private static void Permitted(XmlWriter writer, string executable, string directory)
        {
            writer.WriteStartElement("dict");
            Boolean(writer, "active", true);
            Boolean(writer, "autostart", false);
            Boolean(writer, "iconInTaskbar", false);
            Boolean(writer, "runInBackground", true);
            Value(writer, "os", "integer", "1");
            Value(writer, "executable", "string", executable);
            Value(writer, "path", "string", directory);
            Value(writer, "title", "string", executable);
            writer.WriteEndElement();
        }
        private static void Value(XmlWriter writer, string key, string type, string value) { writer.WriteElementString("key", key); writer.WriteElementString(type, value); }
        private static void Boolean(XmlWriter writer, string key, bool value) { writer.WriteElementString("key", key); writer.WriteStartElement(value ? "true" : "false"); writer.WriteEndElement(); }
    }
}
